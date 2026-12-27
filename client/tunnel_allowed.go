package chclient

import (
	"net"

	"github.com/pkg/errors"

	"github.com/pohcee/procy-server/share/clientconfig"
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
	return clientconfig.IPsAllowed(tunnelAllowed, ips, remotePort)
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
	if ok, err := clientconfig.IPsAllowed(tunnelAllowed, ips, remotePort); !ok || err != nil {
		return nil, false, err
	}
	addrs := make([]string, len(ips))
	for i, ip := range ips {
		addrs[i] = net.JoinHostPort(ip.String(), remotePort)
	}
	return addrs, true, nil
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
	return clientconfig.IPsAllowed(tunnelAllowed, []net.IP{ip}, port)
}
