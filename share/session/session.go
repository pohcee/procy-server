// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// maxHoldSeconds bounds the hold a device may announce (a day).
const maxHoldSeconds = 86400

// dialTimeout bounds the device's dial of the target.
var dialTimeout = 10 * time.Second

// maxReasonLen bounds the message of an answer, so that it always fits in MaxMessage.
const maxReasonLen = 1024

// tlsConn is the inner connection. Close closes raw first, so that it never waits for a peer that doesn't read.
type tlsConn struct {
	*tls.Conn
	raw io.Closer
}

func (c *tlsConn) Close() error {
	err := c.raw.Close()
	_ = c.Conn.Close()
	return err
}

func baseConfig(k Key, alpn string) *tls.Config {
	return &tls.Config{
		MinVersion:             tls.VersionTLS13,
		MaxVersion:             tls.VersionTLS13,
		Certificates:           []tls.Certificate{k.Certificate()},
		NextProtos:             []string{alpn},
		SessionTicketsDisabled: true,
		// Each side pins the other's key, in VerifyConnection (Dial) or Check (Accept); certificate chains and
		// dates mean nothing here.
		InsecureSkipVerify: true, // #nosec G402 -- pinned by fingerprint
	}
}

// setupFailed closes raw and returns err, or the context's error if ctx ended during the setup (a refusal stays a
// refusal).
func setupFailed(ctx context.Context, raw io.Closer, err error) error {
	_ = raw.Close()
	var r *Refused
	if !errors.As(err, &r) && ctx.Err() != nil {
		return fmt.Errorf("session setup: %w (%v)", ctx.Err(), err)
	}
	return err
}

// Dial is the person's side: a TLS client over raw. It returns when the device has connected to the target; a
// refusal is a *Refused. raw has no deadlines; Dial closes it when ctx ends during the setup, and not afterwards. If
// Dial fails, raw is closed. With o.Resume it offers resuming (if the budget allows) and returns a *Stream when the
// device agreed.
func Dial(ctx context.Context, raw io.ReadWriteCloser, o DialOptions) (Conn, error) {
	peer, err := ParseFingerprint(o.PeerKey)
	if err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("the device key: %w", err)
	}
	if o.Key.isZero() || o.ALPN == "" {
		_ = raw.Close()
		return nil, errors.New("session: Dial needs a key and an ALPN protocol")
	}
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	tc, err := clientHandshake(ctx, raw, o, peer)
	if err != nil {
		return nil, setupFailed(ctx, raw, err)
	}
	hello := o.Hello
	hello.Resume, hello.Direct = nil, o.helloDirect()
	budget := o.Budget
	if budget == nil {
		budget = defaultDialBudget
	}
	var recvInit int64
	if o.Resume {
		var ok bool
		if recvInit, ok = reserve(budget, normWindow(o.Window)); ok {
			hello.Resume = &ResumeHello{Offer: true, Window: int(recvInit)}
		}
	}
	unreserve := func() {
		if hello.Resume != nil {
			budget.release(MinWindow + recvInit)
			hello.Resume = nil
		}
	}
	if err := writeMessage(tc, hello); err != nil {
		unreserve()
		return nil, setupFailed(ctx, raw, err)
	}
	var a Answer
	if err := readMessage(tc, &a); err != nil {
		unreserve()
		return nil, setupFailed(ctx, raw, fmt.Errorf("the device's answer: %w", err))
	}
	if !a.OK {
		unreserve()
		if a.Code == "" {
			a.Code = "refused"
		}
		return nil, setupFailed(ctx, raw, &Refused{Code: a.Code, Message: a.Message})
	}
	if a.Resume != nil && (hello.Resume == nil || a.Resume.ID == "" || len(a.Resume.ID) > maxIDLen || a.Resume.Hold < 0 || a.Resume.Hold > maxHoldSeconds) {
		unreserve()
		return nil, setupFailed(ctx, raw, errors.New("the device's answer has a resume that wasn't offered or can't be used"))
	}
	inner, err := o.dialPath(ctx, tc, raw, hello.Direct, a.Direct)
	if err != nil {
		unreserve()
		return nil, setupFailed(ctx, raw, err)
	}
	if !stop() {
		unreserve()
		_ = inner.Close()
		return nil, setupFailed(ctx, raw, ctx.Err())
	}
	if a.Resume == nil {
		unreserve()
		return inner, nil
	}
	s := newStream(streamConfig{budget: budget, maxAhead: o.Window, person: true, hold: time.Duration(a.Resume.Hold) * time.Second,
		id: a.Resume.ID, target: hello.Target, recvInit: recvInit, peerLimit: firstLimit(a.Resume.Window)})
	s.epoch = 1
	s.mu.Lock()
	err = s.attachLocked(inner, 0)
	s.mu.Unlock()
	if err != nil {
		_ = inner.Close()
		return nil, err
	}
	return s, nil
}

// Accept is the device's side: a TLS server that requires a client certificate. o.Check gets the proven
// fingerprint and the hello; o.Dial is called only if it returns nil, with at most 10 s. A refusal is answered to
// the person and returned as a *Refused; a handshake that fails is another error. raw has no deadlines; Accept
// closes it when ctx ends during the setup, and not afterwards. If Accept fails, raw is closed.
func Accept(ctx context.Context, raw io.ReadWriteCloser, o AcceptOptions) (inner Conn, upstream net.Conn, err error) {
	if o.Key.isZero() || o.ALPN == "" || o.Check == nil || o.Dial == nil {
		_ = raw.Close()
		return nil, nil, errors.New("session: Accept needs a key, an ALPN protocol, Check and Dial")
	}
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	tc, err := serverHandshake(ctx, raw, o)
	if err != nil {
		return nil, nil, setupFailed(ctx, raw, err)
	}
	refuse := func(r *Refused) (Conn, net.Conn, error) {
		if len(r.Message) > maxReasonLen {
			r.Message = r.Message[:maxReasonLen]
		}
		_ = writeMessage(tc, Answer{Code: r.Code, Message: r.Message})
		return nil, nil, setupFailed(ctx, raw, r)
	}
	fp := FingerprintOf(tc.ConnectionState().PeerCertificates[0])
	var h Hello
	if err := readMessage(tc, &h); err != nil {
		var bad errBadMessage
		if errors.As(err, &bad) {
			return refuse(&Refused{Code: CodeBadHello, Message: "the hello can't be read"})
		}
		return nil, nil, setupFailed(ctx, raw, err)
	}
	if h.Resume != nil && !h.Resume.Offer {
		return refuse(&Refused{Code: CodeBadHello, Message: "an attachment on a new connection"})
	}
	if r := o.Check(fp, h); r != nil {
		return refuse(r)
	}
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	up, err := o.Dial(dctx, h.Target)
	cancel()
	if err != nil {
		return refuse(&Refused{Code: CodeUnreachable, Message: fmt.Sprintf("the device can't reach %s: %v", h.Target, err)})
	}
	var s *Stream
	var ra *ResumeAnswer
	if h.Resume != nil && o.Holder != nil {
		s, ra = o.Holder.open(o.ConnectionID, o.Person, fp, h.Target, h.Resume.Window)
	}
	fail := func(err error) (Conn, net.Conn, error) {
		_ = up.Close()
		if s != nil {
			s.Abort()
		}
		return nil, nil, setupFailed(ctx, raw, err)
	}
	da, direct := o.answerDirect(fp, h.Direct)
	if err := writeMessage(tc, Answer{OK: true, Resume: ra, Direct: da}); err != nil {
		direct.done()
		return fail(err)
	}
	conn, err := direct.acceptPath(ctx, &tlsConn{Conn: tc, raw: raw})
	if err != nil {
		return fail(err)
	}
	if !stop() {
		_ = conn.Close()
		return fail(ctx.Err())
	}
	if s == nil {
		return conn, up, nil
	}
	s.attachMu.Lock()
	s.mu.Lock()
	if s.epoch > 1 || s.att != nil { // the person reattached already (this answer took long): the newer one carries it
		s.mu.Unlock()
		s.attachMu.Unlock()
		_ = conn.Close()
		return s, up, nil
	}
	err = s.attachLocked(conn, 0)
	s.mu.Unlock()
	s.attachMu.Unlock()
	if err != nil {
		return fail(err)
	}
	return s, up, nil
}
