package chconfig

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/remotedesktop"
)

func TestRemoteDesktop(t *testing.T) {
	c := &Config{Server: defaultValidMinServerConfig}
	require.NoError(t, validate(c))
	assert.Zero(t, c.RemoteDesktop)

	c.RemoteDesktop = RemoteDesktopConfig{GuacdAddress: "127.0.0.1:4822"}
	require.NoError(t, validate(c))
	assert.Equal(t, RemoteDesktopConfig{GuacdAddress: "127.0.0.1:4822", BridgeAddress: "127.0.0.1", MaxSessions: 10}, c.RemoteDesktop)

	c.RemoteDesktop = RemoteDesktopConfig{GuacdAddress: "guacd:4822", BridgeAddress: "172.30.0.2", BridgePorts: "47000-47099", MaxSessions: 3, MaxSessionsPerOrganization: 2}
	require.NoError(t, validate(c))
	assert.Equal(t, remotedesktop.PortRange{First: 47000, Last: 47099}, c.RemoteDesktop.ParsedBridgePorts)

	const guacd = "127.0.0.1:4822"
	for name, r := range map[string]RemoteDesktopConfig{
		"no guacd":       {MaxSessions: 3},
		"no port":        {GuacdAddress: "127.0.0.1"},
		"port name":      {GuacdAddress: "127.0.0.1:guacd"},
		"no host":        {GuacdAddress: ":4822"},
		"every address":  {GuacdAddress: guacd, BridgeAddress: "0.0.0.0"},
		"every address6": {GuacdAddress: guacd, BridgeAddress: "::"},
		"a name":         {GuacdAddress: guacd, BridgeAddress: "localhost"},
		"one port":       {GuacdAddress: guacd, BridgePorts: "47000"},
		"backwards":      {GuacdAddress: guacd, BridgePorts: "47099-47000"},
		"few ports":      {GuacdAddress: guacd, BridgePorts: "47000-47003"},
		"high ports":     {GuacdAddress: guacd, BridgePorts: "65000-66000"},
		"negative":       {GuacdAddress: guacd, MaxSessions: -1},
		"negative too":   {GuacdAddress: guacd, MaxSessionsPerOrganization: -1},
	} {
		c := &Config{Server: defaultValidMinServerConfig, RemoteDesktop: r}
		assert.ErrorContains(t, validate(c), "[remote_desktop]", name)
	}
}
