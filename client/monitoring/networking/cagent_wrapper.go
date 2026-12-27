package networking

import (
	"regexp"
	"slices"

	"github.com/cloudradar-monitoring/cagent/pkg/monitoring/networking"
)

type CAgentNetWatcher struct {
	*networking.NetWatcher
}

const inBytesName = "in_B_per_s"
const outBytesName = "out_B_per_s"

// excludedCards are virtual cards that aren't measured unless they were chosen.
var excludedCards = []string{"^vnet(.*)$", "^virbr(.*)$", "^vmnet(.*)$", "^vEthernet(.*)$", "^docker(.*)$"}

// NewCAgentNetWatcher returns a watcher that measures the chosen cards, virtual ones too.
func NewCAgentNetWatcher(chosen ...string) *CAgentNetWatcher {
	exclude := slices.DeleteFunc(slices.Clone(excludedCards), func(pattern string) bool {
		return slices.ContainsFunc(chosen, regexp.MustCompile(pattern).MatchString)
	})
	nwConfig := networking.NetWatcherConfig{
		NetInterfaceExclude:             nil,
		NetInterfaceExcludeRegex:        exclude,
		NetInterfaceExcludeDisconnected: true,
		NetInterfaceExcludeLoopback:     true,
		NetMetrics:                      []string{inBytesName, outBytesName},
		NetInterfaceMaxSpeed:            1000 * 1000 * 1,
	}
	netWatcher := networking.NewWatcher(nwConfig)

	return &CAgentNetWatcher{netWatcher}
}
