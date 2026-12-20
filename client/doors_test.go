package chclient

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/client/system"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/test"
)

const (
	doorsTestKeyA = "SHA256:AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE"
	doorsTestKeyB = "SHA256:AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI"
)

func testDoorsConfig(enabled bool) clientconfig.DoorsConfig {
	return clientconfig.DoorsConfig{
		Enabled: enabled,
		Entry:   []clientconfig.DoorEntry{{Listen: "192.0.2.20:11112", Target: "127.0.0.1:11112", ExitKey: doorsTestKeyA}},
		Exit:    []clientconfig.DoorExit{{Target: "127.0.0.1:104", EntryKeys: []string{doorsTestKeyB}}},
	}
}

// doorsClient is a client with dataDir and d, logging to a file that the test reads.
func doorsClient(t *testing.T, dataDir string, d clientconfig.DoorsConfig) (*Client, func() string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "client.log")
	f, err := os.Create(logPath)
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	config := &ClientConfigHolder{Config: &clientconfig.Config{
		Client:  clientconfig.ClientConfig{ID: "id", Name: "name", DataDir: dataDir},
		Logging: clientconfig.LogConfig{LogOutput: logger.LogOutput{File: f}, LogLevel: logger.LogLevelInfo},
		Doors:   d,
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

func TestDoorsVersionReported(t *testing.T) {
	c, _ := doorsClient(t, t.TempDir(), testDoorsConfig(true))
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, req.DoorsVersion)

	c, _ = doorsClient(t, t.TempDir(), testDoorsConfig(false))
	req, err = c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, req.DoorsVersion)

	dir := t.TempDir()
	path := filepath.Join(dir, DeviceKeyFile)
	require.NoError(t, os.WriteFile(path, []byte("garbage"), 0o600))
	c, log := doorsClient(t, dir, testDoorsConfig(true))
	req, err = c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, req.DoorsVersion)
	var doorsLine string
	for _, l := range strings.Split(log(), "\n") {
		if strings.Contains(l, "doors are off") {
			doorsLine = l
		}
	}
	assert.Contains(t, doorsLine, path, log())
}

func TestDoorsConfigInvalidAtStart(t *testing.T) {
	d := testDoorsConfig(true)
	d.Entry[0].Sources = []string{"0.0.0.0/0"}
	c := &ClientConfigHolder{Config: &clientconfig.Config{
		Client: clientconfig.ClientConfig{Server: "https://procy.example", DataDir: t.TempDir()},
		Doors:  d,
	}}
	err := c.ParseAndValidate(true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "doors.entry[0].sources")
}

func TestDoorsConfigSentWithoutKey(t *testing.T) {
	c, _ := doorsClient(t, t.TempDir(), testDoorsConfig(true))
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	b, err := chshare.EncodeConnectionRequest(req)
	require.NoError(t, err)
	assert.Contains(t, string(b), doorsTestKeyA)
	assert.Contains(t, string(b), doorsTestKeyB)
	assert.Contains(t, string(b), c.deviceKey.Fingerprint())
	assert.NotContains(t, string(b), "PRIVATE KEY")
}

// A client without [doors] reports no doors at all.
func TestNoDoorsNotReported(t *testing.T) {
	c, _ := doorsClient(t, t.TempDir(), clientconfig.DoorsConfig{})
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	b, err := chshare.EncodeConnectionRequest(req)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "DoorsVersion")
	assert.NotContains(t, string(b), `"doors"`)
}
