// Package stunserver answers STUN binding requests (RFC 8489): it tells whoever asks the address that the request came
// from, and nothing else. It keeps no state, needs no sign-in, and logs no addresses.
package stunserver

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
)

const (
	header      = 20
	cookie      = 0x2112A442
	bindRequest = 0x0001
	bindSuccess = 0x0101
	xorMapped   = 0x0020
)

// Serve answers on conn until it is closed.
func Serve(conn *net.UDPConn) error {
	buf := make([]byte, 1500)
	out := make([]byte, 0, header+24)
	for {
		n, from, err := conn.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil {
			continue // Windows reports a port that wasn't reachable here
		}
		if out = Answer(out[:0], buf[:n], from); len(out) > 0 {
			_, _ = conn.WriteToUDPAddrPort(out, from)
		}
	}
}

// Answer appends the answer to a binding request; nothing for any other message. An answer has 12 bytes more than the
// shortest request over IPv4 (24 over IPv6), so that a false sender's address gains an attacker next to nothing.
func Answer(dst, req []byte, from netip.AddrPort) []byte {
	if len(req) < header || binary.BigEndian.Uint16(req) != bindRequest || binary.BigEndian.Uint32(req[4:]) != cookie ||
		int(binary.BigEndian.Uint16(req[2:])) != len(req)-header || len(req)%4 != 0 {
		return dst
	}
	ip := from.Addr().Unmap().AsSlice()
	family := uint16(1)
	if len(ip) == 16 {
		family = 2
	}
	alen := uint16(4 + len(ip)) //nolint:gosec // 8 or 20
	dst = binary.BigEndian.AppendUint16(dst, bindSuccess)
	dst = binary.BigEndian.AppendUint16(dst, 4+alen)
	dst = append(dst, req[4:header]...) // the cookie and the transaction
	dst = binary.BigEndian.AppendUint16(dst, xorMapped)
	dst = binary.BigEndian.AppendUint16(dst, alen)
	dst = binary.BigEndian.AppendUint16(dst, family)
	dst = binary.BigEndian.AppendUint16(dst, from.Port()^(cookie>>16))
	for i, b := range ip {
		dst = append(dst, b^req[4+i])
	}
	return dst
}
