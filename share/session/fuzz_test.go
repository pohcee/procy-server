// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"
)

func FuzzFrameReader(f *testing.F) {
	f.Add(appendAck(appendData(nil, []byte("abc")), 3, 9))
	f.Add(appendFin(nil, 0))
	f.Add([]byte{frameData, 0x3f, 0xfd})
	f.Fuzz(func(t *testing.T, b []byte) {
		fr := newFrameReader(bytes.NewReader(b))
		for range 1000 {
			fr2, err := fr.next()
			if err != nil {
				return
			}
			if len(fr2.payload) > maxPayload {
				t.Fatal(len(fr2.payload))
			}
		}
	})
}

// FuzzStreamPeer: whatever a peer sends on an attachment, the stream doesn't panic, keeps what waits for its
// application within the limit it gave, stays within its budget, and gives the budget back when it ends.
func FuzzStreamPeer(f *testing.F) {
	f.Add(appendFin(appendData(nil, []byte("abc")), 3), false)
	f.Add(appendAck(nil, 0, 1<<40), true)
	f.Add(append(appendData(nil, bytes.Repeat([]byte{1}, 1000)), frameAbort), false)
	f.Add(appendAck(appendAck(nil, 0, 1<<20), 0, 1<<19), true)
	f.Fuzz(func(t *testing.T, in []byte, person bool) {
		b := NewBudget(8 << 20)
		x, y := net.Pipe()
		s, p := attachedOn(t, person, b, 1<<20, InitialWindow, x, y)
		go func() { _, _ = io.Copy(io.Discard, p.c) }()
		go func() { _, _ = s.Write(make([]byte, 3<<20)) }()
		_, _ = p.c.Write(in)
		_ = p.c.Close()
		select {
		case <-s.Detached():
		case <-s.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("the stream didn't notice the end of the attachment")
		}
		s.mu.Lock()
		if uint64(s.rbuf.Len()) > s.limit /* #nosec G115 */ || s.kept.Len() > 1<<20 {
			t.Fatalf("waiting %d (limit %d), kept %d", s.rbuf.Len(), s.limit, s.kept.Len())
		}
		s.mu.Unlock()
		if b.Used() > b.Max() {
			t.Fatal(b.Used())
		}
		s.Abort()
		if b.Used() != 0 {
			t.Fatalf("budget %d after the end", b.Used())
		}
	})
}

// FuzzHello: the hello a device reads (on a new connection or an attachment) never panics the decoder, and what it
// decodes keeps its bounds checks meaningful.
func FuzzHello(f *testing.F) {
	f.Add([]byte(`{"target":"a:1","resume":{"id":"x","epoch":2,"received":5}}`))
	f.Add([]byte(`{"target":"a:1","resume":{"offer":true,"window":-1}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		var h Hello
		if json.Unmarshal(b, &h) != nil || h.Resume == nil {
			return
		}
		if l := firstLimit(h.Resume.Window); l == 0 {
			t.Fatal("a zero first limit")
		}
	})
}
