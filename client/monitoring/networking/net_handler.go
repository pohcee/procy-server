package networking

import (
	"sync"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/models"
)

// NetHandler measures the chosen cards. It keeps the counters of its last measurement, which the next is worked out
// from, so it is used for as long as the cards stay the same.
type NetHandler struct {
	mu         sync.Mutex
	config     *clientconfig.MonitoringConfig
	netWatcher *CAgentNetWatcher
}

func NewNetHandler(config *clientconfig.MonitoringConfig) *NetHandler {
	nh := &NetHandler{config: config}
	if config.LanCard != nil || config.WanCard != nil {
		var chosen []string
		for _, c := range []*models.NetworkCard{config.LanCard, config.WanCard} {
			if c != nil {
				chosen = append(chosen, c.Name)
			}
		}
		nh.netWatcher = NewCAgentNetWatcher(chosen...)
	}
	return nh
}

// Measures reports whether nh measures the cards that config chooses.
func (nh *NetHandler) Measures(config *clientconfig.MonitoringConfig) bool {
	same := func(a, b *models.NetworkCard) bool {
		return a == nil && b == nil || a != nil && b != nil && a.Name == b.Name
	}
	return same(nh.config.LanCard, config.LanCard) && same(nh.config.WanCard, config.WanCard)
}

func (nh *NetHandler) GetNets() (*models.NetBytes, *models.NetBytes, error) {
	nh.mu.Lock()
	defer nh.mu.Unlock()
	if nh.netWatcher == nil {
		return nil, nil, nil //no net data required
	}

	var mm map[string]interface{}
	mm, err := nh.netWatcher.Results()
	if err != nil {
		return nil, nil, err
	}

	var netLan *models.NetBytes
	if nh.config.LanCard != nil {
		netLan = getNetBytesFromMap(mm, nh.config.LanCard.Name)
	}

	var netWan *models.NetBytes
	if nh.config.WanCard != nil {
		netWan = getNetBytesFromMap(mm, nh.config.WanCard.Name)
	}

	return netLan, netWan, err
}

func getNetBytesFromMap(mm map[string]interface{}, interfaceName string) *models.NetBytes {
	netBytes := &models.NetBytes{}

	bytesIn := mm[inBytesName+"."+interfaceName]
	if bIn, ok := bytesIn.(int); ok {
		netBytes.In = bIn
	}

	bytesOut := mm[outBytesName+"."+interfaceName]
	if bOut, ok := bytesOut.(int); ok {
		netBytes.Out = bOut
	}

	return netBytes
}
