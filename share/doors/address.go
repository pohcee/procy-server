package doors

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// ParseAddress reads one host and one port: an IP (IPv6 in brackets) or a name, and a port from 1 to 65535. IPs are
// kept in netip form (::ffff:a.b.c.d is a.b.c.d), names in lower case. A CIDR, a zone, port 0 and an empty host are
// refused. This is the doors' own parser, not tunnel_allowed's.
func ParseAddress(s string) (Address, error) {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return Address{}, fmt.Errorf("%q isn't host:port: %w", s, err)
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil || p == 0 {
		return Address{}, fmt.Errorf("%q: the port must be a number from 1 to 65535", s)
	}
	if host == "" {
		return Address{}, fmt.Errorf("%q has no host", s)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" {
			return Address{}, fmt.Errorf("%q: an address with a zone isn't supported", s)
		}
		return Address{Host: ip.Unmap().String(), Port: int(p)}, nil
	}
	name := strings.ToLower(host)
	if err := checkName(name); err != nil {
		return Address{}, fmt.Errorf("%q: %w", s, err)
	}
	return Address{Host: name, Port: int(p)}, nil
}

// checkName accepts a DNS name: labels of 1 to 63 letters, digits, '-' or '_', not starting or ending with '-', and
// a last label that isn't only digits (so that it can't be read as an IPv4 address).
func checkName(name string) error {
	if len(name) > 253 {
		return errors.New("the name is longer than 253 characters")
	}
	labels := strings.Split(name, ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return fmt.Errorf("%q isn't an IP address or a host name", name)
		}
		for _, r := range l {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' {
				return fmt.Errorf("%q isn't an IP address or a host name", name)
			}
		}
	}
	if strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return fmt.Errorf("%q isn't an IP address or a host name", name)
	}
	return nil
}

// String is the normalized form: "[::1]:515", "192.0.2.20:11112", "printer.example:515".
func (a Address) String() string {
	return net.JoinHostPort(a.Host, strconv.Itoa(a.Port))
}

// IP is the host as an address, and false when it is a name.
func (a Address) IP() (netip.Addr, bool) {
	ip, err := netip.ParseAddr(a.Host)
	return ip, err == nil
}

// The widest allowed source, as the widest entry of the public ports' IP list (server/publicports.MaxPrefixV4 and
// MaxPrefixV6): a list of a few wide ranges (0.0.0.0/1 and 128.0.0.0/1) would allow every address.
const (
	MaxSourcePrefixV4 = 8
	MaxSourcePrefixV6 = 32
)

// ParseSources reads at least one address or CIDR. Addresses become /32 or /128, CIDRs are masked, and IPv4-mapped
// IPv6 becomes IPv4. Ranges wider than MaxSourcePrefixV4 (IPv4, also when mapped in IPv6) or MaxSourcePrefixV6
// (IPv6), and names, are refused.
func ParseSources(in []string) ([]netip.Prefix, error) {
	if len(in) == 0 {
		return nil, errors.New("at least one allowed source is needed")
	}
	out := make([]netip.Prefix, 0, len(in))
	for _, s := range in {
		p, err := parseSource(s)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func parseSource(s string) (netip.Prefix, error) {
	var p netip.Prefix
	if strings.Contains(s, "/") {
		var err error
		if p, err = netip.ParsePrefix(s); err != nil {
			return netip.Prefix{}, fmt.Errorf("the source %q isn't an address or a CIDR", s)
		}
	} else {
		ip, err := netip.ParseAddr(s)
		if err != nil || ip.Zone() != "" {
			return netip.Prefix{}, fmt.Errorf("the source %q isn't an address or a CIDR", s)
		}
		p = netip.PrefixFrom(ip, ip.BitLen())
	}
	if a := p.Addr(); a.Is4In6() && p.Bits() >= 96 {
		p = netip.PrefixFrom(a.Unmap(), p.Bits()-96)
	}
	p = p.Masked()
	if p.Bits() == 0 {
		return netip.Prefix{}, fmt.Errorf("the source %q allows every address: name the machines or the network", s)
	}
	if p.Addr().Is4() && p.Bits() < MaxSourcePrefixV4 || !p.Addr().Is4() && p.Bits() < MaxSourcePrefixV6 {
		return netip.Prefix{}, fmt.Errorf("the source %q is too wide (at most /%d for IPv4, /%d for IPv6): name the "+
			"machines or the network", s, MaxSourcePrefixV4, MaxSourcePrefixV6)
	}
	return p, nil
}

// SourceStrings is the normalized text of p.
func SourceStrings(p []netip.Prefix) []string {
	out := make([]string, len(p))
	for i, x := range p {
		out[i] = x.String()
	}
	return out
}

// SourceAllowed says whether ip is in one of p; IPv4-mapped IPv6 is matched as IPv4.
func SourceAllowed(p []netip.Prefix, ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	for _, x := range p {
		if x.Contains(ip) {
			return true
		}
	}
	return false
}
