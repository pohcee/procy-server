// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestHolderLimits: beyond Max streams or the memory budget, a new connection works but isn't resumable, and the
// device says why once.
func TestHolderLimits(t *testing.T) {
	tgt, _ := startTarget(t, 1<<40, false)
	var mu sync.Mutex
	var logs []string
	w := newWorld(t, tgt, HolderOptions{Max: 2, Logf: func(f string, _ ...any) {
		mu.Lock()
		logs = append(logs, f)
		mu.Unlock()
	}}, 0)
	var conns []Conn
	for i := range 4 {
		c, _, err := w.person.open(context.Background(), true)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
		if _, ok := c.(*Stream); ok != (i < 2) {
			t.Fatalf("connection %d resumable: %v", i, ok)
		}
	}
	mu.Lock()
	if len(logs) != 1 || !strings.Contains(logs[0], "resume_max") {
		t.Errorf("logs %q", logs)
	}
	mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}

	tgt2, _ := startTarget(t, 1<<40, false)
	w2 := newWorld(t, tgt2, HolderOptions{MaxMemory: 5 * MinWindow}, 0)
	c, _, err := w2.person.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.(*Stream); !ok {
		t.Fatal("the first fits")
	}
	if _, m := w2.dev.holder.Used(); m > 5*MinWindow {
		t.Fatal(m)
	}
	c2, _, err := w2.person.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c2.(*Stream); ok {
		t.Fatal("the second doesn't fit")
	}
	_ = c.Close()
	_ = c2.Close()
}

// TestPersonBudget: a person whose budget can't take a stream doesn't offer resuming.
func TestPersonBudget(t *testing.T) {
	tgt, _ := startTarget(t, 1<<40, false)
	w := newWorld(t, tgt, HolderOptions{}, 0)
	w.person.budget = NewBudget(MinWindow)
	c, _, err := w.person.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.(*Stream); ok {
		t.Fatal("resumable without budget")
	}
	if w.person.budget.Used() != 0 {
		t.Fatal(w.person.budget.Used())
	}
	_ = c.Close()
}

// TestHolderClose ends every stream.
func TestHolderClose(t *testing.T) {
	tgt, res := startTarget(t, 1<<40, false)
	w := newWorld(t, tgt, HolderOptions{}, 0)
	s := openStream(t, w)
	w.dev.holder.Close()
	<-res
	waitDone(t, s, 5*time.Second)
	if k, m := w.dev.holder.Used(); k != 0 || m != 0 {
		t.Fatal(k, m)
	}
}

// TestEndMarkerOnlyForItsOwner: the end of a stream is told only to its person, target and id; anyone else learns
// nothing (resume_unknown).
func TestEndMarkerOnlyForItsOwner(t *testing.T) {
	h := NewHolder(HolderOptions{})
	h.ends["c"] = endMarker{id: "secret", personKey: "SHA256:p", target: "h:1", until: time.Now().Add(time.Minute)}
	h.endFIFO = []string{"c"}
	for _, c := range []struct{ key, target, id, want string }{
		{"SHA256:p", "h:1", "secret", CodeResumeClosed},
		{"SHA256:q", "h:1", "secret", CodeResumeUnknown},
		{"SHA256:p", "h:2", "secret", CodeResumeUnknown},
		{"SHA256:p", "h:1", "secreT", CodeResumeUnknown},
		{"SHA256:p", "h:1", "", CodeResumeUnknown},
	} {
		if s, code := h.lookup("c", c.key, c.target, c.id); s != nil || code != c.want {
			t.Errorf("%+v: %s", c, code)
		}
	}
	h.ends["c"] = endMarker{id: "secret", personKey: "SHA256:p", target: "h:1", until: time.Now().Add(-time.Second)}
	if _, code := h.lookup("c", "SHA256:p", "h:1", "secret"); code != CodeResumeUnknown {
		t.Errorf("an expired marker: %s", code)
	}
}
