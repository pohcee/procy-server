package chconfig

import "errors"

// Defaults of ConnectConfig.
const (
	DefaultConnectMaxPerUser         = 100
	DefaultConnectMaxPerOrganization = 1000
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
}

func (c *ConnectConfig) validate() error {
	if c.MaxPerUser < 0 || c.MaxPerOrganization < 0 {
		return errors.New("[connect] max_per_user and max_per_organization must not be negative")
	}
	if c.MaxPerUser == 0 {
		c.MaxPerUser = DefaultConnectMaxPerUser
	}
	if c.MaxPerOrganization == 0 {
		c.MaxPerOrganization = DefaultConnectMaxPerOrganization
	}
	return nil
}
