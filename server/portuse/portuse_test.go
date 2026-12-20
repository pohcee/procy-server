package portuse

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/tenant"
)

type fakeWriter struct {
	mu     sync.Mutex
	writes [][]Item
	err    error
}

func (w *fakeWriter) Write(_ context.Context, items []Item) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return w.err
	}
	w.writes = append(w.writes, append([]Item(nil), items...))
	return nil
}

var t0 = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

func TestThousandConnectionsInAMinuteMakeOneWrite(t *testing.T) {
	w := &fakeWriter{}
	r := New(Options{NodeID: "n1", Writer: w})
	for i := 0; i < 1000; i++ {
		r.Used("acme", 20005, "tcp", t0.Add(time.Duration(i)*50*time.Millisecond))
	}
	r.Flush(context.Background())
	require.Len(t, w.writes, 1)
	require.Len(t, w.writes[0], 1)
	it := w.writes[0][0]
	assert.Equal(t, tenant.ID("acme"), it.Tenant)
	assert.Equal(t, 20005, it.Port)
	assert.Equal(t, "tcp", it.Protocol)
	assert.EqualValues(t, 1000, it.Connections)
	assert.EqualValues(t, 0, it.TunnelsOpened)
	require.NotNil(t, it.LastConnectionAt)
	assert.Equal(t, t0.Add(999*50*time.Millisecond), *it.LastConnectionAt)
	assert.Nil(t, it.FirstOpenedAt)
	assert.NotEmpty(t, it.Key)

	r.Flush(context.Background())
	assert.Len(t, w.writes, 1, "nothing new: no write")
}

func TestOpenedTwiceAddsUpAndKeepsTheFirst(t *testing.T) {
	w := &fakeWriter{}
	r := New(Options{Writer: w})
	ctx := context.Background()
	r.Opened(ctx, Open{Tenant: "acme", Port: 20005, Protocol: "tcp", ClientID: "c1", Scheme: "ssh", OpenedBy: OpenedByDevice, At: t0})
	r.Opened(ctx, Open{Tenant: "acme", Port: 20005, Protocol: "tcp", ClientID: "c2", Scheme: "rdp", OpenedBy: OpenedByAPI, At: t0.Add(time.Minute)})
	r.Opened(ctx, Open{Tenant: "beta", Port: 20005, Protocol: "tcp", ClientID: "b1", At: t0})
	r.Flush(ctx)
	require.Len(t, w.writes, 1)
	items := w.writes[0]
	require.Len(t, items, 2, "another organization's port is its own row")
	byTenant := map[tenant.ID]Item{}
	for _, it := range items {
		byTenant[it.Tenant] = it
	}
	a := byTenant["acme"]
	assert.EqualValues(t, 2, a.TunnelsOpened)
	assert.Equal(t, t0, *a.FirstOpenedAt)
	assert.Equal(t, t0.Add(time.Minute), *a.LastOpenedAt)
	assert.Equal(t, "c2", a.ClientID)
	assert.Equal(t, "rdp", a.Scheme)
	assert.Equal(t, OpenedByAPI, a.OpenedBy)
	b := byTenant["beta"]
	assert.EqualValues(t, 1, b.TunnelsOpened)
	assert.Equal(t, OpenedByUnknown, b.OpenedBy, "unset is unknown")
	assert.NotEqual(t, a.Key, b.Key)
}

func TestAFailingStoreKeepsTheCountsForTheNextFlush(t *testing.T) {
	w := &fakeWriter{err: errors.New("database down")}
	r := New(Options{Writer: w})
	ctx := context.Background()
	done := make(chan struct{})
	go func() {
		r.Opened(ctx, Open{Tenant: "acme", Port: 20005, Protocol: "tcp", At: t0})
		r.Used("acme", 20005, "tcp", t0)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("recording blocked")
	}
	r.Flush(ctx)
	r.Used("acme", 20005, "tcp", t0.Add(time.Second))
	w.mu.Lock()
	w.err = nil
	w.mu.Unlock()
	r.Flush(ctx)
	require.Len(t, w.writes, 1)
	var opened, conns int64
	for _, it := range w.writes[0] {
		opened += it.TunnelsOpened
		conns += it.Connections
	}
	assert.EqualValues(t, 1, opened)
	assert.EqualValues(t, 2, conns)
}

func TestFullRecorderDropsNewPorts(t *testing.T) {
	w := &fakeWriter{}
	r := New(Options{Writer: w, MaxPending: 1})
	r.Used("acme", 1, "tcp", t0)
	r.Used("acme", 2, "tcp", t0)
	r.Used("acme", 1, "tcp", t0)
	r.Flush(context.Background())
	require.Len(t, w.writes, 1)
	require.Len(t, w.writes[0], 1)
	assert.EqualValues(t, 2, w.writes[0][0].Connections)
}

func TestNilRecorderRecordsNothing(t *testing.T) {
	var r *Counter
	r.Opened(context.Background(), Open{})
	r.Used("acme", 1, "tcp", t0)
	r.Flush(context.Background())
	assert.NoError(t, r.Close())
}

func TestRunWritesEveryInterval(t *testing.T) {
	w := &fakeWriter{}
	r := New(Options{Writer: w, Interval: 10 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	r.Used("acme", 1, "udp", t0)
	require.Eventually(t, func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return len(w.writes) == 1
	}, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, DefaultInterval, time.Minute)
}
