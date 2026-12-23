package doors

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/publicports"
	sharedoors "github.com/pohcee/procy-server/share/doors"
)

// A door's sources are no wider than an entry of the public ports' IP list.
func TestSourcesAsWideAsPublicPortsList(t *testing.T) {
	assert.Equal(t, publicports.MaxPrefixV4, sharedoors.MaxSourcePrefixV4)
	assert.Equal(t, publicports.MaxPrefixV6, sharedoors.MaxSourcePrefixV6)
	d := validDoor()
	d.Sources = []string{"0.0.0.0/1", "128.0.0.0/1"}
	assert.Error(t, d.Validate())
}

func validDoor() Door {
	return Door{Name: "Warehouse to ERP", EntryClientID: "warehouse", Listen: "192.0.2.20:11112", Sources: []string{"192.0.2.31"},
		ExitClientID: "erp", Target: "127.0.0.1:11112", Enabled: true}
}

func TestDoorValidateNormalizes(t *testing.T) {
	d := validDoor()
	d.Name = "  Warehouse to ERP "
	d.Listen = "[0:0:0:0:0:0:0:1]:515"
	d.Target = "Printer.Example:515"
	d.Sources = []string{"192.0.2.31", "::ffff:192.0.2.32", "192.0.2.5/28", "2001:db8::/32", "192.0.2.31/32"}
	require.NoError(t, d.Validate())
	assert.Equal(t, "Warehouse to ERP", d.Name)
	assert.Equal(t, "[::1]:515", d.Listen)
	assert.Equal(t, "printer.example:515", d.Target)
	assert.Equal(t, []string{"192.0.2.31/32", "192.0.2.32/32", "192.0.2.0/28", "2001:db8::/32"}, d.Sources)

	d = validDoor()
	d.Target = "[::ffff:192.0.2.1]:1"
	require.NoError(t, d.Validate())
	assert.Equal(t, "192.0.2.1:1", d.Target)
}

func TestDoorValidateRefuses(t *testing.T) {
	for field, change := range map[string]func(d *Door){
		"name":            func(d *Door) { d.Name = " " },
		"name ":           func(d *Door) { d.Name = strings.Repeat("x", 101) },
		"entry_client_id": func(d *Door) { d.EntryClientID = "" },
		"exit_client_id":  func(d *Door) { d.ExitClientID = "" },
		"exit_client_id ": func(d *Door) { d.ExitClientID = d.EntryClientID },
		"sources":         func(d *Door) { d.Sources = nil },
		"sources ":        func(d *Door) { d.Sources = []string{"0.0.0.0/0"} },
		"sources  ":       func(d *Door) { d.Sources = []string{"192.0.2.1", "::/0"} },
		"sources   ":      func(d *Door) { d.Sources = []string{"host.example"} },
		"sources    ":     func(d *Door) { d.Sources = []string{"192.0.2.1/33"} },
		"listen":          func(d *Door) { d.Listen = ":515" },
		"listen      ":    func(d *Door) { d.Listen = "gateway.example:515" },
		"listen ":         func(d *Door) { d.Listen = "192.0.2.1" },
		"listen  ":        func(d *Door) { d.Listen = "192.0.2.1:0" },
		"listen   ":       func(d *Door) { d.Listen = "192.0.2.1:65536" },
		"listen    ":      func(d *Door) { d.Listen = "::1:515" },
		"listen     ":     func(d *Door) { d.Listen = "192.0.2.0/24:515" },
		"target":          func(d *Door) { d.Target = "[fe80::1%eth0]:515" },
		"target ":         func(d *Door) { d.Target = "515" },
		"target  ":        func(d *Door) { d.Target = "bad_host!:515" },
	} {
		d := validDoor()
		change(&d)
		err := d.Validate()
		var apiErr errors2.APIError
		require.True(t, errors.As(err, &apiErr), "%s: %v", field, err)
		assert.Equal(t, http.StatusBadRequest, apiErr.HTTPStatus, field)
		assert.True(t, strings.HasPrefix(apiErr.Message, strings.TrimSpace(field)+":"), "%s: %s", field, apiErr.Message)
	}
	d := validDoor()
	d.Name = strings.Repeat("ü", 100) // characters, not bytes
	assert.NoError(t, d.Validate())
}

func TestDoorValidateMembers(t *testing.T) {
	d := validDoor()
	d.EntryClientID, d.ExitClientID = "app", "db"
	require.NoError(t, d.Validate())
	assert.Equal(t, []string{"app"}, d.EntryClientIDs)
	assert.Equal(t, []string{"db"}, d.ExitClientIDs)
	assert.False(t, d.Grouped())

	d = validDoor()
	d.EntryClientID, d.ExitClientID = "", ""
	d.EntryClientIDs, d.ExitClientIDs = []string{"app-1", "app-2"}, []string{"db-1", "db-2", "db-3"}
	require.NoError(t, d.Validate())
	assert.Equal(t, "app-1", d.EntryClientID, "without the first, the list decides")
	assert.Equal(t, "db-1", d.ExitClientID)

	moved := d
	moved.ExitClientID = "db-3"
	require.NoError(t, moved.Validate())
	assert.Equal(t, []string{"db-3"}, moved.ExitClientIDs, "a changed first device makes the list stale")
	assert.True(t, d.Grouped())
	assert.True(t, d.IsEntry("app-2"))
	assert.True(t, d.IsExit("db-3"))
	assert.False(t, d.IsExit("app-2"))
	assert.Equal(t, []Member{{DoorID: d.ID, ClientID: "app-2", Role: RoleEntry, Position: 1},
		{DoorID: d.ID, ClientID: "db-2", Role: RoleExit, Position: 1},
		{DoorID: d.ID, ClientID: "db-3", Role: RoleExit, Position: 2}}, d.Extras())

	for name, tc := range map[string]struct {
		entries, exits []string
		want           string
	}{
		"twice":         {[]string{"x", "a", "a"}, []string{"b"}, "entry_client_ids: the device a is listed twice"},
		"empty":         {[]string{"a"}, []string{"b", ""}, "exit_client_ids: a device ID is empty"},
		"both roles":    {[]string{"a", "b"}, []string{"c", "b"}, "exit_client_ids: the device b can't be an entry and an exit"},
		"too many":      {[]string{"a"}, []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}, "exit_client_ids: at most 8"},
		"first is both": {[]string{"a"}, []string{"a"}, "exit_client_id: the exit device must be another"},
	} {
		t.Run(name, func(t *testing.T) {
			d := validDoor()
			d.EntryClientID, d.ExitClientID = "", ""
			d.EntryClientIDs, d.ExitClientIDs = tc.entries, tc.exits
			assert.ErrorContains(t, d.Validate(), tc.want)
		})
	}
}

// A door read without its lists (a process from before them) still names its devices.
func TestDoorMembersWithoutLists(t *testing.T) {
	d := validDoor()
	d.EntryClientID, d.ExitClientID = "app", "db"
	assert.Equal(t, []string{"app"}, d.Entries())
	assert.Equal(t, []string{"db"}, d.Exits())
	list := []Door{d}
	WithMembers(list, []Member{{DoorID: "", ClientID: "db-3", Role: RoleExit, Position: 2},
		{DoorID: "", ClientID: "db-2", Role: RoleExit, Position: 1}, {DoorID: "other", ClientID: "x", Role: RoleEntry, Position: 1}})
	assert.Equal(t, []string{"db", "db-2", "db-3"}, list[0].ExitClientIDs)
	assert.Equal(t, []string{"app"}, list[0].EntryClientIDs)
}
