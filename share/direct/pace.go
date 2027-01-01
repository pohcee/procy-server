package direct

import (
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
	"github.com/pion/webrtc/v4"
)

// A browser's UDP receive buffer is small: a whole congestion window sent at once overflows it. So data packets leave spread
// out, at most burst at once and one per packetTime, about 48 MB/s a connection (measured in Chrome: slower pacing was never better).
const (
	burst      = 16
	packetTime = 25 * time.Microsecond
	mdnsPort   = 5353
	smallest   = 500 // below this it's an acknowledgement or a check, which never waits
)

// fastNet makes the UDP sockets: batched, and with paced they spread out what they send.
type fastNet struct {
	transport.Net
	paced bool
}

func sockets(se *webrtc.SettingEngine, paced bool) error {
	n, err := stdnet.NewNet()
	if err != nil {
		return err
	}
	se.SetNet(&fastNet{n, paced})
	return nil
}

func (f *fastNet) ListenUDP(network string, a *net.UDPAddr) (transport.UDPConn, error) {
	c, err := f.Net.ListenUDP(network, a)
	if err != nil {
		return nil, err
	}
	if a != nil && a.Port == mdnsPort {
		return c, nil // not of a connection, and its owner sets it up by itself
	}
	if u, ok := c.(*net.UDPConn); ok {
		c = batched(u)
	}
	if f.paced {
		c = &pacedConn{UDPConn: c}
	}
	return c, nil
}

type pacedConn struct {
	transport.UDPConn
	pacer
}

func (c *pacedConn) WriteTo(b []byte, a net.Addr) (int, error) {
	if len(b) >= smallest {
		c.wait()
	}
	return c.UDPConn.WriteTo(b, a)
}

type pacer struct {
	mu   sync.Mutex
	next time.Time // when the next packet may leave
}

func (p *pacer) wait() {
	p.mu.Lock()
	now := time.Now()
	if earliest := now.Add(-burst * packetTime); p.next.Before(earliest) {
		p.next = earliest
	}
	p.next = p.next.Add(packetTime)
	d := p.next.Sub(now)
	p.mu.Unlock()
	if d > 0 {
		time.Sleep(d)
	}
}

// sharedPort is the socket of the UDP port that all connections share. What it sends to an address is spread out for that
// address alone.
//
// Over IPv4 it sends nothing to an address that it hasn't heard from. The browser comes to a forwarded port by itself; if
// the device sent first, a router that changes outgoing ports could take the browser's packets for answers to that, and
// the two would never meet. Connections that need both ends to send first have sockets of their own. IPv6 has only
// firewalls, which open when the device sends.
type sharedPort struct {
	net.PacketConn
	mu    sync.Mutex
	heard map[netip.AddrPort]*pacer
}

// maxHeard bounds what false senders can make us remember. Then all start anew: browsers send all the time.
const maxHeard = 10_000

func newSharedPort(c net.PacketConn) *sharedPort {
	return &sharedPort{PacketConn: c, heard: map[netip.AddrPort]*pacer{}}
}

func (c *sharedPort) ReadFrom(b []byte) (int, net.Addr, error) {
	n, a, err := c.PacketConn.ReadFrom(b)
	if err == nil {
		c.pacer(a, true)
	}
	return n, a, err
}

func (c *sharedPort) WriteTo(b []byte, a net.Addr) (int, error) {
	p := c.pacer(a, false)
	if p == nil {
		return len(b), nil
	}
	if len(b) >= smallest {
		p.wait()
	}
	return c.PacketConn.WriteTo(b, a)
}

// pacer is that of an address; nil if nothing may be sent there.
func (c *sharedPort) pacer(a net.Addr, heard bool) *pacer {
	u, ok := a.(*net.UDPAddr)
	if !ok {
		return nil
	}
	to := u.AddrPort()
	to = netip.AddrPortFrom(to.Addr().Unmap(), to.Port())
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.heard[to]
	if p == nil && (heard || to.Addr().Is6()) {
		if len(c.heard) >= maxHeard {
			clear(c.heard)
		}
		p = &pacer{}
		c.heard[to] = p
	}
	return p
}
