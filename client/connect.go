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
	if req.ResumeOf != "" {
		c.handleAttachChannel(ch, req, personKey)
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
	opts := session.AcceptOptions{
		Key:    c.deviceKey,
		ALPN:   session.ALPNPerson,
		Check:  personCheck(personKey, req.Target),
		Links:  c.directLinks(),
		Report: c.reportPath(stream),
		Dial: func(ctx context.Context, _ string) (net.Conn, error) {
			return dialFirst(ctx, addrs) // the target equals req.Target (Check)
		},
	}
	if req.Resume && c.resume.holder != nil && c.resumeServer() != nil {
		// resumable only when the server routes attachments (it said so in its capabilities and in the channel)
		opts.Holder, opts.ConnectionID, opts.Person = c.resume.holder, req.ConnectionID, req.Person
		opts.Dial = func(ctx context.Context, _ string) (net.Conn, error) {
			conn, err := dialFirst(ctx, addrs)
			if err == nil {
				// before the person gets the answer, so before any attachment can come
				c.noteUpstream(req.ConnectionID, conn.RemoteAddr().String())
			}
			return conn, err
		}
	}
	inner, up, err := session.Accept(ctx, raw, opts)
	raw.setupDone.Store(true)
	cancel()
	resumable, _ := inner.(*session.Stream)
	if resumable == nil && opts.Holder != nil {
		c.forgetUpstream(req.ConnectionID)
	}
	res := session.Result{OK: err == nil, Resume: err == nil && resumable != nil}
	if err != nil {
		res.Code = resultCode(err)
		c.Errorf("%s's connection %s to %s failed: %v", req.Person, req.ConnectionID, req.Target, err)
	}
	c.sendResult(stream, req.ConnectionID, res)
	if !res.OK {
		_ = stream.Close()
		return
	}
	upstream, ok := up.(session.Conn)
	if !ok {
		upstream = closeWriteless{up}
	}
	how := ""
	if session.TrafficOf(inner).Path == session.PathDirect {
		how = ", directly"
	}
	if resumable != nil {
		how += ", resumable"
		c.resumeStarted(req.ConnectionID, resumable)
	}
	c.Infof("%s connected to %s (connection %s), encrypted to this device%s", req.Person, req.Target, req.ConnectionID, how)
	// A resumable stream's Read and Write wait while its path is broken, so Relay goes on until it ended.
	sent, received := session.Relay(inner, upstream)
	c.Debugf("Connection %s ended (to the target %d bytes, from it %d bytes)", req.ConnectionID, sent, received)
	if resumable != nil {
		c.resumeEnded(req.ConnectionID, resumable)
		st := resumable.Stats()
		c.Debugf("Connection %s: %d attachments, %d bytes sent again after a break", req.ConnectionID, st.Attachments,
			st.Resent)
	}
}

// resumeUnknown is the rejection of an attachment channel whose stream isn't held (for this person and target); the
// server tells the person resume_unknown.
const resumeUnknown = "procy-resume: unknown"

// handleAttachChannel is an attachment channel: a person continues the resumable stream req.ResumeOf after its path
// broke. Before the channel is accepted, the stream must be held for the same person key and target, and
// tunnel_allowed must still allow it. Nothing is dialed: the stream has its target's connection.
func (c *Client) handleAttachChannel(ch ssh.NewChannel, req session.ChannelRequest, personKey string) {
	if c.resume.streams == nil {
		c.Errorf("Rejecting %s's continuation of connection %s: resumable connections are off", req.Person, req.ResumeOf)
		_ = ch.Reject(ssh.ConnectionFailed, resumeUnknown)
		return
	}
	heldKey, heldTarget, ok := c.resume.streams.Find(req.ResumeOf)
	if !ok || heldKey != personKey || heldTarget != req.Target {
		c.Errorf("Rejecting %s's continuation of connection %s: not held for this person and target", req.Person,
			req.ResumeOf)
		_ = ch.Reject(ssh.ConnectionFailed, resumeUnknown)
		return
	}
	if c.resume.streams.Ended(req.ResumeOf) {
		// only the end marker is left, nothing of the target: AcceptAttach answers resume_closed to its person
		c.acceptAttach(ch, req, personKey)
		return
	}
	// tunnel_allowed against the address the stream is connected to: no lookup, which may fail for a moment after a
	// break of the network. Its rules name addresses and ports only, and change only with a restart.
	upstream, known := c.upstreamOf(req.ResumeOf)
	if !known {
		c.Errorf("Rejecting %s's continuation of connection %s: its target's address isn't known", req.Person,
			req.ResumeOf)
		_ = ch.Reject(ssh.ConnectionFailed, resumeUnknown)
		return
	}
	allowed, err := upstreamAllowed(c.configHolder.Client.TunnelAllowed, upstream, req.Target)
	if !allowed {
		c.Errorf(`Rejecting %s's continuation of connection %s to %q (%s) based on "tunnel_allowed" config: %v (%v)`,
			req.Person, req.ResumeOf, req.Target, upstream, c.configHolder.Client.TunnelAllowed, err)
		if err == nil { // clearly not allowed; else the stream stays until its hold time
			c.resume.streams.Drop(req.ResumeOf, "not_allowed")
		}
		_ = ch.Reject(ssh.Prohibited, `not allowed with "tunnel_allowed" config`)
		return
	}
	c.acceptAttach(ch, req, personKey)
}

// acceptAttach accepts an attachment channel that passed the checks, and hands it to the held stream.
func (c *Client) acceptAttach(ch ssh.NewChannel, req session.ChannelRequest, personKey string) {
	stream, reqs, err := ch.Accept()
	if err != nil {
		c.Debugf("Failed to accept a person's continuation: %s", err)
		return
	}
	go ssh.DiscardRequests(reqs)

	ctx, cancel := context.WithTimeout(context.Background(), connectSetupTimeout)
	raw := &resultFirst{Channel: stream, setup: ctx}
	err = session.AcceptAttach(ctx, raw, session.AcceptOptions{
		Key:          c.deviceKey,
		ALPN:         session.ALPNPerson,
		Check:        personCheck(personKey, req.Target),
		Holder:       c.resume.holder,
		ConnectionID: req.ResumeOf,
		Person:       req.Person,
		Links:        c.directLinks(),
		Report:       c.reportPath(stream),
	}, req.ResumeOf)
	raw.setupDone.Store(true)
	cancel()
	res := session.Result{OK: err == nil, Resume: err == nil}
	if err != nil {
		res.Code = resultCode(err)
		c.Errorf("%s's continuation %s of connection %s to %s failed: %v", req.Person, req.ConnectionID, req.ResumeOf,
			req.Target, err)
	}
	c.sendResult(stream, req.ConnectionID, res)
	if !res.OK {
		_ = stream.Close()
		return
	}
	c.Infof("%s continued connection %s to %s (connection %s)", req.Person, req.ResumeOf, req.Target, req.ConnectionID)
	c.resumeStarted(req.ResumeOf, nil)
}

// personCheck is AcceptOptions.Check: the proven key is the person's that the server named, and the target inside
// TLS is the channel's.
func personCheck(personKey, target string) func(fp string, h session.Hello) *session.Refused {
	return func(fp string, h session.Hello) *session.Refused {
		if fp != personKey {
			return &session.Refused{Code: session.CodeWrongKey, Message: "the key isn't the one Procy named"}
		}
		if h.Target != target {
			return &session.Refused{Code: session.CodeBadHello, Message: "the target differs from the one Procy asked for"}
		}
		return nil
	}
}

// resultCode is Result.Code of a failed setup.
func resultCode(err error) string {
	var refused *session.Refused
	if errors.As(err, &refused) {
		return refused.Code
	}
	// TLS 1.3 with the person's key over procy-person/1 couldn't be set up.
	return session.CodeWrongKey
}

func (c *Client) sendResult(stream ssh.Channel, connectionID string, res session.Result) {
	payload, _ := json.Marshal(res)
	if _, err := stream.SendRequest(session.ResultRequest, false, payload); err != nil {
		c.Debugf("Could not send the result of connection %s: %v", connectionID, err)
	}
}

// reportPath tells the server on the connection's channel how its bytes go (session.PathRequest).
func (c *Client) reportPath(stream ssh.Channel) func(session.PathReport) {
	return func(r session.PathReport) {
		payload, _ := json.Marshal(r)
		if _, err := stream.SendRequest(session.PathRequest, false, payload); err != nil {
			c.Debugf("Could not send how a connection goes: %v", err)
		}
	}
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
