package clientconfig

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// IPsAllowed tells whether tunnelAllowed (ClientConfig.TunnelAllowed, not empty) allows every one of ips at remotePort.
func IPsAllowed(tunnelAllowed []string, ips []net.IP, remotePort string) (bool, error) {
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
		return nil, "", fmt.Errorf("invalid value: %q", input)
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
					return nil, "", fmt.Errorf("invalid ip range: %q", parts[0])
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
		return nil, "", fmt.Errorf("empty value not allowed: %q", input)
	}

	if portStr != "" {
		if _, err := strconv.Atoi(portStr); err != nil {
			return nil, "", fmt.Errorf("invalid port: %q", portStr)
		}
	}

	return ipnet, portStr, nil
}
