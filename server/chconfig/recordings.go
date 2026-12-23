package chconfig

import "fmt"

// RecordingsConfig is the [recordings] section: the recording of terminal sessions in the browser, which each
// organization turns on for itself. Zero values mean the defaults of the recordings package.
type RecordingsConfig struct {
	// Disabled turns the feature off on this server: no recording, no settings, no replay.
	Disabled bool `mapstructure:"disabled"`
	// MaxSessionMB is the most one recording stores, in MiB (default 50).
	MaxSessionMB int `mapstructure:"max_session_mb"`
	// MaxOrganizationMB is the most all recordings of one organization store, in MiB (default 1024).
	MaxOrganizationMB int `mapstructure:"max_organization_mb"`
	// MaxRetentionDays is the longest an organization may keep recordings (default 3650).
	MaxRetentionDays int `mapstructure:"max_retention_days"`
	// DefaultRetentionDays is the retention of an organization that didn't choose one (default 90).
	DefaultRetentionDays int `mapstructure:"default_retention_days"`
}

func (r *RecordingsConfig) validate() error {
	for name, v := range map[string]int{"max_session_mb": r.MaxSessionMB, "max_organization_mb": r.MaxOrganizationMB,
		"max_retention_days": r.MaxRetentionDays, "default_retention_days": r.DefaultRetentionDays} {
		if v < 0 {
			return fmt.Errorf("[recordings] %s can't be negative", name)
		}
	}
	if r.MaxRetentionDays > 0 && r.DefaultRetentionDays > r.MaxRetentionDays {
		return fmt.Errorf("[recordings] default_retention_days %d is above max_retention_days %d", r.DefaultRetentionDays, r.MaxRetentionDays)
	}
	return nil
}
