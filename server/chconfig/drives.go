package chconfig

import (
	"errors"

	"github.com/pohcee/procy-server/server/remotesession"
)

// DrivesConfig is the [drives] section: folders of devices, and of file servers that they reach, as drives on the
// computers of users. The contents of files pass through this process.
type DrivesConfig struct {
	Disabled bool `mapstructure:"disabled"`
	// MaxDrives is how many drives this process has open at once (default 50), and MaxPerUser how many one user.
	MaxDrives  int `mapstructure:"max_drives"`
	MaxPerUser int `mapstructure:"max_per_user"`
	// MaxPerOrganization is how many of them one organization may have (default: all).
	MaxPerOrganization int `mapstructure:"max_per_organization"`
}

func (d *DrivesConfig) validate() error {
	if d.MaxDrives < 0 || d.MaxPerUser < 0 || d.MaxPerOrganization < 0 {
		return errors.New("[drives] max_drives, max_per_user and max_per_organization must not be negative")
	}
	if d.MaxDrives == 0 {
		d.MaxDrives = remotesession.DefaultMaxDrives
	}
	if d.MaxPerUser == 0 {
		d.MaxPerUser = remotesession.DefaultMaxDrivesPerUser
	}
	return nil
}
