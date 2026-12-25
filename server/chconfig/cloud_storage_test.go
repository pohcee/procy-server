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
	defaults := CloudStorageConfig{Enabled: true, TokenLifetime: time.Hour, PushInterval: 30 * time.Minute, StatusRetention: 30 * 24 * time.Hour}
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
