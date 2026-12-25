// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"runtime"
	"testing"
	"time"
)

// Stress tests: short in normal runs; RESUME_RUNS, RESUME_EVERY and RESUME_SIZE make them longer, e.g.
//
//	RESUME_RUNS=300 RESUME_EVERY=5ms go test -count=1 -run TestRandomCuts -v

func openStream(t testing.TB, w *world) *Stream {
	t.Helper()
	c, _, err := w.person.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := c.(*Stream)
	if !ok {
		t.Fatalf("not resumable: %T", c)
	}
	return s
}

func waitDone(t testing.TB, s *Stream, d time.Duration) {
	t.Helper()
	select {
	case <-s.Done():
	case <-time.After(d):
		t.Fatalf("the stream didn't end within %v (stats %+v)", d, s.Stats())
	}
}

// TestResumeBasic: a resumable stream without cuts, both ways, ends cleanly on both sides and gives the budget back.
func TestResumeBasic(t *testing.T) {
	before := runtime.NumGoroutine()
	const n = 4 << 20
	tgt, res := startTarget(t, n, false)
	w := newWorld(t, tgt, HolderOptions{}, 0)
	w.person.budget = NewBudget(DefaultDialMemory)
	s := openStream(t, w)
	g, err := transfer(s, n, false)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	g2 := <-res
	waitDone(t, s, 5*time.Second)
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	if g.n != n || g.sum != seededSum(2, n) || g2.n != n || g2.sum != seededSum(1, n) {
		t.Fatalf("person got %d, target got %d", g.n, g2.n)
	}
	waitFor(t, func() bool { k, m := w.dev.holder.Used(); return k == 0 && m == 0 })
	if u := w.person.budget.Used(); u != 0 {
		t.Errorf("person's budget %d after the end", u)
	}
	w.close()
	waitGoroutines(t, before+2)
}

// settled: the device's Holder holds no stream and no memory, and its end markers are gone once the hold time
// passed.
func settled(t testing.TB, w *world) {
	t.Helper()
	h := w.dev.holder
	waitFor(t, func() bool { k, m := h.Used(); return k == 0 && m == 0 })
	waitFor(t, func() bool { w.dev.mu.Lock(); defer w.dev.mu.Unlock(); return w.dev.finished == len(w.dev.opened) })
	w.dev.mu.Lock()
	bad := w.dev.bad
	w.dev.mu.Unlock()
	if len(bad) > 0 {
		t.Fatalf("%q", bad)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.purgeAtLocked(time.Now().Add(h.o.Hold + time.Second))
	if len(h.ends) != 0 || len(h.endFIFO) != 0 {
		t.Fatalf("%d end markers outlive the hold time", len(h.ends))
	}
}

func waitFor(t testing.TB, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 5 s")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestRandomCuts: both directions at once, cut at random moments; a third of the cuts leave the device's attachment
// half dead (the newer epoch must displace it). Everything arrives byte for byte, and both ends end cleanly after
// Close at once after the copies (as Relay does).
func TestRandomCuts(t *testing.T) {
	goroutines := runtime.NumGoroutine()
	runs := envInt("RESUME_RUNS", 4)
	n := int64(envInt("RESUME_SIZE", 4<<20))
	every := envDuration("RESUME_EVERY", 20*time.Millisecond)
	want1, want2 := seededSum(1, n), seededSum(2, n)
	var cuts, attaches, closedAnswers, strays int
	var resent uint64
	for run := range runs {
		t.Run(fmt.Sprint(run), func(t *testing.T) {
			tgt, res := startTarget(t, n, false)
			w := newWorld(t, tgt, HolderOptions{Window: 1 << 20}, 0)
			w.person.window = 1 << 20
			s := openStream(t, w)
			stop := make(chan struct{})
			go cutter(w.relay, every, 0.33, stop, rand.New(rand.NewPCG(uint64(run), 7) /* #nosec G115 */))
			g1, err := transfer(s, n, false)
			close(stop)
			if err != nil {
				t.Fatalf("run %d: person: %v", run, err)
			}
			_ = s.Close()
			var g2 got
			select {
			case g2 = <-res:
			case <-time.After(30 * time.Second):
				t.Fatalf("run %d: the target didn't end", run)
			}
			waitDone(t, s, 30*time.Second)
			if s.Err() != nil {
				t.Fatalf("run %d: ended with %v", run, s.Err())
			}
			if g1.n != n || g1.sum != want2 {
				t.Fatalf("run %d: person got %d bytes, wrong=%v", run, g1.n, g1.sum != want2)
			}
			if g2.n != n || g2.sum != want1 {
				time.Sleep(time.Second)
				all := []got{g2}
				for len(res) > 0 {
					all = append(all, <-res)
				}
				w.dev.mu.Lock()
				for _, g := range all {
					t.Logf("run %d: the target got %d bytes from %s (dialed by this device: %v), err %v, first bytes %q",
						run, g.n, g.remote, w.dev.dialed[g.remote], g.err, g.head)
				}
				t.Fatalf("run %d: target got %d bytes (%v), wrong=%v; person %+v; device %q; device dialed from %v",
					run, g2.n, g2.err, g2.sum != want1, s.Stats(), w.dev.log, w.dev.dialed)
			}
			if !w.dev.dialed[g2.remote] {
				t.Fatalf("run %d: the target's connection from %s isn't the device's", run, g2.remote)
			}
			settled(t, w)
			w.dev.mu.Lock()
			attaches += w.dev.attaches
			w.dev.mu.Unlock()
			closedAnswers += w.dev.refusedCount(CodeResumeClosed)
			w.dev.mu.Lock()
			strays += w.dev.strays
			bad := w.dev.bad
			w.dev.mu.Unlock()
			if len(bad) > 0 {
				t.Fatalf("run %d: %q", run, bad)
			}
			cuts += w.relay.Cuts()
			resent += s.Stats().Resent
			w.close()
		})
	}
	waitGoroutines(t, goroutines+2)
	t.Logf("%d runs x 2 x %d MiB: %d cuts, %d attachments, person resent %d KiB, %d clean ends confirmed by the end marker, %d stray dials",
		runs, n>>20, cuts, attaches, resent>>10, closedAnswers, strays)
}

// TestHalfCloseCuts: the person sends everything and closes its side; the target answers only after EOF. Cuts in
// both phases.
func TestHalfCloseCuts(t *testing.T) {
	runs := envInt("RESUME_RUNS", 3)
	n := int64(envInt("RESUME_SIZE", 2<<20))
	for run := range runs {
		tgt, res := startTarget(t, n, true)
		w := newWorld(t, tgt, HolderOptions{}, 0)
		s := openStream(t, w)
		stop := make(chan struct{})
		go cutter(w.relay, 15*time.Millisecond, 0.5, stop, rand.New(rand.NewPCG(uint64(run), 9)))
		g1, err := transfer(s, n, true)
		close(stop)
		if err != nil {
			t.Fatal(err)
		}
		g2 := <-res
		if g1.n != n || g1.sum != seededSum(2, n) || g2.n != n || g2.sum != seededSum(1, n) {
			t.Fatalf("run %d: person got %d, target got %d", run, g1.n, g2.n)
		}
		_ = s.Close()
		waitDone(t, s, 10*time.Second)
		if s.Err() != nil {
			t.Fatal(s.Err())
		}
		settled(t, w)
		w.close()
	}
}

// TestEndMarker: cut right when the person has read EOF, so that the device's last ACK is often lost after the
// device ended the stream: the person still ends cleanly (resume_closed).
func TestEndMarker(t *testing.T) {
	runs := envInt("RESUME_RUNS", 30)
	const n = 64 << 10
	viaMarker := 0
	for range runs {
		tgt, res := startTarget(t, n, false)
		w := newWorld(t, tgt, HolderOptions{}, 2*time.Millisecond)
		s := openStream(t, w)
		if _, err := transfer(s, n, false); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(rand.IntN(4000)) * time.Microsecond)
		w.relay.cut(false)
		_ = s.Close()
		<-res
		waitDone(t, s, 10*time.Second)
		if s.Err() != nil {
			t.Fatalf("ended with %v", s.Err())
		}
		viaMarker += w.dev.refusedCount(CodeResumeClosed)
		settled(t, w)
		w.close()
	}
	t.Logf("%d clean ends after a cut at the end, %d of them confirmed by the end marker", runs, viaMarker)
	if runs >= 30 && viaMarker == 0 {
		t.Error("no end was confirmed by the end marker: the test doesn't test it")
	}
}

// TestDeliberateClose: Close before the end (ABORT) closes the device's target at once; no hold.
func TestDeliberateClose(t *testing.T) {
	tgt, res := startTarget(t, 1<<30, false)
	w := newWorld(t, tgt, HolderOptions{}, 0)
	s := openStream(t, w)
	if _, err := io.CopyN(io.Discard, s, 1<<20); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_ = s.Close()
	select {
	case <-res:
	case <-time.After(5 * time.Second):
		t.Fatal("the target wasn't closed")
	}
	settled(t, w)
	t.Logf("the device closed the target %v after the person's Close", time.Since(start).Round(time.Microsecond))
}

// TestTargetAbort: the target resets: the device sends ABORT and the person's Read fails with ErrAborted.
func TestTargetAbort(t *testing.T) {
	tgt, _ := startTarget(t, 1<<30, false)
	w := newWorld(t, tgt, HolderOptions{}, 0)
	s := openStream(t, w)
	if _, err := io.CopyN(io.Discard, s, 64<<10); err != nil {
		t.Fatal(err)
	}
	if !w.dev.holder.Drop(firstHeldID(t, w.dev.holder), "access_lost") {
		t.Fatal("Drop: unknown")
	}
	waitDone(t, s, 5*time.Second)
	if s.Err() != ErrAborted {
		t.Fatalf("person: %v, want ErrAborted", s.Err())
	}
	settled(t, w)
}

func firstHeldID(t testing.TB, h *Holder) string {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	for id := range h.streams {
		return id
	}
	t.Fatal("no stream held")
	return ""
}

// TestHoldExpires: no new attachment: the device closes the target the hold time after the drop; the person gives
// up at its own limit.
func TestHoldExpires(t *testing.T) {
	tgt, res := startTarget(t, 1<<30, false)
	w := newWorld(t, tgt, HolderOptions{Hold: 500 * time.Millisecond}, 0)
	w.person.give = time.Second
	s := openStream(t, w)
	if _, err := io.CopyN(io.Discard, s, 1<<20); err != nil {
		t.Fatal(err)
	}
	_ = w.relay.l.Close() // the server is gone for good
	w.relay.cut(false)
	start := time.Now()
	select {
	case <-res:
	case <-time.After(5 * time.Second):
		t.Fatal("the target wasn't closed")
	}
	el := time.Since(start)
	if el < 400*time.Millisecond || el > 2*time.Second {
		t.Errorf("target closed %v after the cut, hold 500 ms", el)
	}
	waitDone(t, s, 5*time.Second)
	t.Logf("target closed %v after the cut (hold 500 ms); the person gave up: %v", el.Round(time.Millisecond), s.Err())
}

// TestRacingAttachments: while the person's keeper attaches again after cuts (half the cuts leave the device's leg
// half dead), late attempts with the current or an older epoch race it. They are refused as stale and never disturb
// the stream; every byte arrives once.
func TestRacingAttachments(t *testing.T) {
	n := int64(envInt("RESUME_SIZE", 8<<20)) * 4
	tgt, res := startTarget(t, n, false)
	w := newWorld(t, tgt, HolderOptions{}, 0)
	c, id, err := w.person.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	s := c.(*Stream)
	ds := deviceStream(t, w, id)
	stop := make(chan struct{})
	racerDone := make(chan int)
	go cutter(w.relay, envDuration("RESUME_EVERY", 15*time.Millisecond), 0.5, stop, rand.New(rand.NewPCG(1, 2)))
	go func() {
		stale := 0
		defer func() { racerDone <- stale }()
		for {
			select {
			case <-stop:
				return
			default:
			}
			time.Sleep(time.Millisecond)
			ds.mu.Lock()
			e := ds.epoch - rand.Uint64N(2) // equal to the device's last accepted one, or older
			ds.mu.Unlock()
			a, err := rawAttach(w, id, s.id, e, 0, w.person.key)
			if err == nil && a.Code == CodeResumeStale {
				stale++
			} else if err == nil && a.OK {
				t.Errorf("a stale attempt (epoch %d) was taken", e)
				return
			}
		}
	}()
	g1, err := transfer(s, n, false)
	close(stop)
	stale := <-racerDone
	if err != nil {
		t.Fatal(err)
	}
	g2 := <-res
	if g1.n != n || g1.sum != seededSum(2, n) || g2.n != n || g2.sum != seededSum(1, n) {
		t.Fatalf("person got %d, target got %d", g1.n, g2.n)
	}
	_ = s.Close()
	waitDone(t, s, 10*time.Second)
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	settled(t, w)
	t.Logf("%d attachments, %d cuts, %d stale attempts refused", s.Stats().Attachments, w.relay.Cuts(), stale)
}
