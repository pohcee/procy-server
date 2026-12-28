package devicesettings

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ptr[T any](v T) *T { return &v }

func TestValidate(t *testing.T) {
	ok := Monitoring{Enabled: ptr(true), IntervalS: ptr(300), FSTypeInclude: &[]string{"ext4"}, FSPathExclude: &[]string{},
		Network: &Network{Mode: NetworkCards, WAN: &Card{Name: "eth0", MaxMbps: 100}}}
	require.NoError(t, Put{Monitoring: &ok}.Validate())
	require.NoError(t, Put{}.Validate())
	require.NoError(t, Monitoring{Network: &Network{Mode: NetworkAuto}}.Validate())

	for name, c := range map[string]struct {
		m       Monitoring
		setting string
	}{
		"interval short":  {Monitoring{IntervalS: ptr(59)}, MonitoringInterval},
		"interval long":   {Monitoring{IntervalS: ptr(3601)}, MonitoringInterval},
		"no types":        {Monitoring{FSTypeInclude: &[]string{}}, MonitoringFSTypeInclude},
		"empty type":      {Monitoring{FSTypeInclude: &[]string{" "}}, MonitoringFSTypeInclude},
		"many paths":      {Monitoring{FSPathExclude: ptr(strings.Split(strings.Repeat("/x,", 101), ","))}, MonitoringFSPathExclude},
		"control":         {Monitoring{FSPathExclude: &[]string{"/a\nb"}}, MonitoringFSPathExclude},
		"mode":            {Monitoring{Network: &Network{Mode: "x"}}, MonitoringNetwork},
		"auto with card":  {Monitoring{Network: &Network{Mode: NetworkAuto, LAN: &Card{Name: "eth0"}}}, MonitoringNetwork},
		"cards without":   {Monitoring{Network: &Network{Mode: NetworkCards}}, MonitoringNetwork},
		"card no name":    {Monitoring{Network: &Network{Mode: NetworkCards, LAN: &Card{}}}, MonitoringNetwork},
		"card fast below": {Monitoring{Network: &Network{Mode: NetworkCards, LAN: &Card{Name: "e", MaxMbps: -1}}}, MonitoringNetwork},
	} {
		var se *Error
		require.ErrorAs(t, c.m.Validate(), &se, name)
		assert.Equal(t, c.setting, se.Setting, name)
	}
}

func TestPutJSON(t *testing.T) {
	b, err := json.Marshal(Put{})
	require.NoError(t, err)
	assert.Equal(t, "{}", string(b))
	// an empty list is a value, not "not set"
	b, err = json.Marshal(Put{Monitoring: &Monitoring{Enabled: ptr(false), FSPathExclude: &[]string{}}})
	require.NoError(t, err)
	assert.JSONEq(t, `{"monitoring":{"enabled":false,"fs_path_exclude":[]}}`, string(b))
	var p Put
	require.NoError(t, json.Unmarshal(b, &p))
	require.NotNil(t, p.Monitoring.FSPathExclude)
	assert.Nil(t, p.Monitoring.FSTypeInclude)
}

func TestCloneSharesNothing(t *testing.T) {
	p := Put{Monitoring: &Monitoring{Enabled: ptr(true), FSTypeInclude: &[]string{"ext4"}, Network: &Network{Mode: NetworkCards, LAN: &Card{Name: "a"}}}}
	c := p.Clone()
	assert.Equal(t, p, c)
	*c.Monitoring.Enabled = false
	(*c.Monitoring.FSTypeInclude)[0] = "x"
	c.Monitoring.Network.LAN.Name = "b"
	assert.True(t, *p.Monitoring.Enabled)
	assert.Equal(t, "ext4", (*p.Monitoring.FSTypeInclude)[0])
	assert.Equal(t, "a", p.Monitoring.Network.LAN.Name)
}
