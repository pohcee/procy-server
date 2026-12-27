// Package netcards lists the network cards of this computer and finds the one of its default route.
package netcards

import (
	"net"
	"net/netip"

	"github.com/pohcee/procy-server/share/devicesettings"
)

// List returns the cards of this computer, without loopback.
func List() ([]devicesettings.NetworkCard, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	route := routeAddress()
	speeds := speeds()
	cards := make([]devicesettings.NetworkCard, 0, len(ifaces))
	found := false
	for _, i := range ifaces {
		if i.Flags&net.FlagLoopback != 0 {
			continue
		}
		c := devicesettings.NetworkCard{Name: i.Name, Up: i.Flags&net.FlagUp != 0, SpeedMbps: speeds[i.Index]}
		addrs, err := i.Addrs()
		if err != nil {
			addrs = nil // gone meanwhile
		}
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err != nil {
				continue
			}
			ip := p.Addr().Unmap().WithZone("")
			c.Addresses = append(c.Addresses, ip.String())
			if !found && ip == route {
				c.DefaultRoute, found = true, true
			}
		}
		cards = append(cards, c)
	}
	return cards, nil
}

// routeAddress is this computer's address on its default route: that of a UDP socket to a documentation address,
// which the system routes by the default route (nothing is sent). IPv4 before IPv6; invalid without a default route.
func routeAddress() netip.Addr {
	for _, to := range [][2]string{{"udp4", "192.0.2.1:9"}, {"udp6", "[2001:db8::1]:9"}} {
		c, err := net.Dial(to[0], to[1])
		if err != nil {
			continue
		}
		local, ok := c.LocalAddr().(*net.UDPAddr)
		c.Close()
		if ok {
			return local.AddrPort().Addr().Unmap().WithZone("")
		}
	}
	return netip.Addr{}
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// Public reports whether the card has a public address.
func Public(c devicesettings.NetworkCard) bool {
	for _, s := range c.Addresses {
		ip, err := netip.ParseAddr(s)
		if err == nil && ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !cgnat.Contains(ip) {
			return true
		}
	}
	return false
}
