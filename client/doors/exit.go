package doors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

// HandleExit is a procy-door-exit channel from the server: this client as a door's exit. The channel's data names
// the door for the log and is never read as an address. Nothing is dialed before TLS 1.3 with ALPN procy-door/1 is
// up and the entry's key is proven, and only when an exit entry of this client's config has both the hello's target
// and that key; then only that entry's own target is dialed. tunnel_allowed doesn't apply: the exit entry is the
// permission. With from_server, the target and the key may also be those that the server gives with the channel; then
// tunnel_allowed applies, as to a tunnel to this device.
func (m *Manager) HandleExit(ch ssh.NewChannel) {
	if m.key.Fingerprint() == "" {
		m.log.Errorf("Rejecting a connection of a tunnel between devices: this device's key can't be used")
		_ = ch.Reject(ssh.UnknownChannelType, "this device has no usable key")
		return
	}
	var open doors.ExitOpen
	if err := json.Unmarshal(ch.ExtraData(), &open); err != nil || open.V != doors.Version || open.DoorID == "" {
		m.log.Errorf("Rejecting a connection of a tunnel between devices: its data can't be used")
		_ = ch.Reject(ssh.ConnectionFailed, "not a connection of a tunnel between devices, version 1")
		return
	}
	stream, reqs, err := ch.Accept()
	if err != nil {
		m.log.Debugf("Tunnel between devices %s: failed to accept the connection: %v", open.DoorID, err)
		return
	}
	go ssh.DiscardRequests(reqs)

	var target doors.Address
	var dial []string // the addresses tunnel_allowed was checked for; nil: target
	ctx, cancel := context.WithTimeout(context.Background(), m.setup)
	inner, up, err := session.Accept(ctx, stream, session.AcceptOptions{
		Key:   m.key,
		ALPN:  session.ALPNDoor,
		Links: m.links,
		Check: func(fp string, h session.Hello) *session.Refused {
			want, err := doors.ParseAddress(h.Target)
			if err != nil {
				return &session.Refused{Code: doors.CodeNotConfigured, Message: "no [[doors.exit]] of this client has this target"}
			}
			target = want
			if xc, ok := m.exits[want.String()]; ok && xc.keys[fp] {
				return nil
			}
			addrs, refused := m.fromServerTarget(open, want, fp)
			dial = addrs
			return refused
		},
		Dial: func(ctx context.Context, _ string) (net.Conn, error) {
			return dialExitTarget(ctx, target, dial) // what Check matched
		},
	})
	cancel()
	if err != nil {
		m.log.Errorf("Tunnel between devices %s from %s (connection %s) failed: %v", open.DoorID, open.EntryName, open.ConnectionID, err)
		return
	}
	upstream, ok := up.(session.Conn)
	if !ok {
		upstream = closeWriteless{up}
	}
	m.log.Infof("Tunnel between devices %s: %s connected to %s (connection %s), encrypted to this device, %s", open.DoorID,
		open.EntryName, target, open.ConnectionID, wayName(inner))
	sent, received := session.Relay(inner, upstream)
	m.log.Debugf("Tunnel between devices %s: connection %s ended (to the target %d bytes, from it %d bytes)", open.DoorID,
		open.ConnectionID, sent, received)
}

// fromServerTarget checks a connection that the config has no [[doors.exit]] for against what the server gave with it:
// the addresses to dial for want, or the refusal.
func (m *Manager) fromServerTarget(open doors.ExitOpen, want doors.Address, fp string) ([]string, *session.Refused) {
	refuse := func(message string) ([]string, *session.Refused) {
		return nil, &session.Refused{Code: doors.CodeNotConfigured, Message: message}
	}
	if !m.fromServer || open.Target == "" {
		return refuse("no [[doors.exit]] of this client has this target and key")
	}
	given, err := doors.ParseAddress(open.Target)
	if err != nil || given != want || open.EntryKey == "" || open.EntryKey != fp {
		return refuse("the target or the key isn't what Procy has for this tunnel")
	}
	if m.allowed == nil {
		return refuse("this client can't check tunnel_allowed")
	}
	addrs, ok, err := m.allowed(want.String())
	if err != nil {
		m.log.Errorf("Tunnel between devices %s: checking %s against tunnel_allowed: %v", open.DoorID, want, err)
		return nil, &session.Refused{Code: session.CodeUnreachable, Message: "the target can't be resolved"}
	}
	if !ok {
		m.log.Errorf("Tunnel between devices %s: refused: tunnel_allowed of this client doesn't allow %s", open.DoorID, want)
		return refuse("tunnel_allowed of this client doesn't allow this target")
	}
	return addrs, nil
}

// dialExitTarget dials target within exitDialTimeout: only addrs (host:port), when given. Else a name is resolved once,
// and only the addresses of that answer are dialed, in order.
func dialExitTarget(ctx context.Context, target doors.Address, addrs []string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, exitDialTimeout)
	defer cancel()
	if addrs == nil {
		port := strconv.Itoa(target.Port)
		if ip, ok := target.IP(); ok {
			addrs = []string{net.JoinHostPort(ip.Unmap().String(), port)}
		} else {
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", target.Host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				addrs = append(addrs, net.JoinHostPort(ip.Unmap().String(), port))
			}
		}
	}
	d := net.Dialer{KeepAlive: keepAlive}
	err := fmt.Errorf("%s has no address", target.Host)
	for _, addr := range addrs {
		var conn net.Conn
		if conn, err = d.DialContext(ctx, "tcp", addr); err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, errors.Join(err, ctx.Err())
		}
	}
	return nil, err
}
