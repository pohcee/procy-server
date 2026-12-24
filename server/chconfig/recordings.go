package chconfig

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/pohcee/procy-server/server/recordings/blobstore"
)

// Stores of desktop recordings ([recordings] desktop_store).
const (
	DesktopStoreDirectory = "directory"
	DesktopStoreGCS       = "gcs"
	DesktopStoreNone      = "none"
)

// DefaultDesktopDirectory is where a standalone server keeps desktop recordings, under its data directory.
const DefaultDesktopDirectory = "desktop-recordings"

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

	// DesktopStore is where the pictures of desktop recordings are kept: DesktopStoreDirectory, DesktopStoreGCS or
	// DesktopStoreNone. Empty: a directory under the data directory on a standalone server, none on Postgres (a
	// cluster). Validation sets the resolved value.
	DesktopStore string `mapstructure:"desktop_store"`
	// DesktopDirectory is the directory of DesktopStoreDirectory, an absolute path. On Postgres every node must use
	// the same shared directory, so it must be set; standalone, it defaults to DefaultDesktopDirectory in the data
	// directory.
	DesktopDirectory string `mapstructure:"desktop_directory"`
	// DesktopBucket is the Cloud Storage bucket of DesktopStoreGCS.
	DesktopBucket string `mapstructure:"desktop_bucket"`
	// DesktopRate is how many pictures of a desktop are recorded at most each second: 1 (default) or 2.
	DesktopRate float64 `mapstructure:"desktop_rate"`
	// MaxDesktopSessionMB is the most one desktop recording stores, in MiB (default 1024).
	MaxDesktopSessionMB int `mapstructure:"max_desktop_session_mb"`
	// MaxDesktopOrganizationMB is the most the desktop recordings of one organization store, in MiB (default 10240),
	// apart from its terminal recordings.
	MaxDesktopOrganizationMB int `mapstructure:"max_desktop_organization_mb"`
	// DesktopMemoryMB is the memory all desktop recordings of the server may take, in MiB (default a quarter of the
	// machine's memory, at least 256).
	DesktopMemoryMB int `mapstructure:"desktop_memory_mb"`
	// DesktopStoreDefault: DesktopStore was not set, and is the default.
	DesktopStoreDefault bool `mapstructure:"-"`
}

// parseAndValidateRecordings checks [recordings] and resolves the desktop store.
func (c *Config) parseAndValidateRecordings() error {
	if err := c.Recordings.validate(); err != nil {
		return err
	}
	return c.Recordings.resolveDesktopStore(c.Server.DataDir, c.Storage.IsPostgres())
}

// resolveDesktopStore checks the desktop store's settings and fills in the defaults.
func (r *RecordingsConfig) resolveDesktopStore(dataDir string, postgres bool) error {
	if r.DesktopStore == "" {
		r.DesktopStoreDefault = true
		r.DesktopStore = DesktopStoreNone
		if !postgres && r.DesktopDirectory == "" && r.DesktopBucket == "" && dataDir != "" {
			r.DesktopStore = DesktopStoreDirectory
		}
		if r.DesktopDirectory != "" || r.DesktopBucket != "" {
			return errors.New(`[recordings] desktop_directory or desktop_bucket is set without desktop_store: set desktop_store = "directory" or "gcs"`)
		}
	}
	switch r.DesktopStore {
	case DesktopStoreNone:
		if r.DesktopDirectory != "" || r.DesktopBucket != "" {
			return errors.New(`[recordings] desktop_store is "none": remove desktop_directory and desktop_bucket`)
		}
	case DesktopStoreDirectory:
		if r.DesktopBucket != "" {
			return errors.New(`[recordings] desktop_bucket is set, but desktop_store is "directory"`)
		}
		if r.DesktopDirectory == "" {
			if postgres {
				return errors.New(`[recordings] desktop_store = "directory" needs desktop_directory with [storage] backend = "postgres": a directory that every node shares`)
			}
			abs, err := filepath.Abs(filepath.Join(dataDir, DefaultDesktopDirectory))
			if err != nil {
				return fmt.Errorf("[recordings] desktop_directory: %w", err)
			}
			r.DesktopDirectory = abs
		}
		if !filepath.IsAbs(r.DesktopDirectory) {
			return fmt.Errorf("[recordings] desktop_directory %q must be an absolute path", r.DesktopDirectory)
		}
		r.DesktopDirectory = filepath.Clean(r.DesktopDirectory)
	case DesktopStoreGCS:
		if r.DesktopDirectory != "" {
			return errors.New(`[recordings] desktop_directory is set, but desktop_store is "gcs"`)
		}
		if r.DesktopBucket == "" {
			return errors.New(`[recordings] desktop_store = "gcs" needs desktop_bucket`)
		}
		if err := blobstore.ValidBucket(r.DesktopBucket); err != nil {
			return fmt.Errorf("[recordings] desktop_bucket: %w", err)
		}
	default:
		return fmt.Errorf(`[recordings] unknown desktop_store %q: "directory", "gcs" or "none"`, r.DesktopStore)
	}
	return nil
}

func (r *RecordingsConfig) validate() error {
	for name, v := range map[string]int{"max_session_mb": r.MaxSessionMB, "max_organization_mb": r.MaxOrganizationMB,
		"max_retention_days": r.MaxRetentionDays, "default_retention_days": r.DefaultRetentionDays,
		"max_session_output_mb": r.MaxSessionOutputMB, "min_retention_days": r.MinRetentionDays,
		"max_desktop_session_mb": r.MaxDesktopSessionMB, "max_desktop_organization_mb": r.MaxDesktopOrganizationMB,
		"desktop_memory_mb": r.DesktopMemoryMB} {
		if v < 0 {
			return fmt.Errorf("[recordings] %s can't be negative", name)
		}
	}
	if r.DesktopRate != 0 && (r.DesktopRate < 0.1 || r.DesktopRate > 2) {
		return fmt.Errorf("[recordings] desktop_rate %v: from 0.1 to 2 pictures a second", r.DesktopRate)
	}
	if r.MaxRetentionDays > 0 && r.DefaultRetentionDays > r.MaxRetentionDays {
		return fmt.Errorf("[recordings] default_retention_days %d is above max_retention_days %d", r.DefaultRetentionDays, r.MaxRetentionDays)
	}
	if r.MaxRetentionDays > 0 && r.MinRetentionDays > r.MaxRetentionDays {
		return fmt.Errorf("[recordings] min_retention_days %d is above max_retention_days %d", r.MinRetentionDays, r.MaxRetentionDays)
	}
	return nil
}
