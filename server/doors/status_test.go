package doors

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/clientconfig"
	sharedoors "github.com/pohcee/procy-server/share/doors"
)

const (
	entryKey = "SHA256:EEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEE"
	exitKey  = "SHA256:XXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX"
	otherKey = "SHA256:OOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOO"
)

func statusDoor() Door {
	d := Door{ID: "d1", Name: "Warehouse to ERP", EntryClientID: "warehouse", Listen: "192.0.2.20:11112", Sources: []string{"192.0.2.0/28"},
		ExitClientID: "erp", Target: "127.0.0.1:11112", Enabled: true}
	return d
}

// views returns an entry and an exit that both have the door in their configs, as it should be.
func views() (entry, exit ClientView) {
	entry = ClientView{Online: true, DoorsVersion: 1, DeviceKey: entryKey, Name: "warehouse-gateway", Version: FirstClientVersion,
		Config: &clientconfig.DoorsConfig{Enabled: true, Entry: []clientconfig.DoorEntry{
			{Listen: "192.0.2.21:515", Target: "127.0.0.1:515", ExitKey: otherKey},
			{Listen: "192.0.2.20:11112", Target: "127.0.0.1:11112", ExitKey: exitKey},
		}}}
	exit = ClientView{Online: true, DoorsVersion: 1, DeviceKey: exitKey, Name: "erp-gateway", Version: "0.40.1",
		Config: &clientconfig.DoorsConfig{Enabled: true, Exit: []clientconfig.DoorExit{
			{Target: "127.0.0.1:11112", EntryKeys: []string{otherKey, entryKey}},
		}}}
	return entry, exit
}

var listening = &sharedoors.Status{ID: "d1", State: sharedoors.StateListening}

func TestStatusListening(t *testing.T) {
	entry, exit := views()
	s := ComputeStatus(statusDoor(), entry, exit, listening, 2)
	assert.Equal(t, StatusListening, s.Status)
	assert.Empty(t, s.Detail)
	assert.Equal(t, 2, s.Open)
	assert.Contains(t, s.EntryConfig, "[[doors.entry]]")
	assert.Contains(t, s.ExitConfig, "[[doors.exit]]")
}

// Each status, with everything after it in the order also wrong: the first match wins.
func TestStatusFirstMatchWins(t *testing.T) {
	type change func(d *Door, entry, exit *ClientView, reply **sharedoors.Status)
	steps := []struct {
		status string
		change change
	}{
		{StatusDisabled, func(d *Door, _, _ *ClientView, _ **sharedoors.Status) { d.Enabled = false }},
		{StatusEntryOffline, func(_ *Door, e, _ *ClientView, _ **sharedoors.Status) { e.Online = false }},
		{StatusExitOffline, func(_ *Door, _, x *ClientView, _ **sharedoors.Status) { x.Online = false }},
		{StatusEntryNeedsUpdate, func(_ *Door, e, _ *ClientView, _ **sharedoors.Status) { e.Version = "0.9.14" }},
		{StatusExitNeedsUpdate, func(_ *Door, _, x *ClientView, _ **sharedoors.Status) { x.Version = "0.30.3" }},
		{StatusEntryNoKey, func(_ *Door, e, _ *ClientView, _ **sharedoors.Status) { e.DoorsVersion, e.DeviceKey = 0, "" }},
		{StatusExitNoKey, func(_ *Door, _, x *ClientView, _ **sharedoors.Status) { x.DoorsVersion, x.DeviceKey = 0, "" }},
		{StatusEntryNotConfigured, func(_ *Door, e, _ *ClientView, _ **sharedoors.Status) { e.Config.Entry = nil }},
		{StatusExitNotConfigured, func(_ *Door, _, x *ClientView, _ **sharedoors.Status) { x.Config.Exit = nil }},
		{StatusAddressInUse, func(_ *Door, _, _ *ClientView, r **sharedoors.Status) {
			*r = &sharedoors.Status{ID: "d1", State: sharedoors.StateAddressInUse, Detail: "listen 192.0.2.20:11112: in use"}
		}},
	}
	for i, step := range steps {
		d := statusDoor()
		entry, exit := views()
		reply := &sharedoors.Status{ID: "d1", State: sharedoors.StateError, Detail: "boom"}
		for _, later := range steps[i:] {
			later.change(&d, &entry, &exit, &reply)
		}
		got := ComputeStatus(d, entry, exit, reply, 0)
		assert.Equal(t, step.status, got.Status, "step %d", i)
	}
	d := statusDoor()
	entry, exit := views()
	got := ComputeStatus(d, entry, exit, &sharedoors.Status{ID: "d1", State: sharedoors.StateError, Detail: "boom"}, 0)
	assert.Equal(t, StatusError, got.Status)
	assert.Equal(t, "boom", got.Detail)
	// no answer from the entry yet
	got = ComputeStatus(d, entry, exit, nil, 0)
	assert.Equal(t, StatusError, got.Status)
	assert.NotEmpty(t, got.Detail)
}

func TestStatusEntryNotConfigured(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(e *ClientView)
		detail []string
	}{
		"doors off":   {func(e *ClientView) { e.Config.Enabled = false }, []string{"[doors] isn't enabled"}},
		"no config":   {func(e *ClientView) { e.Config = nil }, []string{"isn't in the rport.conf", "[[doors.entry]]"}},
		"listen":      {func(e *ClientView) { e.Config.Entry[1].Listen = "192.0.2.22:11112" }, []string{"listen 192.0.2.20:11112"}},
		"target":      {func(e *ClientView) { e.Config.Entry[1].Target = "127.0.0.1:11113" }, []string{"target", "127.0.0.1:11113", "127.0.0.1:11112"}},
		"exit key":    {func(e *ClientView) { e.Config.Entry[1].ExitKey = otherKey }, []string{"exit_key", otherKey, exitKey}},
		"entry claim": {func(e *ClientView) { e.DeviceKey = entryKey }, nil},
	} {
		entry, exit := views()
		tc.change(&entry)
		got := ComputeStatus(statusDoor(), entry, exit, listening, 0)
		if tc.detail == nil {
			assert.Equal(t, StatusListening, got.Status, name)
			continue
		}
		assert.Equal(t, StatusEntryNotConfigured, got.Status, name)
		for _, want := range tc.detail {
			assert.Contains(t, got.Detail, want, name)
		}
	}
	// the entry's reply says not configured, with its own detail
	entry, exit := views()
	got := ComputeStatus(statusDoor(), entry, exit, &sharedoors.Status{ID: "d1", State: sharedoors.StateNotConfigured, Detail: "sources"}, 0)
	assert.Equal(t, StatusEntryNotConfigured, got.Status)
	assert.Equal(t, "sources", got.Detail)
}

func TestStatusExitNotConfigured(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(x *ClientView)
		detail []string
	}{
		"doors off":   {func(x *ClientView) { x.Config.Enabled = false }, []string{"[doors] isn't enabled"}},
		"target":      {func(x *ClientView) { x.Config.Exit[0].Target = "127.0.0.1:515" }, []string{"target 127.0.0.1:11112"}},
		"missing key": {func(x *ClientView) { x.Config.Exit[0].EntryKeys = []string{otherKey} }, []string{"entry_keys", entryKey}},
	} {
		entry, exit := views()
		tc.change(&exit)
		got := ComputeStatus(statusDoor(), entry, exit, listening, 0)
		assert.Equal(t, StatusExitNotConfigured, got.Status, name)
		for _, want := range tc.detail {
			assert.Contains(t, got.Detail, want, name)
		}
	}
}

// Addresses are compared in normal form only.
func TestStatusNormalizedAddresses(t *testing.T) {
	d := statusDoor()
	d.Listen, d.Target = "[::1]:515", "printer.example:515"
	entry, exit := views()
	entry.Config.Entry[1].Listen, entry.Config.Entry[1].Target = "[0:0:0:0:0:0:0:1]:515", "Printer.Example:515"
	exit.Config.Exit[0].Target = "PRINTER.EXAMPLE:515"
	assert.Equal(t, StatusListening, ComputeStatus(d, entry, exit, listening, 0).Status)
	// a config entry that doesn't parse matches nothing
	entry.Config.Entry[1].Listen = "[::1]:515:5"
	assert.Equal(t, StatusEntryNotConfigured, ComputeStatus(d, entry, exit, listening, 0).Status)
}

func TestStatusNeedsUpdateAndNoKey(t *testing.T) {
	entry, exit := views()
	entry.Version = "0.9.14" // openrport
	got := ComputeStatus(statusDoor(), entry, exit, nil, 0)
	assert.Equal(t, StatusEntryNeedsUpdate, got.Status)
	assert.Contains(t, got.Detail, FirstClientVersion)
	entry.Version = "0.31.2"
	assert.Equal(t, StatusEntryNeedsUpdate, ComputeStatus(statusDoor(), entry, exit, nil, 0).Status)
	entry.Version = "dev" // a version that doesn't parse: decided by what it reports
	assert.Equal(t, StatusListening, ComputeStatus(statusDoor(), entry, exit, listening, 0).Status)
	entry.Version = "0.0.0-src" // a build from source (share.BuildVersion): decided by what it reports
	assert.Equal(t, StatusListening, ComputeStatus(statusDoor(), entry, exit, listening, 0).Status)

	// new enough, doors on, but no key: device.key can't be read
	entry, exit = views()
	exit.DoorsVersion = 0
	// it has a key: its node, of an earlier release, didn't record that it takes doors
	got = ComputeStatus(statusDoor(), entry, exit, listening, 0)
	assert.Equal(t, StatusExitNeedsUpdate, got.Status)
	assert.Contains(t, got.Detail, "still being updated")
	exit.DeviceKey = ""
	got = ComputeStatus(statusDoor(), entry, exit, listening, 0)
	assert.Equal(t, StatusExitNoKey, got.Status)
	assert.Contains(t, got.Detail, "device.key")
	// new enough, doors not enabled: not configured, not no key
	exit.Config.Enabled = false
	got = ComputeStatus(statusDoor(), entry, exit, listening, 0)
	assert.Equal(t, StatusExitNotConfigured, got.Status)
	assert.Contains(t, got.Detail, "[doors] isn't enabled")
}

func TestClientViewOf(t *testing.T) {
	c := &clientdata.Client{ID: "warehouse", Name: "warehouse-gateway", Version: "0.40.0", DeviceKey: entryKey, DoorsVersion: 1,
		ClientConfiguration: &clientconfig.Config{Doors: clientconfig.DoorsConfig{Enabled: true}}}
	v := ClientViewOf(c)
	assert.True(t, v.Online)
	assert.Equal(t, "warehouse-gateway", v.Name)
	require.NotNil(t, v.Config)
	assert.True(t, v.Config.Enabled)
	assert.Equal(t, ClientView{}, ClientViewOf(nil))
	c.ClientConfiguration = nil
	assert.Nil(t, ClientViewOf(c).Config)
	assert.False(t, strings.Contains(FirstClientVersion, "v"))
}

// TestStatusNotEnabled: what to do in the file of a device whose client takes no doors. The website finds "isn't in" and
// "isn't enabled" in these details.
func TestStatusNotEnabled(t *testing.T) {
	lines := func(c *clientconfig.DoorsConfig) { c.Enabled = false }
	none := func(c *clientconfig.DoorsConfig) { *c = clientconfig.DoorsConfig{} }
	const setIt, turnedOff = "add enabled = true under [doors]", "it has enabled = false"
	for _, tc := range []struct {
		version     string
		change      func(c *clientconfig.DoorsConfig)
		entry, exit string
		not         string
	}{
		{"0.33.0", lines, setIt, setIt, turnedOff},
		{"0.33.0-rc.1", lines, setIt, setIt, turnedOff},
		{"0.34.0", lines, turnedOff, turnedOff, setIt},
		{"0.34.0-rc.1", lines, turnedOff, turnedOff, setIt},
		{"0.0.0-src", lines, turnedOff, turnedOff, setIt},
		{"0.34.0", none, "isn't in the rport.conf of the entry device warehouse-gateway: add the [[doors.entry]] lines",
			"isn't in the rport.conf of the exit device erp-gateway: add the [[doors.exit]] lines", "enabled"},
		{"0.33.0", none, "add the [[doors.entry]] lines, and enabled = true under [doors]",
			"add the [[doors.exit]] lines, and enabled = true under [doors]", turnedOff},
	} {
		entry, exit := views()
		entry.Version, entry.DoorsVersion = tc.version, 0
		tc.change(entry.Config)
		got := ComputeStatus(statusDoor(), entry, exit, nil, 0)
		assert.Equal(t, StatusEntryNotConfigured, got.Status, tc.version)
		assert.Contains(t, got.Detail, tc.entry, tc.version)
		assert.NotContains(t, got.Detail, tc.not, tc.version)
		assert.Regexp(t, "isn't (in|enabled)\\b", got.Detail)

		entry, exit = views()
		exit.Version, exit.DoorsVersion = tc.version, 0
		tc.change(exit.Config)
		got = ComputeStatus(statusDoor(), entry, exit, nil, 0)
		assert.Equal(t, StatusExitNotConfigured, got.Status, tc.version)
		assert.Contains(t, got.Detail, tc.exit, tc.version)
		assert.NotContains(t, got.Detail, tc.not, tc.version)
		assert.Regexp(t, "isn't (in|enabled)\\b", got.Detail)
	}
}

// The released website tells a missing setting from a different one by these words.
func TestStatusDetailWebsiteWords(t *testing.T) {
	entry, exit := views()
	entry.Config.Entry[1].Target = "127.0.0.1:11113"
	got := ComputeStatus(statusDoor(), entry, exit, listening, 0)
	assert.Equal(t, "target: the entry device's config has 127.0.0.1:11113 for listen 192.0.2.20:11112, "+
		"which differs from the tunnel's 127.0.0.1:11112", got.Detail)
	assert.NotRegexp(t, "isn't (in|enabled)\\b", got.Detail)
	entry, exit = views()
	assert.Contains(t, ComputeStatus(statusDoor(), entry, exit, nil, 0).Detail, "hasn't answered")
}

// TestStatusFirstVersions: 0.32.0 is the last release without doors; a client that takes doors never needs an
// update, whatever its version says (a release candidate is older than its release).
func TestStatusFirstVersions(t *testing.T) {
	entry, exit := views()
	entry.Version, entry.DoorsVersion, entry.Config = "0.32.0", 0, nil
	assert.Equal(t, StatusEntryNeedsUpdate, ComputeStatus(statusDoor(), entry, exit, nil, 0).Status)
	entry.Version = "0.33.0"
	assert.Equal(t, StatusEntryNotConfigured, ComputeStatus(statusDoor(), entry, exit, nil, 0).Status)
	entry, exit = views()
	entry.Version, exit.Version = "0.33.0-rc.1", "0.33.0-rc.1"
	assert.Equal(t, StatusListening, ComputeStatus(statusDoor(), entry, exit, listening, 0).Status)
	entry.DoorsVersion, entry.DeviceKey = 0, "" // an rc whose device.key can't be read
	assert.Equal(t, StatusEntryNoKey, ComputeStatus(statusDoor(), entry, exit, listening, 0).Status)
}

// TestStatusNarrowerSources: the door listens, but the entry's own config lets fewer machines in than the door.
func TestStatusNarrowerSources(t *testing.T) {
	for name, tc := range map[string]struct {
		config, door []string
		narrower     bool
	}{
		"none in the config": {nil, []string{"192.0.2.0/28"}, false},
		"the same":           {[]string{"192.0.2.0/28"}, []string{"192.0.2.0/28"}, false},
		"wider":              {[]string{"192.0.2.0/24"}, []string{"192.0.2.0/28", "192.0.2.77"}, false},
		"narrower":           {[]string{"192.0.2.0/29"}, []string{"192.0.2.0/28"}, true},
		"one missing":        {[]string{"192.0.2.0/28"}, []string{"192.0.2.0/28", "2001:db8::/32"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			entry, exit := views()
			entry.Config.Entry[1].Sources = tc.config
			d := statusDoor()
			d.Sources = tc.door
			got := ComputeStatus(d, entry, exit, listening, 0)
			assert.Equal(t, StatusListening, got.Status)
			assert.Equal(t, tc.narrower, got.Detail != "", got.Detail)
			if tc.narrower {
				assert.Contains(t, got.Detail, "sources")
				assert.Contains(t, got.Detail, "warehouse-gateway")
			}
		})
	}
}

// TestStatusConfigMistake: the device said why it can't use its [doors].
func TestStatusConfigMistake(t *testing.T) {
	entry, exit := views()
	entry.DoorsVersion, entry.Config = 0, &clientconfig.DoorsConfig{Error: "doors.entry[0].exit_key: no"}
	got := ComputeStatus(statusDoor(), entry, exit, nil, 0)
	assert.Equal(t, StatusEntryNotConfigured, got.Status)
	assert.Contains(t, got.Detail, "doors.entry[0].exit_key: no")
	assert.Contains(t, got.Detail, "warehouse-gateway")
}
