// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testKey(t *testing.T) Key {
	t.Helper()
	k, err := LoadOrCreateKey(filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// datedKey is a key whose certificate is valid only from notBefore to notAfter.
func datedKey(t *testing.T, notBefore, notAfter time.Time) Key {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "old"},
		NotBefore: notBefore, NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return Key{&keyData{fingerprint: fingerprintOfSPKI(spki),
		cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}}}
}

// rawOnly hides everything but Read, Write and Close (no deadlines, no CloseWrite), as an SSH channel or a
// websocket would be, and records what passes and whether it was closed.
type rawOnly struct {
	rwc    io.ReadWriteCloser
	mu     sync.Mutex
	seen   bytes.Buffer
	closed atomic.Bool
}

func (r *rawOnly) Read(p []byte) (int, error) {
	n, err := r.rwc.Read(p)
	r.mu.Lock()
	r.seen.Write(p[:n])
	r.mu.Unlock()
	return n, err
}

func (r *rawOnly) Write(p []byte) (int, error) {
	r.mu.Lock()
	r.seen.Write(p)
	r.mu.Unlock()
	return r.rwc.Write(p)
}

func (r *rawOnly) Close() error { r.closed.Store(true); return r.rwc.Close() }

func (r *rawOnly) saw(b []byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return bytes.Contains(r.seen.Bytes(), b)
}

// rawPair is a connected pair over loopback TCP: buffered as an SSH channel or a websocket is (net.Pipe isn't, and
// TLS 1.3's flights would block each other on it).
func rawPair(t *testing.T) (*rawOnly, *rawOnly) {
	a, b := tcpPair(t)
	return &rawOnly{rwc: a}, &rawOnly{rwc: b}
}

// echoServer answers every connection with what it receives, and ends its writing when the reading ends.
func echoServer(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
				_ = c.(*net.TCPConn).CloseWrite()
			}()
		}
	}()
	return l.Addr().String()
}

type device struct {
	key     Key
	alpn    string
	check   func(fp string, h Hello) *Refused
	dial    func(ctx context.Context, target string) (net.Conn, error)
	dials   atomic.Int32
	gotFP   string
	gotHelo Hello
}

func (d *device) options() AcceptOptions {
	alpn := d.alpn
	if alpn == "" {
		alpn = ALPNPerson
	}
	return AcceptOptions{Key: d.key, ALPN: alpn,
		Check: func(fp string, h Hello) *Refused {
			d.gotFP, d.gotHelo = fp, h
			if d.check != nil {
				return d.check(fp, h)
			}
			return nil
		},
		Dial: func(ctx context.Context, target string) (net.Conn, error) {
			d.dials.Add(1)
			if d.dial != nil {
				return d.dial(ctx, target)
			}
			var nd net.Dialer
			return nd.DialContext(ctx, "tcp", target)
		}}
}

type accepted struct {
	inner Conn
	up    net.Conn
	err   error
}

// startAccept runs Accept on raw and relays when it succeeds.
func startAccept(ctx context.Context, raw io.ReadWriteCloser, o AcceptOptions) <-chan accepted {
	ch := make(chan accepted, 1)
	go func() {
		inner, up, err := Accept(ctx, raw, o)
		ch <- accepted{inner, up, err}
		if err == nil {
			Relay(inner, up.(Conn))
		}
	}()
	return ch
}

func refusedCode(err error) string {
	var r *Refused
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}

func TestSession(t *testing.T) {
	target := echoServer(t)
	person, devKey := testKey(t), testKey(t)
	pRaw, dRaw := rawPair(t)
	d := &device{key: devKey}
	acc := startAccept(t.Context(), dRaw, d.options())
	c, err := Dial(t.Context(), pRaw, DialOptions{Key: person, PeerKey: devKey.Fingerprint(), ALPN: ALPNPerson,
		Hello: Hello{Target: target}})
	if err != nil {
		t.Fatal(err)
	}
	if a := <-acc; a.err != nil {
		t.Fatal(a.err)
	}
	if d.gotFP != person.Fingerprint() || d.gotHelo.Target != target {
		t.Errorf("Check got %q %+v", d.gotFP, d.gotHelo)
	}
	marker := bytes.Repeat([]byte("INVOICE-MARKER "), 1000)
	go func() {
		_, _ = c.Write(marker)
		_ = c.CloseWrite()
	}()
	got, err := io.ReadAll(c)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, marker) {
		t.Errorf("echo: %d bytes, want %d", len(got), len(marker))
	}
	c.Close()
	if pRaw.saw([]byte("INVOICE-MARKER")) || dRaw.saw([]byte("INVOICE-MARKER")) {
		t.Error("the marker is readable in the channel")
	}
	if pRaw.saw([]byte(target)) {
		t.Error("the target is readable in the channel")
	}
}

func TestWrongDeviceKey(t *testing.T) {
	pRaw, dRaw := rawPair(t)
	d := &device{key: testKey(t)}
	acc := startAccept(t.Context(), dRaw, d.options())
	_, err := Dial(t.Context(), pRaw, DialOptions{Key: testKey(t), PeerKey: testKey(t).Fingerprint(),
		ALPN: ALPNPerson, Hello: Hello{Target: "127.0.0.1:22"}})
	if refusedCode(err) != CodeWrongKey {
		t.Fatalf("Dial: %v, want %s", err, CodeWrongKey)
	}
	if a := <-acc; a.err == nil {
		t.Error("Accept: no error")
	}
	if d.dials.Load() != 0 {
		t.Error("the device dialed")
	}
}

func TestWrongPersonKey(t *testing.T) {
	named := testKey(t).Fingerprint()
	pRaw, dRaw := rawPair(t)
	d := &device{key: testKey(t), check: func(fp string, _ Hello) *Refused {
		if fp != named {
			return &Refused{Code: CodeWrongKey}
		}
		return nil
	}}
	acc := startAccept(t.Context(), dRaw, d.options())
	_, err := Dial(t.Context(), pRaw, DialOptions{Key: testKey(t), PeerKey: d.key.Fingerprint(),
		ALPN: ALPNPerson, Hello: Hello{Target: "127.0.0.1:22"}})
	if refusedCode(err) != CodeWrongKey {
		t.Fatalf("Dial: %v, want %s", err, CodeWrongKey)
	}
	if a := <-acc; refusedCode(a.err) != CodeWrongKey {
		t.Errorf("Accept: %v", a.err)
	}
	if d.dials.Load() != 0 {
		t.Error("the device dialed")
	}
}

func TestDoorALPNRefused(t *testing.T) {
	for name, protos := range map[string][]string{"door": {ALPNDoor}, "none": nil, "both": {ALPNDoor, "x"}} {
		t.Run(name, func(t *testing.T) {
			pRaw, dRaw := rawPair(t)
			d := &device{key: testKey(t)}
			acc := startAccept(t.Context(), dRaw, d.options())
			tc := tls.Client(netConn(pRaw), &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, // #nosec G402 -- the test
				NextProtos: protos, Certificates: []tls.Certificate{testKey(t).Certificate()}})
			err := tc.HandshakeContext(t.Context())
			if err == nil {
				err = writeMessage(tc, Hello{Target: "127.0.0.1:22"})
			}
			if err == nil {
				var a Answer
				err = readMessage(tc, &a)
			}
			if err == nil {
				t.Error("the session went on")
			}
			if a := <-acc; a.err == nil {
				t.Error("Accept: no error")
			}
			if d.dials.Load() != 0 {
				t.Error("the device dialed")
			}
		})
	}
	// And the person's side never takes a device that speaks for doors.
	pRaw, dRaw := rawPair(t)
	d := &device{key: testKey(t), alpn: ALPNDoor}
	acc := startAccept(t.Context(), dRaw, d.options())
	if _, err := Dial(t.Context(), pRaw, DialOptions{Key: testKey(t), PeerKey: d.key.Fingerprint(), ALPN: ALPNPerson,
		Hello: Hello{Target: "127.0.0.1:22"}}); err == nil {
		t.Error("Dial to a door: no error")
	}
	<-acc
	if d.dials.Load() != 0 {
		t.Error("the device dialed")
	}
}

func TestOtherTarget(t *testing.T) {
	pRaw, dRaw := rawPair(t)
	d := &device{key: testKey(t), check: func(_ string, h Hello) *Refused {
		if h.Target != "127.0.0.1:22" {
			return &Refused{Code: CodeBadHello, Message: "the target differs"}
		}
		return nil
	}}
	acc := startAccept(t.Context(), dRaw, d.options())
	_, err := Dial(t.Context(), pRaw, DialOptions{Key: testKey(t), PeerKey: d.key.Fingerprint(), ALPN: ALPNPerson,
		Hello: Hello{Target: "127.0.0.1:80"}})
	if refusedCode(err) != CodeBadHello {
		t.Fatalf("Dial: %v", err)
	}
	<-acc
	if d.dials.Load() != 0 {
		t.Error("the device dialed")
	}
}

// personClient is the person's side by hand, for tests that misbehave.
func personClient(t *testing.T, raw io.ReadWriteCloser, cfg func(*tls.Config)) *tls.Conn {
	t.Helper()
	c := &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, NextProtos: []string{ALPNPerson}, // #nosec G402 -- the test
		Certificates: []tls.Certificate{testKey(t).Certificate()}}
	if cfg != nil {
		cfg(c)
	}
	return tls.Client(netConn(raw), c)
}

func TestNoDataBeforeAnswer(t *testing.T) {
	pRaw, dRaw := rawPair(t)
	release := make(chan struct{})
	upDevice, upTarget := net.Pipe()
	d := &device{key: testKey(t), dial: func(context.Context, string) (net.Conn, error) {
		<-release
		return upDevice, nil
	}}
	accCh := make(chan accepted, 1)
	go func() {
		inner, up, err := Accept(t.Context(), dRaw, d.options())
		accCh <- accepted{inner, up, err}
	}()
	tc := personClient(t, pRaw, nil)
	if err := tc.HandshakeContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	hello, _ := encodeMessage(Hello{Target: "127.0.0.1:22"})
	if _, err := tc.Write(append(hello, "EXTRA"...)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	select {
	case <-accCh:
		t.Fatal("Accept returned before the dial")
	default:
	}
	close(release)
	go func() {
		var a Answer
		_ = readMessage(tc, &a)
	}()
	a := <-accCh
	if a.err != nil {
		t.Fatal(a.err)
	}
	defer upTarget.Close()
	got := make([]byte, 5)
	if _, err := io.ReadFull(a.inner, got); err != nil || string(got) != "EXTRA" {
		t.Errorf("after the hello: %q, %v", got, err)
	}
}

func TestTargetUnreachable(t *testing.T) {
	defer func(d time.Duration) { dialTimeout = d }(dialTimeout)
	dialTimeout = 200 * time.Millisecond
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := l.Addr().String()
	l.Close()
	for name, dial := range map[string]func(ctx context.Context, target string) (net.Conn, error){
		"timeout": func(ctx context.Context, _ string) (net.Conn, error) { <-ctx.Done(); return nil, ctx.Err() },
		"refused": nil,
	} {
		t.Run(name, func(t *testing.T) {
			pRaw, dRaw := rawPair(t)
			d := &device{key: testKey(t), dial: dial}
			acc := startAccept(t.Context(), dRaw, d.options())
			start := time.Now()
			_, err := Dial(t.Context(), pRaw, DialOptions{Key: testKey(t), PeerKey: d.key.Fingerprint(),
				ALPN: ALPNPerson, Hello: Hello{Target: closedPort}})
			if refusedCode(err) != CodeUnreachable {
				t.Fatalf("Dial: %v", err)
			}
			if time.Since(start) > 2*time.Second {
				t.Errorf("took %v", time.Since(start))
			}
			if a := <-acc; refusedCode(a.err) != CodeUnreachable {
				t.Errorf("Accept: %v", a.err)
			}
		})
	}
}

func TestWrongClock(t *testing.T) {
	target := echoServer(t)
	expired := datedKey(t, time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC))
	future := datedKey(t, time.Date(2090, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC))
	for name, keys := range map[string][2]Key{"person expired": {expired, future}, "device expired": {future, expired}} {
		t.Run(name, func(t *testing.T) {
			pRaw, dRaw := rawPair(t)
			d := &device{key: keys[1]}
			acc := startAccept(t.Context(), dRaw, d.options())
			c, err := Dial(t.Context(), pRaw, DialOptions{Key: keys[0], PeerKey: keys[1].Fingerprint(),
				ALPN: ALPNPerson, Hello: Hello{Target: target}})
			if err != nil {
				t.Fatal(err)
			}
			<-acc
			c.Close()
		})
	}
}

type recordingCache struct{ puts atomic.Int32 }

func (c *recordingCache) Get(string) (*tls.ClientSessionState, bool) { return nil, false }
func (c *recordingCache) Put(_ string, s *tls.ClientSessionState) {
	if s != nil {
		c.puts.Add(1)
	}
}

func TestTLS13Only(t *testing.T) {
	t.Run("TLS 1.2", func(t *testing.T) {
		pRaw, dRaw := rawPair(t)
		d := &device{key: testKey(t)}
		acc := startAccept(t.Context(), dRaw, d.options())
		tc := personClient(t, pRaw, func(c *tls.Config) {
			c.MinVersion, c.MaxVersion = tls.VersionTLS12, tls.VersionTLS12
		})
		if err := tc.HandshakeContext(t.Context()); err == nil {
			t.Error("TLS 1.2 handshake succeeded")
		}
		if a := <-acc; a.err == nil {
			t.Error("Accept: no error")
		}
		if d.dials.Load() != 0 {
			t.Error("the device dialed")
		}
	})
	t.Run("no tickets", func(t *testing.T) {
		target := echoServer(t)
		pRaw, dRaw := rawPair(t)
		d := &device{key: testKey(t)}
		acc := startAccept(t.Context(), dRaw, d.options())
		cache := &recordingCache{}
		tc := personClient(t, pRaw, func(c *tls.Config) { c.ClientSessionCache = cache })
		if err := tc.HandshakeContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := writeMessage(tc, Hello{Target: target}); err != nil {
			t.Fatal(err)
		}
		var a Answer
		if err := readMessage(tc, &a); err != nil || !a.OK {
			t.Fatalf("answer %+v, %v", a, err)
		}
		<-acc
		if _, err := tc.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 1)
		if _, err := io.ReadFull(tc, b); err != nil {
			t.Fatal(err)
		}
		if cache.puts.Load() != 0 {
			t.Error("the device sent a session ticket")
		}
		tc.Close()
	})
}

func TestOversizedMessage(t *testing.T) {
	tooLong := make([]byte, 2+MaxMessage+1)
	binary.BigEndian.PutUint16(tooLong, MaxMessage+1)
	copy(tooLong[2:], `{"target":"`)
	t.Run("hello", func(t *testing.T) {
		pRaw, dRaw := rawPair(t)
		d := &device{key: testKey(t)}
		acc := startAccept(t.Context(), dRaw, d.options())
		tc := personClient(t, pRaw, nil)
		if err := tc.HandshakeContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		go func() { _, _ = tc.Write(tooLong); _, _ = io.Copy(io.Discard, tc) }()
		select {
		case a := <-acc:
			if a.err == nil {
				t.Error("Accept: no error")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Accept didn't end")
		}
		if d.dials.Load() != 0 {
			t.Error("the device dialed")
		}
	})
	t.Run("answer", func(t *testing.T) {
		pRaw, dRaw := rawPair(t)
		devKey := testKey(t)
		go func() {
			ts := tls.Server(netConn(dRaw), &tls.Config{MinVersion: tls.VersionTLS13, NextProtos: []string{ALPNPerson},
				ClientAuth: tls.RequireAnyClientCert, Certificates: []tls.Certificate{devKey.Certificate()}})
			var h Hello
			if readMessage(ts, &h) == nil {
				_, _ = ts.Write(tooLong)
			}
			_, _ = io.Copy(io.Discard, ts)
		}()
		done := make(chan error, 1)
		go func() {
			_, err := Dial(t.Context(), pRaw, DialOptions{Key: testKey(t), PeerKey: devKey.Fingerprint(),
				ALPN: ALPNPerson, Hello: Hello{Target: "127.0.0.1:22"}})
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Error("Dial: no error")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Dial didn't end")
		}
	})
}

func TestContextEndsSetup(t *testing.T) {
	t.Run("Dial", func(t *testing.T) {
		pRaw, silent := rawPair(t)
		defer silent.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := Dial(ctx, pRaw, DialOptions{Key: testKey(t), PeerKey: testKey(t).Fingerprint(), ALPN: ALPNPerson,
			Hello: Hello{Target: "127.0.0.1:22"}})
		if err == nil || time.Since(start) > 1100*time.Millisecond {
			t.Errorf("Dial: %v after %v", err, time.Since(start))
		}
		if !pRaw.closed.Load() {
			t.Error("raw wasn't closed")
		}
	})
	t.Run("Accept", func(t *testing.T) {
		silent, dRaw := rawPair(t)
		defer silent.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		d := &device{key: testKey(t)}
		start := time.Now()
		_, _, err := Accept(ctx, dRaw, d.options())
		if err == nil || time.Since(start) > 1100*time.Millisecond {
			t.Errorf("Accept: %v after %v", err, time.Since(start))
		}
		if !dRaw.closed.Load() {
			t.Error("raw wasn't closed")
		}
	})
	t.Run("not afterwards", func(t *testing.T) {
		target := echoServer(t)
		pRaw, dRaw := rawPair(t)
		ctx, cancel := context.WithCancel(t.Context())
		d := &device{key: testKey(t)}
		acc := startAccept(ctx, dRaw, d.options())
		c, err := Dial(ctx, pRaw, DialOptions{Key: testKey(t), PeerKey: d.key.Fingerprint(), ALPN: ALPNPerson,
			Hello: Hello{Target: target}})
		if err != nil {
			t.Fatal(err)
		}
		<-acc
		cancel()
		time.Sleep(50 * time.Millisecond)
		if pRaw.closed.Load() || dRaw.closed.Load() {
			t.Fatal("raw closed after the setup")
		}
		if _, err := c.Write([]byte("ping")); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 4)
		if _, err := io.ReadFull(c, b); err != nil || string(b) != "ping" {
			t.Errorf("%q %v", b, err)
		}
		c.Close()
	})
}
