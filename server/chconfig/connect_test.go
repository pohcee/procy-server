package chconfig

import (
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
)

func TestConnect(t *testing.T) {
	c := &Config{Server: defaultValidMinServerConfig}
	require.NoError(t, validate(c))
	assert.Equal(t, ConnectConfig{MaxPerUser: 100, MaxPerOrganization: 1000, ResumeAttemptsPerMinute: 30}, c.Connect)

	c.Connect = ConnectConfig{Disabled: true, MaxPerUser: 3, MaxPerOrganization: 5, ResumeAttemptsPerMinute: 7}
	require.NoError(t, validate(c))
	assert.Equal(t, ConnectConfig{Disabled: true, MaxPerUser: 3, MaxPerOrganization: 5, ResumeAttemptsPerMinute: 7}, c.Connect)

	for _, d := range []ConnectConfig{{MaxPerUser: -1}, {MaxPerOrganization: -1}, {ResumeAttemptsPerMinute: -1}} {
		c.Connect = d
		assert.ErrorContains(t, validate(c), "[connect]")
	}
}

// Resuming is on unless the file turns it off.
func TestConnectResumeDefault(t *testing.T) {
	load := func(toml string) ConnectConfig {
		v := viper.New()
		v.SetConfigType("toml")
		SetDefaults(v)
		c := &Config{}
		require.NoError(t, chshare.DecodeViperConfig(v, c, strings.NewReader(toml)))
		return c.Connect
	}
	for _, toml := range []string{"", "[connect]\n", "[connect]\n#resume = false\n"} {
		assert.True(t, load(toml).Resume, "%q", toml)
	}
	assert.False(t, load("[connect]\nresume = false\n").Resume)
	assert.Equal(t, 5, load("[connect]\nresume_attempts_per_minute = 5\n").ResumeAttemptsPerMinute)
}
