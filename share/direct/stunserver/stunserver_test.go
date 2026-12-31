package stunserver

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/pion/stun/v4"
)

func TestAnswersWithTheSendersAddress(t *testing.T) {
	for _, network := range []string{"127.0.0.1:0", "[::1]:0"} {
		conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort(network)))
		if err != nil {
			t.Skip(err)
		}
		go func() { _ = Serve(conn) }()
		c, err := net.Dial("udp", conn.LocalAddr().String())
		if err != nil {
			t.Fatal(err)
		}
		req := stun.MustBuild(stun.TransactionID, stun.BindingRequest)
		_, _ = c.Write([]byte("not stun at all, but long enough to be"))
		_, _ = c.Write(req.Raw)
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		b := make([]byte, 1500)
		n, err := c.Read(b)
		if err != nil {
			t.Fatal(err)
		}
		res := &stun.Message{Raw: b[:n]}
		if err := res.Decode(); err != nil {
			t.Fatal(err)
		}
		var a stun.XORMappedAddress
		if err := a.GetFrom(res); err != nil {
			t.Fatal(err)
		}
		if a.String() != c.LocalAddr().String() || res.TransactionID != req.TransactionID || res.Type != stun.BindingSuccess {
			t.Fatalf("got %v %v, want %v", res, a, c.LocalAddr())
		}
		_ = c.Close()
		_ = conn.Close()
	}
}

func TestIgnoresOthers(t *testing.T) {
	good := stun.MustBuild(stun.TransactionID, stun.BindingRequest).Raw
	from := netip.MustParseAddrPort("192.0.2.1:1000")
	if len(Answer(nil, good, from)) != 32 {
		t.Fatal("no answer to a good request")
	}
	success := stun.MustBuild(stun.TransactionID, stun.BindingSuccess).Raw // else two servers could answer each other forever
	for _, b := range [][]byte{nil, good[:19], append([]byte{}, append(good, 1)...), success, make([]byte, 20)} {
		if out := Answer(nil, b, from); len(out) != 0 {
			t.Fatalf("answered %x", b)
		}
	}
}
