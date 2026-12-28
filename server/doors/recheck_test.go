package doors

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sharedoors "github.com/pohcee/procy-server/share/doors"
)

// unreliable is a DeviceStore whose reads of a door fail while fails is above 0 (each takes one off), and that counts them.
type unreliable struct {
	StoreDevices
	fails, reads atomic.Int32
}

func (u *unreliable) Door(ctx context.Context, id string) (*Door, error) {
	u.reads.Add(1)
	if u.fails.Add(-1) >= 0 {
		return nil, errNoNode
	}
	return u.StoreDevices.Door(ctx, id)
}

func newUnreliable(t *testing.T) (*harness, *unreliable) {
	u := &unreliable{}
	h := newHarness(t, func(o *ServiceOptions) {
		u.StoreDevices = StoreDevices{Store: o.Store}
		o.Devices, o.Store = u, nil
	})
	h.svc.readAgain = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond}
	return h, u
}

// A door that was turned off and can't be read at first still ends its connections.
func TestChangedReadsAgain(t *testing.T) {
	h, u := newUnreliable(t)
	p := h.pair("d1")
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	off := p.door
	off.Enabled = false
	h.store.put(off)
	puts := p.entry.putCount()
	u.fails.Store(2)
	h.svc.Changed(tenantCtx(), "d1")
	assert.True(t, ended(c.conn, time.Second))
	assert.Equal(t, puts+1, p.entry.putCount(), "the entry gets its doors")
}

// A change that another node tells of is rechecked at once and synced after it (PeerChanged): the recheck doesn't
// forget the entry, which must hear that its door was deleted, or moved to another entry.
func TestRecheckBeforeTheChange(t *testing.T) {
	h := newHarness(t)
	p := h.pair("d1")
	other := h.pair("d2")
	h.svc.Sync(tenantCtx(), p.entry.id)
	puts := p.entry.putCount()

	moved := p.door
	moved.EntryClientID, moved.EntryClientIDs = other.entry.id, nil
	h.store.put(moved)
	h.svc.Recheck(tenantCtx(), "d1")
	h.svc.ChangedHere(tenantCtx(), "d1")
	assert.Equal(t, puts+1, p.entry.putCount(), "the entry it had")

	puts = other.entry.putCount()
	_, _ = h.store.Delete(tenantCtx(), "d1")
	h.svc.Recheck(tenantCtx(), "d1")
	h.svc.ChangedHere(tenantCtx(), "d1")
	assert.Equal(t, puts+1, other.entry.putCount(), "deleted")
	h.svc.mu.Lock()
	defer h.svc.mu.Unlock()
	assert.NotContains(t, h.svc.entries, doorKey{testTenant, "d1"}, "forgotten once told")
}

// A door that was changed and can't be read ends its connections, here and for other nodes; the timer, which doesn't
// know of a change, keeps them.
func TestChangedCantRead(t *testing.T) {
	h, u := newUnreliable(t)
	p := h.pair("d1")
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	served, err := h.svc.OpenForPeer(context.Background(), p.peerOpen())
	require.NoError(t, err)
	defer served.Close()
	require.Len(t, h.svc.served, 1)

	u.fails.Store(1000)
	h.svc.recheckUsed(context.Background())
	assert.True(t, alive(c.conn, time.Second), "an outage alone ends nothing")
	h.svc.Recheck(tenantCtx(), "d1")
	assert.True(t, ended(c.conn, time.Second))
	require.Eventually(t, func() bool {
		h.svc.mu.Lock()
		defer h.svc.mu.Unlock()
		return len(h.svc.served) == 0
	}, time.Second, 10*time.Millisecond)
}

// A client that asks for doors that aren't its own is refused without reading them after a while; the doors it was given
// still work.
func TestUnknownDoorsAreLimited(t *testing.T) {
	h, u := newUnreliable(t)
	p := h.pair("d1")
	h.svc.Sync(tenantCtx(), p.entry.id)
	before := u.reads.Load()
	for i := range 300 {
		_, err := p.entry.open(fmt.Sprintf("made-up-%d", i), "192.0.2.31", p.exit.key.Fingerprint(), p.echo.addr)
		require.Error(t, err)
	}
	ck := clientKey{testTenant, p.entry.id}
	for i := range 300 {
		_, _ = h.svc.entryDoor(tenantCtx(), ck, fmt.Sprintf("denied-%d", i))
	}
	assert.Less(t, u.reads.Load()-before, int32(unknownBurst+30), "of 600 unknown doors")
	_, err := p.open("192.0.2.31")
	require.NoError(t, err)

	// doors of its own that weren't synced to it yet don't count
	other := h.pair("d2")
	for range 2 * unknownBurst {
		d, err := h.svc.entryDoor(tenantCtx(), clientKey{testTenant, other.entry.id}, "d2")
		require.NoError(t, err)
		require.NotNil(t, d)
	}
}

// Entry clients that don't answer don't hold up the check of the open connections, nor each other.
func TestTimersDontWaitForEntries(t *testing.T) {
	h := newHarness(t)
	sync, recheck := make(chan time.Time), make(chan time.Time)
	h.svc.tick, h.svc.recheckTick = sync, recheck
	release := make(chan struct{})
	defer close(release)
	var asked atomic.Int32
	p := h.pair("d1")
	for _, q := range []*pair{p, h.pair("d2")} {
		h.svc.Sync(tenantCtx(), q.entry.id)
		q.entry.mu.Lock()
		q.entry.putReply = func(sharedoors.Put) sharedoors.PutReply {
			asked.Add(1)
			<-release
			return sharedoors.PutReply{}
		}
		q.entry.mu.Unlock()
	}
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.svc.Run(ctx)
	sync <- time.Now()
	require.Eventually(t, func() bool { return asked.Load() == 2 }, 2*time.Second, 10*time.Millisecond, "both at once")
	_, _ = h.store.Delete(tenantCtx(), "d1")
	recheck <- time.Now()
	assert.True(t, ended(c.conn, time.Second))
}
