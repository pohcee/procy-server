package publicports

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestWatcherEnforces(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := newFakeStore(map[tenant.ID]Mode{"a": Open, "b": Open, "c": Open})
	p := NewPolicy(store, Open, nil)
	for _, tid := range []tenant.ID{"a", "b", "c"} {
		_, _ = p.Effective(ctx, tid)
	}
	ports := &fakePorts{tenants: []tenant.ID{"a", "b", "c"}}
	w := NewWatcher(NewEnforcer(p, ports, nil), nil)
	go w.Run(ctx)

	_, _ = store.Set(tenant.WithID(ctx, "a"), Off, "")
	var _ cluster.Watcher = w
	w.OnChanges(ctx, []cluster.Change{
		{Tenant: "a", Entity: Entity, Key: "a", Op: "UPDATE"},
		{Tenant: "b", Entity: "clients", Key: "x", Op: "UPDATE"},
	})
	// the cache is dropped before OnChanges returns: a port started now sees the new mode
	m, err := p.Effective(ctx, "a")
	require.NoError(t, err)
	assert.Equal(t, Off, m)
	require.Eventually(t, func() bool { return len(ports.calls()["a"]) == 1 }, 2*time.Second, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, []string{"a"}, sortedTenants(ports.calls()), "T only")
	assert.Equal(t, []Mode{Off}, ports.calls()["a"])

	w.OnReset(ctx)
	require.Eventually(t, func() bool {
		c := ports.calls()
		return len(c["a"]) == 2 && len(c["b"]) == 1 && len(c["c"]) == 1
	}, 2*time.Second, 5*time.Millisecond, "OnReset enforces all")
}

func TestWatcherWithoutRunDoesNotBlock(t *testing.T) {
	w := NewWatcher(NewEnforcer(NewPolicy(newFakeStore(map[tenant.ID]Mode{}), Open, nil), &fakePorts{}, nil), nil)
	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			w.OnChanges(context.Background(), []cluster.Change{{Tenant: "a", Entity: Entity}})
			w.OnReset(context.Background())
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the feed goroutine was blocked")
	}
}
