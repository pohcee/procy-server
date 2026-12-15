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

	c.RemoteDesktop = RemoteDesktopConfig{GuacdAddress: "127.0.0.1:4831-4833", GuacdRestartSocket: "/run/restart.sock", BridgePorts: "31001-31003"}
	require.NoError(t, validate(c))
	assert.Equal(t, 3, c.RemoteDesktop.MaxSessions)
	assert.Equal(t, []remotedesktop.Instance{{Address: "127.0.0.1:4831", BridgePort: 31001},
		{Address: "127.0.0.1:4832", BridgePort: 31002}, {Address: "127.0.0.1:4833", BridgePort: 31003}}, c.RemoteDesktop.ParsedInstances)
	c.RemoteDesktop = RemoteDesktopConfig{GuacdAddress: "127.0.0.1:4831", GuacdRestartSocket: "/run/restart.sock"}
	require.NoError(t, validate(c))
	assert.Equal(t, []remotedesktop.Instance{{Address: "127.0.0.1:4831"}}, c.RemoteDesktop.ParsedInstances)

	const guacd, several, socket = "127.0.0.1:4822", "127.0.0.1:4831-4833", "/run/restart.sock"
	for name, r := range map[string]RemoteDesktopConfig{
		"no guacd":       {MaxSessions: 3},
		"no guacd, too":  {GuacdRestartSocket: socket},
		"no restart":     {GuacdAddress: several},
		"relative":       {GuacdAddress: several, GuacdRestartSocket: "restart.sock"},
		"more bridges":   {GuacdAddress: several, GuacdRestartSocket: socket, BridgePorts: "31000-31099"},
		"few guacd":      {GuacdAddress: several, GuacdRestartSocket: socket, MaxSessions: 4},
		"bad range":      {GuacdAddress: "127.0.0.1:4833-4831", GuacdRestartSocket: socket},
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
