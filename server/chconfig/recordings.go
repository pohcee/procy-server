package chconfig

import "fmt"

// RecordingsConfig is the [recordings] section: the recording of terminal sessions in the browser, which each
// organization turns on for itself. Zero values mean the defaults of the recordings package.
type RecordingsConfig struct {
	// Disabled: this server records nothing. Organizations that require recording get no terminals here; recordings
	// made before can still be replayed and deleted.
	Disabled bool `mapstructure:"disabled"`
	// MaxSessionMB is the most one recording stores, in MiB (default 50).
	MaxSessionMB int `mapstructure:"max_session_mb"`
	// MaxSessionOutputMB is the most output of one session that is recorded, in MiB, before compression (default 1024).
	MaxSessionOutputMB int `mapstructure:"max_session_output_mb"`
	// MaxOrganizationMB is the most all recordings of one organization store, in MiB (default 1024).
	MaxOrganizationMB int `mapstructure:"max_organization_mb"`
	// MaxRetentionDays is the longest an organization may keep recordings (default 3650).
	MaxRetentionDays int `mapstructure:"max_retention_days"`
	// DefaultRetentionDays is the retention of an organization that didn't choose one (default 90).
	DefaultRetentionDays int `mapstructure:"default_retention_days"`
	// MinRetentionDays is the shortest retention an organization may choose (default 1): what a regulation asks to keep.
	MinRetentionDays int `mapstructure:"min_retention_days"`
}

func (r *RecordingsConfig) validate() error {
	for name, v := range map[string]int{"max_session_mb": r.MaxSessionMB, "max_organization_mb": r.MaxOrganizationMB,
		"max_retention_days": r.MaxRetentionDays, "default_retention_days": r.DefaultRetentionDays,
		"max_session_output_mb": r.MaxSessionOutputMB, "min_retention_days": r.MinRetentionDays} {
		if v < 0 {
			return fmt.Errorf("[recordings] %s can't be negative", name)
		}
	}
	if r.MaxRetentionDays > 0 && r.DefaultRetentionDays > r.MaxRetentionDays {
		return fmt.Errorf("[recordings] default_retention_days %d is above max_retention_days %d", r.DefaultRetentionDays, r.MaxRetentionDays)
	}
	if r.MaxRetentionDays > 0 && r.MinRetentionDays > r.MaxRetentionDays {
		return fmt.Errorf("[recordings] min_retention_days %d is above max_retention_days %d", r.MinRetentionDays, r.MaxRetentionDays)
	}
	return nil
}
