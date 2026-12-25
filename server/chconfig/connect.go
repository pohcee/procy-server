package chconfig

import "errors"

// Defaults of ConnectConfig.
const (
	DefaultConnectMaxPerUser         = 100
	DefaultConnectMaxPerOrganization = 1000
	// DefaultResumeAttemptsPerMinute bounds the attempts to continue one paused connection, per API process.
	DefaultResumeAttemptsPerMinute = 30
)

// ConnectConfig is the [connect] section: people's connections to devices through their sign-in (procy forward,
// procy connect), over the API's websocket /api/v1/ws/connect.
type ConnectConfig struct {
	// Disabled turns the route off: it answers 404 as a server before it, so procy falls back as for one.
	Disabled bool `mapstructure:"disabled"`
	// MaxPerUser and MaxPerOrganization bound the open connections of one user and of one organization, per API
	// process.
	MaxPerUser         int `mapstructure:"max_per_user"`
	MaxPerOrganization int `mapstructure:"max_per_organization"`
	// Resume lets connections encrypted to a device continue after a short break of the path (a restart, an update,
	// the network): this process answers /ws/resume, says "resume" in its answers, and, with a client listener,
	// tells devices that it routes attachments (Capabilities.ResumeVersion). Default true (SetDefaults).
	Resume bool `mapstructure:"resume"`
	// ResumeAttemptsPerMinute bounds the attempts to continue one paused connection, per API process.
	ResumeAttemptsPerMinute int `mapstructure:"resume_attempts_per_minute"`
}

func (c *ConnectConfig) validate() error {
	if c.MaxPerUser < 0 || c.MaxPerOrganization < 0 {
		return errors.New("[connect] max_per_user and max_per_organization must not be negative")
	}
	if c.ResumeAttemptsPerMinute < 0 {
		return errors.New("[connect] resume_attempts_per_minute must not be negative")
	}
	if c.ResumeAttemptsPerMinute == 0 {
		c.ResumeAttemptsPerMinute = DefaultResumeAttemptsPerMinute
	}
	if c.MaxPerUser == 0 {
		c.MaxPerUser = DefaultConnectMaxPerUser
	}
	if c.MaxPerOrganization == 0 {
		c.MaxPerOrganization = DefaultConnectMaxPerOrganization
	}
	return nil
}
