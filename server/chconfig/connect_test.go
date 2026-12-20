package chconfig

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConnect(t *testing.T) {
	c := &Config{Server: defaultValidMinServerConfig}
	require.NoError(t, validate(c))
	assert.Equal(t, ConnectConfig{MaxPerUser: 100, MaxPerOrganization: 1000}, c.Connect)

	c.Connect = ConnectConfig{Disabled: true, MaxPerUser: 3, MaxPerOrganization: 5}
	require.NoError(t, validate(c))
	assert.Equal(t, ConnectConfig{Disabled: true, MaxPerUser: 3, MaxPerOrganization: 5}, c.Connect)

	for _, d := range []ConnectConfig{{MaxPerUser: -1}, {MaxPerOrganization: -1}} {
		c.Connect = d
		assert.ErrorContains(t, validate(c), "[connect]")
	}
}
