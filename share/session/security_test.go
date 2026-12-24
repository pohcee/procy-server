// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

// rawAttach makes one attachment attempt by hand through the world's relay: TLS with key, a resume hello with id,
// epoch and received, and the answer. The attempt's connection is closed afterwards (if it was taken, the stream sees
// a drop).
func rawAttach(w *world, connID, id string, epoch, received uint64, key Key) (Answer, error) {
	return rawAttachHello(w, connID, key, Hello{Target: w.person.target,
		Resume: &ResumeHello{ID: id, Epoch: epoch, Received: received}})
}

func rawAttachHello(w *world, connID string, key Key, h Hello) (Answer, error) {
	raw, err := w.relay.dial()
	if err != nil {
		return Answer{}, err
	}
	defer raw.Close()
	if _, err := fmt.Fprintf(raw, "attach %s\n", connID); err != nil {
		return Answer{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tc, err := clientHandshake(ctx, raw, DialOptions{Key: key, ALPN: ALPNPerson}, w.dev.key.Fingerprint())
	if err != nil {
		return Answer{}, err
	}
	if err := writeMessage(tc, h); err != nil {
		return Answer{}, err
	}
	var a Answer
	err = readMessage(tc, &a)
	return a, err
}

// snapshot is the state of a stream that a refused attempt must not change.
type snapshot struct {
	epoch       uint64
	att         *attachment
	attachments int
	ended       bool
	holdTimer   bool
}

func snap(s *Stream) snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return snapshot{s.epoch, s.att, s.st.Attachments, s.ended, s.holdTimer != nil}
}

func deviceStream(t testing.TB, w *world, connID string) *Stream {
	t.Helper()
	w.dev.holder.mu.Lock()
	defer w.dev.holder.mu.Unlock()
	hs, ok := w.dev.holder.streams[connID]
	if !ok {
		t.Fatal("not held")
	}
	return hs.s
}

// TestRefusedAttachmentsChangeNothing: an attempt with another person's key, another target, a wrong id, a stale or
// equal epoch, an unknown stream, or no resume at all is refused, and the running attachment carries on untouched.
func TestRefusedAttachmentsChangeNothing(t *testing.T) {
	tgt, _ := startTarget(t, 1<<40, false)
	w := newWorld(t, tgt, HolderOptions{}, 0)
	c, connID, err := w.person.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	s := c.(*Stream)
	if _, err := io.CopyN(io.Discard, s, 1<<20); err != nil {
		t.Fatal(err)
	}
	ds := deviceStream(t, w, connID)
	before := snap(ds)
	other := rigKey(t)
	wrongID := s.id[:len(s.id)-1] + "A"
	if wrongID == s.id {
		wrongID = s.id[:len(s.id)-1] + "B"
	}
	for _, c := range []struct {
		name string
		key  Key
		conn string
		h    Hello
		want string
	}{
		{"another person's key", other, connID, Hello{Target: w.person.target, Resume: &ResumeHello{ID: s.id, Epoch: 9}}, CodeWrongKey},
		{"another target", w.person.key, connID, Hello{Target: "127.0.0.1:1", Resume: &ResumeHello{ID: s.id, Epoch: 9}}, CodeBadHello},
		{"a wrong id", w.person.key, connID, Hello{Target: w.person.target, Resume: &ResumeHello{ID: wrongID, Epoch: 9}}, CodeResumeUnknown},
		{"an empty id", w.person.key, connID, Hello{Target: w.person.target, Resume: &ResumeHello{Epoch: 9}}, CodeBadHello},
		{"a long id", w.person.key, connID, Hello{Target: w.person.target, Resume: &ResumeHello{ID: s.id + string(make([]byte, 64)), Epoch: 9}}, CodeBadHello},
		{"epoch 0", w.person.key, connID, Hello{Target: w.person.target, Resume: &ResumeHello{ID: s.id}}, CodeBadHello},
		{"an equal epoch", w.person.key, connID, Hello{Target: w.person.target, Resume: &ResumeHello{ID: s.id, Epoch: 1}}, CodeResumeStale},
		{"an offer", w.person.key, connID, Hello{Target: w.person.target, Resume: &ResumeHello{Offer: true, ID: s.id, Epoch: 9}}, CodeBadHello},
		{"no resume", w.person.key, connID, Hello{Target: w.person.target}, CodeBadHello},
		{"another stream", w.person.key, "c-none", Hello{Target: w.person.target, Resume: &ResumeHello{ID: s.id, Epoch: 9}}, CodeResumeUnknown},
	} {
		a, err := rawAttachHello(w, c.conn, c.key, c.h)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if a.OK || a.Code != c.want {
			t.Errorf("%s: answer %+v, want %s", c.name, a, c.want)
		}
		if after := snap(ds); after != before {
			t.Fatalf("%s changed the stream: %+v → %+v", c.name, before, after)
		}
	}
	// the stream still flows on its first attachment
	if _, err := io.CopyN(io.Discard, s, 1<<20); err != nil {
		t.Fatal(err)
	}
	if st := s.Stats(); st.Attachments != 1 {
		t.Errorf("person's attachments %d", st.Attachments)
	}
}

// TestRefusalsWhileDetachedKeepTheHold: attempts that fail don't restart or stop the hold time, which counts from the
// drop.
func TestRefusalsWhileDetachedKeepTheHold(t *testing.T) {
	tgt, res := startTarget(t, 1<<40, false)
	w := newWorld(t, tgt, HolderOptions{Hold: 600 * time.Millisecond}, 0)
	w.person.give = time.Hour
	c, connID, err := w.person.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	s := c.(*Stream)
	if _, err := io.CopyN(io.Discard, s, 64<<10); err != nil {
		t.Fatal(err)
	}
	// keep the person's keeper away: every attachment goes nowhere
	w.person.offline.Store(true)
	start := time.Now()
	w.relay.cut(false)
	for time.Since(start) < 400*time.Millisecond {
		if a, err := rawAttach(w, connID, "wrong", 99, 0, w.person.key); err == nil && a.OK {
			t.Fatal("taken")
		}
		if a, err := rawAttach(w, connID, s.id, 1, 0, w.person.key); err == nil && a.OK {
			t.Fatal("stale taken")
		}
	}
	select {
	case <-res:
	case <-time.After(3 * time.Second):
		t.Fatal("not expired")
	}
	if el := time.Since(start); el > 900*time.Millisecond {
		t.Errorf("expired %v after the drop, hold 600 ms", el)
	}
	s.Abort()
}

// TestBadOffsetEndsStream: an authenticated attachment whose offset is outside what is kept ends the stream on both
// sides (resume_bad).
func TestBadOffsetEndsStream(t *testing.T) {
	tgt, res := startTarget(t, 1<<40, false)
	w := newWorld(t, tgt, HolderOptions{}, 0)
	c, connID, err := w.person.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	s := c.(*Stream)
	if _, err := io.CopyN(io.Discard, s, 1<<20); err != nil {
		t.Fatal(err)
	}
	a, err := rawAttach(w, connID, s.id, 5, 1<<50, w.person.key)
	if err != nil || a.Code != CodeResumeBad {
		t.Fatalf("%+v %v", a, err)
	}
	<-res
	waitDone(t, s, 5*time.Second)
}

// TestDropWhileDetached: Holder.Drop of a detached stream closes the target at once; Held lists it until then.
func TestDropWhileDetached(t *testing.T) {
	tgt, res := startTarget(t, 1<<40, false)
	w := newWorld(t, tgt, HolderOptions{}, 0)
	w.person.offline.Store(true)
	raw, err := newRelayDial(w)
	if err != nil {
		t.Fatal(err)
	}
	_ = raw
	c, connID, err := w.person.openVia(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	s := c.(*Stream)
	if _, err := io.CopyN(io.Discard, s, 64<<10); err != nil {
		t.Fatal(err)
	}
	if k, tg, ok := w.dev.holder.Find(connID); !ok || k != w.person.key.Fingerprint() || tg != w.person.target {
		t.Fatalf("Find: %q %q %v", k, tg, ok)
	}
	if len(w.dev.holder.Held()) != 0 {
		t.Fatal("an attached stream is listed as held")
	}
	w.relay.cut(false)
	waitFor(t, func() bool { return len(w.dev.holder.Held()) == 1 })
	h := w.dev.holder.Held()[0]
	if h.ConnectionID != connID || h.Person != "p" || h.PersonKey != w.person.key.Fingerprint() || h.Target != w.person.target || time.Since(h.Since) > 5*time.Second {
		t.Fatalf("Held: %+v", h)
	}
	if !w.dev.holder.Drop(connID, "access_lost") {
		t.Fatal("Drop: unknown")
	}
	select {
	case <-res:
	case <-time.After(3 * time.Second):
		t.Fatal("the target wasn't closed")
	}
	if w.dev.holder.Drop(connID, "access_lost") {
		t.Error("dropped twice")
	}
	if _, _, ok := w.dev.holder.Find(connID); ok {
		t.Error("found after Drop")
	}
	s.Abort()
}

// TestAttachTimeout: a peer that opens an attachment channel and says nothing is given up after attachTimeout.
func TestAttachTimeout(t *testing.T) {
	old := attachTimeout
	attachTimeout = 200 * time.Millisecond
	t.Cleanup(func() { attachTimeout = old })
	h := NewHolder(HolderOptions{})
	defer h.Close()
	a, b := net.Pipe()
	defer b.Close()
	k := rigKey(t)
	errc := make(chan error, 1)
	go func() {
		errc <- AcceptAttach(context.Background(), hide{a}, AcceptOptions{Key: k, ALPN: ALPNPerson, Holder: h,
			Check: func(string, Hello) *Refused { return nil }}, "c")
	}()
	select {
	case err := <-errc:
		if err == nil {
			t.Fatal("nil")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("AcceptAttach didn't give up")
	}
}
