package clientconfig

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testDirectKey = "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"

func TestDirectConfigValidate(t *testing.T) {
	good := DirectConfig{Enabled: true, Target: "127.0.0.1:8090", Keys: []string{"a:" + testDirectKey, "b:" + testDirectKey},
		STUN: []string{"stun.example.com:3478"}, UDPPort: 4000, OutsidePort: 7651, OutsideAddresses: []string{"203.0.113.10"}}
	require.NoError(t, good.Validate())
	require.NoError(t, DirectConfig{Target: "nonsense"}.Validate(), "off")
	for want, change := range map[string]func(*DirectConfig){
		"direct.target":               func(c *DirectConfig) { c.Target = "192.0.2.1:80" },
		"direct.listen":               func(c *DirectConfig) { c.Listen = "0.0.0.0:7650" },
		"direct.keys: at least":       func(c *DirectConfig) { c.Keys = nil },
		"direct.keys[1]":              func(c *DirectConfig) { c.Keys[1] = c.Keys[0] },
		"direct.keys: key":            func(c *DirectConfig) { c.Keys = []string{"a:short"} },
		"direct.stun[0]":              func(c *DirectConfig) { c.STUN = []string{"stun.example.com"} },
		"direct.udp_port and":         func(c *DirectConfig) { c.UDPPort = 70000 },
		"need direct.udp_port":        func(c *DirectConfig) { c.UDPPort = 0 },
		"direct.outside_addresses[0]": func(c *DirectConfig) { c.OutsideAddresses = []string{"example.com"} },
		"direct.dir":                  func(c *DirectConfig) { c.Dir = "here" },
		"direct.max_browsers":         func(c *DirectConfig) { c.MaxBrowsers = -1 },
	} {
		c := good
		c.Keys = append([]string{}, good.Keys...)
		change(&c)
		assert.ErrorContains(t, c.Validate(), want)
	}
}

// The addresses in it stay on the device.
func TestDirectConfigIsNotSent(t *testing.T) {
	b, err := json.Marshal(Config{Direct: DirectConfig{Enabled: true, OutsideAddresses: []string{"203.0.113.10"}}})
	require.NoError(t, err)
	assert.NotContains(t, string(b), "203.0.113.10")
}
