package direct

import (
	"context"
	"net"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pion/stun/v4"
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

func TestPortOffer(t *testing.T) {
	const srflx = "a=candidate:7 1 udp 1694498815 203.0.113.10 50123 typ srflx raddr 0.0.0.0 rport 50123\r\n"
	const srflx6 = "a=candidate:8 1 udp 1694498815 2001:db8::1 50124 typ srflx raddr :: rport 50124\r\n"
	sdp := "v=0\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\na=ice-ufrag:u\r\na=ice-pwd:p\r\n" + srflx + srflx + srflx6
	for name, tc := range map[string]struct {
		port Port
		want []string
	}{
		"off":                 {Port{}, nil},
		"address from STUN":   {Port{Number: 4000}, []string{"203.0.113.10 4000"}},
		"another port":        {Port{Number: 4000, Outside: 5000}, []string{"203.0.113.10 5000"}},
		"configured, 2 lines": {Port{Number: 4000, Addresses: []string{"192.0.2.1", "192.0.2.2"}}, []string{"192.0.2.1 4000", "192.0.2.2 4000"}},
	} {
		out, ok := tc.port.offer(sdp)
		var got []string
		for _, m := range regexp.MustCompile(`a=candidate:forwarded 1 udp \d+ (\S+ \d+) typ srflx raddr 0.0.0.0 rport 0\r\n`).FindAllStringSubmatch(out, -1) {
			got = append(got, m[1])
		}
		if !ok || strings.Join(got, ",") != strings.Join(tc.want, ",") || !strings.HasSuffix(out, srflx+srflx+srflx6) {
			t.Errorf("%s: %v %q", name, ok, out)
		}
	}
	if _, ok := (Port{Number: 4000}).offer("v=0\r\na=ice-pwd:p\r\n"); ok {
		t.Error("an address from nowhere")
	}
	for _, p := range []Port{{Outside: 1}, {Number: 70000}, {Number: 1, Outside: -1}, {Number: 1, Addresses: []string{"example.com"}}} {
		if p.check() == nil {
			t.Errorf("%+v was taken", p)
		}
	}
}

// Two browsers with several connections go through the one port.
func TestPortShared(t *testing.T) {
	addr, _ := echo(t)
	p := freePort(t)
	s := newService(t, func(c *Config) { c.Target, c.Port = addr, Port{Number: p, Addresses: []string{"127.0.0.1"}} })
	for range 2 {
		b := newBrowser(t)
		b.connect(s)
		st := b.open()
		_ = st.dc.SendText(message{More: 10}.encode())
		_ = st.dc.Send([]byte("hello"))
		_ = st.dc.SendText(message{End: true}.encode())
		st.wait(t, func(m message) bool { return m.End })
		if st.got.String() != "hello" {
			t.Fatal(st.got.String())
		}
	}
	if n := len(s.Sessions()); n != 2 {
		t.Fatal(n)
	}
	// freed at the end
	s.Close()
	c, err := net.ListenUDP("udp", &net.UDPAddr{Port: p})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
}

// Whoever sends to the port without having been announced hears nothing.
func TestPortIsSilent(t *testing.T) {
	p := freePort(t)
	s := newService(t, func(c *Config) { c.Port = Port{Number: p, Addresses: []string{"127.0.0.1"}} })
	b := newBrowser(t)
	answers, _, err := s.Answer(context.Background(), "", []string{b.offer}) // one is announced, and doesn't come
	if err != nil {
		t.Fatal(err)
	}
	ufrag := regexp.MustCompile(`a=ice-ufrag:(\S+)`).FindStringSubmatch(answers[0])[1]
	check := func(user, pwd string) []byte {
		m, err := stun.Build(stun.TransactionID, stun.BindingRequest, stun.NewUsername(user), stun.NewShortTermIntegrity(pwd), stun.Fingerprint)
		if err != nil {
			t.Fatal(err)
		}
		return m.Raw
	}
	c, err := net.Dial("udp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	hello := append([]byte{22, 254, 253}, make([]byte, 200)...) // the start of a DTLS handshake
	for name, packet := range map[string][]byte{
		"garbage": []byte("hello?"), "empty": {}, "DTLS": hello,
		"plain STUN":      stun.MustBuild(stun.TransactionID, stun.BindingRequest).Raw,
		"unknown name":    check("nobody:x", "secret"),
		"wrong password":  check(ufrag+":x", "secret"),
		"DTLS after that": hello,
	} {
		if _, err = c.Write(packet); err != nil {
			t.Fatal(name, err)
		}
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, err := c.Read(make([]byte, 1500)); err == nil {
		t.Fatalf("an answer of %d bytes", n)
	}
	if st := s.Sessions(); len(st) != 1 || st[0].Links != 0 {
		t.Fatalf("%+v", st)
	}
}

// Over IPv4 the port sends only to whom it has heard from.
func TestPortWaitsForTheBrowser(t *testing.T) {
	a, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	defer b.Close()
	s, buf := newSharedPort(a), make([]byte, 100)
	_, _ = s.WriteTo([]byte("first"), b.LocalAddr())
	_, _ = b.WriteTo([]byte("hello"), a.LocalAddr())
	if _, _, err = s.ReadFrom(buf); err != nil {
		t.Fatal(err)
	}
	_, _ = s.WriteTo([]byte("second"), b.LocalAddr())
	_ = b.SetReadDeadline(time.Now().Add(10 * time.Second))
	n, _, err := b.ReadFrom(buf)
	if err != nil || string(buf[:n]) != "second" {
		t.Fatal(string(buf[:n]), err)
	}
}
