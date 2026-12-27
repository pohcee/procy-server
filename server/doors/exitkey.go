package doors

import (
	"context"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// An entry learns its exits' keys from the server (Definition.Exits). A node reads the key of an exit connected to
// another node from the database and keeps it for SyncEvery, so a first or new key (an exit that connected for the
// first time, or was reinstalled) would reach the entry only minutes later. Three things bring it at once:
//   - the node an exit connects to, when it can list the doors (Store), tells every node (Changed) about each of the
//     exit's doors when the exit's key isn't the one it saw last: they read the exits' keys again and sync the entries;
//   - a node that sends an entry a door without any exit's key (a device process can't be told) reads the keys again
//     and sends the door again after noKeyAgain, then less often, up to SyncEvery;
//   - an attempt that failed with wrong_key makes the entry's node read that exit's key again and sync the entry;
//   - an entry that answers a door with exits not_configured (its config may name only a key the exit got since, and
//     then it never attempts) makes its node read the exits' keys again, at the waits of a door without keys: after
//     noKeyAgain, doubling up to SyncEvery while it stays so.
// The same waits bring the doors again to an entry that didn't answer put_doors, and to one that answered a door
// address_in_use: without them its status would stay so until the next sync of every entry, SyncEvery later.
// None of this lets a key through to an entry without [doors] from_server that its config doesn't name: it checks every
// key against its own.

// noKeyAgain is the first wait before an entry that got a door without any exit's key gets it again; it doubles up
// to SyncEvery.
const noKeyAgain = 10 * time.Second

// keyAgainEvery is how often an entry is synced again after wrong_key, at most.
const keyAgainEvery = 10 * time.Second

// exitKeys is what Service keeps for this.
type exitKeys struct {
	mu   sync.Mutex
	seen map[clientKey]string // the key an exit connected here last had
	// later: the entries with a sync waiting; wait: the next wait of an entry without keys; last: the last sync
	// after wrong_key
	later map[clientKey]bool
	wait  map[clientKey]time.Duration
	last  map[clientKey]time.Time
	// tell: the doors whose nodes are still to be told, in order, each once; workers: the goroutines telling them
	tell    []doorKey
	telling map[doorKey]bool
	workers int
}

// tellWorkers is how many goroutines tell the nodes about the doors of exits with a new key at most: a door whose
// nodes don't answer holds up only one of them.
const tellWorkers = 4

func (k *exitKeys) init() {
	if k.seen == nil {
		k.seen, k.later, k.wait, k.last = map[clientKey]string{}, map[clientKey]bool{}, map[clientKey]time.Duration{},
			map[clientKey]time.Time{}
		k.telling = map[doorKey]bool{}
	}
}

// exitConnected is called by the sync of client, connected here: when its key isn't the one this node saw last, the
// nodes are told about each door that has it as an exit (tellExitDoors: a few workers, each door once while it waits).
// Without a Store (a device process) it does nothing.
func (s *Service) exitConnected(ctx context.Context, client *clientdata.Client) {
	if s.opts.Store == nil || client.DeviceKey == "" {
		return
	}
	_, tid := tenantContext(ctx)
	ck := clientKey{tid, client.GetID()}
	s.keys.mu.Lock()
	s.keys.init()
	same := s.keys.seen[ck] == client.DeviceKey
	s.keys.seen[ck] = client.DeviceKey
	if len(s.keys.seen) > 100000 { // keep it small: forgetting means telling the nodes once more
		clear(s.keys.seen)
	}
	s.keys.mu.Unlock()
	if same {
		return
	}
	list, err := s.opts.Store.ListByClient(ctx, ck.id)
	if err != nil {
		s.log.Errorf("tunnels between devices of client %s: reading them failed: %v", ck.id, err)
		return
	}
	s.keys.mu.Lock()
	defer s.keys.mu.Unlock()
	for _, d := range list {
		if dk := (doorKey{tid, d.ID}); d.IsExit(ck.id) && !s.keys.telling[dk] {
			s.keys.telling[dk] = true
			s.keys.tell = append(s.keys.tell, dk)
		}
	}
	for s.keys.workers < min(tellWorkers, len(s.keys.tell)) {
		s.keys.workers++
		go s.tellExitDoors(context.WithoutCancel(ctx))
	}
}

// tellExitDoors is one of at most tellWorkers goroutines that tell the nodes about the doors of exitConnected, one
// door after another: after a restart every exit's key is new to this node, and its doors would otherwise each start a
// goroutine and a round of peer calls at once.
func (s *Service) tellExitDoors(ctx context.Context) {
	for {
		s.keys.mu.Lock()
		if len(s.keys.tell) == 0 {
			s.keys.workers--
			s.keys.mu.Unlock()
			return
		}
		dk := s.keys.tell[0]
		s.keys.tell = s.keys.tell[1:]
		delete(s.keys.telling, dk)
		s.keys.mu.Unlock()
		s.Changed(tenant.WithID(ctx, dk.tid), dk.id)
	}
}

// keyLater schedules the next sync of entry ck while it must get its doors again soon (again: a door without any exit's
// key, or one it couldn't take yet); else it resets the wait.
func (s *Service) keyLater(ctx context.Context, ck clientKey, again bool) {
	s.keys.mu.Lock()
	defer s.keys.mu.Unlock()
	s.keys.init()
	if !again {
		delete(s.keys.wait, ck)
		return
	}
	wait := s.keys.wait[ck]
	if wait == 0 {
		wait = s.noKeyAgain
	}
	s.keys.wait[ck] = min(2*wait, SyncEvery)
	s.syncLaterLocked(ctx, ck, wait)
}

// keyFailed is called when an attempt of entry to exit failed with code: on wrong_key, the exit's key is read again
// and the entry synced, at most every keyAgainEvery.
func (s *Service) keyFailed(ctx context.Context, entry, exit, code string) {
	if code != session.CodeWrongKey {
		return
	}
	_, tid := tenantContext(ctx)
	ck := clientKey{tid, entry}
	s.mu.Lock()
	delete(s.names, clientKey{tid, exit})
	s.mu.Unlock()
	s.keys.mu.Lock()
	defer s.keys.mu.Unlock()
	s.keys.init()
	wait := max(keyAgainEvery-time.Since(s.keys.last[ck]), 0)
	if s.syncLaterLocked(ctx, ck, wait) {
		s.keys.last[ck] = time.Now().Add(wait)
	}
}

// syncLaterLocked syncs entry ck after wait, unless a sync is waiting already; with s.keys.mu held.
func (s *Service) syncLaterLocked(ctx context.Context, ck clientKey, wait time.Duration) bool {
	if s.keys.later[ck] {
		return false
	}
	s.keys.later[ck] = true
	ctx = tenant.WithID(context.WithoutCancel(ctx), ck.tid)
	time.AfterFunc(wait, func() {
		s.keys.mu.Lock()
		delete(s.keys.later, ck)
		s.keys.mu.Unlock()
		s.Sync(ctx, ck.id)
	})
	return true
}
