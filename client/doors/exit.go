package doors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

// HandleExit is a procy-door-exit channel from the server: this client as a door's exit. The channel's data names
// the door for the log and is never read as an address. Nothing is dialed before TLS 1.3 with ALPN procy-door/1 is
// up and the entry's key is proven, and only when an exit entry of this client's config has both the hello's target
// and that key; then only that entry's own target is dialed. tunnel_allowed doesn't apply: the exit entry is the
// permission.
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

	var conf exitConf
	ctx, cancel := context.WithTimeout(context.Background(), m.setup)
	inner, up, err := session.Accept(ctx, stream, session.AcceptOptions{
		Key:  m.key,
		ALPN: session.ALPNDoor,
		Check: func(fp string, h session.Hello) *session.Refused {
			target, err := doors.ParseAddress(h.Target)
			if err != nil {
				return &session.Refused{Code: doors.CodeNotConfigured, Message: "no [[doors.exit]] of this client has this target"}
			}
			xc, ok := m.exits[target.String()]
			if !ok || !xc.keys[fp] {
				return &session.Refused{Code: doors.CodeNotConfigured,
					Message: "no [[doors.exit]] of this client has this target and key"}
			}
			conf = xc
			return nil
		},
		Dial: func(ctx context.Context, _ string) (net.Conn, error) {
			return dialExitTarget(ctx, conf.target) // the config's own target, which Check matched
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
	m.log.Infof("Tunnel between devices %s: %s connected to %s (connection %s), encrypted to this device", open.DoorID,
		open.EntryName, conf.target, open.ConnectionID)
	sent, received := session.Relay(inner, upstream)
	m.log.Debugf("Tunnel between devices %s: connection %s ended (to the target %d bytes, from it %d bytes)", open.DoorID,
		open.ConnectionID, sent, received)
}

// dialExitTarget dials target within exitDialTimeout. A name is resolved once, and only the addresses of that
// answer are dialed, in order.
func dialExitTarget(ctx context.Context, target doors.Address) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, exitDialTimeout)
	defer cancel()
	var ips []netip.Addr
	if ip, ok := target.IP(); ok {
		ips = []netip.Addr{ip}
	} else {
		var err error
		if ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", target.Host); err != nil {
			return nil, err
		}
	}
	d := net.Dialer{KeepAlive: keepAlive}
	err := fmt.Errorf("%s has no address", target.Host)
	for _, ip := range ips {
		var conn net.Conn
		if conn, err = d.DialContext(ctx, "tcp", net.JoinHostPort(ip.Unmap().String(), strconv.Itoa(target.Port))); err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, errors.Join(err, ctx.Err())
		}
	}
	return nil, err
}
