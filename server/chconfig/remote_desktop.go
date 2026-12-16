package chconfig

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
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
	// GuacdAddress is host:port for one guacd that serves all desktops, or host:first-last for one for each desktop,
	// each at its own port.
	GuacdAddress string `mapstructure:"guacd_address"`
	// GuacdRestartSocket is the Unix socket where a guacd that serves one desktop at a time is restarted.
	GuacdRestartSocket string `mapstructure:"guacd_restart_socket"`
	// BridgeAddress is the IP address of this machine where guacd reaches this process (default 127.0.0.1).
	BridgeAddress string `mapstructure:"bridge_address"`
	// BridgePorts are the TCP ports for that, as "first-last" (default: any free port). With a guacd for each desktop,
	// each of them gets one of these, in the same order.
	BridgePorts string `mapstructure:"bridge_ports"`
	// MaxSessions is how many desktops this process has open at once (default 10, or one for each guacd).
	MaxSessions int `mapstructure:"max_sessions"`
	// MaxSessionsPerOrganization is how many of them one organization may have (default: all).
	MaxSessionsPerOrganization int `mapstructure:"max_sessions_per_organization"`

	ParsedBridgePorts remotedesktop.PortRange  `mapstructure:"-"`
	ParsedInstances   []remotedesktop.Instance `mapstructure:"-"`
}

func (c *Config) parseAndValidateRemoteDesktop() error {
	r := &c.RemoteDesktop
	if r.GuacdAddress == "" {
		if r.GuacdRestartSocket != "" || r.BridgeAddress != "" || r.BridgePorts != "" || r.MaxSessions != 0 || r.MaxSessionsPerOrganization != 0 {
			return errors.New("[remote_desktop] settings are given but guacd_address is missing")
		}
		return nil
	}
	host, port, err := net.SplitHostPort(r.GuacdAddress)
	if !strings.Contains(port, "-") {
		port += "-" + port
	}
	guacd, ok := parsePorts(port)
	if err != nil || host == "" || !ok {
		return fmt.Errorf("[remote_desktop] guacd_address must be host:port, or host:first-last for several, it is %q", r.GuacdAddress)
	}
	count := guacd.Last - guacd.First + 1
	if count > 1 && r.GuacdRestartSocket == "" {
		return errors.New("[remote_desktop] several guacd need guacd_restart_socket: each one is restarted before it serves another desktop")
	}
	if r.GuacdRestartSocket != "" && !filepath.IsAbs(r.GuacdRestartSocket) {
		return fmt.Errorf("[remote_desktop] guacd_restart_socket must be a full path, it is %q", r.GuacdRestartSocket)
	}
	if r.BridgeAddress == "" {
		r.BridgeAddress = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(r.BridgeAddress)
	if err != nil || ip.IsUnspecified() || ip.IsMulticast() {
		return fmt.Errorf("[remote_desktop] bridge_address must be one IP address of this machine, it is %q", r.BridgeAddress)
	}
	if r.BridgePorts != "" {
		r.ParsedBridgePorts, ok = parsePorts(r.BridgePorts)
		n := r.ParsedBridgePorts.Last - r.ParsedBridgePorts.First + 1
		switch {
		case r.GuacdRestartSocket == "" && (!ok || n < minBridgePorts):
			return fmt.Errorf("[remote_desktop] bridge_ports must be a range of at least %d ports such as 31000-31099, it is %q",
				minBridgePorts, r.BridgePorts)
		case r.GuacdRestartSocket != "" && (!ok || n != count):
			return fmt.Errorf("[remote_desktop] bridge_ports must have one port for each guacd, such as %d-%d, it is %q",
				20000+guacd.First, 20000+guacd.Last, r.BridgePorts)
		}
	}
	r.ParsedInstances = nil
	if r.GuacdRestartSocket != "" {
		for i := range count {
			instance := remotedesktop.Instance{Address: net.JoinHostPort(host, strconv.Itoa(guacd.First+i))}
			if r.BridgePorts != "" {
				instance.BridgePort = r.ParsedBridgePorts.First + i
			}
			r.ParsedInstances = append(r.ParsedInstances, instance)
		}
		if r.MaxSessions == 0 {
			r.MaxSessions = count
		}
		if r.MaxSessions > count {
			return fmt.Errorf("[remote_desktop] max_sessions is %d, but there are only %d guacd for them (guacd_address)", r.MaxSessions, count)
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

func parsePorts(s string) (p remotedesktop.PortRange, ok bool) {
	first, last, ok := strings.Cut(s, "-")
	var err, err2 error
	p.First, err = strconv.Atoi(strings.TrimSpace(first))
	p.Last, err2 = strconv.Atoi(strings.TrimSpace(last))
	return p, ok && err == nil && err2 == nil && p.First >= 1 && p.Last <= 65535 && p.First <= p.Last
}
