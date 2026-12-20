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
// Dial fails, raw is closed.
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
	conf := baseConfig(o.Key, o.ALPN)
	conf.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 || FingerprintOf(cs.PeerCertificates[0]) != peer {
			return &Refused{Code: CodeWrongKey, Message: "the device's key isn't the one Procy named"}
		}
		if cs.NegotiatedProtocol != o.ALPN {
			return fmt.Errorf("the device speaks %q, not %q", cs.NegotiatedProtocol, o.ALPN)
		}
		return nil
	}
	tc := tls.Client(netConn(raw), conf)
	if err := tc.HandshakeContext(ctx); err != nil {
		return nil, setupFailed(ctx, raw, err)
	}
	if err := writeMessage(tc, o.Hello); err != nil {
		return nil, setupFailed(ctx, raw, err)
	}
	var a Answer
	if err := readMessage(tc, &a); err != nil {
		return nil, setupFailed(ctx, raw, fmt.Errorf("the device's answer: %w", err))
	}
	if !a.OK {
		if a.Code == "" {
			a.Code = "refused"
		}
		return nil, setupFailed(ctx, raw, &Refused{Code: a.Code, Message: a.Message})
	}
	if !stop() {
		return nil, setupFailed(ctx, raw, ctx.Err())
	}
	return &tlsConn{Conn: tc, raw: raw}, nil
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
	conf := baseConfig(o.Key, o.ALPN)
	conf.ClientAuth = tls.RequireAnyClientCert
	conf.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("no certificate")
		}
		if cs.NegotiatedProtocol != o.ALPN {
			return fmt.Errorf("the peer speaks %q, not %q", cs.NegotiatedProtocol, o.ALPN)
		}
		return nil
	}
	tc := tls.Server(netConn(raw), conf)
	if err := tc.HandshakeContext(ctx); err != nil {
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
	if r := o.Check(fp, h); r != nil {
		return refuse(r)
	}
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	up, err := o.Dial(dctx, h.Target)
	cancel()
	if err != nil {
		return refuse(&Refused{Code: CodeUnreachable, Message: fmt.Sprintf("the device can't reach %s: %v", h.Target, err)})
	}
	if err := writeMessage(tc, Answer{OK: true}); err != nil {
		_ = up.Close()
		return nil, nil, setupFailed(ctx, raw, err)
	}
	if !stop() {
		_ = up.Close()
		return nil, nil, setupFailed(ctx, raw, ctx.Err())
	}
	return &tlsConn{Conn: tc, raw: raw}, up, nil
}
