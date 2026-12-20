package chconfig

import (
	"errors"
	"time"

	"github.com/spf13/viper"

	"github.com/pohcee/procy-server/share/logger"
)

// Defaults of DoorsConfig (share/doors/PROTOCOL.md).
const (
	DefaultDoorsMaxConnections = 100
	DefaultDoorsNewPerSecond   = 20
	DefaultDoorsBurst          = 100
	DefaultDoorsMaxPerClient   = 50
	DefaultDoorsSetupTimeout   = 30 * time.Second
)

// DoorsConfig is the [doors] section: tunnels between devices ("doors" in the configuration, the API and the code),
// from a LAN machine through an entry client to a target behind an exit client, encrypted from client to client. Each
// door must also be in both clients' own configs.
type DoorsConfig struct {
	// Enabled serves the doors API and door channels; on by default (setDoorsDefaults). A Config made in code without
	// the defaults has it off.
	Enabled bool `mapstructure:"enabled"`
	// ByDefault: the config file doesn't set Enabled (DoorsByDefault). Then limits that can't be used turn doors off
	// instead of stopping a server that started with them while doors were off by default.
	ByDefault bool `mapstructure:"-"`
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
	v.SetDefault("doors.enabled", true)
	v.SetDefault("doors.max_connections", DefaultDoorsMaxConnections)
	v.SetDefault("doors.new_per_second", DefaultDoorsNewPerSecond)
	v.SetDefault("doors.burst", DefaultDoorsBurst)
	v.SetDefault("doors.max_per_client", DefaultDoorsMaxPerClient)
	v.SetDefault("doors.setup_timeout", DefaultDoorsSetupTimeout)
}

// DoorsByDefault reports whether the config file that v read doesn't set [doors] enabled.
func DoorsByDefault(v *viper.Viper) bool {
	return !v.InConfig("doors.enabled")
}

func (c *Config) validateDoors(mLog *logger.MemLogger) error {
	d := &c.Doors
	if !d.Enabled {
		return nil
	}
	if d.MaxConnections <= 0 || d.NewPerSecond <= 0 || d.Burst <= 0 || d.MaxPerClient <= 0 || d.SetupTimeout <= 0 {
		err := errors.New("[doors] max_connections, new_per_second, burst, max_per_client and setup_timeout must be positive")
		if !d.ByDefault {
			return err
		}
		d.Enabled = false
		mLog.Errorf("tunnels between devices are off: %v", err)
	}
	return nil
}
