package doors

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

// peerCluster delivers Changed to other nodes as peer.DoorsCluster does (Node.PeerChanged: ChangedHere).
type peerCluster struct {
	fakeCluster
	mu    sync.Mutex
	nodes []*Service
}

func (c *peerCluster) Changed(ctx context.Context, id string) {
	c.fakeCluster.Changed(ctx, id)
	c.mu.Lock()
	nodes := c.nodes
	c.mu.Unlock()
	for _, n := range nodes {
		n.ChangedHere(ctx, id)
	}
}

// storedKeys is the database's record of the devices' names and keys, as ServiceOptions.StoredClient reads it.
type storedKeys struct {
	mu   sync.Mutex
	keys map[string]string
}

func (s *storedKeys) set(id, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[id] = key
}

func (s *storedKeys) read(_ context.Context, id string) (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return id + "-name", s.keys[id]
}

// lastExits is what the entry got last for door id: the exits' keys.
func lastExits(d *device, id string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.puts) == 0 {
		return nil
	}
	var keys []string
	for _, def := range d.puts[len(d.puts)-1].Doors {
		if def.ID == id {
			for _, x := range def.Exits {
				keys = append(keys, x.Key)
			}
		}
	}
	return keys
}

// An exit that connects with its first key, or a new one, to another node than the entry's: the entry gets the key
// at once, not after the 5 minutes that node keeps what it read (#41 M-b).
func TestExitKeyReachesEntriesOnOtherNodes(t *testing.T) {
	db := &storedKeys{keys: map[string]string{}}
	cluster := &peerCluster{}
	a := newHarness(t, func(o *ServiceOptions) { o.StoredClient = db.read }) // the entry's node
	b := newHarness(t, func(o *ServiceOptions) {                             // the exit's node, which serves the API
		o.Store = a.store
		o.StoredClient = db.read
		o.Cluster = cluster
	})
	b.store = a.store
	cluster.nodes = []*Service{a.svc}

	entry := a.connect(testTenant, "entry", takesFailover)
	exitKey := newKey(t)
	d := Door{TenantID: testTenant, ID: "d1", Name: "d1", EntryClientID: "entry", Listen: "192.0.2.20:5432",
		Sources: []string{"192.0.2.0/24"}, ExitClientID: "exit", Target: "127.0.0.1:5432", Enabled: true}
	a.store.put(d)
	a.svc.Sync(tenantCtx(), "entry")
	assert.Empty(t, lastExits(entry, "d1"), "the exit never connected: no key")

	// its first connection
	exit := b.connectKey(testTenant, "exit", takesFailover, exitKey, nil)
	db.set("exit", exitKey.Fingerprint())
	b.svc.Sync(tenantCtx(), "exit")
	require.Eventually(t, func() bool {
		return assert.ObjectsAreEqual([]string{exitKey.Fingerprint()}, lastExits(entry, "d1"))
	}, 3*time.Second, 20*time.Millisecond)

	// reinstalled: a new key; the entry's node still has the old one in its cache
	_ = exit.conn.Close()
	newExitKey := newKey(t)
	b.connectKey(testTenant, "exit", takesFailover, newExitKey, nil)
	db.set("exit", newExitKey.Fingerprint())
	b.svc.Sync(tenantCtx(), "exit")
	require.Eventually(t, func() bool {
		return assert.ObjectsAreEqual([]string{newExitKey.Fingerprint()}, lastExits(entry, "d1"))
	}, 3*time.Second, 20*time.Millisecond)

	// the same key again (the daily reconnect): nothing to tell
	before := len(cluster.changed)
	b.svc.Sync(tenantCtx(), "exit")
	assert.Len(t, cluster.changed, before)
}

// A node that can't tell the others (a device process) still gets a first key soon: while a door it sends has no
// exit with a known key, it reads the keys again and sends the door again within seconds (#41 M-b).
func TestEntryWithoutExitKeysSyncedAgain(t *testing.T) {
	db := &storedKeys{keys: map[string]string{}}
	h := newHarness(t, func(o *ServiceOptions) { o.StoredClient = db.read })
	h.svc.noKeyAgain = 50 * time.Millisecond
	entry := h.connect(testTenant, "entry", takesFailover)
	h.store.put(Door{TenantID: testTenant, ID: "d1", Name: "d1", EntryClientID: "entry", Listen: "192.0.2.20:5432",
		Sources: []string{"192.0.2.0/24"}, ExitClientID: "exit", Target: "127.0.0.1:5432", Enabled: true})
	h.svc.Sync(tenantCtx(), "entry")
	assert.Empty(t, lastExits(entry, "d1"))
	key := newKey(t).Fingerprint()
	db.set("exit", key) // connected to another node
	require.Eventually(t, func() bool { return assert.ObjectsAreEqual([]string{key}, lastExits(entry, "d1")) },
		3*time.Second, 20*time.Millisecond)
}

// An entry whose attempt failed because the exit has another key than the server sent (wrong_key): the server reads
// the exit's key again and sends the door again. A key that the entry's config doesn't name is still never used:
// that is the entry's check (#41 M-b).
func TestWrongKeyReadsTheKeyAgain(t *testing.T) {
	db := &storedKeys{keys: map[string]string{}}
	h := newHarness(t, func(o *ServiceOptions) { o.StoredClient = db.read })
	entry := h.connect(testTenant, "entry", takesFailover)
	h.store.put(Door{TenantID: testTenant, ID: "d1", Name: "d1", EntryClientID: "entry", Listen: "192.0.2.20:5432",
		Sources: []string{"192.0.2.0/24"}, ExitClientID: "exit", Target: "127.0.0.1:5432", Enabled: true})
	old := newKey(t).Fingerprint()
	db.set("exit", old)
	h.svc.Sync(tenantCtx(), "entry")
	assert.Equal(t, []string{old}, lastExits(entry, "d1"))
	fresh := newKey(t).Fingerprint()
	db.set("exit", fresh)
	h.svc.keyFailed(tenantCtx(), "entry", "exit", session.CodeWrongKey)
	require.Eventually(t, func() bool { return assert.ObjectsAreEqual([]string{fresh}, lastExits(entry, "d1")) },
		3*time.Second, 20*time.Millisecond)
}

// notConfiguredUnless is an entry's answer to put_doors when its config names only the key want for the exits: a door
// without that key is not_configured (the entry never attempts, so wrong_key can't happen).
func notConfiguredUnless(want string) func(sharedoors.Put) sharedoors.PutReply {
	return func(p sharedoors.Put) sharedoors.PutReply {
		r := sharedoors.PutReply{}
		for _, d := range p.Doors {
			st := sharedoors.Status{ID: d.ID, State: sharedoors.StateNotConfigured, Detail: "no exit key of the config"}
			for _, x := range d.Exits {
				if x.Key == want {
					st = sharedoors.Status{ID: d.ID, State: sharedoors.StateListening}
				}
			}
			r.Doors = append(r.Doors, st)
		}
		return r
	}
}

// A device process (no Store: it can't tell the other nodes) whose entry's config names only the exit's new key: the
// entry answers not_configured and never attempts, so no wrong_key comes. The node reads the exit's key again and
// sends the door again within seconds; a door that stays not_configured is read again ever less often, up to
// SyncEvery (#41 M-3).
func TestNotConfiguredReadsTheKeysAgain(t *testing.T) {
	db := &storedKeys{keys: map[string]string{}}
	reads := atomic.Int32{}
	h := newHarness(t, func(o *ServiceOptions) {
		o.StoredClient = func(ctx context.Context, id string) (string, string) {
			reads.Add(1)
			return db.read(ctx, id)
		}
	})
	h.svc.noKeyAgain = 50 * time.Millisecond
	old, fresh := newKey(t).Fingerprint(), newKey(t).Fingerprint()
	db.set("exit", old)
	entry := h.connect(testTenant, "entry", takesFailover)
	entry.mu.Lock()
	entry.putReply = notConfiguredUnless(fresh)
	entry.mu.Unlock()
	h.store.put(Door{TenantID: testTenant, ID: "d1", Name: "d1", EntryClientID: "entry", Listen: "192.0.2.20:5432",
		Sources: []string{"192.0.2.0/24"}, ExitClientID: "exit", Target: "127.0.0.1:5432", Enabled: true})
	h.svc.Sync(tenantCtx(), "entry")
	assert.Equal(t, []string{old}, lastExits(entry, "d1"))

	db.set("exit", fresh) // reinstalled, connected to another node
	require.Eventually(t, func() bool { return assert.ObjectsAreEqual([]string{fresh}, lastExits(entry, "d1")) },
		3*time.Second, 20*time.Millisecond)

	// a door that stays not_configured: the reads back off
	entry.mu.Lock()
	entry.putReply = notConfiguredUnless("a key no exit has")
	entry.mu.Unlock()
	h.svc.Sync(tenantCtx(), "entry")
	reads.Store(0)
	time.Sleep(1600 * time.Millisecond)
	// 50 ms doubling: about 5 reads in 1.6 s (100, 200, 400, 800 ms), not the 30 of a read every 50 ms
	assert.LessOrEqual(t, reads.Load(), int32(8), "backed off")
}

// stuckCluster is a fakeCluster whose Changed waits for gate (when set) and, of door stuck, for release, and that counts
// the calls under way.
type stuckCluster struct {
	fakeCluster
	stuck   string
	gate    chan struct{}
	release chan struct{}
	now     atomic.Int32
	most    atomic.Int32
}

func (c *stuckCluster) Changed(ctx context.Context, id string) {
	n := c.now.Add(1)
	defer c.now.Add(-1)
	for {
		m := c.most.Load()
		if n <= m || c.most.CompareAndSwap(m, n) {
			break
		}
	}
	if c.gate != nil {
		<-c.gate
	}
	c.fakeCluster.Changed(ctx, id)
	if id == c.stuck {
		<-c.release
	}
	time.Sleep(5 * time.Millisecond)
}

// A node with every role that restarts sees each exit's key for the first time: it tells the nodes about the exits'
// doors with a few workers (tellWorkers), each door once however many of its exits connect while it waits, not with
// a goroutine per door; a door whose nodes don't answer holds up only its worker (#41 L-2).
func TestExitKeysToldByFewWorkers(t *testing.T) {
	// the nodes answer only once every exit has connected: however slow the machine, the workers have taken at most
	// tellWorkers doors off the queue by then
	cluster := &stuckCluster{stuck: "d0", gate: make(chan struct{}), release: make(chan struct{})}
	h := newHarness(t, func(o *ServiceOptions) { o.Cluster = cluster })
	h.svc.opts.Store = h.store
	const n = 40
	for i := range n {
		h.store.put(Door{TenantID: testTenant, ID: fmt.Sprintf("d%d", i), Name: "d", EntryClientID: "entry",
			Listen: fmt.Sprintf("192.0.2.20:%d", 5000+i), Sources: []string{"192.0.2.0/24"}, ExitClientID: fmt.Sprintf("x%d", i),
			ExitClientIDs: []string{fmt.Sprintf("x%d", i), "shared"}, Target: "127.0.0.1:5432", Enabled: true})
	}
	ctx := tenantCtx()
	for i := range n {
		h.svc.exitConnected(ctx, &clientdata.Client{ID: fmt.Sprintf("x%d", i), DeviceKey: fmt.Sprintf("SHA256:k%d", i)})
	}
	h.svc.exitConnected(ctx, &clientdata.Client{ID: "shared", DeviceKey: "SHA256:shared"})
	close(cluster.gate)
	told := func() map[string]int {
		cluster.mu.Lock()
		defer cluster.mu.Unlock()
		seen := map[string]int{}
		for _, c := range cluster.changed {
			seen[c]++
		}
		return seen
	}
	// d0 doesn't answer: the others are told meanwhile
	require.Eventually(t, func() bool { return len(told()) == n }, 5*time.Second, 10*time.Millisecond)
	assert.LessOrEqual(t, cluster.most.Load(), int32(tellWorkers), "at most tellWorkers at once")
	assert.Greater(t, cluster.most.Load(), int32(1), "more than one")
	close(cluster.release)
	time.Sleep(100 * time.Millisecond)
	total := 0
	for _, k := range told() {
		total += k
	}
	// once each, those being told when the shared exit connected aside: their news came after (their shared key)
	assert.LessOrEqual(t, total, n+tellWorkers)
}

// An entry that couldn't take its door when it got it: it refused put_doors (its doors weren't ready), or another
// program held the door's address. The door is sent again within seconds, not only at the next sync of every entry
// (SyncEvery), so its status doesn't stay "hasn't answered" or address_in_use for minutes.
func TestDoorSentAgainUntilTheEntryTakesIt(t *testing.T) {
	inUse := func(p sharedoors.Put) sharedoors.PutReply {
		r := sharedoors.PutReply{}
		for _, d := range p.Doors {
			r.Doors = append(r.Doors, sharedoors.Status{ID: d.ID, State: sharedoors.StateAddressInUse, Detail: "in use"})
		}
		return r
	}
	listening := func(p sharedoors.Put) sharedoors.PutReply {
		r := sharedoors.PutReply{}
		for _, d := range p.Doors {
			r.Doors = append(r.Doors, sharedoors.Status{ID: d.ID, State: sharedoors.StateListening})
		}
		return r
	}
	for name, first := range map[string]func(*device){
		"refused":        func(d *device) { d.refuse = 1 },
		"address in use": func(d *device) { d.putReply = inUse },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.svc.noKeyAgain = 50 * time.Millisecond
			h.connect(testTenant, "exit", takesFailover)
			entry := h.connect(testTenant, "entry", takesFailover)
			door := Door{TenantID: testTenant, ID: "d1", Name: "d1", EntryClientID: "entry", Listen: "192.0.2.20:5432",
				Sources: []string{"192.0.2.0/24"}, ExitClientID: "exit", Target: "127.0.0.1:5432", Enabled: true}
			h.store.put(door)
			entry.mu.Lock()
			first(entry)
			entry.mu.Unlock()
			h.svc.Sync(tenantCtx(), "entry")
			assert.NotEqual(t, sharedoors.StateListening, stateOf(h.svc.Reply(door)))

			entry.mu.Lock()
			entry.putReply = listening
			entry.mu.Unlock()
			require.Eventually(t, func() bool { return stateOf(h.svc.Reply(door)) == sharedoors.StateListening },
				3*time.Second, 20*time.Millisecond)

			// taken: no more syncs than the periodic one
			n := entry.putCount()
			time.Sleep(300 * time.Millisecond)
			assert.Equal(t, n, entry.putCount(), "not sent again once taken")
		})
	}
}

func stateOf(st *sharedoors.Status) string {
	if st == nil {
		return ""
	}
	return st.State
}
