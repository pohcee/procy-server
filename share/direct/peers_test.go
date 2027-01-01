package direct

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"testing"
	"time"
)

func newPeers(t testing.TB) *Peers {
	t.Helper()
	n, err := NewNet(nil, Port{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPeers(n)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(); n.Close() })
	return p
}

func peerUp(t testing.TB, a, b *Peers) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	id, offers, err := a.Offer(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	answers, err := b.Answer(ctx, "a", id, offers)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Connect(ctx, id, answers); err != nil {
		t.Fatal(err)
	}
	return id
}

func pair(t testing.TB, a, b *Peers, id, ticket string) (x, y PeerStream) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	take, forget := b.Expect(ticket)
	defer forget()
	x, err := a.Open(ctx, id, ticket)
	if err != nil {
		t.Fatal(err)
	}
	if y, err = take(ctx); err != nil {
		t.Fatal(err)
	}
	return x, y
}

func TestPeers(t *testing.T) {
	a, b := newPeers(t), newPeers(t)
	if a.Link("b") != "" || a.Busy("b") {
		t.Fatal("a link before there is one")
	}
	id := peerUp(t, a, b)
	if a.Link("b") != id || a.Link("c") != "" || a.Busy("b") || a.Failed("b") {
		t.Fatal("the link isn't there")
	}
	for !b.Has("a", id) {
		time.Sleep(10 * time.Millisecond)
	}
	if b.Has("c", id) || b.Link("a") != "" {
		t.Fatal("somebody else's link")
	}

	x, y := pair(t, a, b, id, "t1")
	data := make([]byte, 20<<20)
	_, _ = rand.Read(data)
	// each way, one direction ends before the other
	for _, s := range [][2]PeerStream{{x, y}, {y, x}} {
		go func() {
			_, _ = s[0].Write(data)
			_ = s[0].CloseWrite()
		}()
		if got, err := io.ReadAll(s[1]); err != nil || !bytes.Equal(got, data) {
			t.Fatalf("%d of %d bytes: %v", len(got), len(data), err)
		}
	}
	_ = x.Close()
	_ = y.Close()

	// what was written before Close arrives
	x, y = pair(t, a, b, id, "t2")
	if _, err := x.Write(data[:1<<20]); err != nil {
		t.Fatal(err)
	}
	_ = x.Close()
	if got, err := io.ReadAll(y); err != nil || !bytes.Equal(got, data[:1<<20]) {
		t.Fatalf("%d bytes: %v", len(got), err)
	}
	if _, err := y.Write(data); err == nil {
		t.Fatal("writing to a closed stream")
	}
	for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if _, n := a.Count(); n == 0 {
			break
		}
		if time.Since(start) > 10*time.Second {
			t.Fatal("streams are left")
		}
	}

	// a reader that stops makes the writer stop
	x, y = pair(t, a, b, id, "t3")
	wrote := make(chan int, 1)
	go func() {
		n, _ := x.Write(data)
		wrote <- n
	}()
	select {
	case <-wrote:
		t.Fatal("nobody read, and all was written")
	case <-time.After(500 * time.Millisecond):
	}
	b.Close()
	if n := <-wrote; n != peerWindow {
		t.Errorf("%d bytes were on their way", n)
	}
	if _, err := io.Copy(io.Discard, y); err == nil {
		t.Error("the stream ended in order")
	}
}

func TestPeersRefuse(t *testing.T) {
	a, b := newPeers(t), newPeers(t)
	id := peerUp(t, a, b)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// a ticket that nobody expects
	x, err := a.Open(ctx, id, "guessed")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = x.Read(make([]byte, 1)); err == nil {
		t.Fatal("an unknown ticket was taken")
	}
	if _, err = b.Open(ctx, id, "t"); !errors.Is(err, ErrNoLink) {
		t.Fatalf("the answering side opened a stream: %v", err)
	}
	for range maxPerPeer {
		var offers []string
		if id, offers, err = a.Offer(ctx, "b"); err != nil {
			t.Fatal(err)
		}
		if _, err = b.Answer(ctx, "a", id, offers); err != nil {
			break
		}
	}
	if !errors.Is(err, ErrPeersBusy) {
		t.Fatalf("too many links: %v", err)
	}
}

func TestPeersIdle(t *testing.T) {
	a, b := newPeers(t), newPeers(t)
	a.idle = 300 * time.Millisecond
	id := peerUp(t, a, b)
	x, y := pair(t, a, b, id, "t")
	time.Sleep(600 * time.Millisecond)
	if a.Link("b") == "" {
		t.Fatal("a link in use ended")
	}
	_ = x.Close()
	_ = y.Close()
	time.Sleep(time.Second)
	if a.Link("b") != "" {
		t.Fatal("an idle link stayed")
	}
}

func BenchmarkPeers(b *testing.B) {
	p, q := newPeers(b), newPeers(b)
	x, y := pair(b, p, q, peerUp(b, p, q), "t")
	buf := make([]byte, 1<<20)
	b.SetBytes(1 << 20)
	b.ResetTimer()
	go func() {
		for range b.N {
			_, _ = x.Write(buf)
		}
		_ = x.CloseWrite()
	}()
	if n, err := io.Copy(io.Discard, y); err != nil || n != int64(b.N)<<20 {
		b.Fatal(n, err)
	}
}
