package publicports

import (
	"net"
	"strings"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/share/models"
)

// Check says whether mode allows a tunnel with r's ACL; nil: allowed. Pure, no I/O. The rule is the same for TCP,
// UDP and tunnels with the HTTP proxy (r.ACL is the list of the public port, the proxy's for those).
//
//   - Open allows everything, as before.
//   - List needs a non-empty ACL whose every entry is an address or a range no wider than MaxPrefixV4 (IPv4) or
//     MaxPrefixV6 (IPv6); an IPv4 range written as IPv6 (::ffff:a.b.c.d/n) counts as IPv4. An ACL that doesn't
//     parse is no list.
//   - Off, and any unknown mode, refuses everything.
func Check(mode Mode, r models.Remote) *Refusal {
	switch mode {
	case Open:
		return nil
	case List:
		why, entry := classify(r.ACL)
		switch why {
		case WhyAllowed:
			return nil
		case WhyTooWide:
			return RefusedListTooWide(entry)
		}
		return RefusedListRequired
	}
	return RefusedOff
}

// Why classifies acl under mode: WhyAllowed, WhyOff, WhyNoList or WhyTooWide (as Check decides).
func Why(mode Mode, acl *string) string {
	switch mode {
	case Open:
		return WhyAllowed
	case List:
		why, _ := classify(acl)
		return why
	}
	return WhyOff
}

// classify is how mode List sees acl: WhyAllowed, WhyNoList, or WhyTooWide with the first entry that is too wide.
func classify(acl *string) (why, entry string) {
	if acl == nil || *acl == "" {
		return WhyNoList, ""
	}
	if _, err := clienttunnel.ParseTunnelACL(*acl); err != nil {
		return WhyNoList, ""
	}
	for _, e := range strings.Split(*acl, ",") {
		parsed, err := clienttunnel.ParseTunnelACL(e)
		if err != nil || parsed == nil {
			return WhyNoList, ""
		}
		for _, n := range parsed.AllowedIPs {
			if tooWide(n) {
				return WhyTooWide, e
			}
		}
	}
	return WhyAllowed, ""
}

// tooWide says whether n is wider than an entry of a list may be.
func tooWide(n net.IPNet) bool {
	ones, bits := n.Mask.Size()
	switch {
	case bits == 8*net.IPv4len:
		return ones < MaxPrefixV4
	case bits == 8*net.IPv6len && n.IP.To4() != nil:
		// an IPv4-mapped range (::ffff:0:0/96 is every IPv4 address): its IPv4 width
		return ones-96 < MaxPrefixV4
	case bits == 8*net.IPv6len:
		return ones < MaxPrefixV6
	}
	return true // a mask that isn't a prefix
}
