package chconfig

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"

	"github.com/pohcee/procy-server/share/storage/gcs"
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
	// DefaultProcyPrefix is where Procy storage keeps organizations: <prefix><organization id>/.
	DefaultProcyPrefix = "orgs/"
	// DefaultProcyLimit is the size limit of an organization's Procy storage unless an operator sets another.
	DefaultProcyLimit = "10GB"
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

	// Procy storage (server/procystorage): a bucket this server's operator runs, one folder per organization, offered
	// as the place of an organization's shared storage. Off without ProcyBucket.
	ProcyBucket string `mapstructure:"procy_bucket"`
	// ProcyPrefix is the folder of the organizations in ProcyBucket: each gets <prefix><organization id>/.
	ProcyPrefix string `mapstructure:"procy_prefix"`
	// ProcyDefaultLimit is an organization's size limit unless an operator sets another ("10GB" is 10^9 bytes ten
	// times; "10GiB" binary).
	ProcyDefaultLimit string `mapstructure:"procy_default_limit"`
	// ProcyDefaultLimitBytes is ProcyDefaultLimit in bytes, set by validate.
	ProcyDefaultLimitBytes int64 `mapstructure:"-"`
	// ProcyUsageLogsBucket is the bucket Google writes ProcyBucket's usage logs to (downloads and requests per
	// organization); "": none, only the stored bytes are counted.
	ProcyUsageLogsBucket string `mapstructure:"procy_usage_logs_bucket"`
	// ProcyCredentials is a Google credentials file of an account that can manage ProcyBucket; "": the application
	// default credentials (on Google Cloud, the machine's service account).
	ProcyCredentials string `mapstructure:"procy_credentials"`
	// ProcyTokenAccount is the service account (email) people's tokens of shared storage in Procy storage are made
	// of, so that they last 15 minutes (iamcredentials generateAccessToken): the account of ProcyCredentials needs
	// roles/iam.serviceAccountTokenCreator on it, and it needs roles/storage.objectAdmin on ProcyBucket. "": made of
	// ProcyCredentials' own token, and work up to an hour.
	ProcyTokenAccount string `mapstructure:"procy_token_account"`
	// CustomerAccount is the service account (email) of storage locations without a key (access "procy"): an
	// organization grants it access to its own bucket and marks the bucket with the label
	// procy-organization=<organization id>. Its tokens are made with ProcyCredentials (iamcredentials
	// generateAccessToken: roles/iam.serviceAccountTokenCreator on it). "": such locations are off.
	CustomerAccount string `mapstructure:"customer_account"`
}

func setCloudStorageDefaults(v *viper.Viper) {
	v.SetDefault("cloud_storage.enabled", true)
	v.SetDefault("cloud_storage.token_lifetime", DefaultCloudStorageTokenLifetime)
	v.SetDefault("cloud_storage.push_interval", DefaultCloudStoragePushInterval)
	v.SetDefault("cloud_storage.status_retention", DefaultCloudStorageStatusRetention)
	v.SetDefault("cloud_storage.procy_prefix", DefaultProcyPrefix)
	v.SetDefault("cloud_storage.procy_default_limit", DefaultProcyLimit)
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
	c.CustomerAccount = strings.TrimSpace(c.CustomerAccount)
	if a := c.CustomerAccount; a != "" && !serviceAccountEmail(a) {
		return fmt.Errorf("[cloud_storage] customer_account %q: a service account's email, such as "+
			"'procy-customers@example-project.iam.gserviceaccount.com'", a)
	}
	return c.validateProcy()
}

// Validate is validate, for packages that check a [cloud_storage] on its own.
func (c *CloudStorageConfig) Validate() error { return c.validate() }

// validateProcy checks the Procy storage keys (only with procy_bucket set) and fills in their defaults.
func (c *CloudStorageConfig) validateProcy() error {
	c.ProcyBucket = strings.TrimSpace(c.ProcyBucket)
	if c.ProcyBucket == "" {
		return nil
	}
	if err := gcs.ValidBucket(c.ProcyBucket); err != nil {
		return fmt.Errorf("[cloud_storage] procy_bucket: %w", err)
	}
	if c.ProcyUsageLogsBucket != "" {
		if err := gcs.ValidBucket(c.ProcyUsageLogsBucket); err != nil {
			return fmt.Errorf("[cloud_storage] procy_usage_logs_bucket: %w", err)
		}
		if c.ProcyUsageLogsBucket == c.ProcyBucket {
			return fmt.Errorf("[cloud_storage] procy_usage_logs_bucket must be another bucket than procy_bucket")
		}
	}
	c.ProcyTokenAccount = strings.TrimSpace(c.ProcyTokenAccount)
	if a := c.ProcyTokenAccount; a != "" && !serviceAccountEmail(a) {
		return fmt.Errorf("[cloud_storage] procy_token_account %q: a service account's email, such as "+
			"'procy-tokens@example-project.iam.gserviceaccount.com'", a)
	}
	if c.ProcyPrefix == "" {
		c.ProcyPrefix = DefaultProcyPrefix
	}
	p := strings.Trim(c.ProcyPrefix, "/")
	if p == "" || strings.Contains(p, "//") || strings.ContainsAny(p, "\\\r\n") || strings.Contains("/"+p+"/", "/../") ||
		strings.Contains("/"+p+"/", "/./") {
		return fmt.Errorf("[cloud_storage] procy_prefix %q: a folder such as %q", c.ProcyPrefix, DefaultProcyPrefix)
	}
	c.ProcyPrefix = p + "/"
	if c.ProcyDefaultLimit == "" {
		c.ProcyDefaultLimit = DefaultProcyLimit
	}
	n, err := ParseSize(c.ProcyDefaultLimit)
	if err != nil || n <= 0 {
		return fmt.Errorf("[cloud_storage] procy_default_limit %q: a size such as %q", c.ProcyDefaultLimit, DefaultProcyLimit)
	}
	c.ProcyDefaultLimitBytes = n
	return nil
}

// serviceAccountEmail reports whether a looks like a service account's email.
func serviceAccountEmail(a string) bool {
	return strings.Count(a, "@") == 1 && !strings.HasPrefix(a, "@") && strings.HasSuffix(a, ".gserviceaccount.com") &&
		!strings.ContainsAny(a, "/ ")
}

// sizeUnits are the units ParseSize knows: decimal (KB = 1000) and binary (KiB = 1024), as the website and procy
// write them.
var sizeUnits = map[string]float64{"": 1, "B": 1, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12, "PB": 1e15,
	"KIB": 1 << 10, "MIB": 1 << 20, "GIB": 1 << 30, "TIB": 1 << 40, "PIB": 1 << 50}

// ParseSize reads a size such as "10GB", "1.5 TB", "500MiB" or "1048576" in bytes. KB, MB, GB, TB and PB are
// decimal (GB = 10^9 bytes); KiB, MiB, GiB, TiB and PiB binary (GiB = 2^30 bytes).
func ParseSize(s string) (int64, error) {
	t := strings.ToUpper(strings.TrimSpace(s))
	i := strings.IndexFunc(t, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	num, unit := t, ""
	if i >= 0 {
		num, unit = strings.TrimSpace(t[:i]), strings.TrimSpace(t[i:])
	}
	mult, ok := sizeUnits[unit]
	if !ok || num == "" {
		return 0, fmt.Errorf("%q is not a size such as 10GB", s)
	}
	f, err := strconv.ParseFloat(num, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("%q is not a size such as 10GB", s)
	}
	v := f * mult
	if v >= math.MaxInt64 {
		return 0, fmt.Errorf("%q is too large", s)
	}
	return int64(v), nil
}
