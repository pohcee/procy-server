package doors_test

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
		Enabled: true, FromServer: true,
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
				off := strings.Contains(tc.conf, "enabled = false")
				assert.Equal(t, !off, strings.Contains(string(b), `"from_server":true`), "%s", b)
				assert.Equal(t, !off, strings.Contains(string(b), `"doors"`), "turned off, nothing is reported: %s", b)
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
	assert.Equal(t, 3, doors.Reported(c, 1), "failover, and doors set from the server")
	assert.Equal(t, 0, doors.Reported(c, 0), "no device key")
	c.Enabled = false
	assert.Equal(t, 0, doors.Reported(c, 1))
	assert.Equal(t, 3, doors.Reported(clientconfig.DoorsConfig{FromServer: true}, 1), "no lines, doors from the server")
	assert.Equal(t, 0, doors.Reported(clientconfig.DoorsConfig{FromServer: true}, 0), "no device key")
}

// Doors come from the server by default only where the server may already run commands and make connections; the file
// has the last word.
func TestDoorsFromServerDefault(t *testing.T) {
	for name, tc := range map[string]struct {
		conf string
		want bool
	}{
		"nothing":                          {"", true},
		"commands off":                     {"[remote-commands]\n  enabled = false\n", false},
		"connections by the server off":    {"[connections]\n  accept_from_server = false\n", false},
		"only chosen commands":             {"[remote-commands]\n  allow = ['^/usr/bin/uptime$']\n", false},
		"chosen commands, and scripts":     {"[remote-commands]\n  allow = ['^/usr/bin/uptime$']\n[remote-scripts]\n  enabled = true\n", true},
		"nothing denied":                   {"[remote-commands]\n  deny = []\n", true},
		"more commands denied":             {"[remote-commands]\n  deny = ['.*']\n", false},
		"commands off, asked for":          {"[remote-commands]\n  enabled = false\n[doors]\n  from_server = true\n", true},
		"turned off":                       {"[doors]\n  from_server = false\n", false},
		"all doors off":                    {"[doors]\n  enabled = false\n", false},
		"all doors off, though asked for":  {"[doors]\n  enabled = false\n  from_server = true\n", false},
		"enabled = true changes nothing":   {"[doors]\n  enabled = true\n", true},
		"enabled = true with commands off": {"[remote-commands]\n  enabled = false\n[doors]\n  enabled = true\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rport.conf")
			require.NoError(t, os.WriteFile(path, []byte("[client]\n  server = 'https://procy.example'\n"+tc.conf), 0o600))
			conf, err := cli.DecodeConfig(path, nil, false)
			require.NoError(t, err)
			assert.Equal(t, tc.want, conf.Doors.FromServer)
		})
	}
}

// Several exits: exit_keys, alone or after exit_key; the first is reported as exit_key, for a server before 0.36.
func TestDoorsConfigExitKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rport.conf")
	require.NoError(t, os.WriteFile(path, []byte(`
[client]
  server = 'https://procy.example'
[doors]
  reconnect_grace = '10s'
  [[doors.entry]]
    listen  = '192.0.2.20:5432'
    target  = '10.8.0.9:5432'
    exit_keys = ['`+keyA+`', '`+keyB+`']
    shared_address = true
  [[doors.entry]]
    listen  = '192.0.2.20:2575'
    target  = '10.8.0.9:2575'
    exit_key = '`+keyC+`'
    exit_keys = ['`+keyA+`', '`+keyC+`']
`), 0o600))
	conf, err := cli.DecodeConfig(path, nil, false)
	require.NoError(t, err)
	require.NoError(t, conf.Doors.Validate())
	assert.True(t, conf.Doors.Enabled)
	e := conf.Doors.Entry
	assert.Equal(t, keyA, e[0].ExitKey)
	assert.Equal(t, []string{keyA, keyB}, e[0].Keys())
	assert.True(t, e[0].SharedAddress)
	assert.Equal(t, []string{keyC, keyA}, e[1].Keys())
	assert.False(t, e[1].SharedAddress)
	assert.Equal(t, 10*time.Second, conf.Doors.Grace())

	b, err := json.Marshal(conf.Doors)
	require.NoError(t, err)
	assert.Contains(t, string(b), `"exit_key":"`+keyA+`","exit_keys":["`+keyA+`","`+keyB+`"],"shared_address":true`)
	assert.NotContains(t, string(b), "reconnect_grace", "the server has no use for it")
}

func TestDoorsConfigGrace(t *testing.T) {
	c := validDoors()
	assert.Equal(t, clientconfig.DefaultReconnectGrace, c.Grace())
	zero, tooLong, negative := time.Duration(0), 6*time.Minute, -time.Second
	c.ReconnectGrace = &zero
	assert.Equal(t, time.Duration(0), c.Grace())
	assert.NoError(t, c.Validate())
	for _, d := range []*time.Duration{&tooLong, &negative} {
		c.ReconnectGrace = d
		assert.ErrorContains(t, c.Validate(), "doors.reconnect_grace")
	}
}

func TestDoorsConfigExitKeysInvalid(t *testing.T) {
	for name, tc := range map[string]struct {
		entry clientconfig.DoorEntry
		want  string
	}{
		"no key":   {clientconfig.DoorEntry{}, "doors.entry[0].exit_key: an exit key is needed"},
		"bad list": {clientconfig.DoorEntry{ExitKeys: []string{keyA, "SHA256:nope"}}, "doors.entry[0].exit_keys: "},
		"bad one":  {clientconfig.DoorEntry{ExitKey: "nope", ExitKeys: []string{keyA}}, "doors.entry[0].exit_key: "},
		"too many": {clientconfig.DoorEntry{ExitKeys: nineKeys()}, "doors.entry[0].exit_keys: at most 8 keys"},
	} {
		t.Run(name, func(t *testing.T) {
			e := tc.entry
			e.Listen, e.Target = "192.0.2.20:104", "127.0.0.1:104"
			c := clientconfig.DoorsConfig{Enabled: true, Entry: []clientconfig.DoorEntry{e}}
			assert.ErrorContains(t, c.Validate(), tc.want)
		})
	}
}

func nineKeys() []string {
	out := make([]string, 9)
	for i := range out {
		b := make([]byte, 32)
		b[0] = byte(i + 1)
		out[i] = "SHA256:" + base64.RawStdEncoding.EncodeToString(b)
	}
	return out
}
