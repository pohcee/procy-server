// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"io"
	"os"
	"runtime"
	"testing"
	"time"
)

// Measurements, with RESUME_MEASURE=1:
//
//	RESUME_MEASURE=1 go test -count=1 -run 'TestThroughput|TestReattachTime|TestIdleMemory' -v

func measuring(t *testing.T) {
	if os.Getenv("RESUME_MEASURE") == "" {
		t.Skip("RESUME_MEASURE=1")
	}
}

// TestThroughput: device → person, one direction, no cuts: today's connection against a resumable one, through the
// relay. With a round trip, the relay keeps at most 2 MiB on the way, released a round trip later, as the SSH
// channel's window between server and device.
func TestThroughput(t *testing.T) {
	measuring(t)
	type cfg struct {
		rtt time.Duration
		n   int64
	}
	for _, k := range []cfg{{0, 2 << 30}, {10 * time.Millisecond, 512 << 20}, {50 * time.Millisecond, 128 << 20}} {
		var rate [2]float64
		for i, resume := range []bool{false, true} {
			tgt, _ := startTarget(t, k.n, false)
			w := newWorld(t, tgt, HolderOptions{}, k.rtt/2)
			if k.rtt > 0 {
				w.relay.inflight = 2 << 20
			}
			c, _, err := w.person.open(context.Background(), resume)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := c.(*Stream); ok != resume {
				t.Fatalf("resumable %v", ok)
			}
			start := time.Now()
			_ = c.CloseWrite()
			got, err := io.Copy(io.Discard, c)
			el := time.Since(start)
			if err != nil || got != k.n {
				t.Fatalf("%d of %d: %v", got, k.n, err)
			}
			rate[i] = float64(k.n) / el.Seconds() / (1 << 20)
			_ = c.Close()
			w.close()
		}
		t.Logf("round trip %4v: today %7.1f MiB/s, resumable %7.1f MiB/s (%.0f %%)", k.rtt, rate[0], rate[1], 100*rate[1]/rate[0])
		if k.rtt > 0 && rate[1] < 0.9*rate[0] {
			t.Errorf("round trip %v: resumable %.1f MiB/s, today %.1f MiB/s", k.rtt, rate[1], rate[0])
		}
	}
}

// TestReattachTime: from a cut to bytes flowing again on loopback (TCP, TLS 1.3 with Ed25519 both ways, hello,
// answer, resend).
func TestReattachTime(t *testing.T) {
	measuring(t)
	tgt, _ := startTarget(t, 1<<40, false)
	w := newWorld(t, tgt, HolderOptions{}, 0)
	s := openStream(t, w)
	buf := make([]byte, 64<<10)
	var total time.Duration
	const n = 200
	for range n {
		if _, err := io.ReadFull(s, buf); err != nil {
			t.Fatal(err)
		}
		a := s.Stats().Attachments
		w.relay.cut(false)
		start := time.Now()
		for s.Stats().Attachments == a {
			time.Sleep(20 * time.Microsecond)
			if time.Since(start) > 3*time.Second {
				t.Fatal("not attached again")
			}
		}
		total += time.Since(start)
	}
	t.Logf("cut to attached again: %v on average over %d cuts", total/n, n)
}

func heapNow() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// TestIdleMemory: idle connections after a 4 KiB exchange (both ends, relay and target in this process): heap per
// connection, today and resumable, and the budget each end takes.
func TestIdleMemory(t *testing.T) {
	measuring(t)
	const n = 500
	for _, resume := range []bool{false, true} {
		tgt, _ := startTarget(t, 4096, true)
		w := newWorld(t, tgt, HolderOptions{Max: n, MaxMemory: 1 << 30}, 0)
		w.person.budget = NewBudget(1 << 30)
		before := heapNow()
		var keep []Conn
		for range n {
			c, _, err := w.person.open(context.Background(), resume)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.Write(make([]byte, 4096)); err != nil {
				t.Fatal(err)
			}
			keep = append(keep, c)
		}
		time.Sleep(300 * time.Millisecond) // ACKs
		after := heapNow()
		_, devMem := w.dev.holder.Used()
		t.Logf("resumable %v: %.1f KiB heap per connection (both ends, relay, target); budget per stream: person %d KiB, device %d KiB",
			resume, float64(after-before)/n/1024, w.person.budget.Used()/n>>10, devMem/n>>10)
		for _, c := range keep {
			_ = c.Close()
		}
		w.close()
	}
}
