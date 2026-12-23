package doors

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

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
