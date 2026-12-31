// Package probe says whether a device's UDP port can be reached from where the program that asks runs. It speaks only as
// much of ICE as that takes: one offer without addresses, and STUN requests to the port with the answer's password. It
// makes no connection, and a device can't make it send anything to another port or to an address inside a network.
package probe

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/pion/stun/v4"
)

const (
	again       = 300 * time.Millisecond
	maxAddress  = 4
	attrControl = stun.AttrType(0x802A) // ICE-CONTROLLING
)

// Probe is one question.
type Probe struct{ user, password, fingerprint string }

// New makes one.
func New() Probe {
	b := make([]byte, 60)
	_, _ = rand.Read(b)
	fp := make([]string, 32)
	for i := range fp {
		fp[i] = fmt.Sprintf("%02X", b[i])
	}
	return Probe{user: hex.EncodeToString(b[32:40]), password: hex.EncodeToString(b[40:]), fingerprint: strings.Join(fp, ":")}
}

// Offer is what the device answers (introduce.OfferRequest with Test).
func (p Probe) Offer() string {
	return strings.Join([]string{"v=0", "o=- 1 1 IN IP4 127.0.0.1", "s=-", "t=0 0", "a=group:BUNDLE 0",
		"m=application 9 UDP/DTLS/SCTP webrtc-datachannel", "c=IN IP4 0.0.0.0", "a=mid:0", "a=sctp-port:5000",
		"a=ice-ufrag:" + p.user, "a=ice-pwd:" + p.password, "a=fingerprint:sha-256 " + p.fingerprint, "a=setup:actpass", ""}, "\r\n")
}

// ErrNoAddress: the answer has no public address with the port.
var ErrNoAddress = errors.New("the device knows no address outside for its port")

type answer struct {
	user, password string
	to             []netip.AddrPort
}

// parse reads the answer: only public addresses, and only with the port.
func parse(sdp string, port int, public func(netip.Addr) bool) answer {
	var a answer
	seen := map[netip.AddrPort]bool{}
	for line := range strings.Lines(sdp) {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "a=ice-ufrag:"); ok {
			a.user = v
		} else if v, ok := strings.CutPrefix(line, "a=ice-pwd:"); ok {
			a.password = v
		} else if v, ok := strings.CutPrefix(line, "a=candidate:"); ok {
			f := strings.Fields(v) // foundation component protocol priority address port typ …
			if len(f) < 8 || !strings.EqualFold(f[2], "udp") || f[5] != strconv.Itoa(port) {
				continue
			}
			ip, err := netip.ParseAddr(f[4])
			to := netip.AddrPortFrom(ip.Unmap(), uint16(port)) //nolint:gosec // it is the text of a port
			if err == nil && public(to.Addr()) && !seen[to] && len(a.to) < maxAddress {
				seen[to] = true
				a.to = append(a.to, to)
			}
		}
	}
	return a
}

var shared = netip.MustParsePrefix("100.64.0.0/10") // between a provider and its customers

// Public says whether ip is an address on the internet.
func Public(ip netip.Addr) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !shared.Contains(ip)
}

// Reach asks the device's port at its public addresses in the answer until ctx ends; one that answers is enough.
func (p Probe) Reach(ctx context.Context, answerSDP string, port int) (bool, error) {
	return p.reach(ctx, parse(answerSDP, port, Public))
}

func (p Probe) reach(ctx context.Context, a answer) (bool, error) {
	if len(a.to) == 0 || a.user == "" || a.password == "" {
		return false, ErrNoAddress
	}
	var conns []*net.UDPConn
	got := make(chan bool, 2*len(a.to))
	key := stun.NewShortTermIntegrity(a.password)
	for _, to := range a.to {
		c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(to))
		if err != nil {
			continue // no IPv6 here, for example
		}
		defer c.Close()
		conns = append(conns, c)
		go func() {
			buf := make([]byte, 1500)
			for {
				n, err := c.Read(buf)
				if errors.Is(err, net.ErrClosed) {
					return
				}
				if err != nil {
					select {
					case <-ctx.Done():
						return
					case <-time.After(again / 3): // refused: it may open yet
						continue
					}
				}
				m := &stun.Message{Raw: append([]byte(nil), buf[:n]...)}
				if m.Decode() == nil && m.Type == stun.BindingSuccess && key.Check(m) == nil {
					got <- true
					return
				}
			}
		}()
	}
	if len(conns) == 0 {
		return false, ErrNoAddress
	}
	tick := time.NewTicker(again)
	defer tick.Stop()
	for {
		m, err := stun.Build(stun.TransactionID, stun.BindingRequest, stun.NewUsername(a.user+":"+p.user),
			stun.RawAttribute{Type: attrControl, Value: []byte(p.password[:8])},
			stun.RawAttribute{Type: stun.AttrPriority, Value: []byte{0x6E, 0, 0x1E, 0xFF}}, key, stun.Fingerprint)
		if err != nil {
			return false, err
		}
		for _, c := range conns {
			_, _ = c.Write(m.Raw)
		}
		select {
		case <-got:
			return true, nil
		case <-ctx.Done():
			return false, nil
		case <-tick.C:
		}
	}
}
