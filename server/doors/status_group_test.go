package doors

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/clientconfig"
	sharedoors "github.com/pohcee/procy-server/share/doors"
)

const (
	entry2Key = "SHA256:FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF"
	exit2Key  = "SHA256:YYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYYY"
)

// groupViews are two entries and two exits, each configured for all of the other side, as it should be.
func groupViews() (Door, DoorViews) {
	d := Door{ID: "d1", Name: "Orders database", EntryClientID: "app1", Listen: "192.0.2.20:5432",
		Sources: []string{"192.0.2.0/28"}, ExitClientID: "db1", Target: "127.0.0.1:5432", Enabled: true}
	d.EntryClientIDs = []string{"app1", "app2"}
	d.ExitClientIDs = []string{"db1", "db2"}
	entryConf := func() *clientconfig.DoorsConfig {
		return &clientconfig.DoorsConfig{Enabled: true, Entry: []clientconfig.DoorEntry{
			{Listen: "192.0.2.20:5432", Target: "127.0.0.1:5432", ExitKey: exitKey, ExitKeys: []string{exit2Key}},
		}}
	}
	exitConf := func() *clientconfig.DoorsConfig {
		return &clientconfig.DoorsConfig{Enabled: true, Exit: []clientconfig.DoorExit{
			{Target: "127.0.0.1:5432", EntryKeys: []string{entryKey, entry2Key}},
		}}
	}
	v := DoorViews{
		"app1": {Online: true, DoorsVersion: sharedoors.VersionFailover, DeviceKey: entryKey, Name: "gw-a", Version: "0.40.0", Config: entryConf()},
		"app2": {Online: true, DoorsVersion: sharedoors.VersionFailover, DeviceKey: entry2Key, Name: "gw-b", Version: "0.40.0", Config: entryConf()},
		"db1":  {Online: true, DoorsVersion: sharedoors.VersionFailover, DeviceKey: exitKey, Name: "dc-a", Version: "0.40.0", Config: exitConf()},
		"db2":  {Online: true, DoorsVersion: sharedoors.VersionFailover, DeviceKey: exit2Key, Name: "dc-b", Version: "0.40.0", Config: exitConf()},
	}
	return d, v
}

func bothListening() map[string]EntryReply {
	return map[string]EntryReply{"app1": {Reply: listening, Open: 2}, "app2": {Reply: listening, Open: 1}}
}

func TestGroupListening(t *testing.T) {
	d, v := groupViews()
	s := ComputeDoorStatus(d, v, bothListening())
	assert.Equal(t, StatusListening, s.Status, s.Detail)
	assert.Equal(t, 3, s.Open)
	require.Len(t, s.Devices, 4)
	want := []struct{ id, role, status string }{
		{"app1", RoleEntry, StatusListening}, {"app2", RoleEntry, StatusListening},
		{"db1", RoleExit, StatusReady}, {"db2", RoleExit, StatusReady},
	}
	for i, w := range want {
		assert.Equal(t, w.id, s.Devices[i].ClientID)
		assert.Equal(t, w.role, s.Devices[i].Role)
		assert.Equal(t, w.status, s.Devices[i].Status, s.Devices[i].Detail)
	}
	assert.Equal(t, 2, s.Devices[0].Open)
	assert.Equal(t, s.Devices[0].Config, s.EntryConfig)
	assert.Equal(t, s.Devices[2].Config, s.ExitConfig)
}

func TestGroupDegraded(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(d *Door, v DoorViews, r map[string]EntryReply)
		device string
		status string
	}{
		"an exit offline": {func(_ *Door, v DoorViews, _ map[string]EntryReply) {
			setView(v, "db1", func(c *ClientView) { c.Online = false })
		},
			"db1", StatusExitOffline},
		"an entry offline": {func(_ *Door, v DoorViews, _ map[string]EntryReply) {
			setView(v, "app2", func(c *ClientView) { c.Online = false })
		},
			"app2", StatusEntryOffline},
		"an entry without failover": {func(_ *Door, v DoorViews, _ map[string]EntryReply) {
			setView(v, "app1", func(c *ClientView) { c.DoorsVersion = 1 })
		}, "app1", StatusEntryNeedsUpdate},
		"an entry lacks an exit's key": {func(_ *Door, v DoorViews, _ map[string]EntryReply) {
			setView(v, "app2", func(c *ClientView) { c.Config.Entry[0].ExitKeys = nil })
		}, "app2", StatusEntryNotConfigured},
		"an exit lacks an entry's key": {func(_ *Door, v DoorViews, _ map[string]EntryReply) {
			setView(v, "db2", func(c *ClientView) { c.Config.Exit[0].EntryKeys = []string{entryKey} })
		}, "db2", StatusExitNotConfigured},
		"an entry's address in use": {func(_ *Door, _ DoorViews, r map[string]EntryReply) {
			r["app1"] = EntryReply{Reply: &sharedoors.Status{ID: "d1", State: sharedoors.StateAddressInUse, Detail: "in use"}}
		}, "app1", StatusAddressInUse},
	} {
		t.Run(name, func(t *testing.T) {
			d, v := groupViews()
			r := bothListening()
			tc.change(&d, v, r)
			s := ComputeDoorStatus(d, v, r)
			assert.Equal(t, StatusDegraded, s.Status)
			for _, ds := range s.Devices {
				if ds.ClientID == tc.device {
					assert.Equal(t, tc.status, ds.Status)
					assert.NotEmpty(t, ds.Detail)
					assert.Contains(t, s.Detail, ds.Detail)
				}
			}
		})
	}
}

func TestGroupDown(t *testing.T) {
	d, v := groupViews()
	setView(v, "db1", func(c *ClientView) { c.Online = false })
	setView(v, "db2", func(c *ClientView) { c.Online = false })
	s := ComputeDoorStatus(d, v, bothListening())
	assert.Equal(t, StatusExitOffline, s.Status, "no exit: nothing goes through")

	d, v = groupViews()
	s = ComputeDoorStatus(d, v, map[string]EntryReply{})
	assert.Equal(t, StatusError, s.Status, "no entry answered")

	d, v = groupViews()
	d.Enabled = false
	assert.Equal(t, StatusDisabled, ComputeDoorStatus(d, v, bothListening()).Status)
}

// A door with one entry and one exit has the status it always had, and its two devices.
func TestSingleDoorStatusUnchanged(t *testing.T) {
	entry, exit := views()
	d := statusDoor()
	s := ComputeDoorStatus(d, DoorViews{"warehouse": entry, "erp": exit}, map[string]EntryReply{"warehouse": {Reply: listening, Open: 2}})
	devices := s.Devices
	s.Devices = nil
	assert.Equal(t, ComputeStatus(d, entry, exit, listening, 2), s)
	require.Len(t, devices, 2)
	assert.Equal(t, StatusListening, devices[0].Status)
	assert.Equal(t, StatusReady, devices[1].Status)
}

func TestGroupConfigLines(t *testing.T) {
	d, v := groupViews()
	s := ComputeDoorStatus(d, v, bothListening())
	assert.Equal(t, "[[doors.entry]]\n"+
		"  # tunnel Orders database, to the exit devices dc-a, dc-b, tried in this order\n"+
		"  listen = '192.0.2.20:5432'\n"+
		"  target = '127.0.0.1:5432'\n"+
		"  exit_key = '"+exitKey+"'\n"+
		"  exit_keys = ['"+exit2Key+"']\n"+
		"  sources = ['192.0.2.0/28']\n", s.Devices[0].Config)
	assert.Equal(t, "[[doors.exit]]\n"+
		"  # tunnel Orders database, from the entry devices gw-a, gw-b\n"+
		"  target = '127.0.0.1:5432'\n"+
		"  entry_keys = ['"+entryKey+"', '"+entry2Key+"']\n", s.Devices[2].Config)

	// an unknown key: comments only
	setView(v, "db2", func(c *ClientView) { c.DeviceKey = "" })
	s = ComputeDoorStatus(d, v, bothListening())
	for _, line := range splitLines(s.Devices[0].Config) {
		assert.Equal(t, "#", line[:1], line)
	}
	assert.Contains(t, s.Devices[0].Config, "rport --print-device-key on dc-b")
}

func setView(v DoorViews, id string, f func(*ClientView)) {
	c := v[id]
	f(&c)
	v[id] = c
}

func splitLines(s string) []string {
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// An entry that does failover uses the key of the door's exit wherever its config lists it; one that doesn't uses
// only its exit_key (#41 H1).
func TestEntryKeysAfterAnExitWasRemoved(t *testing.T) {
	entry, exit := views()
	entry.DoorsVersion = sharedoors.VersionFailover
	entry.Config.Entry[1].ExitKey, entry.Config.Entry[1].ExitKeys = otherKey, []string{exitKey}
	s := ComputeDoorStatus(statusDoor(), DoorViews{"warehouse": entry, "erp": exit}, map[string]EntryReply{"warehouse": {Reply: listening}})
	assert.Equal(t, StatusListening, s.Status, s.Detail)

	entry.DoorsVersion = sharedoors.Version
	s = ComputeDoorStatus(statusDoor(), DoorViews{"warehouse": entry, "erp": exit}, map[string]EntryReply{"warehouse": {Reply: listening}})
	assert.Equal(t, StatusEntryNotConfigured, s.Status)
	assert.Contains(t, s.Detail, "exit_key")

	// two entries, one exit: the old entry's exit_key must be that exit's
	d, v := groupViews()
	d.ExitClientIDs = d.ExitClientIDs[1:]
	d.ExitClientID = d.ExitClientIDs[0]
	setView(v, "app2", func(c *ClientView) { c.DoorsVersion = sharedoors.Version }) // exit_key is db1's, exit_keys db2's
	s = ComputeDoorStatus(d, v, bothListening())
	assert.Equal(t, StatusDegraded, s.Status, s.Detail)
	assert.Equal(t, StatusEntryNotConfigured, s.Devices[1].Status)
	assert.Contains(t, s.Devices[1].Detail, "exit_key")
	assert.Equal(t, StatusListening, s.Devices[0].Status, "the new entry uses exit_keys")

	// and when no entry can: nothing works, and the status says so
	setView(v, "app1", func(c *ClientView) { c.DoorsVersion = sharedoors.Version })
	s = ComputeDoorStatus(d, v, bothListening())
	assert.Equal(t, StatusEntryNotConfigured, s.Status, s.Detail)
}
