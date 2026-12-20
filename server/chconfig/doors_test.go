package chconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
)

func loadDoors(t *testing.T, toml string) DoorsConfig {
	t.Helper()
	v := viper.New()
	v.SetConfigType("toml")
	SetDefaults(v)
	c := &Config{}
	require.NoError(t, chshare.DecodeViperConfig(v, c, strings.NewReader(toml)))
	return c.Doors
}

func TestDoorsDefaults(t *testing.T) {
	defaults := DoorsConfig{Enabled: true, MaxConnections: 100, NewPerSecond: 20, Burst: 100, MaxPerClient: 50, SetupTimeout: 30 * time.Second}
	for _, toml := range []string{"", "[doors]\n", "[doors]\n#enabled = false\n"} {
		d := loadDoors(t, toml)
		assert.Equal(t, defaults, d, "on by default: %q", toml)
		require.NoError(t, validate(&Config{Server: defaultValidMinServerConfig, Doors: d}))
	}

	assert.False(t, loadDoors(t, "[doors]\nenabled = false\n").Enabled)

	d := loadDoors(t, "[doors]\nenabled = true\nmax_connections = 5\nsetup_timeout = '10s'\n")
	assert.Equal(t, DoorsConfig{Enabled: true, MaxConnections: 5, NewPerSecond: 20, Burst: 100, MaxPerClient: 50, SetupTimeout: 10 * time.Second}, d)
	require.NoError(t, validate(&Config{Server: defaultValidMinServerConfig, Doors: d}))
}

// Limits that can't be used were ignored while [doors] was off by default: a server whose file doesn't set enabled still
// starts with them, without doors, and says why.
func TestDoorsOnByDefaultNeverStopsTheServer(t *testing.T) {
	load := func(toml string) (c *Config, log string, err error) {
		v := viper.New()
		v.SetConfigType("toml")
		SetDefaults(v)
		c = &Config{}
		require.NoError(t, chshare.DecodeViperConfig(v, c, strings.NewReader(toml)))
		c.Server = defaultValidMinServerConfig
		c.Doors.ByDefault = DoorsByDefault(v)
		mLog := logger.NewMemLogger()
		err = c.ParseAndValidate(&mLog)
		path := filepath.Join(t.TempDir(), "log")
		out := logger.NewLogOutput(path)
		require.NoError(t, out.Start())
		defer out.Shutdown()
		mLog.Flush(logger.NewLogger("test", out, logger.LogLevelError))
		b, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		return c, string(b), err
	}
	c, log, err := load("[doors]\nmax_connections = 0\n")
	require.NoError(t, err)
	assert.False(t, c.Doors.Enabled)
	assert.Contains(t, log, "tunnels between devices are off: [doors] max_connections")

	_, _, err = load("[doors]\nenabled = true\nmax_connections = 0\n")
	assert.ErrorContains(t, err, "[doors]")

	c, log, err = load("[doors]\nmax_connections = 7\n")
	require.NoError(t, err)
	assert.True(t, c.Doors.Enabled)
	assert.Equal(t, 7, c.Doors.MaxConnections)
	assert.NotContains(t, log, "between devices")
}

func TestDoorsLimitsMustBePositive(t *testing.T) {
	for _, change := range []func(d *DoorsConfig){
		func(d *DoorsConfig) { d.MaxConnections = 0 },
		func(d *DoorsConfig) { d.NewPerSecond = -1 },
		func(d *DoorsConfig) { d.Burst = 0 },
		func(d *DoorsConfig) { d.MaxPerClient = 0 },
		func(d *DoorsConfig) { d.SetupTimeout = 0 },
	} {
		d := loadDoors(t, "[doors]\nenabled = true\n")
		change(&d)
		assert.ErrorContains(t, validate(&Config{Server: defaultValidMinServerConfig, Doors: d}), "[doors]")
	}
}

// Doors are stored in Postgres too, for every role of a node.
func TestDoorsWithPostgres(t *testing.T) {
	for _, enabled := range []string{"true", "false"} {
		c := postgresConfig()
		c.Doors = loadDoors(t, "[doors]\nenabled = "+enabled+"\n")
		assert.NoError(t, validate(c))
	}
}
