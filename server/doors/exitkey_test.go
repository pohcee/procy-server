package doors

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
