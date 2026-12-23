package doors_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chclient "github.com/pohcee/procy-server/client"
	"github.com/pohcee/procy-server/client/doors"
	"github.com/pohcee/procy-server/cmd/rport/cli"
	"github.com/pohcee/procy-server/share/clientconfig"
)

const (
	keyA = "SHA256:AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE"
	keyB = "SHA256:AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI"
	keyC = "SHA256:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM"
)

func TestDoorsConfigLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rport.conf")
	require.NoError(t, os.WriteFile(path, []byte(`
[client]
  server = 'https://procy.example'
[doors]
  enabled = true
  [[doors.entry]]
    listen  = '192.0.2.20:11112'
    target  = '127.0.0.1:11112'
    exit_key = '`+keyA+`'
    sources = ['192.0.2.31', '192.0.2.0/28']
  [[doors.exit]]
    target = '127.0.0.1:515'
    entry_keys = ['`+keyB+`', '`+keyC+`']
`), 0o600))
	conf, err := cli.DecodeConfig(path, nil, false)
	require.NoError(t, err)
	assert.Equal(t, clientconfig.DoorsConfig{
		Enabled: true,
		Entry: []clientconfig.DoorEntry{{Listen: "192.0.2.20:11112", Target: "127.0.0.1:11112", ExitKey: keyA,
			Sources: []string{"192.0.2.31", "192.0.2.0/28"}}},
		Exit: []clientconfig.DoorExit{{Target: "127.0.0.1:515", EntryKeys: []string{keyB, keyC}}},
	}, conf.Doors)
	assert.NoError(t, conf.Doors.Validate())
}

// Without enabled in the file, the lines turn tunnels between devices on; enabled in the file keeps its meaning.
func TestDoorsEnabledByTheLines(t *testing.T) {
	entry := "[[doors.entry]]\n  listen = '192.0.2.20:11112'\n  target = '127.0.0.1:11112'\n  exit_key = '" + keyA + "'\n"
	exit := "[[doors.exit]]\n  target = '127.0.0.1:515'\n  entry_keys = ['" + keyB + "']\n"
	for name, tc := range map[string]struct {
		conf string
		want bool
	}{
		"nothing":               {"", false},
		"an empty section":      {"[doors]\n", false},
		"an entry":              {entry, true},
		"an exit":               {exit, true},
		"both, no [doors]":      {entry + exit, true},
		"both, under [doors]":   {"[doors]\n" + entry + exit, true},
		"[doors] after a line":  {entry + "[doors]\n", true},
		"true, under [doors]":   {"[doors]\n  enabled = true\n" + entry, true},
		"true without lines":    {"[doors]\n  enabled = true\n", true},
		"false with lines":      {"[doors]\n  enabled = false\n" + entry + exit, false},
		"false without lines":   {"[doors]\n  enabled = false\n", false},
		"lines that are no use": {strings.Replace(entry, keyA, "SHA256:…", 1), true},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rport.conf")
			require.NoError(t, os.WriteFile(path, []byte("[client]\n  server = 'https://procy.example'\n  data_dir = '/d'\n"+tc.conf), 0o600))
			conf, err := cli.DecodeConfig(path, nil, false)
			require.NoError(t, err)
			assert.Equal(t, tc.want, conf.Doors.Enabled)
			require.NoError(t, conf.ParseAndValidate(true), "never stops the client")
			if name == "lines that are no use" {
				assert.False(t, conf.Doors.Enabled)
				assert.Contains(t, conf.Doors.Error, "doors.entry[0].exit_key")
			}
			if !strings.Contains(tc.conf, "doors.") {
				b, err := json.Marshal(conf.Config)
				require.NoError(t, err)
				assert.Equal(t, tc.want, strings.Contains(string(b), `"doors"`), "without lines nothing is reported: %s", b)
			}
		})
	}
}

// The commented examples of rport.example.conf are valid once uncommented.
func TestDoorsConfigExample(t *testing.T) {
	b, err := os.ReadFile("../../rport.example.conf")
	require.NoError(t, err)
	var doorsPart []byte
	in := false
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		switch {
		case line == "#[[doors.entry]]":
			in = true
		case in && (len(line) == 0 || line[0] != '#'):
			in = false
		}
		if in {
			doorsPart = append(doorsPart, uncomment(line)...)
			doorsPart = append(doorsPart, '\n')
		}
	}
	require.NotEmpty(t, doorsPart, "no #[[doors.entry]] in rport.example.conf")
	doorsPart = []byte(strings.ReplaceAll(string(doorsPart), "SHA256:…", keyA))
	path := filepath.Join(t.TempDir(), "rport.conf")
	require.NoError(t, os.WriteFile(path, doorsPart, 0o600)) // #nosec G703 -- the test's own temporary file
	conf, err := cli.DecodeConfig(path, nil, false)
	require.NoError(t, err, string(doorsPart))
	assert.True(t, conf.Doors.Enabled, "the lines are enough")
	assert.Len(t, conf.Doors.Entry, 1)
	assert.Len(t, conf.Doors.Exit, 1)
	assert.NotEmpty(t, conf.Doors.Entry[0].Sources)
}

// uncomment removes one leading '#' and keeps comments that are made of two ('##').
func uncomment(line string) string {
	if len(line) > 1 && line[0] == '#' && line[1] != '#' {
		return line[1:]
	}
	return "#" + line
}

func validDoors() clientconfig.DoorsConfig {
	return clientconfig.DoorsConfig{
		Enabled: true,
		Entry: []clientconfig.DoorEntry{
			{Listen: "192.0.2.20:11112", Target: "127.0.0.1:11112", ExitKey: keyA},
			{Listen: "[::1]:515", Target: "printer.example:515", ExitKey: keyB, Sources: []string{"::1"}},
		},
		Exit: []clientconfig.DoorExit{{Target: "127.0.0.1:515", EntryKeys: []string{keyC}}},
	}
}

func TestDoorsConfigInvalid(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(c *clientconfig.DoorsConfig)
		want   string
	}{
		"bad listen":  {func(c *clientconfig.DoorsConfig) { c.Entry[1].Listen = "::1:515" }, "doors.entry[1].listen: "},
		"name listen": {func(c *clientconfig.DoorsConfig) { c.Entry[1].Listen = "printer.example:515" }, "doors.entry[1].listen: "},
		"bad target":  {func(c *clientconfig.DoorsConfig) { c.Entry[1].Target = "printer.example" }, "doors.entry[1].target: "},
		"bad key":     {func(c *clientconfig.DoorsConfig) { c.Entry[1].ExitKey = "SHA256:abc" }, "doors.entry[1].exit_key: "},
		"no key":      {func(c *clientconfig.DoorsConfig) { c.Entry[0].ExitKey = "" }, "doors.entry[0].exit_key: "},
		"bad source":  {func(c *clientconfig.DoorsConfig) { c.Entry[1].Sources = []string{"host.example"} }, "doors.entry[1].sources: "},
		"any source": {func(c *clientconfig.DoorsConfig) { c.Entry[1].Sources = []string{"192.0.2.1", "0.0.0.0/0"} },
			"doors.entry[1].sources: "},
		"same listen": {func(c *clientconfig.DoorsConfig) { c.Entry[0].Listen = "[0:0:0:0:0:0:0:1]:515" },
			"doors.entry[1].listen: "},
		"no entry keys":   {func(c *clientconfig.DoorsConfig) { c.Exit[0].EntryKeys = nil }, "doors.exit[0].entry_keys: "},
		"bad entry key":   {func(c *clientconfig.DoorsConfig) { c.Exit[0].EntryKeys = []string{keyA, "x"} }, "doors.exit[0].entry_keys: "},
		"bad exit target": {func(c *clientconfig.DoorsConfig) { c.Exit[0].Target = "127.0.0.1:0" }, "doors.exit[0].target: "},
	} {
		t.Run(name, func(t *testing.T) {
			c := validDoors()
			tc.change(&c)
			err := c.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			c.Enabled = false
			assert.Error(t, c.Validate(), "entries are validated also when doors are off")
		})
	}
}

func TestDoorsConfigValid(t *testing.T) {
	c := validDoors()
	// the same target twice, with other listen addresses and keys
	c.Entry = append(c.Entry, clientconfig.DoorEntry{Listen: "192.0.2.21:11112", Target: "127.0.0.1:11112", ExitKey: keyC})
	// two exit entries with one target: the keys of both may use it
	c.Exit = append(c.Exit, clientconfig.DoorExit{Target: "[::ffff:127.0.0.1]:515", EntryKeys: []string{keyA}})
	assert.NoError(t, c.Validate())
	assert.NoError(t, clientconfig.DoorsConfig{}.Validate())
}

// A mistake in [doors] turns doors off and is reported; it never stops the client, which may be the only way to
// reach the device and correct it.
func TestDoorsConfigMistakeKeepsTheClient(t *testing.T) {
	c := validDoors()
	c.Entry[0].ExitKey = "SHA256:…"
	path := filepath.Join(t.TempDir(), "rport.conf")
	require.NoError(t, os.WriteFile(path, []byte("[client]\n  server = 'https://procy.example'\n"), 0o600))
	loaded, err := cli.DecodeConfig(path, nil, false)
	require.NoError(t, err)
	loaded.Doors = c
	conf := chclient.ClientConfigHolder{Config: loaded.Config}
	require.NoError(t, conf.ParseAndValidate(true))
	assert.False(t, conf.Doors.Enabled)
	assert.Empty(t, conf.Doors.Entry)
	assert.Empty(t, conf.Doors.Exit)
	assert.Contains(t, conf.Doors.Error, "doors.entry[0].exit_key: ")
	assert.Equal(t, 0, doors.Reported(conf.Doors, 1))
}

func TestReported(t *testing.T) {
	c := validDoors()
	assert.Equal(t, 1, doors.Reported(c, 1))
	assert.Equal(t, 0, doors.Reported(c, 0), "no device key")
	c.Enabled = false
	assert.Equal(t, 0, doors.Reported(c, 1))
}
