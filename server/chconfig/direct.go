package chconfig

import (
	"fmt"
	"net"
	"strconv"
)

// DirectConfig is [direct]. Introducing browsers to devices needs no setting here: organizations set their keys.
type DirectConfig struct {
	// STUNListen is stun_listen: a UDP address where this process tells whoever asks the address that they ask from
	// (STUN, share/direct/stunserver); "": none.
	STUNListen string `mapstructure:"stun_listen"`
	// STUNServers is stun_servers, "host:port": what devices, browsers of this server's website and procy ask for their
	// outside address. Without any, direct connections work only between computers that reach each other's own addresses.
	STUNServers []string `mapstructure:"stun_servers"`
}

const maxSTUNServers = 4

func (c DirectConfig) validate() error {
	if len(c.STUNServers) > maxSTUNServers {
		return fmt.Errorf("[direct] stun_servers: at most %d", maxSTUNServers)
	}
	for _, s := range c.STUNServers {
		host, port, err := net.SplitHostPort(s)
		if n, perr := strconv.Atoi(port); err != nil || perr != nil || host == "" || n < 1 || n > 65535 {
			return fmt.Errorf("[direct] stun_servers: %q must be HOST:PORT", s)
		}
	}
	if c.STUNListen == "" {
		return nil
	}
	if _, err := net.ResolveUDPAddr("udp", c.STUNListen); err != nil {
		return fmt.Errorf("[direct] stun_listen: %w", err)
	}
	return nil
}
