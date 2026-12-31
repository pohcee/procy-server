package tunnelactivity

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeWriter struct {
	mu     sync.Mutex
	writes [][]Connection
	err    error
}

func (w *fakeWriter) Write(_ context.Context, cs []Connection) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return w.err
	}
	w.writes = append(w.writes, append([]Connection(nil), cs...))
	return nil
}

func (w *fakeWriter) all() []Connection {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []Connection
	for _, b := range w.writes {
		out = append(out, b...)
	}
	return out
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

var target = Target{TenantID: "org-a", ClientID: "c1", TunnelID: "1", Protocol: ProtocolTCP, Scheme: "ssh", LocalPort: 20005, Remote: "127.0.0.1:22"}

func newTestRecorder(w Writer, o Options) (*Recorder, *clock) {
	c := &clock{t: time.Date(2026, 11, 28, 10, 0, 5, 0, time.UTC)}
	o.Writer, o.Now, o.NodeID = w, c.now, "node-1"
	return New(o), c
}

func TestNilRecorderRecordsNothing(t *testing.T) {
	var r *Recorder
	tun := r.Tunnel(target)
	assert.Nil(t, tun)
	c := tun.Open(net.ParseIP("203.0.113.7"), 1)
	assert.Nil(t, c)
	c.Close(1, 2)
	c.Fail("x")
	tun.Deny(net.ParseIP("203.0.113.7"), "acl")
	assert.Nil(t, tun.WithProtocol(ProtocolUDP))
	r.Flush(context.Background(), true)
	assert.NoError(t, r.Close())
	r.Run(context.Background())
}

func TestOpenAndCloseInOneFlushAreOneWrite(t *testing.T) {
	w := &fakeWriter{}
	r, clk := newTestRecorder(w, Options{})
	c := r.Tunnel(target).Open(net.ParseIP("203.0.113.7"), 51234)
	clk.add(3 * time.Second)
	c.Close(100, 200)
	c.Close(1, 1) // only the first end counts
	r.Flush(context.Background(), false)

	got := w.all()
	require.Len(t, got, 1)
	g := got[0]
	assert.True(t, strings.HasPrefix(g.Key, "node-1:"), g.Key)
	assert.Equal(t, "org-a", string(g.TenantID))
	assert.Equal(t, "node-1", g.NodeID)
	assert.Equal(t, "c1", g.ClientID)
	assert.Equal(t, "1", g.TunnelID)
	assert.Equal(t, ProtocolTCP, g.Protocol)
	assert.Equal(t, "ssh", g.Scheme)
	assert.Equal(t, 20005, g.LocalPort)
	assert.Equal(t, "127.0.0.1:22", g.Remote)
	assert.Equal(t, "203.0.113.7", g.SourceIP)
	assert.Equal(t, 51234, g.SourcePort)
	assert.Equal(t, StatusAllowed, g.Status)
	assert.Equal(t, 1, g.Attempts)
	require.NotNil(t, g.EndedAt)
	assert.Equal(t, 3*time.Second, g.EndedAt.Sub(g.StartedAt))
	assert.EqualValues(t, 100, g.BytesToDevice)
	assert.EqualValues(t, 200, g.BytesToUser)
}

func TestOpenIsWrittenThenItsEnd(t *testing.T) {
	w := &fakeWriter{}
	r, _ := newTestRecorder(w, Options{})
	c := r.Tunnel(target).Open(net.ParseIP("198.51.100.1"), 1000)
	r.Flush(context.Background(), false)
	c.Fail("open channel: refused")
	r.Flush(context.Background(), false)

	require.Len(t, w.writes, 2)
	assert.Nil(t, w.writes[0][0].EndedAt)
	assert.Equal(t, StatusAllowed, w.writes[0][0].Status)
	assert.Equal(t, w.writes[0][0].Key, w.writes[1][0].Key)
	assert.Equal(t, StatusFailed, w.writes[1][0].Status)
	assert.Equal(t, "open channel: refused", w.writes[1][0].Reason)
	assert.NotNil(t, w.writes[1][0].EndedAt)
}

func TestKeysAreUnique(t *testing.T) {
	w := &fakeWriter{}
	r, _ := newTestRecorder(w, Options{})
	r2, _ := newTestRecorder(w, Options{})
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		for _, rec := range []*Recorder{r, r2} {
			k := rec.Tunnel(target).Open(net.ParseIP("203.0.113.7"), i).Key()
			assert.False(t, seen[k], k)
			seen[k] = true
			assert.LessOrEqual(t, len(k), 200)
		}
	}
}

func TestDenialsAreGroupedPerSourceAndWindow(t *testing.T) {
	w := &fakeWriter{}
	r, clk := newTestRecorder(w, Options{})
	tun := r.Tunnel(target)
	for i := 0; i < 50; i++ {
		tun.Deny(net.ParseIP("203.0.113.9"), "acl")
	}
	tun.Deny(net.ParseIP("203.0.113.10"), "acl")
	r.Flush(context.Background(), false)
	assert.Empty(t, w.all(), "the window is still counting")

	clk.add(10 * time.Second)
	tun.Deny(net.ParseIP("203.0.113.9"), "acl")
	clk.add(DenyWindow)
	tun.Deny(net.ParseIP("203.0.113.9"), "acl") // the next window
	r.Flush(context.Background(), false)

	got := w.all()
	require.Len(t, got, 2)
	bySource := map[string]Connection{}
	for _, c := range got {
		bySource[c.SourceIP] = c
	}
	g := bySource["203.0.113.9"]
	assert.Equal(t, StatusDenied, g.Status)
	assert.Equal(t, 51, g.Attempts)
	assert.Equal(t, 0, g.SourcePort)
	assert.Equal(t, "acl", g.Reason)
	require.NotNil(t, g.EndedAt)
	assert.Equal(t, 10*time.Second, g.EndedAt.Sub(g.StartedAt))
	assert.Equal(t, 1, bySource["203.0.113.10"].Attempts)

	r.Flush(context.Background(), true)
	got = w.all()
	require.Len(t, got, 3)
	assert.Equal(t, 1, got[2].Attempts)
}

func TestDenyGroupsAreBounded(t *testing.T) {
	w := &fakeWriter{}
	r, _ := newTestRecorder(w, Options{MaxDenyGroups: 2})
	tun := r.Tunnel(target)
	tun.Deny(net.ParseIP("203.0.113.1"), "acl")
	tun.Deny(net.ParseIP("203.0.113.2"), "acl")
	tun.Deny(net.ParseIP("203.0.113.3"), "acl")
	tun.Deny(net.ParseIP("203.0.113.1"), "acl") // an existing group still counts
	assert.EqualValues(t, 1, r.dropped.Load())
	r.Flush(context.Background(), true)
	assert.Len(t, w.all(), 2)
}

func TestOneTunnelsFloodOfSourcesOverflowsIntoOneGroup(t *testing.T) {
	w := &fakeWriter{}
	r, clk := newTestRecorder(w, Options{})
	flooded, other := r.Tunnel(target), r.Tunnel(Target{TenantID: "org-b", ClientID: "c9", TunnelID: "1"})
	for i := 0; i < MaxDenyGroupsPerTunnel+300; i++ {
		flooded.Deny(net.IPv4(198, 51, byte(i/256), byte(i%256)), "acl") //nolint:gosec // i < 65536
	}
	other.Deny(net.ParseIP("203.0.113.1"), "acl")
	assert.Zero(t, r.dropped.Load(), "nothing dropped: the rest is counted in the overflow group")
	clk.add(DenyWindow)
	r.Flush(context.Background(), false)
	var overflow *Connection
	n := map[string]int{}
	for _, c := range w.all() {
		n[c.ClientID]++
		if c.SourceIP == OverflowSource {
			overflow = &c
		}
	}
	assert.Equal(t, MaxDenyGroupsPerTunnel+1, n[target.ClientID], "one by one up to the limit, then the overflow group")
	assert.Equal(t, 1, n["c9"], "the other tunnel's denial is recorded")
	require.NotNil(t, overflow)
	assert.Equal(t, 300, overflow.Attempts)

	// the next window starts over
	flooded.Deny(net.ParseIP("203.0.113.50"), "acl")
	r.Flush(context.Background(), true)
	assert.Equal(t, "203.0.113.50", w.all()[len(w.all())-1].SourceIP)
}

func TestFullQueueDrops(t *testing.T) {
	w := &fakeWriter{}
	r, _ := newTestRecorder(w, Options{QueueSize: 3})
	tun := r.Tunnel(target)
	for i := 0; i < 5; i++ {
		tun.Open(net.ParseIP("203.0.113.7"), i)
	}
	assert.EqualValues(t, 2, r.dropped.Load())
	r.Flush(context.Background(), false)
	assert.Len(t, w.all(), 3)
}

func TestFailedWriteIsRetried(t *testing.T) {
	w := &fakeWriter{err: errors.New("database down")}
	r, _ := newTestRecorder(w, Options{})
	tun := r.Tunnel(target)
	c := tun.Open(net.ParseIP("203.0.113.7"), 1)
	tun.Open(net.ParseIP("203.0.113.7"), 2)
	r.Flush(context.Background(), false)
	c.Close(5, 6)
	r.Flush(context.Background(), false)

	w.mu.Lock()
	w.err = nil
	w.mu.Unlock()
	r.Flush(context.Background(), false)
	got := w.all()
	require.Len(t, got, 2)
	assert.Equal(t, 1, got[0].SourcePort)
	assert.NotNil(t, got[0].EndedAt, "the end replaced the open write")
	assert.Equal(t, 2, got[1].SourcePort)
}

func TestRetriesAreBoundedByTheQueueSize(t *testing.T) {
	w := &fakeWriter{err: errors.New("database down")}
	r, _ := newTestRecorder(w, Options{QueueSize: 2})
	tun := r.Tunnel(target)
	tun.Open(net.ParseIP("203.0.113.7"), 1)
	tun.Open(net.ParseIP("203.0.113.7"), 2)
	r.Flush(context.Background(), false)
	tun.Open(net.ParseIP("203.0.113.7"), 3)
	r.Flush(context.Background(), false) // 3 pending, 2 kept: the oldest is dropped

	w.mu.Lock()
	w.err = nil
	w.mu.Unlock()
	r.Flush(context.Background(), false)
	got := w.all()
	require.Len(t, got, 2)
	assert.Equal(t, []int{2, 3}, []int{got[0].SourcePort, got[1].SourcePort})
}

func TestCoalesceNeverUndoesAnEnd(t *testing.T) {
	end := time.Now()
	in := []Connection{
		{Key: "a"}, {Key: "b"}, {Key: "a", EndedAt: &end}, {Key: "a"},
	}
	out := coalesce(in)
	require.Len(t, out, 2)
	assert.Equal(t, "a", out[0].Key)
	assert.NotNil(t, out[0].EndedAt)
	assert.Equal(t, "b", out[1].Key)
}

func TestWritesAreBatched(t *testing.T) {
	w := &fakeWriter{}
	r, _ := newTestRecorder(w, Options{})
	tun := r.Tunnel(target)
	for i := 0; i < writeBatch+10; i++ {
		tun.Open(net.ParseIP("203.0.113.7"), i)
	}
	r.Flush(context.Background(), false)
	require.Len(t, w.writes, 2)
	assert.Len(t, w.writes[0], writeBatch)
	assert.Len(t, w.writes[1], 10)
}

func TestRunFlushesPeriodically(t *testing.T) {
	w := &fakeWriter{}
	r := New(Options{NodeID: "n", Writer: w, FlushInterval: 10 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	r.Tunnel(target).Open(net.ParseIP("2001:db8::1"), 1)
	assert.Eventually(t, func() bool { return len(w.all()) == 1 }, time.Second, 5*time.Millisecond)
	assert.Equal(t, "2001:db8::1", w.all()[0].SourceIP)
	cancel()
	<-done
}

func TestWithProtocol(t *testing.T) {
	w := &fakeWriter{}
	r, _ := newTestRecorder(w, Options{})
	tun := r.Tunnel(target)
	tun.WithProtocol(ProtocolUDP).Open(net.ParseIP("203.0.113.7"), 1)
	tun.Open(net.ParseIP("203.0.113.7"), 2)
	r.Flush(context.Background(), false)
	got := w.all()
	require.Len(t, got, 2)
	assert.Equal(t, ProtocolUDP, got[0].Protocol)
	assert.Equal(t, ProtocolTCP, got[1].Protocol)
}

func TestClip(t *testing.T) {
	assert.Equal(t, "short", clip("short"))
	long := strings.Repeat("é", 150) // 300 bytes
	c := clip(long)
	assert.LessOrEqual(t, len(c), maxReason)
	assert.Equal(t, strings.Repeat("é", 100), c)
}

func TestConcurrentUse(t *testing.T) {
	w := &fakeWriter{}
	r := New(Options{NodeID: "n", Writer: w, FlushInterval: time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tun := r.Tunnel(target)
			for i := 0; i < 200; i++ {
				c := tun.Open(net.ParseIP("203.0.113.7"), i)
				tun.Deny(net.ParseIP("198.51.100.4"), "acl")
				c.Close(1, 1)
			}
		}()
	}
	wg.Wait()
	cancel()
	<-done
	require.NoError(t, r.Close())
	n := 0
	for _, c := range w.all() {
		if c.Status == StatusAllowed && c.EndedAt != nil {
			n++
		}
	}
	assert.Equal(t, 1600, n)
}

func TestCloseAt(t *testing.T) {
	w := &fakeWriter{}
	r, clk := newTestRecorder(w, Options{})
	c := r.Tunnel(target).Open(net.ParseIP("203.0.113.7"), 1)
	last := clk.now().Add(5 * time.Second)
	clk.add(2 * time.Minute)
	c.CloseAt(last, 3, 4)
	r.Flush(context.Background(), false)
	got := w.all()
	require.Len(t, got, 1)
	assert.True(t, got[0].EndedAt.Equal(last))
	r.Tunnel(target).Drop()
	assert.EqualValues(t, 1, r.dropped.Load())
}

// What goes directly between the two ends is written when that starts, and added to what the server carried at the end.
func TestDirect(t *testing.T) {
	w := &fakeWriter{}
	r, _ := newTestRecorder(w, Options{})
	c := r.Tunnel(Target{TunnelID: "d1", Protocol: ProtocolDoor}).Open(net.ParseIP("192.0.2.9"), 5)
	r.Flush(context.Background(), false)
	c.Direct(10, 20)
	r.Flush(context.Background(), false)
	c.Direct(1000, 2000)
	c.Direct(5, -1) // a device that counts back changes nothing
	r.Flush(context.Background(), false)
	c.Close(1, 2)
	c.Direct(9999, 9999)
	r.Flush(context.Background(), false)
	got := w.all()
	require.Len(t, got, 3)
	assert.Equal(t, "", got[0].Path)
	assert.Equal(t, PathDirect, got[1].Path)
	assert.Equal(t, int64(1001), got[2].BytesToDevice)
	assert.Equal(t, int64(2002), got[2].BytesToUser)
	keys := map[string]bool{}
	for _, x := range got {
		keys[x.WriteKey()] = true
	}
	assert.Len(t, keys, 3)
	(*Conn)(nil).Direct(1, 1)
}
