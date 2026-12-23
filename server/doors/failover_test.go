package doors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/tunnelactivity"
	chshare "github.com/pohcee/procy-server/share"
	sharedoors "github.com/pohcee/procy-server/share/doors"
)

var takesFailover = chshare.ConnectionRequest{ConnectVersion: 1, DoorsVersion: sharedoors.VersionFailover}

// group is a door with two entries and two exits, each exit allowing both entries.
type group struct {
	entries, exits []*device
	echo           *echo
	door           Door
}

func (h *harness) group(id string) *group {
	h.t.Helper()
	g := &group{echo: newEcho(h.t)}
	for _, n := range []string{"-entry1", "-entry2"} {
		g.entries = append(g.entries, h.connect(testTenant, id+n, takesFailover))
	}
	for _, n := range []string{"-exit1", "-exit2"} {
		g.exits = append(g.exits, h.connect(testTenant, id+n, takesFailover))
	}
	g.door = Door{TenantID: testTenant, ID: id, Name: "door " + id, Listen: "192.0.2.20:5432", Target: g.echo.addr,
		Sources: []string{"192.0.2.0/24"}, Enabled: true,
		EntryClientID: g.entries[0].id, EntryClientIDs: []string{g.entries[0].id, g.entries[1].id},
		ExitClientID: g.exits[0].id, ExitClientIDs: []string{g.exits[0].id, g.exits[1].id}}
	h.store.put(g.door)
	for _, x := range g.exits {
		for _, e := range g.entries {
			x.allowExit(g.echo.addr, e)
		}
	}
	return g
}

// openVia opens a connection from entry through exit (exitID in the EntryOpen; "": none, version 1).
func (g *group) openVia(entry *device, exitID string, exitKey string) (*entryConn, error) {
	open := sharedoors.EntryOpen{V: sharedoors.Version, DoorID: g.door.ID, SourceIP: "192.0.2.31", SourcePort: 40000}
	if exitID != "" {
		open.V, open.ExitID = sharedoors.VersionFailover, exitID
	}
	data, _ := json.Marshal(open)
	return entry.openRaw(data, exitKey, g.echo.addr, true)
}

func TestSyncSendsTheExits(t *testing.T) {
	h := newHarness(t)
	g := h.group("d1")
	for _, e := range g.entries {
		h.svc.Sync(tenantCtx(), e.id)
		require.Equal(t, 1, e.putCount(), "every entry of the door gets it")
		e.mu.Lock()
		def := e.puts[0].Doors[0]
		e.mu.Unlock()
		assert.Equal(t, []sharedoors.Exit{
			{ID: g.exits[0].id, Name: g.exits[0].id + "-name", Key: g.exits[0].key.Fingerprint()},
			{ID: g.exits[1].id, Name: g.exits[1].id + "-name", Key: g.exits[1].key.Fingerprint()},
		}, def.Exits, "in the door's order, with each key")
		assert.Equal(t, g.exits[0].id+"-name", def.ExitName, "the first, for a client before failover")
	}

	// one exit: the list too, so that an entry that lists more keys than the door's exits pins the right one
	p := h.pair("d2")
	h.svc.Sync(tenantCtx(), p.entry.id)
	p.entry.mu.Lock()
	assert.Equal(t, []sharedoors.Exit{{ID: p.exit.id, Name: p.exit.id + "-name", Key: p.exit.key.Fingerprint()}},
		p.entry.puts[0].Doors[0].Exits)
	p.entry.mu.Unlock()
}

func TestEntryChoosesTheExit(t *testing.T) {
	h := newHarness(t)
	g := h.group("d1")
	h.svc.Sync(tenantCtx(), g.entries[1].id)

	// the second entry through the second exit
	c, err := g.openVia(g.entries[1], g.exits[1].id, g.exits[1].key.Fingerprint())
	require.NoError(t, err)
	roundTrip(t, c.conn, []byte("through exit 2"))
	_ = c.conn.Close()
	assert.Equal(t, int32(0), g.exits[0].channels.Load())
	assert.Equal(t, int32(1), g.exits[1].channels.Load())

	// version 1, or version 2 without exit_id: the first exit
	c, err = g.openVia(g.entries[1], "", g.exits[0].key.Fingerprint())
	require.NoError(t, err)
	_ = c.conn.Close()
	assert.Equal(t, int32(1), g.exits[0].channels.Load())

	// an exit that isn't the door's: refused, nothing sent to it
	other := h.connect(testTenant, "other", takesFailover)
	_, err = g.openVia(g.entries[1], other.id, other.key.Fingerprint())
	var refused *ssh.OpenChannelError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, CodeExitUnknown, refused.Message)
	assert.Equal(t, int32(0), other.channels.Load())
	// nor an entry as the exit
	_, err = g.openVia(g.entries[1], g.entries[0].id, g.entries[0].key.Fingerprint())
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, CodeExitUnknown, refused.Message)
	assert.Equal(t, int32(0), g.entries[0].channels.Load())

	// the exit device's key is pinned by the entry: the server can't send it elsewhere
	_, err = g.openVia(g.entries[1], g.exits[1].id, g.exits[0].key.Fingerprint())
	require.Error(t, err)
}

func TestExitOfflineFailsFast(t *testing.T) {
	h := newHarness(t)
	g := h.group("d1")
	h.clients.remove(testTenant, g.exits[0].id)
	start := time.Now()
	_, err := g.openVia(g.entries[0], g.exits[0].id, g.exits[0].key.Fingerprint())
	var refused *ssh.OpenChannelError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, CodeExitOffline, refused.Message)
	assert.Less(t, time.Since(start), 2*time.Second)
	// the next one works
	c, err := g.openVia(g.entries[0], g.exits[1].id, g.exits[1].key.Fingerprint())
	require.NoError(t, err)
	_ = c.conn.Close()
}

// A removed exit ends the connections through it, not the others.
func TestRemovedExitEndsItsConnections(t *testing.T) {
	h := newHarness(t)
	g := h.group("d1")
	c1, err := g.openVia(g.entries[0], g.exits[0].id, g.exits[0].key.Fingerprint())
	require.NoError(t, err)
	defer c1.conn.Close()
	c2, err := g.openVia(g.entries[0], g.exits[1].id, g.exits[1].key.Fingerprint())
	require.NoError(t, err)
	defer c2.conn.Close()

	d := g.door
	d.ExitClientIDs = []string{g.exits[0].id}
	h.store.put(d)
	h.svc.Changed(tenantCtx(), d.ID)
	assert.True(t, ended(c2.conn, 5*time.Second), "through the removed exit")
	assert.True(t, alive(c1.conn, 300*time.Millisecond))
}

func TestGroupStatus(t *testing.T) {
	h := newHarness(t)
	g := h.group("d1")
	listening := func(p sharedoors.Put) sharedoors.PutReply {
		r := sharedoors.PutReply{}
		for _, d := range p.Doors {
			r.Doors = append(r.Doors, sharedoors.Status{ID: d.ID, State: sharedoors.StateListening})
		}
		return r
	}
	for _, e := range g.entries {
		e.putReply = listening
		h.svc.Sync(tenantCtx(), e.id)
	}
	got := h.svc.Status(tenantCtx(), g.door)
	require.Len(t, got.Devices, 4)
	for i, ds := range got.Devices {
		role := RoleEntry
		if i >= 2 {
			role = RoleExit
		}
		assert.Equal(t, role, ds.Role)
	}
	// the devices reported no [doors]: nothing goes through
	assert.Equal(t, StatusEntryNotConfigured, got.Status)
}

// countingOpener counts the opens that reach the opener (in a cluster, each costs a lookup of the exit's node).
type countingOpener struct {
	ExitOpener
	n atomic.Int32
}

func (o *countingOpener) OpenExit(ctx context.Context, d Door, source netip.Addr, req sharedoors.ExitOpen) (io.ReadWriteCloser, error) {
	o.n.Add(1)
	return o.ExitOpener.OpenExit(ctx, d, source, req)
}

// The attempts of one LAN connection (the same conn_id) count once against the door's rate, make one row of activity,
// and an exit that is offline is looked up at most once a second, however many attempts ask for it (#41 M1).
func TestRetriesOfOneConnection(t *testing.T) {
	var opener *countingOpener
	h := newHarness(t, func(o *ServiceOptions) {
		o.Limits.NewPerSecond, o.Limits.Burst = 1, 2
		opener = &countingOpener{ExitOpener: &LocalOpener{Clients: o.Clients}}
		o.Opener = opener
	})
	h.svc.retryKeep = 300 * time.Millisecond
	g := h.group("d1")
	h.clients.remove(testTenant, g.exits[0].id)
	open := func(connID string) string {
		t.Helper()
		data, _ := json.Marshal(sharedoors.EntryOpen{V: sharedoors.VersionFailover, DoorID: g.door.ID, SourceIP: "192.0.2.31",
			SourcePort: 40000, ExitID: g.exits[0].id, ConnID: connID})
		_, err := g.entries[0].openRaw(data, g.exits[0].key.Fingerprint(), g.echo.addr, true)
		var refused *ssh.OpenChannelError
		require.ErrorAs(t, err, &refused)
		return refused.Message
	}
	for range 6 {
		assert.Equal(t, CodeExitOffline, open("lan-1"))
	}
	assert.Equal(t, int32(1), opener.n.Load(), "the offline exit was looked up once")
	assert.Equal(t, CodeExitOffline, open("lan-2"), "a new LAN connection takes the rest of the burst")
	assert.Equal(t, CodeLimit, open("lan-3"))

	failed := func() int {
		n := 0
		for _, r := range h.rowsNow() {
			if r.Status == tunnelactivity.StatusFailed {
				n++
			}
		}
		return n
	}
	require.Eventually(t, func() bool { return failed() == 2 }, 3*time.Second, 50*time.Millisecond, "one row per LAN connection")
	time.Sleep(500 * time.Millisecond)
	assert.Equal(t, 2, failed())
}

type refusingOpener struct{}

func (refusingOpener) OpenExit(context.Context, Door, netip.Addr, sharedoors.ExitOpen) (io.ReadWriteCloser, error) {
	return nil, ErrExitNotReady
}

// A failure that the entry doesn't wait out (only exit_offline, a failed setup and no answer are) is recorded soon: the
// entry tries its other exits at once, or closes the LAN connection, so no attempt follows later (#41 M1).
func TestFailureWithoutRetryRecordedSoon(t *testing.T) {
	h := newHarness(t, func(o *ServiceOptions) { o.Opener = refusingOpener{} })
	h.svc.retryKeep = time.Hour
	h.svc.retryQuiet = 200 * time.Millisecond
	g := h.group("d1")
	data, _ := json.Marshal(sharedoors.EntryOpen{V: sharedoors.VersionFailover, DoorID: g.door.ID, SourceIP: "192.0.2.31",
		SourcePort: 40000, ExitID: g.exits[0].id, ConnID: "lan-1"})
	_, err := g.entries[0].openRaw(data, g.exits[0].key.Fingerprint(), g.echo.addr, true)
	var refused *ssh.OpenChannelError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, CodeExitNotReady, refused.Message)
	require.Eventually(t, func() bool {
		for _, r := range h.rowsNow() {
			if r.Status == tunnelactivity.StatusFailed {
				return true
			}
		}
		return false
	}, 3*time.Second, 50*time.Millisecond)
}

type sequenceOpener struct {
	errs []error
	n    atomic.Int32
}

func (o *sequenceOpener) OpenExit(context.Context, Door, netip.Addr, sharedoors.ExitOpen) (io.ReadWriteCloser, error) {
	return nil, o.errs[min(int(o.n.Add(1))-1, len(o.errs)-1)]
}

// Once a failure of the LAN connection was one the entry waits out, its next round may come after a pause: a later
// failure of another kind doesn't record it soon (no second row, no second count against the rate).
func TestFailureAfterAWaitedOutOneWaits(t *testing.T) {
	h := newHarness(t, func(o *ServiceOptions) {
		o.Opener = &sequenceOpener{errs: []error{ErrExitOffline, ErrExitNotReady}}
	})
	h.svc.retryKeep = time.Hour
	h.svc.retryQuiet = 100 * time.Millisecond
	h.svc.offlineFor = 0
	g := h.group("d1")
	for _, want := range []string{CodeExitOffline, CodeExitNotReady} {
		data, _ := json.Marshal(sharedoors.EntryOpen{V: sharedoors.VersionFailover, DoorID: g.door.ID, SourceIP: "192.0.2.31",
			SourcePort: 40000, ExitID: g.exits[0].id, ConnID: "lan-1"})
		_, err := g.entries[0].openRaw(data, g.exits[0].key.Fingerprint(), g.echo.addr, true)
		var refused *ssh.OpenChannelError
		require.ErrorAs(t, err, &refused)
		assert.Equal(t, want, refused.Message)
	}
	time.Sleep(500 * time.Millisecond)
	for _, r := range h.rowsNow() {
		assert.NotEqual(t, tunnelactivity.StatusFailed, r.Status)
	}
}

// A failure that the entry waits out is recorded when no attempt follows within the entry's longest pause between
// rounds and a margin: not only after the setup time, which counts from the last attempt's start (#41 M1).
func TestWaitedOutFailureRecordedAfterThePause(t *testing.T) {
	h := newHarness(t)
	h.svc.retryKeep = time.Hour
	h.svc.retryPause = 200 * time.Millisecond
	g := h.group("d1")
	h.clients.remove(testTenant, g.exits[0].id)
	data, _ := json.Marshal(sharedoors.EntryOpen{V: sharedoors.VersionFailover, DoorID: g.door.ID, SourceIP: "192.0.2.31",
		SourcePort: 40000, ExitID: g.exits[0].id, ConnID: "lan-1"})
	_, err := g.entries[0].openRaw(data, g.exits[0].key.Fingerprint(), g.echo.addr, true)
	var refused *ssh.OpenChannelError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, CodeExitOffline, refused.Message)
	require.Eventually(t, func() bool {
		for _, r := range h.rowsNow() {
			if r.Status == tunnelactivity.StatusFailed {
				return true
			}
		}
		return false
	}, 3*time.Second, 50*time.Millisecond)
}

// One conn_id gives no more than the door's rate: an attempt is free only while that conn_id has no other in flight
// and its last attempt failed (#41 M-a).
func TestOneConnIDDoesntMultiplyTheRate(t *testing.T) {
	h := newHarness(t, func(o *ServiceOptions) { o.Limits.NewPerSecond, o.Limits.Burst = 1, 1 })
	g := h.group("d1")
	data, _ := json.Marshal(sharedoors.EntryOpen{V: sharedoors.VersionFailover, DoorID: g.door.ID, SourceIP: "192.0.2.31",
		SourcePort: 40000, ExitID: g.exits[0].id, ConnID: "lan-1"})
	var wg sync.WaitGroup
	var ok, limited atomic.Int32
	var conns sync.Map
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := g.entries[0].openRaw(data, g.exits[0].key.Fingerprint(), g.echo.addr, true)
			var refused *ssh.OpenChannelError
			switch {
			case err == nil:
				ok.Add(1)
				conns.Store(i, c)
			case errors.As(err, &refused) && refused.Message == CodeLimit:
				limited.Add(1)
			}
		}()
	}
	wg.Wait()
	conns.Range(func(_, c any) bool { _ = c.(*entryConn).ch.Close(); return true })
	assert.Equal(t, int32(1), ok.Load(), "one connection at rate 1, burst 1")
	assert.Equal(t, int32(19), limited.Load())

	// after a success, the same conn_id again is a new connection: counted
	time.Sleep(10 * time.Millisecond)
	_, err := g.entries[0].openRaw(data, g.exits[0].key.Fingerprint(), g.echo.addr, true)
	var refused *ssh.OpenChannelError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, CodeLimit, refused.Message)
}

// A refused source doesn't start the retries of a conn_id: its next attempt from an allowed source counts (#41 M-a).
func TestRefusedSourceStartsNoRetry(t *testing.T) {
	h := newHarness(t, func(o *ServiceOptions) { o.Limits.NewPerSecond, o.Limits.Burst = 1, 2 })
	g := h.group("d1")
	open := func(source string) string {
		data, _ := json.Marshal(sharedoors.EntryOpen{V: sharedoors.VersionFailover, DoorID: g.door.ID, SourceIP: source,
			SourcePort: 40000, ExitID: g.exits[0].id, ConnID: "lan-1"})
		c, err := g.entries[0].openRaw(data, g.exits[0].key.Fingerprint(), g.echo.addr, true)
		if err == nil {
			_ = c.ch.Close()
			return "ok"
		}
		var refused *ssh.OpenChannelError
		require.ErrorAs(t, err, &refused)
		return refused.Message
	}
	assert.Equal(t, CodeNotAllowed, open("198.51.100.1"))
	assert.Equal(t, "ok", open("192.0.2.31"))
	assert.Equal(t, CodeLimit, open("192.0.2.31"), "the refused source and the success took the burst")
}

// The retries a server keeps for one entry device are capped (#41 M-a).
func TestRetriesPerEntryCapped(t *testing.T) {
	h := newHarness(t)
	g := h.group("d1")
	k := func(i int) retryKey { return retryKey{testTenant, g.door.ID, g.entries[0].id, fmt.Sprint("lan-", i)} }
	for i := range maxRetriesPerEntry {
		require.NotNil(t, h.svc.attempt(k(i), 1), i)
	}
	assert.Nil(t, h.svc.attempt(k(maxRetriesPerEntry), 1), "beyond the cap: an ordinary connection")
	other := retryKey{testTenant, g.door.ID, "another entry", "lan-1"}
	assert.NotNil(t, h.svc.attempt(other, 1), "another entry has its own")
}

// The attempts of one LAN connection stop being retries: after the setup time, or after too many.
func TestRetriesAreBounded(t *testing.T) {
	h := newHarness(t, func(o *ServiceOptions) { o.Limits.NewPerSecond, o.Limits.Burst = 1, 1 })
	g := h.group("d1")
	h.clients.remove(testTenant, g.exits[0].id)
	h.svc.offlineFor = 0
	codes := map[string]int{}
	maxRetries := retryRounds * 2 // the door's two exits
	for range maxRetries + 2 {
		data, _ := json.Marshal(sharedoors.EntryOpen{V: sharedoors.VersionFailover, DoorID: g.door.ID, SourceIP: "192.0.2.31",
			SourcePort: 40000, ExitID: g.exits[0].id, ConnID: "lan-1"})
		_, err := g.entries[0].openRaw(data, g.exits[0].key.Fingerprint(), g.echo.addr, true)
		var refused *ssh.OpenChannelError
		require.ErrorAs(t, err, &refused)
		codes[refused.Message]++
	}
	assert.Equal(t, map[string]int{CodeExitOffline: maxRetries, CodeLimit: 2}, codes)
}
