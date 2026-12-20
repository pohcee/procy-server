package publicports

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/tenant"
)

// fakePorts records what it is asked to close.
type fakePorts struct {
	mu      sync.Mutex
	tenants []tenant.ID
	closed  map[tenant.ID][]Mode
}

func (f *fakePorts) CloseRefusedPorts(_ context.Context, tid tenant.ID, mode Mode) ([]Closed, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed == nil {
		f.closed = map[tenant.ID][]Mode{}
	}
	f.closed[tid] = append(f.closed[tid], mode)
	return []Closed{{ClientID: string(tid)}}, nil
}

func (f *fakePorts) PortTenants() []tenant.ID {
	return f.tenants
}

func (f *fakePorts) calls() map[tenant.ID][]Mode {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[tenant.ID][]Mode{}
	for k, v := range f.closed {
		out[k] = append([]Mode(nil), v...)
	}
	return out
}

func TestEnforceReadsTheModeAfresh(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore(map[tenant.ID]Mode{"a": Open})
	p := NewPolicy(store, Open, nil)
	_, _ = p.Effective(ctx, "a") // cached: open
	_, _ = store.Set(tenant.WithID(ctx, "a"), List, "")
	ports := &fakePorts{}
	e := NewEnforcer(p, ports, nil)
	closed, err := e.Enforce(ctx, "a")
	require.NoError(t, err)
	assert.Equal(t, []Closed{{ClientID: "a"}}, closed)
	assert.Equal(t, map[tenant.ID][]Mode{"a": {List}}, ports.calls())
}

func TestEnforceStoreDown(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore(map[tenant.ID]Mode{"a": Off})
	store.setErr(errors.New("database down"))
	ports := &fakePorts{}
	e := NewEnforcer(NewPolicy(store, Open, nil), ports, nil)
	closed, err := e.Enforce(ctx, "a")
	require.Error(t, err)
	assert.Empty(t, closed)
	assert.Empty(t, ports.calls(), "a failed read closes nothing")
}

func TestEnforceAll(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore(map[tenant.ID]Mode{"a": Off, "b": Open})
	ports := &fakePorts{tenants: []tenant.ID{"a", "b"}}
	e := NewEnforcer(NewPolicy(store, List, nil), ports, nil)
	e.EnforceAll(ctx)
	assert.Equal(t, map[tenant.ID][]Mode{"a": {Off}, "b": {List}}, ports.calls(), "the cap applies")
}

func TestNilEnforcer(t *testing.T) {
	var e *ProcessEnforcer
	closed, err := e.Enforce(context.Background(), "a")
	require.NoError(t, err)
	assert.Nil(t, closed)
	e.EnforceAll(context.Background())
}

func sortedTenants(m map[tenant.ID][]Mode) []string {
	var out []string
	for k := range m {
		out = append(out, string(k))
	}
	sort.Strings(out)
	return out
}

// EnforceAll (the periodic recheck) keeps the fallback, a failed read closing nothing; Enforce (a change) drops it.
func TestEnforceKeepsOrDropsFallback(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore(map[tenant.ID]Mode{"a": Open})
	p := NewPolicy(store, Open, nil)
	_, _ = p.Effective(ctx, "a")
	ports := &fakePorts{tenants: []tenant.ID{"a"}}
	e := NewEnforcer(p, ports, nil)

	store.setErr(errors.New("database down"))
	p.Expire("")
	e.EnforceAll(ctx)
	assert.Empty(t, ports.calls(), "a failed read closes nothing, the fallback isn't enforced")
	got, err := p.Effective(ctx, "a")
	require.NoError(t, err, "the recheck keeps the fallback")
	assert.Equal(t, Open, got)

	_, err = e.Enforce(ctx, "a")
	require.Error(t, err)
	assert.Empty(t, ports.calls())
	_, err = p.Effective(ctx, "a")
	require.Error(t, err, "Enforce is a change: no fallback")
}

// retrying is e retrying quickly until the test ends.
func retrying(t *testing.T, e *ProcessEnforcer) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e.SetLifetime(ctx)
	e.SetRetryBackoff(5*time.Millisecond, 20*time.Millisecond)
}

// An enforcement whose read fails (after a change, or a reset of the change feed) is retried until a read succeeds,
// so that a lowered setting is enforced eventually.
func TestEnforceRetriesAFailedRead(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore(map[tenant.ID]Mode{"a": Off, "b": List})
	store.setErr(errors.New("database down"))
	ports := &fakePorts{tenants: []tenant.ID{"a", "b"}}
	e := NewEnforcer(NewPolicy(store, Open, nil), ports, nil)
	retrying(t, e)

	_, err := e.Enforce(ctx, "a") // a change
	require.Error(t, err)
	e.EnforceAll(ctx) // a reset
	time.Sleep(30 * time.Millisecond)
	assert.Empty(t, ports.calls(), "nothing while the store is down")
	assert.GreaterOrEqual(t, store.readsOf("a"), 3, "retried")

	store.setErr(nil)
	assert.Eventually(t, func() bool {
		c := ports.calls()
		return len(c["a"]) > 0 && len(c["b"]) > 0
	}, time.Second, 5*time.Millisecond)
	assert.Equal(t, Off, ports.calls()["a"][0])
	assert.Equal(t, List, ports.calls()["b"][0])

	reads := store.readsOf("a")
	time.Sleep(60 * time.Millisecond)
	assert.Equal(t, reads, store.readsOf("a"), "no retry once a read succeeded")
}

// A later change that fails too keeps the retry going (one per tenant), from the shortest wait again.
func TestEnforceRetryOnePerTenant(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore(map[tenant.ID]Mode{"a": Off})
	store.setErr(errors.New("database down"))
	ports := &fakePorts{}
	e := NewEnforcer(NewPolicy(store, Open, nil), ports, nil)
	retrying(t, e)
	for i := 0; i < 20; i++ {
		_, _ = e.Enforce(ctx, "a")
	}
	assert.Equal(t, 1, e.retries(), "one retry for the tenant")
	store.setErr(nil)
	assert.Eventually(t, func() bool { return len(ports.calls()["a"]) > 0 }, time.Second, 5*time.Millisecond)
	assert.Eventually(t, func() bool { return e.retries() == 0 }, time.Second, 5*time.Millisecond)
}
