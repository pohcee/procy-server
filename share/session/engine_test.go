// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// A stream against a peer played by hand: the test writes the peer's frames and reads what the stream sends.

type handPeer struct {
	t  testing.TB
	c  net.Conn // the peer's end
	fr *frameReader
}

// attachedStream is a stream (the device's side unless person) attached to one end of a TCP pair; the other end is
// the peer. budget nil: a large one.
func attachedStream(t testing.TB, person bool, budget *Budget, maxAhead int, peerLimit uint64) (*Stream, *handPeer) {
	t.Helper()
	a, b := tcpPair(t)
	return attachedOn(t, person, budget, maxAhead, peerLimit, a, b)
}

func attachedOn(t testing.TB, person bool, budget *Budget, maxAhead int, peerLimit uint64, a, b net.Conn) (*Stream, *handPeer) {
	t.Helper()
	if budget == nil {
		budget = NewBudget(1 << 30)
	}
	recvInit, ok := reserve(budget, normWindow(maxAhead))
	if !ok {
		t.Fatal("no budget")
	}
	s := newStream(streamConfig{budget: budget, maxAhead: maxAhead, person: person, recvInit: recvInit,
		peerLimit: peerLimit, id: "id", target: "t", hold: time.Hour, holdsOn: !person})
	s.epoch = 1
	s.mu.Lock()
	if err := s.attachLocked(a, 0); err != nil {
		t.Fatal(err)
	}
	s.mu.Unlock()
	t.Cleanup(func() { s.Abort(); _ = b.Close() })
	p := &handPeer{t: t, c: b, fr: newFrameReader(b)}
	return s, p
}

func (p *handPeer) send(b []byte) {
	p.t.Helper()
	if _, err := p.c.Write(b); err != nil {
		p.t.Fatal(err)
	}
}

func (p *handPeer) data(n int) { p.send(appendData(nil, bytes.Repeat([]byte{'x'}, n))) }

// next is the stream's next frame within d.
func (p *handPeer) next(d time.Duration) (frame, error) {
	_ = p.c.SetReadDeadline(time.Now().Add(d))
	defer func() { _ = p.c.SetReadDeadline(time.Time{}) }()
	f, err := p.fr.next()
	if f.payload != nil {
		b := append([]byte(nil), f.payload...)
		f.release()
		f.payload = b
	}
	return f, err
}

func (p *handPeer) mustNext(typ byte) frame {
	p.t.Helper()
	f, err := p.next(2 * time.Second)
	if err != nil {
		p.t.Fatalf("waiting for frame %d: %v", typ, err)
	}
	if f.typ != typ {
		p.t.Fatalf("frame %d, want %d", f.typ, typ)
	}
	return f
}

// TestFrameReader: each frame type, and what breaks the protocol.
func TestFrameReader(t *testing.T) {
	var b []byte
	b = appendData(b, []byte("abc"))
	b = appendAck(b, 7, 9)
	b = appendFin(b, 11)
	b = append(b, frameAbort)
	fr := newFrameReader(bytes.NewReader(b))
	for _, want := range []frame{{typ: frameData, payload: []byte("abc")}, {typ: frameAck, off: 7, limit: 9}, {typ: frameFin, off: 11}, {typ: frameAbort}} {
		f, err := fr.next()
		if err != nil || f.typ != want.typ || f.off != want.off || f.limit != want.limit || !bytes.Equal(f.payload, want.payload) {
			t.Fatalf("%+v %v, want %+v", f, err, want)
		}
	}
	if _, err := fr.next(); err != io.EOF {
		t.Fatalf("end: %v", err)
	}
	for name, in := range map[string][]byte{
		"empty DATA":   {frameData, 0, 0},
		"long DATA":    {frameData, 0x3f, 0xfe},
		"unknown type": {0x06},
		"type 0":       {0x00},
	} {
		if _, err := newFrameReader(bytes.NewReader(in)).next(); !errors.Is(err, ErrProtocol) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, in := range map[string][]byte{
		"cut DATA": {frameData, 0, 5, 'a'},
		"cut ACK":  {frameAck, 0, 0},
		"cut FIN":  {frameFin, 1},
	} {
		if _, err := newFrameReader(bytes.NewReader(in)).next(); err != io.ErrUnexpectedEOF && err != io.EOF {
			t.Errorf("%s: %v", name, err)
		}
	}
	if maxPayload+3 != 16384 {
		t.Fatal("a DATA frame must fit one TLS record")
	}
}

// TestAckOnRead: the stream acknowledges what its application read, not what arrived; the ACK carries the limit.
func TestAckOnRead(t *testing.T) {
	s, p := attachedStream(t, false, nil, DefaultWindow, InitialWindow)
	start := p.mustNext(frameAck) // every attachment starts with an ACK
	if start.off != 0 || start.limit != InitialWindow {
		t.Fatalf("start ACK %+v", start)
	}
	p.data(1000)
	if f, err := p.next(100 * time.Millisecond); err == nil {
		t.Fatalf("an ACK before the application read: %+v", f)
	}
	buf := make([]byte, 600)
	if n, _ := s.Read(buf); n != 600 {
		t.Fatal(n)
	}
	f := p.mustNext(frameAck) // within ackDelay
	if f.off != 600 || f.limit < InitialWindow {
		t.Fatalf("ACK %+v", f)
	}
	// 64 KiB read: at once
	p.data(maxPayload)
	p.data(maxPayload)
	p.data(maxPayload)
	p.data(maxPayload)
	p.data(maxPayload)
	if _, err := io.ReadFull(s, make([]byte, 400+5*maxPayload)); err != nil {
		t.Fatal(err)
	}
	for f = p.mustNext(frameAck); f.off != 1000+5*maxPayload; f = p.mustNext(frameAck) { // at once after 64 KiB
		if f.off < 600 || f.off > 1000+5*maxPayload {
			t.Fatalf("ACK %+v", f)
		}
	}
}

// TestNeverStopsReading: an application that reads nothing doesn't keep the stream from noticing a drop.
func TestNeverStopsReading(t *testing.T) {
	s, p := attachedStream(t, false, nil, DefaultWindow, InitialWindow)
	for range InitialWindow / maxPayload {
		p.data(maxPayload)
	}
	_ = p.c.Close()
	select {
	case <-s.Detached():
	case <-time.After(2 * time.Second):
		t.Fatal("the drop wasn't noticed")
	}
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
}

// TestDataBeyondLimit: a peer that sends past its credit breaks the protocol: the stream ends and tells it (ABORT).
func TestDataBeyondLimit(t *testing.T) {
	s, p := attachedStream(t, false, nil, DefaultWindow, InitialWindow)
	p.mustNext(frameAck)
	for range InitialWindow / maxPayload {
		p.data(maxPayload)
	}
	p.data(InitialWindow%maxPayload + 1)
	p.mustNext(frameAbort)
	<-s.Done()
	if !errors.Is(s.Err(), ErrProtocol) {
		t.Fatal(s.Err())
	}
	if _, err := s.Read(make([]byte, 1)); !errors.Is(err, ErrProtocol) {
		t.Fatal(err)
	}
}

// TestBadAcks: an ACK outside [base, end+1], one of the FIN before it was sent, and a limit that goes down end the
// stream.
func TestBadAcks(t *testing.T) {
	for name, f := range map[string]func(s *Stream, p *handPeer){
		"beyond the end": func(_ *Stream, p *handPeer) { p.send(appendAck(nil, 5, InitialWindow)) },
		"the FIN unsent": func(s *Stream, p *handPeer) {
			_, _ = s.Write([]byte("ab"))
			p.mustNext(frameData)
			p.send(appendAck(nil, 3, InitialWindow))
		},
		"below the base": func(s *Stream, p *handPeer) {
			_, _ = s.Write([]byte("abcd"))
			p.mustNext(frameData)
			p.send(appendAck(nil, 3, InitialWindow))
			p.send(appendAck(nil, 2, InitialWindow))
		},
		"limit down": func(_ *Stream, p *handPeer) { p.send(appendAck(nil, 0, InitialWindow-1)) },
		"FIN at the wrong offset": func(_ *Stream, p *handPeer) {
			p.data(3)
			p.send(appendFin(nil, 2))
		},
		"FIN twice": func(_ *Stream, p *handPeer) {
			p.send(appendFin(nil, 0))
			p.send(appendFin(nil, 1))
		},
		"DATA after FIN": func(_ *Stream, p *handPeer) {
			p.send(appendFin(nil, 0))
			p.data(1)
		},
		"unknown frame":     func(_ *Stream, p *handPeer) { p.send([]byte{9}) },
		"END to the device": func(_ *Stream, p *handPeer) { p.send([]byte{frameEnd}) },
	} {
		t.Run(name, func(t *testing.T) {
			s, p := attachedStream(t, false, nil, DefaultWindow, InitialWindow)
			p.mustNext(frameAck)
			f(s, p)
			select {
			case <-s.Done():
			case <-time.After(2 * time.Second):
				t.Fatal("not ended")
			}
			if !errors.Is(s.Err(), ErrProtocol) {
				t.Fatal(s.Err())
			}
		})
	}
}

// TestAbortReceived: ABORT ends the stream at once; Read and Write fail with ErrAborted.
func TestAbortReceived(t *testing.T) {
	s, p := attachedStream(t, false, nil, DefaultWindow, InitialWindow)
	p.data(10)
	p.send([]byte{frameAbort})
	<-s.Done()
	if _, err := s.Read(make([]byte, 10)); err != ErrAborted {
		t.Fatal(err)
	}
	if _, err := s.Write([]byte("x")); err != ErrAborted {
		t.Fatal(err)
	}
}

// TestCredit: the sender never goes past the peer's limit; a larger limit lets it go on.
func TestCredit(t *testing.T) {
	s, p := attachedStream(t, false, nil, DefaultWindow, 100)
	p.mustNext(frameAck)
	wrote := make(chan int, 1)
	go func() { n, _ := s.Write(make([]byte, 250)); wrote <- n }()
	f := p.mustNext(frameData)
	if len(f.payload) != 100 {
		t.Fatalf("sent %d with a limit of 100", len(f.payload))
	}
	if g, err := p.next(100 * time.Millisecond); err == nil {
		t.Fatalf("more after the limit: %+v", g)
	}
	p.send(appendAck(nil, 0, 300)) // credit without reading
	f = p.mustNext(frameData)
	if len(f.payload) != 150 {
		t.Fatal(len(f.payload))
	}
	if n := <-wrote; n != 250 {
		t.Fatal(n)
	}
	if st := s.Stats(); st.Kept != 250 {
		t.Fatalf("kept %d", st.Kept)
	}
	p.send(appendAck(nil, 250, 300))
	waitFor(t, func() bool { return s.Stats().Kept == 0 })
}

// TestHostilePeerNeverAcks: a peer that gives a huge limit and never acknowledges: the sender keeps at most its own
// window, and its budget use stays bounded.
func TestHostilePeerNeverAcks(t *testing.T) {
	b := NewBudget(64 << 20)
	s, p := attachedStream(t, false, b, 1<<20, InitialWindow)
	p.mustNext(frameAck)
	p.send(appendAck(nil, 0, 1<<62))
	go func() { _, _ = s.Write(make([]byte, 64<<20)) }()
	go func() { _, _ = io.Copy(io.Discard, p.c) }()
	time.Sleep(300 * time.Millisecond)
	if st := s.Stats(); st.Kept != 1<<20 || st.MaxKept != 1<<20 {
		t.Fatalf("kept %d, at most %d, want the window 1 MiB", st.Kept, st.MaxKept)
	}
	if u := b.Used(); u > 1<<20+InitialWindow+MinWindow {
		t.Fatalf("budget %d", u)
	}
}

// TestTinyFrames: endless one-byte DATA from a peer whose application side never reads is bounded by the limit.
func TestTinyFrames(t *testing.T) {
	s, p := attachedStream(t, false, nil, DefaultWindow, InitialWindow)
	go func() { _, _ = io.Copy(io.Discard, p.c) }()
	one := appendData(nil, []byte{1})
	w := bufio.NewWriterSize(p.c, 64<<10)
	for i := 0; i <= InitialWindow; i++ {
		if _, err := w.Write(one); err != nil {
			break
		}
	}
	_ = w.Flush()
	<-s.Done()
	if !errors.Is(s.Err(), ErrProtocol) {
		t.Fatal(s.Err())
	}
}

// TestHalfCloseEngine: FIN after the last byte; the peer's FIN is io.EOF; Close after both is graceful and the stream
// ends cleanly once the device side has everything.
func TestHalfCloseEngine(t *testing.T) {
	s, p := attachedStream(t, false, nil, DefaultWindow, InitialWindow)
	p.mustNext(frameAck)
	if _, err := s.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write([]byte("d")); err == nil {
		t.Fatal("write after CloseWrite")
	}
	f := p.mustNext(frameData)
	if string(f.payload) != "abc" {
		t.Fatal(string(f.payload))
	}
	if f = p.mustNext(frameFin); f.off != 3 {
		t.Fatal(f.off)
	}
	p.data(2)
	p.send(appendFin(nil, 2))
	b, err := io.ReadAll(s)
	if err != nil || len(b) != 2 {
		t.Fatal(len(b), err)
	}
	_ = s.Close() // graceful: both directions ended
	if f = p.mustNext(frameAck); f.off != 3 {
		t.Fatalf("ACK %+v, want 3 (2 bytes and the FIN)", f)
	}
	select {
	case <-s.Done():
		t.Fatal("ended before its FIN was acknowledged")
	default:
	}
	p.send(appendAck(nil, 4, InitialWindow))
	<-s.Done()
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	p.mustNext(frameEnd) // the device tells the person it ended
}

// TestEndFrame: the person's stream ends cleanly only on the device's END, and END before its side is done is a
// protocol error.
func TestEndFrame(t *testing.T) {
	s, p := attachedStream(t, true, nil, DefaultWindow, InitialWindow)
	p.mustNext(frameAck)
	_ = s.CloseWrite()
	p.mustNext(frameFin)
	p.send(appendFin(nil, 0))
	if _, err := s.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal(err)
	}
	p.send(appendAck(nil, 1, InitialWindow))
	p.mustNext(frameAck)
	_ = p.c.Close() // a cut: not the device's end
	<-s.Detached()
	select {
	case <-s.Done():
		t.Fatal("ended without the device's END")
	default:
	}

	s2, p2 := attachedStream(t, true, nil, DefaultWindow, InitialWindow)
	p2.mustNext(frameAck)
	_ = s2.CloseWrite()
	p2.mustNext(frameFin)
	p2.send(appendFin(nil, 0))
	_, _ = s2.Read(make([]byte, 1))
	p2.send(appendAck(nil, 1, InitialWindow))
	p2.send([]byte{frameEnd})
	<-s2.Done()
	if s2.Err() != nil {
		t.Fatal(s2.Err())
	}

	s3, p3 := attachedStream(t, true, nil, DefaultWindow, InitialWindow)
	p3.send([]byte{frameEnd})
	<-s3.Done()
	if !errors.Is(s3.Err(), ErrProtocol) {
		t.Fatal(s3.Err())
	}
}

// TestCloseAborts: Close before both directions ended sends ABORT.
func TestCloseAborts(t *testing.T) {
	s, p := attachedStream(t, false, nil, DefaultWindow, InitialWindow)
	p.mustNext(frameAck)
	_ = s.CloseWrite()
	p.mustNext(frameFin)
	_ = s.Close()
	p.mustNext(frameAbort)
	if s.Err() == nil {
		t.Fatal("no error")
	}
}

// TestCreditGrows: a sender that uses all its credit, to a reader that keeps up, gets more, up to the window ahead of
// what was read and never more.
func TestCreditGrows(t *testing.T) {
	s, p := attachedStream(t, false, nil, DefaultWindow, InitialWindow)
	go func() { _, _ = io.Copy(io.Discard, s) }()
	var sent, limit uint64 = 0, InitialWindow
	for range 40 {
		for sent < limit {
			n := min(uint64(maxPayload), limit-sent)
			p.data(int(n))
			sent += n
		}
		f := p.mustNext(frameAck)
		for f.off != sent {
			f = p.mustNext(frameAck)
		}
		if f.limit > f.off+DefaultWindow || f.limit < limit {
			t.Fatalf("limit %d, read %d, earlier limit %d", f.limit, f.off, limit)
		}
		limit = f.limit
		if limit-sent == DefaultWindow {
			return
		}
	}
	t.Fatalf("the credit didn't grow to the window: %d ahead", limit-sent)
}

// TestBudgetMinimum: a budget without room for MinWindow each way makes no stream; streams give everything back
// when they end.
func TestBudgetMinimum(t *testing.T) {
	b := NewBudget(3 * MinWindow)
	r1, ok := reserve(b, DefaultWindow)
	if !ok || r1 != 2*MinWindow {
		t.Fatalf("first: %d %v", r1, ok)
	}
	if _, ok := reserve(b, DefaultWindow); ok {
		t.Fatal("a second stream without room")
	}
	b.release(MinWindow + r1)
	if b.Used() != 0 {
		t.Fatal(b.Used())
	}
	s, _ := attachedStream(t, false, b, DefaultWindow, InitialWindow)
	if u := b.Used(); u != 3*MinWindow {
		t.Fatalf("used %d", u)
	}
	s.Abort()
	if u := b.Used(); u != 0 {
		t.Fatalf("used %d after the end", u)
	}
}
