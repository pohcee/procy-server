// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// failConn is a connection whose writes fail once fail is set; reads go on until it is closed.
type failConn struct {
	net.Conn
	fail atomic.Bool
}

func (c *failConn) Write(p []byte) (int, error) {
	if c.fail.Load() {
		return 0, errors.New("the path broke")
	}
	return c.Conn.Write(p)
}

// cleanEndWithFailingWrite brings a device stream to its clean end while its writer's next write fails.
func cleanEndWithFailingWrite(t *testing.T, s *Stream, fc *failConn, p *handPeer) {
	t.Helper()
	p.mustNext(frameAck) // first thing on the attachment
	if err := s.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	p.mustNext(frameFin)
	p.send(appendAck(nil, 1, 1<<20)) // our FIN acknowledged
	p.send(appendFin(nil, 0))        // the person's FIN
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.mu.Lock()
		ready := s.finAcked && s.peerFin
		s.mu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("frames not taken")
		}
		time.Sleep(time.Millisecond)
	}
	fc.fail.Store(true) // the cut: the last ACK can't be written
	if _, err := s.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("want EOF, got %v", err)
	}
	waitDone(t, s, time.Second)
}

// TestCleanEndFailingWriteRunsOnEnd: a clean end whose last write fails still runs onEnd.
func TestCleanEndFailingWriteRunsOnEnd(t *testing.T) {
	a, b := tcpPair(t)
	fc := &failConn{Conn: a}
	s, p := attachedOn(t, false, nil, 0, 1<<20, fc, b)
	called := make(chan struct{})
	s.mu.Lock()
	s.onEnd = func(*Stream) { close(called) }
	s.mu.Unlock()
	cleanEndWithFailingWrite(t, s, fc, p)
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatalf("onEnd never ran (err %v)", s.Err())
	}
}

// TestCleanEndFailingWriteFreesHolder: the same through a Holder of Max 1: the slot is free again, the end marker is
// there.
func TestCleanEndFailingWriteFreesHolder(t *testing.T) {
	h := NewHolder(HolderOptions{Max: 1})
	defer h.Close()
	s, ra := h.open("c1", "p", "SHA256:x", "t", 0)
	if s == nil || ra == nil {
		t.Fatal("not resumable")
	}
	a, b := tcpPair(t)
	fc := &failConn{Conn: a}
	s.peerLimit = 1 << 20
	s.mu.Lock()
	if err := s.attachLocked(fc, 0); err != nil {
		t.Fatal(err)
	}
	s.mu.Unlock()
	p := &handPeer{t: t, c: b, fr: newFrameReader(b)}
	cleanEndWithFailingWrite(t, s, fc, p)
	deadline := time.Now().Add(2 * time.Second)
	for {
		if n, _ := h.Used(); n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the ended stream is still held")
		}
		time.Sleep(time.Millisecond)
	}
	if !h.Ended("c1") {
		t.Fatal("no end marker")
	}
	if s2, _ := h.open("c2", "p", "SHA256:x", "t", 0); s2 == nil {
		t.Fatal("a new connection isn't resumable")
	}
}

// TestOnEndOnEveryEnd: every way a held stream ends takes it out of the Holder.
func TestOnEndOnEveryEnd(t *testing.T) {
	ends := map[string]func(s *Stream, h *Holder){
		"abort":    func(s *Stream, _ *Holder) { s.Abort() },
		"close":    func(s *Stream, _ *Holder) { _ = s.Close() },
		"drop":     func(_ *Stream, h *Holder) { h.Drop("c1", "test") },
		"expiry":   func(s *Stream, _ *Holder) { s.mu.Lock(); s.detachLocked(s.att, true); s.mu.Unlock() },
		"protocol": func(s *Stream, _ *Holder) { s.mu.Lock(); s.failLocked(ErrProtocol, true); s.mu.Unlock() },
		"aborted":  func(s *Stream, _ *Holder) { s.mu.Lock(); s.failLocked(ErrAborted, false); s.mu.Unlock() },
		"while-drop": func(s *Stream, _ *Holder) {
			s.mu.Lock()
			s.detachLocked(s.att, false)
			s.failLocked(ErrExpired, false)
			s.mu.Unlock()
		},
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			h := NewHolder(HolderOptions{Max: 1, Hold: 50 * time.Millisecond})
			defer h.Close()
			s, _ := h.open("c1", "p", "SHA256:x", "t", 0)
			a, b := tcpPair(t)
			s.mu.Lock()
			if err := s.attachLocked(a, 0); err != nil {
				t.Fatal(err)
			}
			s.mu.Unlock()
			go func() { _, _ = io.Copy(io.Discard, b) }()
			end(s, h)
			waitDone(t, s, 2*time.Second)
			deadline := time.Now().Add(2 * time.Second)
			for {
				if n, _ := h.Used(); n == 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("still held after %v", s.Err())
				}
				time.Sleep(time.Millisecond)
			}
		})
	}
}

// TestHeldOnlyAfterAnAttachment: a stream between open and its first attachment isn't listed as held.
func TestHeldOnlyAfterAnAttachment(t *testing.T) {
	h := NewHolder(HolderOptions{Max: 2})
	defer h.Close()
	s, _ := h.open("c1", "p", "SHA256:x", "t", 0)
	if got := h.Held(); len(got) != 0 {
		t.Fatalf("held before the first attachment: %+v", got)
	}
	a, b := tcpPair(t)
	go func() { _, _ = io.Copy(io.Discard, b) }()
	s.mu.Lock()
	if err := s.attachLocked(a, 0); err != nil {
		t.Fatal(err)
	}
	s.detachLocked(s.att, true)
	s.mu.Unlock()
	got := h.Held()
	if len(got) != 1 || got[0].Since.IsZero() {
		t.Fatalf("held after a drop: %+v", got)
	}
}

// TestWrongKeyFromThePath: whoever relays an attachment can show any certificate; that leaves the person's stream as
// it was, held by the device, and the next attachment through the real device carries on.
func TestWrongKeyFromThePath(t *testing.T) {
	target, _ := startTarget(t, 1<<40, false)
	w := newWorld(t, target, HolderOptions{}, 0)
	c, connID, err := w.person.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	s := c.(*Stream)
	t.Cleanup(s.Abort)
	if _, err := io.CopyN(io.Discard, s, 64<<10); err != nil {
		t.Fatal(err)
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	mitm := rigKey(t)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		c, err := l.Accept()
		if err != nil {
			return
		}
		conf := baseConfig(mitm, ALPNPerson)
		conf.ClientAuth = tls.RequireAnyClientCert
		_ = tls.Server(c, conf).Handshake()
		_ = c.Close()
	}()
	fake, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	before := snap(s)
	err = s.Reattach(context.Background(), hide{fake}, w.person.dialOptions(true))
	wg.Wait()
	var wk *WrongKeyError
	var r *Refused
	if !errors.As(err, &wk) || errors.As(err, &r) {
		t.Fatalf("Reattach: %v", err)
	}
	if after := snap(s); after != before {
		t.Fatalf("the stream changed: %+v, was %+v", after, before)
	}
	select {
	case <-s.Detached():
		t.Fatal("the running attachment was ended")
	case <-s.Done():
		t.Fatal("ended")
	default:
	}
	if _, _, held := w.dev.holder.Find(connID); !held {
		t.Fatal("the device let go")
	}
	if _, err := io.CopyN(io.Discard, s, 64<<10); err != nil {
		t.Fatal(err)
	}
}

// abortOnAnswer calls Abort when the person starts reading the device's answer to the hello of epoch.
type abortOnAnswer struct {
	io.ReadWriteCloser
	s     *Stream
	epoch uint64
	once  sync.Once
}

func (c *abortOnAnswer) Read(p []byte) (int, error) {
	c.s.mu.Lock()
	sent := c.s.epoch >= c.epoch
	c.s.mu.Unlock()
	if sent {
		c.once.Do(func() { time.Sleep(20 * time.Millisecond); c.s.Abort() })
	}
	return c.ReadWriteCloser.Read(p)
}

// TestAbortDuringReattach: Abort while the device answers returns the abort and tells the device on the attachment
// it just took.
func TestAbortDuringReattach(t *testing.T) {
	target, _ := startTarget(t, 1<<40, false)
	w := newWorld(t, target, HolderOptions{}, 0)
	w.person.offline.Store(true)
	c, connID, err := w.person.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	s := c.(*Stream)
	if _, err := io.CopyN(io.Discard, s, 64<<10); err != nil {
		t.Fatal(err)
	}
	dev := deviceStream(t, w, connID)
	w.relay.cut(false)
	<-s.Detached()

	raw, err := w.relay.dial()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(raw, "attach "+connID+"\n"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	next := s.epoch + 1
	s.mu.Unlock()
	err = s.Reattach(context.Background(), &abortOnAnswer{ReadWriteCloser: hide{raw}, s: s, epoch: next}, w.person.dialOptions(true))
	if !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Reattach: %v", err)
	}
	waitDone(t, dev, 3*time.Second)
	if !errors.Is(dev.Err(), ErrAborted) {
		t.Fatalf("the device's stream ended with %v", dev.Err())
	}
}
