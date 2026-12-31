package probe

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/direct/daemon"
	"github.com/pohcee/procy-server/share/direct/introduce"
)

func freePort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenUDP("udp", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

// A device answers at its forwarded port, and only for the answer that it gave.
func TestReach(t *testing.T) {
	port := freePort(t)
	h := daemon.NewHost("d", t.TempDir(), slog.New(slog.DiscardHandler))
	defer h.Close()
	// 192.0.2.1 is the site's address; the test asks on this computer instead
	st := h.Apply(introduce.Settings{Forwarded: introduce.Forwarded{UDPPort: port, OutsideAddresses: []string{"192.0.2.1"}}})
	if st.Detail != "" {
		t.Fatal(st.Detail)
	}

	p := New()
	res, err := h.Offer(t.Context(), introduce.OfferRequest{Test: true, Offers: []string{p.Offer()}})
	if err != nil || len(res.Answers) != 1 {
		t.Fatal(err, res)
	}
	a := parse(res.Answers[0], port, func(ip netip.Addr) bool { return ip.String() == "192.0.2.1" })
	if len(a.to) != 1 {
		t.Fatal(res.Answers[0])
	}

	a.to = []netip.AddrPort{netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port))} //nolint:gosec // a port
	ask := func(a answer) bool {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		ok, err := p.reach(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !ask(a) {
		t.Error("the device doesn't answer")
	}
	wrong := a
	wrong.password = "0123456789012345678901"
	if ask(wrong) {
		t.Error("it answers a wrong password")
	}
	closed := a
	closed.to = []netip.AddrPort{netip.AddrPortFrom(a.to[0].Addr(), uint16(freePort(t)))} //nolint:gosec // a port
	if ask(closed) {
		t.Error("a closed port answers")
	}
}

// Whatever a device says, nothing goes to another port or into a network.
func TestParse(t *testing.T) {
	sdp := "a=ice-ufrag:u\r\na=ice-pwd:p\r\n"
	for _, c := range []string{"udp 1 203.0.113.7 5000 typ srflx", "udp 1 203.0.113.7 5000 typ host", "udp 1 203.0.113.8 22 typ host",
		"tcp 1 203.0.113.9 5000 typ host", "udp 1 192.168.1.5 5000 typ host", "udp 1 127.0.0.1 5000 typ host", "udp 1 169.254.169.254 5000 typ host",
		"udp 1 100.64.1.1 5000 typ host", "udp 1 ::ffff:10.0.0.1 5000 typ host", "udp 1 fd00::1 5000 typ host", "udp 1 2001:db8::1 5000 typ host",
		"udp 1 224.0.0.1 5000 typ host", "udp 1 name.example.com 5000 typ host", "udp 1"} {
		sdp += "a=candidate:1 1 " + c + "\r\n"
	}
	a := parse(sdp, 5000, Public)
	if !slices.Equal(a.to, []netip.AddrPort{netip.MustParseAddrPort("203.0.113.7:5000"), netip.MustParseAddrPort("[2001:db8::1]:5000")}) {
		t.Error(a.to)
	}
	_, err := New().Reach(t.Context(), "a=ice-ufrag:u\r\na=ice-pwd:p\r\n", 5000)
	if !errors.Is(err, ErrNoAddress) {
		t.Error(err)
	}
}
