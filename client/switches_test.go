package chclient

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/files"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/switches"
)

func switchesConfig(dataDir string) *clientconfig.Config {
	c := &clientconfig.Config{}
	c.Client.Server = "https://u:SECRET@connect.example.com"
	c.Client.Auth = "id:SECRET"
	c.Client.AuthUser, c.Client.AuthPass = "id", "SECRET"
	c.Client.Proxy = "http://u:SECRET@proxy.example.com"
	c.Client.FallbackServers = []string{"https://u:SECRET@b.example.com"}
	c.Client.Fingerprint = "SECRET"
	c.Client.Name = "pacs-gateway"
	c.Client.DataDir = dataDir
	c.Client.TunnelAllowed = []string{"127.0.0.1:22"}
	c.Connection.HeadersRaw = []string{"Authorization: SECRET"}
	c.RemoteCommands.Enabled = true
	c.Logging.LogLevel = logger.LogLevelError
	return c
}

func TestSwitchesHasNoSecret(t *testing.T) {
	r := Switches(switchesConfig("/data"))
	b, err := r.JSON()
	require.NoError(t, err)
	assert.NotContains(t, string(b), "SECRET")
	assert.True(t, r.Accept.On)
	assert.Equal(t, "https://connect.example.com", r.Accept.Device.Server)
	assert.Equal(t, switches.BeManaged{On: true, Commands: true}, r.Manage)
	assert.Equal(t, chshare.BuildVersion, r.Client.Version)
}

func TestWriteSwitches(t *testing.T) {
	dir := t.TempDir()
	config := switchesConfig(dir)
	want := Switches(config)
	c, err := NewClient(&ClientConfigHolder{Config: config}, files.NewFileSystem())
	require.NoError(t, err)
	path := filepath.Join(dir, "switches.json")

	// Twice: the second replaces the first, with the new switches
	c.WriteSwitches(want)
	want.Manage.Scripts = true
	c.WriteSwitches(want)

	got, err := switches.ReadReport(path, chshare.BuildVersion)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o644), fi.Mode().Perm())
	}
	left, err := filepath.Glob(path + "?*")
	require.NoError(t, err)
	assert.Empty(t, left)
}

func TestWriteSwitchesReplacesSymlink(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(t.TempDir(), "other")
	require.NoError(t, os.WriteFile(other, []byte("mine"), 0o600))
	path := switches.ReportPath(dir)
	if err := os.Symlink(other, path); err != nil {
		t.Skip("no symlinks here:", err)
	}
	require.NoError(t, writeSwitches(path, Switches(switchesConfig(dir))))
	b, err := os.ReadFile(other)
	require.NoError(t, err)
	assert.Equal(t, "mine", string(b))
	_, err = switches.ReadReport(path, "")
	assert.NoError(t, err)
}

// A client that can't write the file starts and goes on.
func TestWriteSwitchesFails(t *testing.T) {
	dir := t.TempDir()
	config := switchesConfig(dir)
	c, err := NewClient(&ClientConfigHolder{Config: config}, files.NewFileSystem())
	require.NoError(t, err)

	// A folder has the file's name
	require.NoError(t, os.Mkdir(switches.ReportPath(dir), 0o700))
	require.Error(t, writeSwitches(switches.ReportPath(dir), Switches(config)))
	c.WriteSwitches(Switches(config))
	left, err := filepath.Glob(switches.ReportPath(dir) + "?*")
	require.NoError(t, err)
	assert.Empty(t, left, "a temporary file stays")

	config.Client.DataDir = filepath.Join(dir, "missing")
	c.WriteSwitches(Switches(config))
	assert.NoDirExists(t, config.Client.DataDir)
}
