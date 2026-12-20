package chconfig

import (
	"errors"
	"time"

	"github.com/spf13/viper"
)

// Defaults of DoorsConfig (share/doors/PROTOCOL.md).
const (
	DefaultDoorsMaxConnections = 100
	DefaultDoorsNewPerSecond   = 20
	DefaultDoorsBurst          = 100
	DefaultDoorsMaxPerClient   = 50
	DefaultDoorsSetupTimeout   = 30 * time.Second
)

// DoorsConfig is the [doors] section: local doors, from a LAN machine through an entry client to a target behind an
// exit client, encrypted from client to client. Each door must also be in both clients' own configs.
type DoorsConfig struct {
	// Enabled serves the doors API and door channels; off by default.
	Enabled bool `mapstructure:"enabled"`
	// MaxConnections is how many connections one door has open at once.
	MaxConnections int `mapstructure:"max_connections"`
	// NewPerSecond and Burst bound how fast one door takes new connections.
	NewPerSecond int `mapstructure:"new_per_second"`
	Burst        int `mapstructure:"burst"`
	// MaxPerClient is how many doors one entry client may have.
	MaxPerClient int `mapstructure:"max_per_client"`
	// SetupTimeout is the most time from a connection's accept to connected.
	SetupTimeout time.Duration `mapstructure:"setup_timeout"`
}

func setDoorsDefaults(v *viper.Viper) {
	v.SetDefault("doors.enabled", false)
	v.SetDefault("doors.max_connections", DefaultDoorsMaxConnections)
	v.SetDefault("doors.new_per_second", DefaultDoorsNewPerSecond)
	v.SetDefault("doors.burst", DefaultDoorsBurst)
	v.SetDefault("doors.max_per_client", DefaultDoorsMaxPerClient)
	v.SetDefault("doors.setup_timeout", DefaultDoorsSetupTimeout)
}

func (c *Config) validateDoors() error {
	d := c.Doors
	if !d.Enabled {
		return nil
	}
	// phase 3a of connections step 3: doors are stored in SQLite only; 3b adds Postgres and removes this check
	if c.Storage.IsPostgres() {
		return errors.New(`[doors] enabled needs [storage] backend = "sqlite" in this version`)
	}
	if d.MaxConnections <= 0 || d.NewPerSecond <= 0 || d.Burst <= 0 || d.MaxPerClient <= 0 || d.SetupTimeout <= 0 {
		return errors.New("[doors] max_connections, new_per_second, burst, max_per_client and setup_timeout must be positive")
	}
	return nil
}
