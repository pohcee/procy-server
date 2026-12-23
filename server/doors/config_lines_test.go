package doors

import (
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
)

// load decodes a client's rport.conf with the given lines as the client does.
func load(t *testing.T, toml string) clientconfig.DoorsConfig {
	t.Helper()
	var c clientconfig.Config
	v := viper.New()
	v.SetConfigType("toml")
	require.NoError(t, chshare.DecodeViperConfig(v, &c, strings.NewReader("[doors]\n  enabled = true\n"+toml)), toml)
	return c.Doors
}

func TestConfigLinesLoadAndMatch(t *testing.T) {
	d := statusDoor()
	d.Name = "Warehouse to ERP\n[[doors.exit]]" // a name can't break out of its comment
	d.Sources = []string{"192.0.2.0/28", "2001:db8::/32"}
	entry, exit := views()
	entryTOML, exitTOML := ConfigLines(d, entry, exit)

	e := load(t, entryTOML)
	require.Len(t, e.Entry, 1)
	assert.Empty(t, e.Exit)
	// the entry's own config caps the sources too, so a server can't widen them alone
	assert.Equal(t, clientconfig.DoorEntry{Listen: d.Listen, Target: d.Target, ExitKey: exitKey, Sources: d.Sources}, e.Entry[0])
	assert.Contains(t, entryTOML, "\n  sources = ['192.0.2.0/28', '2001:db8::/32']\n")
	assert.True(t, strings.HasPrefix(entryTOML, "[[doors.entry]]\n"), entryTOML)

	x := load(t, exitTOML)
	require.Len(t, x.Exit, 1)
	assert.Empty(t, x.Entry)
	assert.Equal(t, clientconfig.DoorExit{Target: d.Target, EntryKeys: []string{entryKey}}, x.Exit[0])

	// what the lines give is what the status asks for
	entry.Config, exit.Config = &e, &x
	assert.Equal(t, StatusListening, ComputeStatus(d, entry, exit, listening, 0).Status)
}

func TestConfigLinesUnknownKeys(t *testing.T) {
	d := statusDoor()
	entry, exit := views()
	entry.DeviceKey, exit.DeviceKey = "", ""
	entryTOML, exitTOML := ConfigLines(d, entry, exit)
	assert.Contains(t, entryTOML, "rport --print-device-key")
	assert.Contains(t, entryTOML, "erp-gateway")
	assert.Contains(t, exitTOML, "warehouse-gateway")
	// without the key the lines are all comments: pasted as they are, they change nothing
	for _, lines := range []string{entryTOML, exitTOML} {
		for _, l := range strings.Split(strings.TrimSuffix(lines, "\n"), "\n") {
			assert.True(t, strings.HasPrefix(l, "#"), l)
		}
	}
	assert.Empty(t, load(t, entryTOML).Entry)
	assert.Empty(t, load(t, exitTOML).Exit)
}
