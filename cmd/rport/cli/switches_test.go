package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chclient "github.com/pohcee/procy-server/client"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/switches"
)

func writeConf(t *testing.T, content string) string {
	t.Helper()
	conf := filepath.Join(t.TempDir(), "rport.conf")
	require.NoError(t, os.WriteFile(conf, []byte(content), 0o600))
	return conf
}

func printedSwitches(t *testing.T, conf string, args ...string) switches.Report {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, PrintSwitches(conf, deviceKeyFlags(t, append([]string{"--print-switches", "-c", conf}, args...)...), &out))
	var r switches.Report
	require.NoError(t, json.Unmarshal(out.Bytes(), &r))
	return r
}

// share/switches reads rport.conf without the client's code, so it has the client's defaults a second time. They are
// compared here, as a service (the config alone) and started by a person (with flags that aren't given).
func TestSwitchesDefaults(t *testing.T) {
	for name, content := range map[string]string{
		"empty":         "",
		"empty section": "[client]\n[remote-commands]\n[remote-scripts]\n[file-reception]\n[connections]\n[storage]\n",
	} {
		conf := writeConf(t, content)
		d, err := switches.Read(conf)
		require.NoError(t, err)
		for _, withFlags := range []bool{false, true} {
			viperCfg := preconfigureViperReader(conf)
			if withFlags {
				BindPFlagsToViperConfig(deviceKeyFlags(t), viperCfg)
			}
			var c clientconfig.Config
			require.NoError(t, chshare.DecodeViperConfig(viperCfg, &c, nil))
			assert.Equal(t, c.RemoteCommands.Enabled, d.Commands, "%s: remote-commands.enabled", name)
			assert.Equal(t, c.RemoteScripts.Enabled, d.Scripts, "%s: remote-scripts.enabled", name)
			assert.Equal(t, c.FileReceptionConfig.Enabled, d.FileReception, "%s: file-reception.enabled", name)
			assert.Equal(t, c.Storage.Enabled, d.Storage, "%s: storage.enabled", name)
			assert.Equal(t, c.Client.DataDir, d.DataDir, "%s: client.data_dir", name)
			assert.Equal(t, c.Client.TunnelAllowed, d.TunnelAllowed, "%s: client.tunnel_allowed", name)
			assert.Equal(t, c.Connections.AcceptFromServer, d.AcceptFromServer, "%s: connections.accept_from_server", name)
			assert.Equal(t, c.Connections.AcceptPeople, d.AcceptPeople, "%s: connections.accept_people", name)
		}
	}
	assert.Equal(t, filepath.Join(chclient.DefaultDataDir, "switches.json"), switches.ReportPath(""))
}

// The client and share/switches read the same from the configs that the installers write.
func TestPrintSwitchesAsRead(t *testing.T) {
	confs, err := filepath.Glob("../../../share/switches/testdata/*.conf")
	require.NoError(t, err)
	require.NotEmpty(t, confs)
	confs = append(confs, writeConf(t, `
[client]
  server = "https://u:SECRET@connect.example.com/path"
  auth = "id:SECRET"
  id = "abc"
  name = "erp-gateway"
  tunnel_allowed = ['127.0.0.1:22', '127.0.0.1:11112']
[remote-commands]
  enabled = false
[connections]
  accept_from_server = false
`))
	for _, conf := range confs {
		d, err := switches.Read(conf)
		require.NoError(t, err)
		assert.Equal(t, switches.NewReport(d, chshare.BuildVersion), printedSwitches(t, conf), conf)
	}
}

func TestPrintSwitchesFlags(t *testing.T) {
	conf := writeConf(t, "[client]\n  server = \"https://a.example.com\"\n  auth = \"id:pw\"\n")
	r := printedSwitches(t, conf, "--remote-scripts-enabled", "--name", "other", "b.example.com:8080")
	assert.True(t, r.Manage.Scripts)
	assert.Equal(t, "other", r.Accept.Device.Name)
	assert.Equal(t, "b.example.com:8080", r.Accept.Device.Server)
}

func TestPrintSwitchesChangesNothing(t *testing.T) {
	dir := t.TempDir()
	conf := writeConf(t, "[client]\n  data_dir = '"+filepath.Join(dir, "data")+"'\n[logging]\n  log_file = '"+filepath.Join(dir, "log")+"'\n")
	printedSwitches(t, conf)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestPrintSwitchesBrokenConfig(t *testing.T) {
	for _, content := range []string{
		"[client]\n  auth = \"id:SECRET\n",
		"[client]\n  auth = id:SECRET\n",
		"[client]\n  auth = [[\"id:SECRET\"]]\n",
	} {
		conf := writeConf(t, content)
		var out bytes.Buffer
		err := PrintSwitches(conf, deviceKeyFlags(t, "-c", conf), &out)
		require.Error(t, err, content)
		assert.NotContains(t, err.Error(), "SECRET")
		assert.Contains(t, err.Error(), conf)
		assert.Empty(t, out.String())
	}
	missing := filepath.Join(t.TempDir(), "rport.conf")
	require.Error(t, PrintSwitches(missing, deviceKeyFlags(t, "-c", missing), &bytes.Buffer{}))
}
