package chconfig

import (
	"fmt"
	"time"

	"github.com/spf13/viper"
)

// Defaults and limits of CloudStorageConfig.
const (
	DefaultCloudStorageTokenLifetime   = time.Hour
	MinCloudStorageTokenLifetime       = 10 * time.Minute
	MaxCloudStorageTokenLifetime       = time.Hour // Google's downscoped tokens live at most as long as their source
	DefaultCloudStoragePushInterval    = 30 * time.Minute
	MinCloudStoragePushInterval        = time.Minute
	DefaultCloudStorageStatusRetention = 30 * 24 * time.Hour
	MinCloudStorageStatusRetention     = time.Hour
)

// CloudStorageConfig is the [cloud_storage] section: copies of devices' folders to Google Cloud Storage buckets, and
// buckets as drives on devices (server/cloudstorage). File contents go between the devices and Google; this server
// keeps the settings, sends devices short-lived tokens and shows what they report. ([storage] is where the server
// keeps its own data.)
type CloudStorageConfig struct {
	// Enabled serves the cloud storage API and sends devices their settings; on by default (setCloudStorageDefaults). A
	// Config made in code without the defaults has it off.
	Enabled bool `mapstructure:"enabled"`
	// TokenLifetime is when a device is told its token expires, at most (it then asks for a new one). Google's token
	// itself stays valid for its own lifetime (up to an hour); this doesn't shorten that.
	TokenLifetime time.Duration `mapstructure:"token_lifetime"`
	// PushInterval is how often every device with copies or drives is sent its settings again, with fresh tokens.
	PushInterval time.Duration `mapstructure:"push_interval"`
	// StatusRetention is how long the status of an item nothing was heard of is kept.
	StatusRetention time.Duration `mapstructure:"status_retention"`
}

func setCloudStorageDefaults(v *viper.Viper) {
	v.SetDefault("cloud_storage.enabled", true)
	v.SetDefault("cloud_storage.token_lifetime", DefaultCloudStorageTokenLifetime)
	v.SetDefault("cloud_storage.push_interval", DefaultCloudStoragePushInterval)
	v.SetDefault("cloud_storage.status_retention", DefaultCloudStorageStatusRetention)
}

// validate fills in what a Config made in code leaves out and checks the limits.
func (c *CloudStorageConfig) validate() error {
	if !c.Enabled {
		return nil
	}
	if c.TokenLifetime == 0 {
		c.TokenLifetime = DefaultCloudStorageTokenLifetime
	}
	if c.PushInterval == 0 {
		c.PushInterval = DefaultCloudStoragePushInterval
	}
	if c.StatusRetention == 0 {
		c.StatusRetention = DefaultCloudStorageStatusRetention
	}
	switch {
	case c.TokenLifetime < MinCloudStorageTokenLifetime || c.TokenLifetime > MaxCloudStorageTokenLifetime:
		return fmt.Errorf("[cloud_storage] token_lifetime must be from %s to %s", MinCloudStorageTokenLifetime, MaxCloudStorageTokenLifetime)
	case c.PushInterval < MinCloudStoragePushInterval:
		return fmt.Errorf("[cloud_storage] push_interval must be at least %s", MinCloudStoragePushInterval)
	case c.PushInterval >= c.TokenLifetime:
		return fmt.Errorf("[cloud_storage] push_interval (%s) must be shorter than token_lifetime (%s): devices would run out of valid tokens",
			c.PushInterval, c.TokenLifetime)
	case c.StatusRetention < MinCloudStorageStatusRetention:
		return fmt.Errorf("[cloud_storage] status_retention must be at least %s", MinCloudStorageStatusRetention)
	}
	return nil
}
