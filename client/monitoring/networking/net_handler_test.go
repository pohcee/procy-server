package networking

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/models"
)

func TestNewNetHandler(t *testing.T) {
	netHandler := NewNetHandler(&clientconfig.MonitoringConfig{
		Enabled:                       true,
		Interval:                      0,
		FSTypeInclude:                 nil,
		FSPathExclude:                 nil,
		FSPathExcludeRecurse:          false,
		FSIdentifyMountpointsByDevice: false,
		NetLan:                        []string{"wlp2s0", "10"},
		NetWan:                        nil,
		LanCard: &models.NetworkCard{
			Name:     "wlp2s0",
			MaxSpeed: 10,
		},
		WanCard: nil,
	})

	assert.NotNil(t, netHandler.netWatcher)
}

func TestNewNetHandlerNoNetworkMonitoring(t *testing.T) {
	netHandler := NewNetHandler(&clientconfig.MonitoringConfig{
		Enabled:                       true,
		Interval:                      0,
		FSTypeInclude:                 nil,
		FSPathExclude:                 nil,
		FSPathExcludeRecurse:          false,
		FSIdentifyMountpointsByDevice: false,
		NetLan:                        []string{},
		NetWan:                        nil,
		LanCard:                       nil,
		WanCard:                       nil,
	})

	assert.Nil(t, netHandler.netWatcher)
}

func TestMeasuresTheSameCards(t *testing.T) {
	lan := func(name string, speed int) *clientconfig.MonitoringConfig {
		return &clientconfig.MonitoringConfig{LanCard: &models.NetworkCard{Name: name, MaxSpeed: speed}}
	}
	nh := NewNetHandler(lan("eno1", 1000))
	assert.True(t, nh.Measures(lan("eno1", 100)), "the speed doesn't change what is measured")
	assert.False(t, nh.Measures(lan("eno2", 1000)))
	assert.False(t, nh.Measures(&clientconfig.MonitoringConfig{}))
	assert.False(t, nh.Measures(&clientconfig.MonitoringConfig{WanCard: &models.NetworkCard{Name: "eno1"}}))
}
