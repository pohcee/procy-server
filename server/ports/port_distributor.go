package ports

import (
	"fmt"
	"sync"

	mapset "github.com/deckarep/golang-set"
	"github.com/shirou/gopsutil/v3/net"

	"github.com/pohcee/procy-server/share/models"
)

type PortDistributor struct {
	allowedPorts mapset.Set

	portsPools map[string]mapset.Set
	mu         sync.RWMutex
	// held are ports kept out of the pools whether or not anything listens on them (Hold)
	held mapset.Set
}

func NewPortDistributor(allowedPorts mapset.Set) *PortDistributor {
	return &PortDistributor{
		allowedPorts: allowedPorts,
		portsPools:   make(map[string]mapset.Set),
		held:         mapset.NewSet(),
	}
}

// NewPortDistributorForTests is used only for unit-testing.
func NewPortDistributorForTests(allowedPorts, tcpPortsPool, udpPortsPool mapset.Set) *PortDistributor {
	return &PortDistributor{
		allowedPorts: allowedPorts,
		portsPools: map[string]mapset.Set{
			models.ProtocolTCP: tcpPortsPool,
			models.ProtocolUDP: udpPortsPool,
		},
		held: mapset.NewSet(),
	}
}

func (d *PortDistributor) GetRandomPort(protocol string) (int, error) {
	subProtocols := []string{protocol}
	if protocol == models.ProtocolTCPUDP {
		subProtocols = []string{models.ProtocolTCP, models.ProtocolUDP}
	}
	for _, p := range subProtocols {
		pool := d.getPoolFromMap(p)
		if pool == nil {
			err := d.refresh(p)
			if err != nil {
				return 0, err
			}
		}
	}

	port := d.getPool(protocol).Pop()
	if port == nil {
		return 0, fmt.Errorf("no ports available")
	}

	// Make sure port is removed from all pools for tcp+udp protocol
	for _, p := range subProtocols {
		pool := d.getPoolFromMap(p)
		pool.Remove(port)
	}

	return port.(int), nil
}

// Hold keeps port out of the pools of every protocol until Release, also when nothing listens on it: it is neither
// given out nor free for a tunnel that asks for it.
func (d *PortDistributor) Hold(port int) {
	d.held.Add(port)
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, pool := range d.portsPools {
		pool.Remove(port)
	}
}

// Release ends Hold: the port is back in its pools at their next Refresh when nothing listens on it.
func (d *PortDistributor) Release(port int) {
	d.held.Remove(port)
}

func (d *PortDistributor) IsPortAllowed(port int) bool {
	return d.allowedPorts.Contains(port)
}

func (d *PortDistributor) IsPortBusy(protocol string, port int) bool {
	return !d.getPool(protocol).Contains(port)
}

func (d *PortDistributor) getPool(protocol string) mapset.Set {
	pool := d.getPoolFromMap(protocol)
	if protocol == models.ProtocolTCPUDP {
		pool = d.portsPools[models.ProtocolTCP].Intersect(d.portsPools[models.ProtocolUDP])
	}
	return pool
}

func (d *PortDistributor) Refresh() error {
	err := d.refresh(models.ProtocolTCP)
	if err != nil {
		return err
	}
	err = d.refresh(models.ProtocolUDP)
	if err != nil {
		return err
	}
	return nil
}

func (d *PortDistributor) refresh(protocol string) error {
	busyPorts, err := ListBusyPorts(protocol)
	if err != nil {
		return err
	}

	pool := d.allowedPorts.Difference(busyPorts).Difference(d.held)
	d.setPool(protocol, pool)

	return nil
}

func ListBusyPorts(protocol string) (mapset.Set, error) {
	result := mapset.NewSet()
	connections, err := net.Connections(protocol)
	if err != nil {
		return nil, err
	}

	for _, c := range connections {
		isActive := c.Status == "LISTEN" || c.Status == "NONE" || c.Status == ""
		if isActive && c.Laddr.Port != 0 {
			result.Add(int(c.Laddr.Port))
		}
	}

	return result, nil
}

func (d *PortDistributor) getPoolFromMap(protocol string) (pool mapset.Set) {
	d.mu.RLock()
	pool = d.portsPools[protocol]
	d.mu.RUnlock()
	return pool
}

func (d *PortDistributor) setPool(protocol string, pool mapset.Set) {
	d.mu.Lock()
	d.portsPools[protocol] = pool
	d.mu.Unlock()
}
