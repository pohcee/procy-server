package direct

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/webrtc/v4"
)

// Port is the one UDP port that a site can forward to the device, for networks whose router picks another outside port
// for every destination: there, only a port that is known beforehand can be reached.
//
// All connections share it. The browser's packets are told apart by the name that each got in its answer; packets without
// such a name get no answer.
type Port struct {
	// Number is the port on the device. 0 means that there is none.
	Number int
	// Outside is the port that the router forwards from; Number when it's 0.
	Outside int
	// Addresses are the site's outside addresses. Without any it's the one that the STUN servers see.
	Addresses []string
}

// forwarded is the foundation of the candidates for a forwarded port, by which the browser's client tells them apart.
const forwarded = "forwarded"

func (p Port) check() error {
	if p.Number == 0 {
		if p.Outside != 0 || len(p.Addresses) > 0 {
			return errors.New("an outside port or address needs a UDP port")
		}
		return nil
	}
	for _, n := range []int{p.Number, p.Outside} {
		if n < 0 || n > 65535 {
			return fmt.Errorf("%d isn't a UDP port", n)
		}
	}
	for _, a := range p.Addresses {
		if ip, err := netip.ParseAddr(a); err != nil || ip.Zone() != "" || ip.IsUnspecified() {
			return fmt.Errorf("outside address %q isn't an IP address", a)
		}
	}
	return nil
}

// listen opens the port on all addresses, IPv4 and IPv6, for all connections of the service.
func (p Port) listen(se *webrtc.SettingEngine, log logging.LoggerFactory) (ice.UDPMux, error) {
	if p.Number == 0 {
		return nil, nil
	}
	c, err := net.ListenUDP("udp", &net.UDPAddr{Port: p.Number})
	if err != nil {
		return nil, err
	}
	// as much as the system allows: many browsers share it
	_ = c.SetReadBuffer(4 << 20)
	_ = c.SetWriteBuffer(4 << 20)
	mux := ice.NewUDPMuxDefault(ice.UDPMuxParams{Logger: log.NewLogger("ice"), UDPConn: newSharedPort(c)})
	se.SetICEUDPMux(mux)
	return mux, nil
}

// offer adds the forwarded port to an answer. It says whether there was an address for it.
func (p Port) offer(sdp string) (string, bool) {
	if p.Number == 0 {
		return sdp, true
	}
	addrs := p.Addresses
	if len(addrs) == 0 {
		for line := range strings.Lines(sdp) {
			// candidate:foundation component protocol priority address port typ type
			f := strings.Fields(line)
			if len(f) < 8 || !strings.HasPrefix(f[0], "a=candidate:") || f[7] != "srflx" || slices.Contains(addrs, f[4]) {
				continue
			}
			if ip, err := netip.ParseAddr(f[4]); err == nil && ip.Is4() { // nobody forwards ports of IPv6
				addrs = append(addrs, f[4])
			}
		}
	}
	port := p.Outside
	if port == 0 {
		port = p.Number
	}
	var out strings.Builder
	for line := range strings.Lines(sdp) {
		out.WriteString(line)
		if strings.HasPrefix(line, "a=ice-pwd:") {
			for i, a := range addrs {
				// below what STUN found, which needs nobody's help
				prio := 90<<24 | (65535-i)<<8 | 255
				fmt.Fprintf(&out, "a=candidate:%s 1 udp %d %s %d typ srflx raddr 0.0.0.0 rport 0\r\n", forwarded, prio, a, port)
			}
		}
	}
	return out.String(), len(addrs) > 0
}
