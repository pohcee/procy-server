package chconfig

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublicPortsConfig(t *testing.T) {
	c := &Config{Server: defaultValidMinServerConfig}
	require.NoError(t, validate(c))
	assert.Equal(t, PublicPortsConfig{Max: "open", NewOrganizations: "open"}, c.PublicPorts, "as before by default")

	c.PublicPorts = PublicPortsConfig{Max: "list"}
	require.NoError(t, validate(c))
	assert.Equal(t, PublicPortsConfig{Max: "list", NewOrganizations: "list"}, c.PublicPorts, "new organizations start at a lower max")

	c.PublicPorts = PublicPortsConfig{Max: "open", NewOrganizations: "off"}
	require.NoError(t, validate(c))
	assert.Equal(t, PublicPortsConfig{Max: "open", NewOrganizations: "off"}, c.PublicPorts)

	for _, p := range []PublicPortsConfig{{Max: "closed"}, {Max: "OPEN"}, {NewOrganizations: "on"}, {Max: "list", NewOrganizations: "open"},
		{Max: "off", NewOrganizations: "list"}} {
		c.PublicPorts = p
		assert.ErrorContains(t, validate(c), "[public_ports]", p)
	}
}
