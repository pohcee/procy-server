package chclient

import (
	"net"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

// Used to override in tests
var lookupIP = net.LookupIP

func TunnelIsAllowed(tunnelAllowed []string, remote string) (bool, error) {
	if len(tunnelAllowed) == 0 {
		return true, nil
	}

	host, remotePort, err := net.SplitHostPort(remote)
	if err != nil {
		return false, err
	}
	ips, err := lookupIP(host)
	if err != nil {
		return false, err
	}
	return ipsAllowed(tunnelAllowed, ips, remotePort)
}

// TunnelAllowedAddrs resolves remote's host once and checks every address against tunnelAllowed. When all are
// allowed it returns them as host:port, to be dialed instead of remote, so a name that resolves elsewhere by the time
// of the dial (DNS rebinding) can't get past the check. With no tunnelAllowed, remote is returned as it is.
func TunnelAllowedAddrs(tunnelAllowed []string, remote string) ([]string, bool, error) {
	if len(tunnelAllowed) == 0 {
		return []string{remote}, true, nil
	}
	host, remotePort, err := net.SplitHostPort(remote)
	if err != nil {
		return nil, false, err
	}
	ips, err := lookupIP(host)
	if err != nil {
		return nil, false, err
	}
	if len(ips) == 0 {
		return nil, false, errors.Errorf("%s has no address", host)
	}
	if ok, err := ipsAllowed(tunnelAllowed, ips, remotePort); !ok || err != nil {
		return nil, false, err
	}
	addrs := make([]string, len(ips))
	for i, ip := range ips {
		addrs[i] = net.JoinHostPort(ip.String(), remotePort)
	}
	return addrs, true, nil
}

// ipsAllowed tells whether tunnelAllowed allows every one of ips at remotePort.
func ipsAllowed(tunnelAllowed []string, ips []net.IP, remotePort string) (bool, error) {
iploop:
	for _, ip := range ips {
		for _, ta := range tunnelAllowed {
			ipnet, port, err := ParseTunnelAllowed(ta)
			if err != nil {
				return false, err
			}

			if ipnet != nil {
				if !ipnet.Contains(ip) {
					continue
				}
			} else if !ip.IsLoopback() {
				// a port alone is that port on this device
				continue
			}

			if port != "" {
				if port != remotePort {
					continue
				}
			}
			continue iploop
		}
		return false, nil
	}

	return true, nil
}

// ParseTunnelAllowed parses an entry of tunnel_allowed: an IP address or range, a port, or both. Without an address,
// the returned network is nil: the entry is for this device only (its loopback addresses).
func ParseTunnelAllowed(input string) (*net.IPNet, string, error) {
	var err error

	parts := strings.Split(input, ":")
	if len(parts) < 1 || len(parts) > 2 {
		return nil, "", errors.Errorf("invalid value: %q", input)
	}

	portStr := ""
	if len(parts) == 2 {
		portStr = parts[1]
	}

	var ipnet *net.IPNet
	if parts[0] != "" {
		_, ipnet, err = net.ParseCIDR(parts[0])
		if err != nil {
			ip := net.ParseIP(parts[0])
			if ip == nil {
				if len(parts) == 1 {
					portStr = parts[0]
				} else {
					return nil, "", errors.Errorf("invalid ip range: %q", parts[0])
				}
			} else {
				ipnet = &net.IPNet{
					IP:   ip,
					Mask: net.CIDRMask(32, 32),
				}
			}
		}
	}

	if portStr == "" && ipnet == nil {
		return nil, "", errors.Errorf("empty value not allowed: %q", input)
	}

	if portStr != "" {
		if _, err := strconv.Atoi(portStr); err != nil {
			return nil, "", errors.Errorf("invalid port: %q", portStr)
		}
	}

	return ipnet, portStr, nil
}

// upstreamAllowed checks tunnelAllowed against upstream, the address (ip:port) a connection to target is connected to,
// without a lookup. The port is target's, as for a new connection.
func upstreamAllowed(tunnelAllowed []string, upstream, target string) (bool, error) {
	if len(tunnelAllowed) == 0 {
		return true, nil
	}
	host, _, err := net.SplitHostPort(upstream)
	if err != nil {
		return false, err
	}
	_, port, err := net.SplitHostPort(target)
	if err != nil {
		return false, err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false, errors.Errorf("%q isn't an IP address", host)
	}
	return ipsAllowed(tunnelAllowed, []net.IP{ip}, port)
}
