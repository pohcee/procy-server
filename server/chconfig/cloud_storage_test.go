package chconfig

import (
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
)

func loadCloudStorage(t *testing.T, toml string) CloudStorageConfig {
	t.Helper()
	v := viper.New()
	v.SetConfigType("toml")
	SetDefaults(v)
	c := &Config{}
	require.NoError(t, chshare.DecodeViperConfig(v, c, strings.NewReader(toml)))
	return c.CloudStorage
}

func TestCloudStorageDefaults(t *testing.T) {
	defaults := CloudStorageConfig{Enabled: true, TokenLifetime: time.Hour, PushInterval: 30 * time.Minute, StatusRetention: 30 * 24 * time.Hour,
		ProcyPrefix: "orgs/", ProcyDefaultLimit: "10GB"}
	for _, toml := range []string{"", "[cloud_storage]\n", "[cloud_storage]\n#enabled = false\n"} {
		c := loadCloudStorage(t, toml)
		assert.Equal(t, defaults, c, "on by default: %q", toml)
		require.NoError(t, validate(&Config{Server: defaultValidMinServerConfig, CloudStorage: c}))
	}
	assert.False(t, loadCloudStorage(t, "[cloud_storage]\nenabled = false\n").Enabled)

	c := loadCloudStorage(t, "[cloud_storage]\ntoken_lifetime = '45m'\npush_interval = '15m'\n")
	assert.Equal(t, 45*time.Minute, c.TokenLifetime)
	assert.Equal(t, 15*time.Minute, c.PushInterval)
	require.NoError(t, c.validate())

	// a Config made in code gets the defaults when it turns it on
	inCode := CloudStorageConfig{Enabled: true}
	require.NoError(t, inCode.validate())
	inCode.ProcyPrefix, inCode.ProcyDefaultLimit = defaults.ProcyPrefix, defaults.ProcyDefaultLimit
	assert.Equal(t, defaults, inCode)
}

func TestCloudStorageLimits(t *testing.T) {
	for name, c := range map[string]CloudStorageConfig{
		"short token":       {Enabled: true, TokenLifetime: time.Minute},
		"long token":        {Enabled: true, TokenLifetime: 2 * time.Hour},
		"push too often":    {Enabled: true, PushInterval: time.Second},
		"push after expiry": {Enabled: true, TokenLifetime: 30 * time.Minute, PushInterval: 30 * time.Minute},
		"short retention":   {Enabled: true, StatusRetention: time.Minute},
	} {
		assert.Error(t, c.validate(), name)
	}
	off := CloudStorageConfig{TokenLifetime: time.Minute}
	assert.NoError(t, off.validate(), "not checked while off")
}

func TestProcyStorageConfig(t *testing.T) {
	c := loadCloudStorage(t, "[cloud_storage]\nprocy_bucket = 'example-procy'\nprocy_usage_logs_bucket = 'example-procy-logs'\n")
	require.NoError(t, c.validate())
	assert.Equal(t, "orgs/", c.ProcyPrefix)
	assert.Equal(t, int64(10e9), c.ProcyDefaultLimitBytes)

	c = loadCloudStorage(t, "[cloud_storage]\nprocy_bucket = 'example-procy'\nprocy_prefix = '/tenants'\nprocy_default_limit = '1.5 TB'\n")
	require.NoError(t, c.validate())
	assert.Equal(t, "tenants/", c.ProcyPrefix)
	assert.Equal(t, int64(1.5e12), c.ProcyDefaultLimitBytes)

	for name, toml := range map[string]string{
		"bad bucket":        "procy_bucket = 'Example'",
		"bad logs":          "procy_bucket = 'example-procy'\nprocy_usage_logs_bucket = 'x'",
		"same buckets":      "procy_bucket = 'example-procy'\nprocy_usage_logs_bucket = 'example-procy'",
		"bad prefix":        "procy_bucket = 'example-procy'\nprocy_prefix = 'a/../b'",
		"empty prefix":      "procy_bucket = 'example-procy'\nprocy_prefix = '/'",
		"bad token account": "procy_bucket = 'example-procy'\nprocy_token_account = 'tokens'",
		"bad limit":         "procy_bucket = 'example-procy'\nprocy_default_limit = 'lots'",
		"zero limit":        "procy_bucket = 'example-procy'\nprocy_default_limit = '0GB'",
	} {
		bad := loadCloudStorage(t, "[cloud_storage]\n"+toml+"\n")
		assert.Error(t, bad.validate(), name)
	}
	// without a bucket nothing else is checked
	c = loadCloudStorage(t, "[cloud_storage]\nprocy_default_limit = 'lots'\n")
	assert.NoError(t, c.validate())
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"10GB": 10e9, "10 gib": 10 << 30, "50MB": 50e6, "500MiB": 500 << 20,
		"1048576": 1 << 20, "1TiB": 1 << 40, "2 tb": 2e12, "1.5KiB": 1536, "0": 0} {
		got, err := ParseSize(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{"", "GB", "-1GB", "10XB", "1e3GB", "99999999PB", "10G"} {
		_, err := ParseSize(in)
		assert.Error(t, err, in)
	}
}

func TestCustomerAccountConfig(t *testing.T) {
	c := loadCloudStorage(t, "[cloud_storage]\ncustomer_account = ' procy-customers@example-project.iam.gserviceaccount.com '\n")
	require.NoError(t, c.validate())
	assert.Equal(t, "procy-customers@example-project.iam.gserviceaccount.com", c.CustomerAccount)
	for _, a := range []string{"customers", "a@b.com", "@x.iam.gserviceaccount.com", "a b@x.iam.gserviceaccount.com"} {
		bad := loadCloudStorage(t, "[cloud_storage]\ncustomer_account = '"+a+"'\n")
		assert.Error(t, bad.validate(), a)
	}
}
