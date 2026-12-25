package clientconfig

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// StorageConfig is [storage]: what the Procy server may ask this client to do with cloud storage — copy folders and
// shared drives to a Google Cloud Storage bucket and back, and make cloud drives (share/storage). The file is the
// authority: the server can't configure a path or bucket that these settings don't allow.
type StorageConfig struct {
	// Enabled is enabled. When the file doesn't set it, it follows [remote-commands] enabled (EnableByRemoteCommands):
	// on by default, off on a device whose remote commands are off.
	Enabled bool `json:"enabled" mapstructure:"enabled"`
	// AllowedPaths is allowed_paths: the folders (and \\host\share for shared drives) that copies and cloud drives may
	// use, with everything inside them. Empty: any.
	AllowedPaths []string `json:"allowed_paths,omitempty" mapstructure:"allowed_paths"`
	// AllowedBuckets is allowed_buckets: the bucket names that may be used, exactly. Empty: any.
	AllowedBuckets []string `json:"allowed_buckets,omitempty" mapstructure:"allowed_buckets"`
	// GoogleCredentials is google_credentials: the path of a Google key file for storage locations with device access
	// ("" = GOOGLE_APPLICATION_CREDENTIALS, gcloud's credentials, or the metadata server of a Google VM). Only the path
	// is reported, never the file.
	GoogleCredentials string `json:"google_credentials,omitempty" mapstructure:"google_credentials"`
	// ProcyPath is procy_path: the procy program that runs cloud drives, when it isn't next to rport.
	ProcyPath string `json:"procy_path,omitempty" mapstructure:"procy_path"`
	// MaxParallel is max_parallel: files that one copy transfers at once (0: DefaultStorageParallel).
	MaxParallel int `json:"max_parallel,omitempty" mapstructure:"max_parallel"`
	// Error is why the client can't use its [storage]: storage is off, and the client reports this. Never read from a
	// file.
	Error string `json:"error,omitempty" mapstructure:"-"`
}

// EnableByRemoteCommands sets Enabled when the file doesn't: storage is on only if remote commands are, so a device
// locked down by turning commands off doesn't get a new way to move files.
func (c *StorageConfig) EnableByRemoteCommands(remoteCommands bool) {
	c.Enabled = remoteCommands
}

// DefaultStorageParallel is StorageConfig.MaxParallel when the file doesn't set it.
const DefaultStorageParallel = 8

// MaxStorageParallel is the most that max_parallel may be.
const MaxStorageParallel = 64

// Parallel is MaxParallel, DefaultStorageParallel when unset.
func (c StorageConfig) Parallel() int {
	if c.MaxParallel <= 0 {
		return DefaultStorageParallel
	}
	return c.MaxParallel
}

// bucketName is a GCS bucket name: 3 to 63 characters (222 with dots), lower case letters, digits, '-', '_' and '.',
// starting and ending with a letter or digit.
var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,220}[a-z0-9]$`)

// ValidBucketName reports whether name can be a GCS bucket's name.
func ValidBucketName(name string) bool {
	if !bucketName.MatchString(name) || strings.Contains(name, "..") || strings.HasPrefix(name, "goog") {
		return false
	}
	if !strings.Contains(name, ".") && len(name) > 63 {
		return false
	}
	for part := range strings.SplitSeq(name, ".") {
		if part == "" || len(part) > 63 {
			return false
		}
	}
	return true
}

// IsUNC reports whether p is a shared drive's path, \\host\share[\folder] (or with forward slashes).
func IsUNC(p string) bool {
	return strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//")
}

// Validate checks the settings, also when storage is off, and names the first wrong one (storage.allowed_paths[1]:
// …). Paths must be absolute on this computer; a shared drive in allowed_paths is \\host\share with an optional
// folder.
func (c StorageConfig) Validate() error {
	for i, p := range c.AllowedPaths {
		at := func(err error) error { return fmt.Errorf("storage.allowed_paths[%d]: %w", i, err) }
		switch {
		case strings.TrimSpace(p) == "":
			return at(errors.New("empty"))
		case IsUNC(p):
			parts := strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' })
			if len(parts) < 2 {
				return at(fmt.Errorf(`%q: a shared drive is \\host\share`, p))
			}
			for _, part := range parts {
				if part == "." || part == ".." {
					return at(fmt.Errorf("%q: no . or .. in the path", p))
				}
			}
		case !filepath.IsAbs(p) && !isDriveRoot(p):
			return at(fmt.Errorf("%q: the path must be absolute", p))
		}
	}
	for i, b := range c.AllowedBuckets {
		if !ValidBucketName(b) {
			return fmt.Errorf("storage.allowed_buckets[%d]: %q isn't a bucket name", i, b)
		}
	}
	if c.GoogleCredentials != "" && !filepath.IsAbs(c.GoogleCredentials) {
		return fmt.Errorf("storage.google_credentials: %q: the path must be absolute", c.GoogleCredentials)
	}
	if c.ProcyPath != "" && !filepath.IsAbs(c.ProcyPath) {
		return fmt.Errorf("storage.procy_path: %q: the path must be absolute", c.ProcyPath)
	}
	if c.MaxParallel < 0 || c.MaxParallel > MaxStorageParallel {
		return fmt.Errorf("storage.max_parallel: from 1 to %d", MaxStorageParallel)
	}
	return nil
}

// isDriveRoot reports whether p is a Windows drive letter, "Z:", which allowed_paths may name for a cloud drive's
// letter.
func isDriveRoot(p string) bool {
	return len(p) == 2 && p[1] == ':' && (p[0]|0x20) >= 'a' && (p[0]|0x20) <= 'z'
}
