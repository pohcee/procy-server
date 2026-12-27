package monitoring

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
)

func ptr[T any](v T) *T { return &v }

var testCards = []devicesettings.NetworkCard{
	{Name: "docker0", Addresses: []string{"172.17.0.1"}, Up: true},
	{Name: "eno1", Addresses: []string{"192.168.1.5"}, Up: true, DefaultRoute: true, SpeedMbps: 2500},
	{Name: "eno2", Up: true},
}

func fileConfig() clientconfig.MonitoringConfig {
	return clientconfig.MonitoringConfig{Enabled: true, Interval: time.Hour, FSTypeInclude: []string{"ext4"},
		FSPathExclude: []string{"/mnt/*"}, LanCard: &models.NetworkCard{Name: "docker0", MaxSpeed: 1000}}
}

func testMonitor(cards []devicesettings.NetworkCard, err error) *Monitor {
	m := NewMonitor(logger.NewLogger("test", logger.LogOutput{}, logger.LogLevelError), fileConfig(), nil)
	m.cards = func() ([]devicesettings.NetworkCard, error) { return cards, err }
	return m
}

func TestApplyNothingRunsTheFile(t *testing.T) {
	r := testMonitor(testCards, nil).Apply(nil)
	assert.True(t, r.OK)
	assert.Empty(t, r.Problems)
	assert.Equal(t, devicesettings.RunningMonitoring{Enabled: true, IntervalS: 3600, FSTypeInclude: []string{"ext4"},
		FSPathExclude: []string{"/mnt/*"}, LAN: &devicesettings.Card{Name: "docker0", MaxMbps: 1000}}, r.Monitoring)
	assert.Equal(t, testCards, r.NetworkCards)
}

func TestApplyOverTheFile(t *testing.T) {
	m := testMonitor(testCards, nil)
	r := m.Apply(&devicesettings.Monitoring{IntervalS: ptr(120), FSPathExclude: &[]string{},
		Network: &devicesettings.Network{Mode: devicesettings.NetworkAuto}})
	assert.True(t, r.OK)
	assert.Equal(t, 120, r.Monitoring.IntervalS)
	assert.Equal(t, []string{"ext4"}, r.Monitoring.FSTypeInclude, "not set: as in the file")
	assert.Empty(t, r.Monitoring.FSPathExclude)
	assert.Equal(t, &devicesettings.Card{Name: "eno1", MaxMbps: 2500}, r.Monitoring.LAN, "a private address: LAN")
	assert.Nil(t, r.Monitoring.WAN)

	// the whole set: what the next one doesn't set is as in the file again
	r = m.Apply(&devicesettings.Monitoring{Enabled: ptr(false)})
	assert.False(t, r.Monitoring.Enabled)
	assert.Equal(t, 3600, r.Monitoring.IntervalS)
	assert.Equal(t, "docker0", r.Monitoring.LAN.Name)

	m.Forget()
	assert.Equal(t, fileConfig(), m.config)
}

func TestApplyNetwork(t *testing.T) {
	public := []devicesettings.NetworkCard{{Name: "ens4", Addresses: []string{"203.0.113.5"}, DefaultRoute: true}}
	r := testMonitor(public, nil).Apply(&devicesettings.Monitoring{Network: &devicesettings.Network{Mode: devicesettings.NetworkAuto}})
	assert.Equal(t, &devicesettings.Card{Name: "ens4", MaxMbps: devicesettings.DefaultMbps}, r.Monitoring.WAN)
	assert.Nil(t, r.Monitoring.LAN)

	r = testMonitor(testCards, nil).Apply(&devicesettings.Monitoring{Network: &devicesettings.Network{Mode: devicesettings.NetworkOff}})
	assert.True(t, r.OK)
	assert.Nil(t, r.Monitoring.LAN)

	r = testMonitor(testCards, nil).Apply(&devicesettings.Monitoring{Network: &devicesettings.Network{Mode: devicesettings.NetworkCards,
		LAN: &devicesettings.Card{Name: "eno1"}, WAN: &devicesettings.Card{Name: "eno2", MaxMbps: 50}}})
	assert.True(t, r.OK)
	assert.Equal(t, &devicesettings.Card{Name: "eno1", MaxMbps: 2500}, r.Monitoring.LAN)
	assert.Equal(t, &devicesettings.Card{Name: "eno2", MaxMbps: 50}, r.Monitoring.WAN)
}

// A setting that can't be used is as in the file; the others apply.
func TestApplyProblems(t *testing.T) {
	r := testMonitor(testCards, nil).Apply(&devicesettings.Monitoring{IntervalS: ptr(5), FSTypeInclude: &[]string{"xfs"},
		Network: &devicesettings.Network{Mode: devicesettings.NetworkCards, LAN: &devicesettings.Card{Name: "nope"}}})
	assert.False(t, r.OK)
	assert.Equal(t, []devicesettings.Problem{{Setting: devicesettings.MonitoringInterval, Message: "must be 60 to 3600 seconds"},
		{Setting: devicesettings.MonitoringNetwork, Message: `the device has no network card "nope"`}}, r.Problems)
	assert.Equal(t, 3600, r.Monitoring.IntervalS)
	assert.Equal(t, []string{"xfs"}, r.Monitoring.FSTypeInclude)
	assert.Equal(t, "docker0", r.Monitoring.LAN.Name)

	r = testMonitor(nil, errors.New("no cards")).Apply(&devicesettings.Monitoring{Network: &devicesettings.Network{Mode: devicesettings.NetworkAuto}})
	assert.False(t, r.OK)
}

// The measurements start again only when a setting changed, and only while started.
func TestApplyRestarts(t *testing.T) {
	m := testMonitor(testCards, nil)
	m.file.Enabled, m.config.Enabled = false, false
	m.Apply(&devicesettings.Monitoring{Enabled: ptr(false)})
	m.Start(context.Background())
	require.Nil(t, m.stopRun, "off in the file")
	m.Stop()
	assert.Nil(t, m.connCtx)
	// while stopped nothing starts
	m.Apply(&devicesettings.Monitoring{Enabled: ptr(true)})
	assert.Nil(t, m.stopRun)
	assert.True(t, m.config.Enabled, "for the next start")
}

// The counters of the network cards are kept for as long as the cards are the same: else the first measurement of each
// run would be 0.
func TestRunsKeepTheNetworkCounters(t *testing.T) {
	m := testMonitor(testCards, nil)
	first := m.newRun(m.config).netHandler
	c := m.config
	c.Interval = time.Minute
	assert.Same(t, first, m.newRun(c).netHandler)
	c.LanCard = &models.NetworkCard{Name: "eno1"}
	assert.NotSame(t, first, m.newRun(c).netHandler)
}
