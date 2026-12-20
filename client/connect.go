package chclient

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/session"
)

// connectSetupTimeout bounds TLS, the hello and the dial of a person's connection.
var connectSetupTimeout = 30 * time.Second

// connectDialKeepAlive is the TCP keepalive of the connection to the target.
const connectDialKeepAlive = 60 * time.Second

// handleConnectChannel is a person's connection, encrypted to this device (PROTOCOL.md section 3). The channel's
// data is never read as an address. Nothing is dialed before the person's key is proven, the target inside TLS
// equals the channel's, and tunnel_allowed allows it.
func (c *Client) handleConnectChannel(ch ssh.NewChannel) {
	if !c.acceptsPeople() {
		c.rejectRefused(ch, chshare.RefusePeople, "accept_people")
		return
	}
	if c.deviceKey.Fingerprint() == "" {
		// Not said at connect (ConnectVersion 0), so the server doesn't send it; refuse it if one comes anyway.
		c.Errorf("Rejecting a person's connection: this device has no usable key")
		_ = ch.Reject(ssh.UnknownChannelType, "this device has no usable key")
		return
	}
	var req session.ChannelRequest
	if err := json.Unmarshal(ch.ExtraData(), &req); err != nil || req.V != session.Version ||
		req.ALPN != session.ALPNPerson || req.Target == "" {
		c.Errorf("Rejecting a person's connection: its request can't be used")
		_ = ch.Reject(ssh.ConnectionFailed, "not a person's connection of version 1")
		return
	}
	personKey, err := session.ParseFingerprint(req.PersonKey)
	if err != nil {
		c.Errorf("Rejecting a person's connection: %v", err)
		_ = ch.Reject(ssh.ConnectionFailed, "no person key")
		return
	}
	if _, _, err := net.SplitHostPort(req.Target); err != nil {
		c.Errorf("Rejecting a person's connection to %q: %v", req.Target, err)
		_ = ch.Reject(ssh.ConnectionFailed, "the target isn't host:port")
		return
	}
	// resolved once: the dial goes only to the addresses checked here
	addrs, allowed, err := TunnelAllowedAddrs(c.configHolder.Client.TunnelAllowed, req.Target)
	if err != nil {
		c.Errorf("Could not check if remote is allowed: %v", err)
	}
	if !allowed {
		c.Errorf(`Rejecting %s's connection to %q based on "tunnel_allowed" config: %v`, req.Person, req.Target,
			c.configHolder.Client.TunnelAllowed)
		_ = ch.Reject(ssh.Prohibited, `not allowed with "tunnel_allowed" config`)
		return
	}
	stream, reqs, err := ch.Accept()
	if err != nil {
		c.Debugf("Failed to accept a person's connection: %s", err)
		return
	}
	go ssh.DiscardRequests(reqs)

	ctx, cancel := context.WithTimeout(context.Background(), connectSetupTimeout)
	raw := &resultFirst{Channel: stream, setup: ctx}
	inner, up, err := session.Accept(ctx, raw, session.AcceptOptions{
		Key:  c.deviceKey,
		ALPN: session.ALPNPerson,
		Check: func(fp string, h session.Hello) *session.Refused {
			if fp != personKey {
				return &session.Refused{Code: session.CodeWrongKey, Message: "the key isn't the one Procy named"}
			}
			if h.Target != req.Target {
				return &session.Refused{Code: session.CodeBadHello, Message: "the target differs from the one Procy asked for"}
			}
			return nil
		},
		Dial: func(ctx context.Context, _ string) (net.Conn, error) {
			return dialFirst(ctx, addrs) // the target equals req.Target (Check)
		},
	})
	raw.setupDone.Store(true)
	cancel()
	res := session.Result{OK: err == nil}
	if err != nil {
		var refused *session.Refused
		if errors.As(err, &refused) {
			res.Code = refused.Code
		} else {
			// TLS 1.3 with the person's key over procy-person/1 couldn't be set up.
			res.Code = session.CodeWrongKey
		}
		c.Errorf("%s's connection %s to %s failed: %v", req.Person, req.ConnectionID, req.Target, err)
	}
	payload, _ := json.Marshal(res)
	if _, err := stream.SendRequest(session.ResultRequest, false, payload); err != nil {
		c.Debugf("Could not send the result of connection %s: %v", req.ConnectionID, err)
	}
	if !res.OK {
		_ = stream.Close()
		return
	}
	upstream, ok := up.(session.Conn)
	if !ok {
		upstream = closeWriteless{up}
	}
	c.Infof("%s connected to %s (connection %s), encrypted to this device", req.Person, req.Target, req.ConnectionID)
	sent, received := session.Relay(inner, upstream)
	c.Debugf("Connection %s ended (to the target %d bytes, from it %d bytes)", req.ConnectionID, sent, received)
}

// dialFirst dials addrs in order and returns the first connection made, or the last error.
func dialFirst(ctx context.Context, addrs []string) (net.Conn, error) {
	d := net.Dialer{KeepAlive: connectDialKeepAlive}
	err := errors.New("no address to dial")
	for _, a := range addrs {
		var conn net.Conn
		if conn, err = d.DialContext(ctx, "tcp", a); err == nil {
			return conn, nil
		}
	}
	return nil, err
}

// resultFirst is the channel during the setup of a person's connection: a Close of the setup's own failure waits
// until the result has been sent; a Close because the setup ran out of time, or after the setup, is done at once.
type resultFirst struct {
	ssh.Channel
	setup     context.Context
	setupDone atomic.Bool
}

func (r *resultFirst) Close() error {
	if r.setup.Err() == nil && !r.setupDone.Load() {
		return nil
	}
	return r.Channel.Close()
}

// closeWriteless is a net.Conn without CloseWrite: ending its writing ends it.
type closeWriteless struct{ net.Conn }

func (c closeWriteless) CloseWrite() error { return c.Close() }
