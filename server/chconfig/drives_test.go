package chconfig

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDrives(t *testing.T) {
	c := &Config{Server: defaultValidMinServerConfig}
	require.NoError(t, validate(c))
	assert.Equal(t, DrivesConfig{MaxDrives: 50, MaxPerUser: 10}, c.Drives)

	c.Drives = DrivesConfig{Disabled: true, MaxDrives: 3, MaxPerUser: 2}
	require.NoError(t, validate(c))
	assert.Equal(t, DrivesConfig{Disabled: true, MaxDrives: 3, MaxPerUser: 2}, c.Drives)

	for _, d := range []DrivesConfig{{MaxDrives: -1}, {MaxPerUser: -1}, {MaxPerOrganization: -1}} {
		c.Drives = d
		assert.ErrorContains(t, validate(c), "[drives]")
	}
}
