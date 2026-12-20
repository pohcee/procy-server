package chconfig

import (
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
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
	d := loadDoors(t, "")
	assert.Equal(t, DoorsConfig{MaxConnections: 100, NewPerSecond: 20, Burst: 100, MaxPerClient: 50, SetupTimeout: 30 * time.Second}, d)
	c := &Config{Server: defaultValidMinServerConfig, Doors: d}
	require.NoError(t, validate(c))
	assert.False(t, c.Doors.Enabled, "off by default")

	d = loadDoors(t, "[doors]\nenabled = true\nmax_connections = 5\nsetup_timeout = '10s'\n")
	assert.Equal(t, DoorsConfig{Enabled: true, MaxConnections: 5, NewPerSecond: 20, Burst: 100, MaxPerClient: 50, SetupTimeout: 10 * time.Second}, d)
	require.NoError(t, validate(&Config{Server: defaultValidMinServerConfig, Doors: d}))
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

// In phase 3a doors are stored in SQLite only.
func TestDoorsNotWithPostgresYet(t *testing.T) {
	c := postgresConfig()
	c.Doors = loadDoors(t, "[doors]\nenabled = true\n")
	assert.ErrorContains(t, validate(c), "[doors] enabled needs [storage] backend = \"sqlite\"")
	c = postgresConfig()
	c.Doors = loadDoors(t, "")
	assert.NoError(t, validate(c))
}
