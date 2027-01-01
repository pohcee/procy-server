// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// fakeNet is what lies between two fakeLinks: TCP on loopback.
type fakeNet struct {
	mu      sync.Mutex
	streams map[string]chan Conn // by ticket
	open    []Conn
	links   map[string]string // the answering side's name for a link, and whose it is
}

func newFakeNet() *fakeNet {
	return &fakeNet{streams: map[string]chan Conn{}, links: map[string]string{}}
}

type fakeLinks struct {
	net                                  *fakeNet
	link                                 string // of the dialing side
	offers                               int
	failed, noOffer, noConnect, noAnswer bool
	unlucky                              bool
	answerCode                           string
}

func (l *fakeLinks) Link(string) string { return l.link }
func (l *fakeLinks) Busy(string) bool   { return l.failed }
func (l *fakeLinks) Failed(string) bool { return l.unlucky }
func (l *fakeLinks) Offer(context.Context, string) (string, []string, error) {
	l.offers++
	if l.noOffer {
		return "", nil, errors.New("no network")
	}
	return "new", []string{"offer"}, nil
}
func (l *fakeLinks) Connect(ctx context.Context, _ string, _ []string) error {
	if l.noConnect {
		<-ctx.Done()
		return ctx.Err()
	}
	l.link = "new"
	return nil
}
func (l *fakeLinks) Open(_ context.Context, _, ticket string) (Conn, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer ln.Close()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		return nil, err
	}
	o, err := ln.Accept()
	if err != nil {
		return nil, err
	}
	l.net.mu.Lock()
	defer l.net.mu.Unlock()
	ch := l.net.streams[ticket]
	if ch == nil {
		return nil, errors.New("nobody expects it")
	}
	ch <- o.(*net.TCPConn)
	l.net.open = append(l.net.open, c.(*net.TCPConn), o.(*net.TCPConn))
	return c.(*net.TCPConn), nil
}
func (l *fakeLinks) Has(peer, link string) bool {
	l.net.mu.Lock()
	defer l.net.mu.Unlock()
	return l.net.links[link] == peer
}
func (l *fakeLinks) Answer(_ context.Context, peer, link string, _ []string) ([]string, error) {
	if l.answerCode != "" {
		return nil, &NoDirectError{l.answerCode}
	}
	l.net.mu.Lock()
	defer l.net.mu.Unlock()
	l.net.links[link] = peer
	return []string{"answer"}, nil
}
func (l *fakeLinks) Expect(ticket string) (func(context.Context) (Conn, error), func()) {
	ch := make(chan Conn, 1)
	l.net.mu.Lock()
	l.net.streams[ticket] = ch
	l.net.mu.Unlock()
	return func(ctx context.Context) (Conn, error) {
			select {
			case c := <-ch:
				return c, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}, func() {
			l.net.mu.Lock()
			delete(l.net.streams, ticket)
			l.net.mu.Unlock()
		}
}

// cutDirect breaks every direct stream.
func (n *fakeNet) cutDirect() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, c := range n.open {
		_ = c.(*net.TCPConn).SetLinger(0)
		_ = c.Close()
	}
	n.open = nil
}

// counted is a transport that counts what it carries.
type counted struct {
	net.Conn
	mu sync.Mutex
	n  int
}

func (c *counted) Write(p []byte) (int, error) {
	c.mu.Lock()
	c.n += len(p)
	c.mu.Unlock()
	return c.Conn.Write(p)
}

func (c *counted) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

type directPair struct {
	person, device Conn
	target         net.Conn // the target's end
	relay          *counted // the person's end of the way through the server
	server         net.Conn // the device's end
	personKey, key Key
	holder         *Holder
}

// The same two ends each time: a link belongs to them.
var (
	directKeys     [2]Key
	directKeysOnce sync.Once
)

func directTCP(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	a, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	return a, b
}

func (p *directPair) accept(o AcceptOptions) AcceptOptions {
	o.Key, o.ALPN = p.key, ALPNPerson
	o.Check = func(string, Hello) *Refused { return nil }
	return o
}

func dialDirectPair(t *testing.T, path string, person, device Links, resume bool) (*directPair, error) {
	t.Helper()
	directKeysOnce.Do(func() { directKeys = [2]Key{rigKey(t), rigKey(t)} })
	a, b := directTCP(t)
	up, target := directTCP(t)
	p := &directPair{target: target, relay: &counted{Conn: a}, server: b, personKey: directKeys[0], key: directKeys[1]}
	o := p.accept(AcceptOptions{Links: device, Dial: func(context.Context, string) (net.Conn, error) { return up, nil }})
	if resume {
		p.holder = NewHolder(HolderOptions{})
		t.Cleanup(p.holder.Close)
		o.Holder, o.ConnectionID = p.holder, "c1"
	}
	accepted := make(chan error, 1)
	go func() {
		var err error
		p.device, _, err = Accept(context.Background(), b, o)
		if err == nil {
			go func() { Relay(p.device, up.(*net.TCPConn)) }()
		}
		accepted <- err
	}()
	var err error
	p.person, err = Dial(context.Background(), p.relay, p.dialOptions(path, person, resume))
	if err != nil {
		return p, err
	}
	if err := <-accepted; err != nil {
		t.Fatal(err)
	}
	return p, nil
}

func (p *directPair) dialOptions(path string, links Links, resume bool) DialOptions {
	return DialOptions{Key: p.personKey, PeerKey: p.key.Fingerprint(), ALPN: ALPNPerson, Hello: Hello{Target: "127.0.0.1:22"},
		Resume: resume, Path: path, Links: links, DirectWait: 300 * time.Millisecond}
}

// exchange sends data to the target and back.
func (p *directPair) exchange(t *testing.T, size int) {
	t.Helper()
	data := make([]byte, size)
	_, _ = rand.Read(data)
	go func() {
		_, _ = p.person.Write(data)
		_ = p.person.CloseWrite()
	}()
	got, err := io.ReadAll(p.target)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("the target got %d of %d bytes: %v", len(got), len(data), err)
	}
	go func() {
		_, _ = p.target.Write(data)
		_ = p.target.Close()
	}()
	if got, err = io.ReadAll(p.person); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("the person got %d of %d bytes: %v", len(got), len(data), err)
	}
	_ = p.person.Close()
}

func TestDirect(t *testing.T) {
	const size = 3 << 20
	for _, resume := range []bool{false, true} {
		n := newFakeNet()
		person, device := &fakeLinks{net: n}, &fakeLinks{net: n}
		for range 2 { // the second uses the link of the first
			p, err := dialDirectPair(t, PathDirect, person, device, resume)
			if err != nil {
				t.Fatal(err)
			}
			if tr := TrafficOf(p.person); tr.Path != PathDirect {
				t.Fatalf("%+v", tr)
			}
			p.exchange(t, size)
			if tr := TrafficOf(p.person); tr.Sent < size || tr.Received < size {
				t.Errorf("counted %+v", tr)
			}
			if c := p.relay.count(); c > 10_000 {
				t.Errorf("%d bytes went through the server", c)
			}
		}
		if person.offers != 1 {
			t.Errorf("%d links were made", person.offers)
		}
	}
}

func TestDirectOtherwiseRelay(t *testing.T) {
	n := newFakeNet()
	cases := map[string]struct {
		person, device Links
		code           string
	}{
		"no way through":        {&fakeLinks{net: n, noConnect: true}, &fakeLinks{net: n}, CodeNoDirect},
		"no offer":              {&fakeLinks{net: n, noOffer: true}, &fakeLinks{net: n}, CodeNoDirect},
		"the device is busy":    {&fakeLinks{net: n}, &fakeLinks{net: n, answerCode: CodeDirectBusy}, CodeDirectBusy},
		"the device refuses":    {&fakeLinks{net: n}, nil, CodeDirectRefused},
		"it failed a while ago": {&fakeLinks{net: n, failed: true, noConnect: true}, &fakeLinks{net: n}, CodeNoDirect},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p, err := dialDirectPair(t, PathDirectFirst, c.person, c.device, false)
			if err != nil {
				t.Fatal(err)
			}
			if tr := TrafficOf(p.person); tr.Path != PathRelay {
				t.Fatalf("%+v", tr)
			}
			p.exchange(t, 100_000)
			_, err = dialDirectPair(t, PathDirect, c.person, c.device, false)
			var nd *NoDirectError
			if !errors.As(err, &nd) || nd.Code != c.code {
				t.Fatalf("direct only: %v, want %s", err, c.code)
			}
		})
	}
}

// The way through the server is what ends a connection from outside, and it may break.
func TestDirectEndsWithTheServer(t *testing.T) {
	n := newFakeNet()
	p, err := dialDirectPair(t, PathDirect, &fakeLinks{net: n}, &fakeLinks{net: n}, false)
	if err != nil {
		t.Fatal(err)
	}
	_ = p.server.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(io.Discard, p.person)
		_, _ = io.Copy(io.Discard, p.target)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the connection went on without the server")
	}
}

// A resumable connection whose direct stream breaks goes on through the server, with every byte.
func TestDirectBreaks(t *testing.T) {
	n := newFakeNet()
	person, device := &fakeLinks{net: n}, &fakeLinks{net: n}
	p, err := dialDirectPair(t, PathDirectFirst, person, device, true)
	if err != nil {
		t.Fatal(err)
	}
	s := p.person.(*Stream)
	go func() {
		time.Sleep(50 * time.Millisecond)
		detached := s.Detached()
		n.cutDirect()
		<-detached
		person.failed = true
		a, b := directTCP(t)
		go func() {
			_ = AcceptAttach(context.Background(), b, p.accept(AcceptOptions{Holder: p.holder, Links: device}), "c1")
		}()
		if err := s.Reattach(context.Background(), a, p.dialOptions(PathDirectFirst, person, true)); err != nil {
			t.Error(err)
		}
		if tr := TrafficOf(s); tr.Path != PathRelay {
			t.Errorf("%+v", tr)
		}
	}()
	p.exchange(t, 40<<20)
}
