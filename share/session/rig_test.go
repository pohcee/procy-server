// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// This file is a small world for resumable streams: a target service, a device with a Holder, a relay standing for
// the server (it can be cut, and can add a round trip and an SSH-like window), and a person who attaches again after
// every drop.

// seeded is n bytes of a seeded generator.
type seeded struct {
	r *rand.ChaCha8
	n int64
}

func newSeeded(seed uint64, n int64) *seeded {
	var s [32]byte
	for i := range 8 {
		s[i] = byte(seed >> (8 * i)) // #nosec G115 -- the low byte
	}
	return &seeded{r: rand.NewChaCha8(s), n: n}
}

func (s *seeded) Read(p []byte) (int, error) {
	if s.n == 0 {
		return 0, io.EOF
	}
	p = p[:min(int64(len(p)), s.n)]
	_, _ = s.r.Read(p)
	s.n -= int64(len(p))
	return len(p), nil
}

func seededSum(seed uint64, n int64) [32]byte {
	h := sha256.New()
	_, _ = io.Copy(h, newSeeded(seed, n))
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

type got struct {
	n      int64
	sum    [32]byte
	err    error
	remote string // who connected to the target
	head   []byte // the first bytes it got
}

// headWriter keeps the first bytes written.
type headWriter struct{ b []byte }

func (w *headWriter) Write(p []byte) (int, error) {
	if room := 96 - len(w.b); room > 0 {
		w.b = append(w.b, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

// startTarget is the service on the device's side: it sends n bytes of seed 2 and hashes what it gets. With
// answerAfterEOF it first reads to EOF (a half-close) and only then sends.
func startTarget(t testing.TB, n int64, answerAfterEOF bool) (string, <-chan got) {
	// Another address than relays and devices (127.0.0.1): a late dial to a closed relay or device of an earlier run
	// can't reach a target that reused its port. RESUME_TARGET_IP=127.0.0.1 is the rig as it was.
	ip := os.Getenv("RESUME_TARGET_IP")
	if ip == "" {
		ip = "127.0.0.2"
	}
	l, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan got, 64)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				h := sha256.New()
				var wg sync.WaitGroup
				send := func() {
					_, _ = io.Copy(c, newSeeded(2, n))
					_ = c.(*net.TCPConn).CloseWrite()
				}
				if !answerAfterEOF {
					wg.Add(1)
					go func() { defer wg.Done(); send() }()
				}
				hw := &headWriter{}
				k, err := io.Copy(io.MultiWriter(h, hw), c)
				if answerAfterEOF && err == nil {
					send()
				}
				wg.Wait()
				var s [32]byte
				copy(s[:], h.Sum(nil))
				out <- got{k, s, err, c.RemoteAddr().String(), hw.b}
			}()
		}
	}()
	t.Cleanup(func() { _ = l.Close() })
	return l.Addr().String(), out
}

// relay stands for the Procy server: it copies bytes between the person's leg and the device's leg, and can be cut.
type relay struct {
	l     net.Listener
	to    string
	delay time.Duration // one way
	// inflight bounds the bytes on the way, released one round trip after they were read, as the SSH channel's
	// window between server and device. 0: unbounded.
	inflight int

	mu     sync.Mutex
	legs   map[*leg]struct{}
	cuts   int
	closed bool
	wg     sync.WaitGroup
	done   chan struct{}
}

type leg struct {
	a, b  net.Conn
	keepB bool
}

func newRelay(t testing.TB, to string, delay time.Duration) *relay {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &relay{l: l, to: to, delay: delay, legs: map[*leg]struct{}{}, done: make(chan struct{})}
	r.wg.Add(1)
	go r.serve()
	return r
}

func (r *relay) dial() (net.Conn, error) { return net.Dial("tcp", r.l.Addr().String()) }

func (r *relay) serve() {
	defer r.wg.Done()
	for {
		a, err := r.l.Accept()
		if err != nil {
			return
		}
		b, err := net.Dial("tcp", r.to)
		if err != nil {
			_ = a.Close()
			continue
		}
		p := &leg{a: a, b: b}
		r.mu.Lock()
		if r.closed {
			r.mu.Unlock()
			_ = a.Close()
			_ = b.Close()
			continue
		}
		r.legs[p] = struct{}{}
		r.wg.Add(1)
		r.mu.Unlock()
		go func() {
			defer r.wg.Done()
			done := make(chan struct{}, 2)
			go func() { r.copy(b, a); done <- struct{}{} }()
			go func() { r.copy(a, b); done <- struct{}{} }()
			<-done
			_ = a.Close()
			r.mu.Lock()
			keep := p.keepB
			delete(r.legs, p)
			r.mu.Unlock()
			if keep { // half dead: the device's side stays until the device sees a newer attachment
				select {
				case <-time.After(2 * time.Second):
				case <-r.done:
				}
			}
			_ = b.Close()
			<-done
		}()
	}
}

func (r *relay) copy(dst, src net.Conn) {
	if r.delay == 0 {
		_, _ = io.CopyBuffer(struct{ io.Writer }{dst}, struct{ io.Reader }{src}, make([]byte, 32<<10))
		_ = dst.Close()
		return
	}
	type chunk struct {
		b  []byte
		at time.Time
	}
	q := make(chan chunk, 1<<16)
	var mu sync.Mutex
	cond := sync.NewCond(&mu)
	inflight := 0
	stop := make(chan struct{})
	go func() {
		defer close(q)
		for {
			if r.inflight > 0 {
				mu.Lock()
				for inflight >= r.inflight {
					cond.Wait()
				}
				mu.Unlock()
			}
			b := make([]byte, 32<<10)
			n, err := src.Read(b)
			if n > 0 {
				mu.Lock()
				inflight += n
				mu.Unlock()
				select {
				case q <- chunk{b[:n], time.Now().Add(r.delay)}:
				case <-stop:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	defer func() {
		close(stop)
		_ = dst.Close()
		_ = src.Close()
		mu.Lock()
		inflight = math.MinInt32 // release the reader
		cond.Broadcast()
		mu.Unlock()
		for range q {
		}
	}()
	for c := range q {
		time.Sleep(time.Until(c.at))
		if _, err := dst.Write(c.b); err != nil {
			return
		}
		n := len(c.b)
		time.AfterFunc(r.delay, func() { // the window update travels back
			mu.Lock()
			inflight -= n
			cond.Broadcast()
			mu.Unlock()
		})
	}
}

// cut drops every relayed connection. personOnly closes only the person's leg: the device's attachment stays up,
// half dead, as when an API process dies and the device's node hasn't noticed yet.
func (r *relay) cut(personOnly bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cuts++
	for p := range r.legs {
		p.keepB = personOnly
		_ = p.a.Close()
		if !personOnly {
			_ = p.b.Close()
		}
		delete(r.legs, p)
	}
}

func (r *relay) Cuts() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cuts
}

func (r *relay) close() {
	r.mu.Lock()
	if !r.closed {
		close(r.done)
	}
	r.closed = true
	r.mu.Unlock()
	_ = r.l.Close()
	r.cut(false)
}

// testDevice accepts channels: each raw connection starts with one line, "new ID" or "attach ID", as the channel
// request would say.
type testDevice struct {
	t        testing.TB
	key      Key
	personFP string
	target   string
	holder   *Holder
	l        net.Listener
	wg       sync.WaitGroup

	mu       sync.Mutex
	attaches int
	refused  map[string]int
	ended    map[string]error // connection id → the stream's end
	log      []string         // what happened to each new connection, for failures
	opened   map[string]bool  // connection ids that came as "new"
	strays   int              // attachments for connections this device never had (a late dial of an earlier run)
	dialed   map[string]bool  // local addresses of the device's connections to the target
	bad      []string         // clean ends where the bytes written to the target aren't what the stream received
	finished int              // new connections whose handling is over
}

func newTestDevice(t testing.TB, personFP, target string, o HolderOptions) *testDevice {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	d := &testDevice{t: t, key: rigKey(t), personFP: personFP, target: target, holder: NewHolder(o), l: l,
		refused: map[string]int{}, ended: map[string]error{}, opened: map[string]bool{}, dialed: map[string]bool{}}
	d.wg.Add(1)
	go d.serve()
	return d
}

func (d *testDevice) addr() string { return d.l.Addr().String() }

func (d *testDevice) serve() {
	defer d.wg.Done()
	for {
		raw, err := d.l.Accept()
		if err != nil {
			return
		}
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			d.handle(raw)
		}()
	}
}

func (d *testDevice) options(id string) AcceptOptions {
	return AcceptOptions{
		Key: d.key, ALPN: ALPNPerson, Holder: d.holder, ConnectionID: id, Person: "p",
		Check: func(fp string, h Hello) *Refused {
			if fp != d.personFP {
				return &Refused{Code: CodeWrongKey}
			}
			if h.Target != d.target {
				return &Refused{Code: CodeBadHello}
			}
			return nil
		},
		Dial: func(ctx context.Context, target string) (net.Conn, error) {
			var dl net.Dialer
			c, err := dl.DialContext(ctx, "tcp", target)
			if err == nil {
				d.mu.Lock()
				d.dialed[c.LocalAddr().String()] = true
				d.mu.Unlock()
			}
			return c, err
		},
	}
}

// lineConn reads the channel's first line, then passes everything else on.
type lineConn struct {
	net.Conn
	br *bufio.Reader
}

func (c *lineConn) Read(p []byte) (int, error) { return c.br.Read(p) }

func (d *testDevice) handle(raw net.Conn) {
	br := bufio.NewReader(raw)
	line, err := br.ReadString('\n')
	if err != nil {
		_ = raw.Close()
		return
	}
	kind, id, _ := strings.Cut(strings.TrimSpace(line), " ")
	rw := hide{&lineConn{Conn: raw, br: br}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	d.mu.Lock()
	if kind == "new" {
		d.opened[id] = true
	} else if !d.opened[id] {
		d.strays++
	}
	d.mu.Unlock()
	if kind == "attach" {
		err := AcceptAttach(ctx, rw, d.options(id), id)
		d.mu.Lock()
		var r *Refused
		if errors.As(err, &r) {
			d.refused[r.Code]++
		} else if err == nil {
			d.attaches++
		}
		d.mu.Unlock()
		return
	}
	defer func() {
		d.mu.Lock()
		d.finished++
		d.mu.Unlock()
	}()
	inner, up, err := Accept(ctx, rw, d.options(id))
	if err != nil {
		d.mu.Lock()
		d.log = append(d.log, fmt.Sprintf("%s: Accept: %v", id, err))
		d.mu.Unlock()
		return
	}
	toTarget, fromTarget := Relay(inner, up.(*net.TCPConn))
	if s, ok := inner.(*Stream); ok {
		<-s.Done()
		d.mu.Lock()
		d.ended[id] = s.Err()
		// A clean end needs the device's application (Relay) to have read EOF after every received byte; all of
		// them must have been written to the target.
		if st := s.Stats(); s.Err() == nil && uint64(toTarget) != st.Received { // #nosec G115
			d.bad = append(d.bad, fmt.Sprintf("%s: clean end, received %d, written to the target %d", id, st.Received, toTarget))
		}
		d.log = append(d.log, fmt.Sprintf("%s: relayed %d to the target, %d back; ended %v; %+v", id, toTarget,
			fromTarget, s.Err(), s.Stats()))
		d.mu.Unlock()
	}
}

func (d *testDevice) refusedCount(code string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.refused[code]
}

func (d *testDevice) close() {
	_ = d.l.Close()
	d.holder.Close()
	d.wg.Wait()
}

func rigKey(t testing.TB) Key {
	k, err := LoadOrCreateKey(t.TempDir() + "/k")
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// testPerson opens streams through a relay and keeps them attached.
type testPerson struct {
	key      Key
	deviceFP string
	target   string
	dial     func() (net.Conn, error)
	window   int
	budget   *Budget
	give     time.Duration // give up after this long without an attachment
	offline  atomic.Bool   // every attachment attempt fails

	attempts, reattaches atomic.Int64
}

var connectionIDs atomic.Int64

func (p *testPerson) open(ctx context.Context, resume bool) (Conn, string, error) {
	raw, err := p.dial()
	if err != nil {
		return nil, "", err
	}
	return p.openOn(ctx, raw, resume)
}

// openVia opens a resumable stream over raw (already dialed).
func (p *testPerson) openVia(ctx context.Context, raw net.Conn) (Conn, string, error) {
	return p.openOn(ctx, raw, true)
}

func (p *testPerson) openOn(ctx context.Context, raw net.Conn, resume bool) (Conn, string, error) {
	id := fmt.Sprintf("c%d", connectionIDs.Add(1))
	if _, err := fmt.Fprintf(raw, "new %s\n", id); err != nil {
		return nil, "", err
	}
	c, err := Dial(ctx, hide{raw}, p.dialOptions(resume))
	if err != nil {
		return nil, "", err
	}
	if s, ok := c.(*Stream); ok {
		go p.keep(ctx, s, id)
	}
	return c, id, nil
}

func (p *testPerson) dialOptions(resume bool) DialOptions {
	return DialOptions{Key: p.key, PeerKey: p.deviceFP, ALPN: ALPNPerson, Hello: Hello{Target: p.target},
		Resume: resume, Window: p.window, Budget: p.budget}
}

// keep attaches again after every drop, until the stream ended or give passed without an attachment.
func (p *testPerson) keep(ctx context.Context, s *Stream, id string) {
	for {
		select {
		case <-s.Done():
			return
		case <-s.Detached():
		}
		start := time.Now()
		wait := time.Millisecond
		for {
			select {
			case <-s.Done():
				return
			default:
			}
			if ctx.Err() != nil || time.Since(start) > p.give {
				s.Abort()
				return
			}
			p.attempts.Add(1)
			err := p.reattach(ctx, s, id)
			if os.Getenv("RESUME_DEBUG") != "" && err != nil {
				fmt.Fprintln(os.Stderr, "reattach:", err)
			}
			var r *Refused
			if errors.As(err, &r) {
				return
			}
			if err == nil {
				p.reattaches.Add(1)
				break
			}
			time.Sleep(wait)
			wait = min(wait*2, 100*time.Millisecond)
		}
	}
}

func (p *testPerson) reattach(ctx context.Context, s *Stream, id string) error {
	if p.offline.Load() {
		return errors.New("offline")
	}
	return p.reattachNow(ctx, s, id)
}

// reattachNow attaches even when offline is set (the keeper's attempts are kept away).
func (p *testPerson) reattachNow(ctx context.Context, s *Stream, id string) error {
	raw, err := p.dial()
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(raw, "attach %s\n", id); err != nil {
		_ = raw.Close()
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.Reattach(ctx, hide{raw}, p.dialOptions(true))
}

type world struct {
	dev    *testDevice
	relay  *relay
	person *testPerson
}

func newWorld(t testing.TB, target string, o HolderOptions, delay time.Duration) *world {
	pk := rigKey(t)
	dev := newTestDevice(t, pk.Fingerprint(), target, o)
	r := newRelay(t, dev.addr(), delay)
	p := &testPerson{key: pk, deviceFP: dev.key.Fingerprint(), target: target, dial: r.dial, give: 30 * time.Second}
	w := &world{dev: dev, relay: r, person: p}
	t.Cleanup(w.close)
	return w
}

func (w *world) close() {
	w.relay.close()
	w.relay.wg.Wait()
	w.dev.close()
}

// transfer sends n bytes of seed 1, closes its side, and reads everything; it returns what it read. With readAfter
// it sends everything first.
func transfer(c Conn, n int64, sendFirst bool) (got, error) {
	var werr error
	var wg sync.WaitGroup
	write := func() {
		_, werr = io.Copy(c, newSeeded(1, n))
		if werr == nil {
			werr = c.CloseWrite()
		}
	}
	if sendFirst {
		write()
	} else {
		wg.Add(1)
		go func() { defer wg.Done(); write() }()
	}
	h := sha256.New()
	k, err := io.Copy(h, c)
	wg.Wait()
	var s [32]byte
	copy(s[:], h.Sum(nil))
	if werr != nil {
		return got{}, werr
	}
	return got{n: k, sum: s, err: err}, err
}

func cutter(r *relay, every time.Duration, personOnlyShare float64, stop <-chan struct{}, rng *rand.Rand) {
	for {
		d := time.Duration(rng.Int64N(int64(every))) + every/10
		select {
		case <-stop:
			return
		case <-time.After(d):
			r.cut(rng.Float64() < personOnlyShare)
		}
	}
}

// envInt is an integer from the environment, or def.
func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

func envDuration(name string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// waitGoroutines waits until at most n goroutines run, and fails with a dump if they don't within 5 s.
func waitGoroutines(t testing.TB, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > n {
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<20)
			t.Fatalf("%d goroutines, want at most %d:\n%s", runtime.NumGoroutine(), n, buf[:runtime.Stack(buf, true)])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// hide passes only Read, Write and Close, as an SSH channel or a websocket (no deadlines, no CloseWrite).
type hide struct{ io.ReadWriteCloser }

func newRelayDial(w *world) (net.Conn, error) { return w.relay.dial() }
