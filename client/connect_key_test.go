package chclient

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/client/system"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/test"
)

// keyClient is a client with dataDir, logging to a file that the test reads.
func keyClient(t *testing.T, dataDir string) (*Client, func() string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "client.log")
	f, err := os.Create(logPath)
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	config := &ClientConfigHolder{Config: &clientconfig.Config{
		Client:  clientconfig.ClientConfig{ID: "id", Name: "name", DataDir: dataDir},
		Logging: clientconfig.LogConfig{LogOutput: logger.LogOutput{File: f}, LogLevel: logger.LogLevelInfo},
	}}
	c, err := NewClient(config, test.NewFileAPIMock())
	require.NoError(t, err)
	e := errors.New("test error")
	c.systemInfo = &system.MockSystemInfo{ReturnGoArch: "test-arch", ReturnHostnameError: e, ReturnUnameError: e,
		ReturnHostInfoError: e, ReturnInterfaceAddrsError: e, ReturnCPUInfoError: e, ReturnMemoryError: e}
	return c, func() string {
		b, err := os.ReadFile(logPath)
		require.NoError(t, err)
		return string(b)
	}
}

func TestConnectionRequestHasDeviceKey(t *testing.T) {
	dir := t.TempDir()
	c, _ := keyClient(t, dir)
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	k, err := session.LoadOrCreateKey(filepath.Join(dir, "device.key"))
	require.NoError(t, err)
	assert.Equal(t, session.Version, req.ConnectVersion)
	assert.Equal(t, k.Fingerprint(), req.DeviceKey)
	b, err := chshare.EncodeConnectionRequest(req)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "PRIVATE KEY")
	assert.NotContains(t, string(b), "device.key")
}

func TestDamagedDeviceKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "device.key")
	require.NoError(t, os.WriteFile(path, []byte("garbage"), 0o600))
	c, log := keyClient(t, dir)
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, req.ConnectVersion)
	assert.Equal(t, "", req.DeviceKey)
	assert.True(t, errorLogged(log(), path), log())
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "garbage", string(b), "the damaged key was changed")
}

func TestNoDataDirWritable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user can't write")
	}
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	c, log := keyClient(t, dir)
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, req.ConnectVersion)
	assert.Equal(t, "", req.DeviceKey)
	assert.True(t, errorLogged(log(), filepath.Join(dir, "device.key")), log())
}

func TestNoDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	c, _ := keyClient(t, dir)
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, req.ConnectVersion)
	_, err = os.Stat(dir)
	assert.True(t, os.IsNotExist(err), "the client made the data folder itself")
}

// errorLogged tells whether an error line of the log names s.
func errorLogged(log, s string) bool {
	for _, l := range strings.Split(log, "\n") {
		if strings.Contains(l, " error: ") && strings.Contains(l, s) {
			return true
		}
	}
	return false
}
