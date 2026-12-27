package doors

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	sharedoors "github.com/pohcee/procy-server/share/doors"
)

var takesManaged = chshare.ConnectionRequest{ConnectVersion: 1, DoorsVersion: sharedoors.VersionManaged}

// managedViews are a door whose devices take it from the server: their files have nothing.
func managedViews() (Door, ClientView, ClientView) {
	view := func(name, key string) ClientView {
		return ClientView{Online: true, DoorsVersion: sharedoors.VersionManaged, DeviceKey: key, Name: name,
			Version: FirstClientManaged, Config: &clientconfig.DoorsConfig{FromServer: true}}
	}
	return statusDoor(), view("warehouse-gateway", entryKey), view("erp-gateway", exitKey)
}

func managedStatus(d Door, entry, exit ClientView, reply *sharedoors.Status) StatusView {
	return ComputeDoorStatus(d, DoorViews{d.EntryClientID: entry, d.ExitClientID: exit},
		map[string]EntryReply{d.EntryClientID: {Reply: reply}})
}

func TestStatusManaged(t *testing.T) {
	d, entry, exit := managedViews()
	s := managedStatus(d, entry, exit, listening)
	assert.Equal(t, StatusListening, s.Status, s.Detail)
	require.Len(t, s.Devices, 2)
	assert.Equal(t, FromServerOn, s.Devices[0].FromServer)
	assert.Equal(t, FromServerOn, s.Devices[1].FromServer)
	assert.Equal(t, StatusReady, s.Devices[1].Status)

	// lines of an earlier door on the same address and target, with other keys, change nothing
	entry.Config = &clientconfig.DoorsConfig{Enabled: true, FromServer: true, Entry: []clientconfig.DoorEntry{
		{Listen: d.Listen, Target: "127.0.0.1:9", ExitKey: otherKey}}}
	exit.Config = &clientconfig.DoorsConfig{Enabled: true, FromServer: true, Exit: []clientconfig.DoorExit{
		{Target: d.Target, EntryKeys: []string{otherKey}}}}
	s = managedStatus(d, entry, exit, listening)
	assert.Equal(t, StatusListening, s.Status, s.Detail)
	assert.Equal(t, StatusReady, s.Devices[1].Status)
}

func TestStatusManagedTunnelAllowed(t *testing.T) {
	for rule, ok := range map[string]bool{"127.0.0.1": true, "127.0.0.0/8:11112": true, "11112": true, "192.0.2.0/24": false,
		"127.0.0.1:22": false} {
		d, entry, exit := managedViews()
		exit.TunnelAllowed = []string{rule}
		s := managedStatus(d, entry, exit, listening)
		if ok {
			assert.Equal(t, StatusListening, s.Status, rule)
			continue
		}
		assert.Equal(t, StatusExitNotConfigured, s.Status, rule)
		assert.Contains(t, s.Detail, "tunnel_allowed", rule)
		assert.Equal(t, StatusExitNotConfigured, s.Devices[1].Status, rule)
		// a line of the exit's own is the permission, as before
		exit.Config = &clientconfig.DoorsConfig{Enabled: true, FromServer: true, Exit: []clientconfig.DoorExit{
			{Target: d.Target, EntryKeys: []string{entryKey}}}}
		s = managedStatus(d, entry, exit, listening)
		assert.Equal(t, StatusListening, s.Status, rule)
		assert.Equal(t, StatusReady, s.Devices[1].Status, rule)
	}
}

// A device that doesn't take doors from the server still needs its lines, and the detail says the other way.
func TestStatusNotManaged(t *testing.T) {
	d, entry, exit := managedViews()
	exit.Config = &clientconfig.DoorsConfig{}
	s := managedStatus(d, entry, exit, listening)
	assert.Equal(t, StatusExitNotConfigured, s.Status)
	assert.Contains(t, s.Detail, "from_server = true")
	assert.Equal(t, FromServerOff, s.Devices[1].FromServer)

	exit.Version, exit.DoorsVersion = "0.45.0", sharedoors.VersionFailover
	s = managedStatus(d, entry, exit, listening)
	assert.Equal(t, StatusExitNotConfigured, s.Status)
	assert.Contains(t, s.Detail, FirstClientManaged)
	assert.Equal(t, FromServerNeedsUpdate, s.Devices[1].FromServer)

	d, entry, exit = managedViews()
	entry.DoorsVersion, entry.DeviceKey = 0, ""
	assert.Equal(t, StatusEntryNoKey, managedStatus(d, entry, exit, nil).Status)
}

// Two real clients without a line in their files, through the service.
func TestDoorFromServerManagers(t *testing.T) {
	h := newHarness(t)
	echo := newEcho(t)
	listen := "127.0.0.1:" + strconv.Itoa(freePort(t))
	exit := h.fromServer("exit")
	entry := h.fromServer("entry")
	door := Door{TenantID: testTenant, ID: "d1", Name: "d1", EntryClientID: entry.id, Listen: listen,
		Sources: []string{"127.0.0.0/8"}, ExitClientID: exit.id, Target: echo.addr, Enabled: true}
	h.store.put(door)
	h.svc.Changed(tenantCtx(), "d1")
	require.Equal(t, &sharedoors.Status{ID: "d1", State: sharedoors.StateListening}, h.svc.Reply(door))
	echoThrough(t, listen)

	// another target: nothing to do on the devices
	other := newEcho(t)
	door.Target = other.addr
	h.store.put(door)
	h.svc.Changed(tenantCtx(), "d1")
	echoThrough(t, listen)
	assert.Equal(t, int32(1), other.dials.Load())
}

// The exit's node gives the exit the entry's key as stored; what the entry's node says only makes it read again.
func TestOpenForPeerEntryKey(t *testing.T) {
	stored := map[string]string{}
	reads := 0
	h := newHarness(t, func(o *ServiceOptions) {
		o.StoredClient = func(_ context.Context, id string) (string, string) { reads++; return id + "-name", stored[id] }
	})
	exit := h.connect(testTenant, "exit", takesManaged)
	h.store.put(Door{TenantID: testTenant, ID: "d1", Name: "d1", EntryClientID: "entry", Listen: "192.0.2.20:11112",
		Sources: []string{"192.0.2.0/24"}, ExitClientID: "exit", Target: "127.0.0.1:9", Enabled: true})
	open := func(said string) sharedoors.ExitOpen {
		t.Helper()
		s, err := h.svc.OpenForPeer(context.Background(), PeerOpen{Tenant: testTenant, DoorID: "d1", EntryClientID: "entry",
			ConnectionID: "door-1", SourceIP: "192.0.2.31", EntryKey: said})
		require.NoError(t, err)
		require.NoError(t, s.Close())
		exit.mu.Lock()
		defer exit.mu.Unlock()
		return exit.exitOpens[len(exit.exitOpens)-1]
	}
	stored["entry"] = entryKey
	o := open(otherKey)
	assert.Equal(t, "127.0.0.1:9", o.Target)
	assert.Equal(t, entryKey, o.EntryKey, "the stored key, not the caller's")

	// reinstalled: its new key is read at once, not after SyncEvery
	stored["entry"] = otherKey
	assert.Equal(t, entryKey, open("").EntryKey, "a node from before says none")
	h.svc.mu.Lock()
	ck := clientKey{testTenant, "entry"}
	n := h.svc.names[ck]
	n.at = n.at.Add(-2 * entryKeyAgain)
	h.svc.names[ck] = n
	h.svc.mu.Unlock()
	before := reads
	assert.Equal(t, otherKey, open(otherKey).EntryKey)
	assert.Equal(t, before+1, reads)
	assert.Equal(t, otherKey, open(entryKey).EntryKey, "within entryKeyAgain, no further read")
	assert.Equal(t, before+1, reads)
}

func TestSyncSaysShared(t *testing.T) {
	h := newHarness(t)
	entry := h.connect(testTenant, "entry", takesManaged)
	d := Door{TenantID: testTenant, ID: "d1", Name: "d1", EntryClientID: "entry", Listen: "192.0.2.20:11112",
		Sources: []string{"192.0.2.0/24"}, ExitClientID: "exit", Target: "127.0.0.1:9", Enabled: true}
	h.store.put(d)
	h.svc.Sync(tenantCtx(), "entry")
	d.EntryClientIDs = []string{"entry", "entry2"}
	h.store.put(d)
	h.svc.Sync(tenantCtx(), "entry")
	require.Eventually(t, func() bool { return entry.putCount() >= 2 }, 5*time.Second, 5*time.Millisecond)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	assert.False(t, entry.puts[0].Doors[0].Shared)
	assert.True(t, entry.puts[1].Doors[0].Shared)
}
