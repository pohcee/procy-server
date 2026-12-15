package chconfig

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/pohcee/procy-server/server/remotedesktop"
	"github.com/pohcee/procy-server/server/remotesession"
)

// minBridgePorts: a desktop uses a port only until guacd has connected, but browsers may all come back at once.
const minBridgePorts = 10

// RemoteDesktopConfig is the [remote_desktop] section: remote desktops in a browser tab, which need guacd 1.6 or later.
// Off without a guacd address. It has nothing to do with guacd_address in [server], which belongs to RDP tunnels with
// a proxy.
type RemoteDesktopConfig struct {
	// GuacdAddress is host:port.
	GuacdAddress string `mapstructure:"guacd_address"`
	// BridgeAddress is the IP address of this machine where guacd reaches this process (default 127.0.0.1).
	BridgeAddress string `mapstructure:"bridge_address"`
	// BridgePorts are the TCP ports for that, as "first-last" (default: any free port).
	BridgePorts string `mapstructure:"bridge_ports"`
	// MaxSessions is how many desktops this process has open at once (default 10).
	MaxSessions int `mapstructure:"max_sessions"`
	// MaxSessionsPerOrganization is how many of them one organization may have (default: all).
	MaxSessionsPerOrganization int `mapstructure:"max_sessions_per_organization"`

	ParsedBridgePorts remotedesktop.PortRange `mapstructure:"-"`
}

func (c *Config) parseAndValidateRemoteDesktop() error {
	r := &c.RemoteDesktop
	if r.GuacdAddress == "" {
		if r.BridgeAddress != "" || r.BridgePorts != "" || r.MaxSessions != 0 || r.MaxSessionsPerOrganization != 0 {
			return errors.New("[remote_desktop] settings are given but guacd_address is missing")
		}
		return nil
	}
	host, port, err := net.SplitHostPort(r.GuacdAddress)
	if n, e := strconv.Atoi(port); err != nil || host == "" || e != nil || n < 1 || n > 65535 {
		return fmt.Errorf("[remote_desktop] guacd_address must be host:port, it is %q", r.GuacdAddress)
	}
	if r.BridgeAddress == "" {
		r.BridgeAddress = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(r.BridgeAddress)
	if err != nil || ip.IsUnspecified() || ip.IsMulticast() {
		return fmt.Errorf("[remote_desktop] bridge_address must be one IP address of this machine, it is %q", r.BridgeAddress)
	}
	if r.BridgePorts != "" {
		first, last, _ := strings.Cut(r.BridgePorts, "-")
		p := &r.ParsedBridgePorts
		p.First, err = strconv.Atoi(strings.TrimSpace(first))
		if err == nil {
			p.Last, err = strconv.Atoi(strings.TrimSpace(last))
		}
		if err != nil || p.First < 1 || p.Last > 65535 || p.Last-p.First+1 < minBridgePorts {
			return fmt.Errorf("[remote_desktop] bridge_ports must be a range of at least %d ports such as 47000-47099, it is %q",
				minBridgePorts, r.BridgePorts)
		}
	}
	if r.MaxSessions < 0 || r.MaxSessionsPerOrganization < 0 {
		return errors.New("[remote_desktop] max_sessions and max_sessions_per_organization must not be negative")
	}
	if r.MaxSessions == 0 {
		r.MaxSessions = remotesession.DefaultMaxDesktops
	}
	return nil
}
