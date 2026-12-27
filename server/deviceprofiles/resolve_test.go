package deviceprofiles

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/share/devicesettings"
)

func ptr[T any](v T) *T { return &v }

func profile(id string, m devicesettings.Monitoring) Profile {
	return Profile{ID: id, Name: "name of " + id, Settings: Settings{Monitoring: &m}}
}

func TestResolve(t *testing.T) {
	auto := devicesettings.Network{Mode: devicesettings.NetworkAuto}
	cards := devicesettings.Network{Mode: devicesettings.NetworkCards, LAN: &devicesettings.Card{Name: "eth0"}}
	set, effective := Resolve(Settings{Monitoring: &devicesettings.Monitoring{Network: &cards}}, []Profile{
		profile("1", devicesettings.Monitoring{IntervalS: ptr(300), Network: &auto}),
		{ID: "empty"},
		profile("2", devicesettings.Monitoring{IntervalS: ptr(60), FSPathExclude: &[]string{}, Enabled: ptr(false)}),
	})
	assert.Equal(t, Settings{Monitoring: &devicesettings.Monitoring{Enabled: ptr(false), IntervalS: ptr(300),
		FSPathExclude: &[]string{}, Network: &cards}}, set)
	assert.Equal(t, []Effective{
		{Setting: devicesettings.MonitoringNetwork, Value: cards, Source: SourceDevice},
		{Setting: devicesettings.MonitoringInterval, Value: 300, Source: SourceProfile, ProfileID: "1", ProfileName: "name of 1"},
		{Setting: devicesettings.MonitoringEnabled, Value: false, Source: SourceProfile, ProfileID: "2", ProfileName: "name of 2"},
		{Setting: devicesettings.MonitoringFSPathExclude, Value: []string{}, Source: SourceProfile, ProfileID: "2", ProfileName: "name of 2"},
	}, effective)

	set, effective = Resolve(Settings{}, []Profile{{ID: "empty"}})
	assert.Equal(t, Settings{}, set)
	assert.Empty(t, effective)
}

func TestFor(t *testing.T) {
	groups := map[string]*cgroups.ClientGroup{
		"linux": {ID: "linux", Params: &cgroups.ClientParams{OSKernel: &cgroups.ParamValues{"linux"}}},
		"empty": {ID: "empty", Params: &cgroups.ClientParams{}},
	}
	profiles := []Profile{{ID: "by group", ClientGroupIDs: []string{"gone", "linux"}}, {ID: "nobody", ClientGroupIDs: []string{"empty"}},
		{ID: "by device", ClientIDs: []string{"c1"}}, {ID: "none"}}
	ids := func(s cgroups.Subject) []string {
		out := []string{}
		for _, p := range For(&s, profiles, groups) {
			out = append(out, p.ID)
		}
		return out
	}
	assert.Equal(t, []string{"by group", "by device"}, ids(cgroups.Subject{ClientID: "c1", OSKernel: "linux"}))
	assert.Equal(t, []string{"by group"}, ids(cgroups.Subject{ClientID: "c2", OSKernel: "linux"}))
	assert.Empty(t, ids(cgroups.Subject{ClientID: "c2", OSKernel: "windows"}))
}

func TestKeyOf(t *testing.T) {
	at := time.Date(2026, 12, 27, 10, 0, 0, 5, time.UTC)
	s := Settings{Monitoring: &devicesettings.Monitoring{IntervalS: ptr(60)}}
	assert.Equal(t, keyOf(at, s), keyOf(at.In(time.FixedZone("x", 3600)), s.Clone()))
	assert.NotEqual(t, keyOf(at, s), keyOf(at.Add(time.Nanosecond), s), "another connection")
	assert.NotEqual(t, keyOf(at, s), keyOf(at, Settings{}))
}
