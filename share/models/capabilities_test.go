package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// capabilities030 is models.Capabilities as released in 0.30 (and openrport 0.9.x).
type capabilities030 struct {
	ServerVersion      string
	MonitoringVersion  int
	IPAddressesVersion int
}

// A server's capabilities with DoorsVersion decode into a released client's struct without error; a server without
// doors sends the capabilities of before.
func TestCapabilitiesOldClient(t *testing.T) {
	b, err := json.Marshal(Capabilities{ServerVersion: "0.32.0", MonitoringVersion: 1, IPAddressesVersion: 1, DoorsVersion: 1})
	require.NoError(t, err)
	var old capabilities030
	require.NoError(t, json.Unmarshal(b, &old))
	assert.Equal(t, capabilities030{ServerVersion: "0.32.0", MonitoringVersion: 1, IPAddressesVersion: 1}, old)

	b, err = json.Marshal(Capabilities{ServerVersion: "0.32.0", MonitoringVersion: 1, IPAddressesVersion: 1})
	require.NoError(t, err)
	before, err := json.Marshal(capabilities030{ServerVersion: "0.32.0", MonitoringVersion: 1, IPAddressesVersion: 1})
	require.NoError(t, err)
	assert.Equal(t, string(before), string(b))

	var c Capabilities
	require.NoError(t, json.Unmarshal(before, &c))
	assert.Equal(t, 0, c.DoorsVersion)
}

// A server that routes resumes says ResumeVersion; a released client decodes it without error; a server without it
// sends the capabilities of before.
func TestCapabilitiesResume(t *testing.T) {
	b, err := json.Marshal(Capabilities{ServerVersion: "0.38.0", MonitoringVersion: 1, IPAddressesVersion: 1, ResumeVersion: 1})
	require.NoError(t, err)
	assert.Contains(t, string(b), `"ResumeVersion":1`)
	var old capabilities030
	require.NoError(t, json.Unmarshal(b, &old))
	assert.Equal(t, capabilities030{ServerVersion: "0.38.0", MonitoringVersion: 1, IPAddressesVersion: 1}, old)

	b, err = json.Marshal(Capabilities{ServerVersion: "0.38.0", MonitoringVersion: 1, IPAddressesVersion: 1, DoorsVersion: 1})
	require.NoError(t, err)
	assert.NotContains(t, string(b), "ResumeVersion")
}
