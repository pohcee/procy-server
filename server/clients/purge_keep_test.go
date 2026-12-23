package clients

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// keeperStore is a memStore that keeps the devices kept from the purge (PurgeKeeper).
type keeperStore struct {
	*memStore
	kept []string
}

func (s keeperStore) KeptIDs(context.Context) ([]string, error) { return s.kept, nil }

// A device that a tunnel between devices names stays, also when it is disconnected longer than
// keep_disconnected_clients: it is listed, found, counted and not purged (#41 M-c).
func TestDevicesOfDoorsAreNotObsolete(t *testing.T) {
	store := keeperStore{memStore: newMemStore(), kept: []string{"member"}}
	b := ctxFor(tenantB)
	store.put(t, tenantB, New(t).ID("member").DisconnectedDuration(2*hour).Logger(testLog).Build())
	store.put(t, tenantB, New(t).ID("other").DisconnectedDuration(2*hour).Logger(testLog).Build())
	repo := NewClientRepositoryWithDB(nil, &hour, KeepConnectionStateOnLoad(store), testLog)

	ids := func() []string {
		var out []string
		for _, c := range repo.GetAllClients(b) {
			out = append(out, c.GetID())
		}
		return out
	}
	assert.Equal(t, []string{"member"}, ids())
	got, err := repo.GetByID(b, "member")
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Equal(t, 1, repo.Count(b), "it counts against the device limits")

	deleted, err := repo.DeleteObsolete(b)
	require.NoError(t, err)
	require.Len(t, deleted, 1)
	assert.Equal(t, "other", deleted[0].GetID())
	assert.Equal(t, []string{"member"}, ids())

	// once no door names it, it is obsolete again
	store.kept = nil
	repo.clientStore = KeepConnectionStateOnLoad(store)
	deleted, err = repo.DeleteObsolete(b)
	require.NoError(t, err)
	require.Len(t, deleted, 1)
	assert.Empty(t, ids())
}

// A process that doesn't purge (another API process, a device process) reads the kept devices again when what it read
// is older than keptMaxAge: a tunnel made elsewhere after its load keeps its devices listed there too (#41 M-1).
func TestKeptReadAgainWhenOld(t *testing.T) {
	store := keeperStore{memStore: newMemStore()}
	b := ctxFor(tenantB)
	store.put(t, tenantB, New(t).ID("late").DisconnectedDuration(2*hour).Logger(testLog).Build())
	repo := NewClientRepositoryWithDB(nil, &hour, KeepConnectionStateOnLoad(store), testLog)
	got, err := repo.GetByID(b, "late")
	require.NoError(t, err)
	assert.Nil(t, got, "obsolete before any tunnel names it")

	// a tunnel made by another process names it
	store.kept = []string{"late"}
	repo.clientStore = KeepConnectionStateOnLoad(store)
	got, err = repo.GetByID(b, "late")
	require.NoError(t, err)
	assert.Nil(t, got, "what was read a moment ago holds")

	old := keptMaxAge
	keptMaxAge = 0
	t.Cleanup(func() { keptMaxAge = old })
	got, err = repo.GetByID(b, "late")
	require.NoError(t, err)
	assert.NotNil(t, got, "read again once old")
	assert.Len(t, repo.GetAllClients(b), 1)
}

// slowKeeper is a keeperStore whose KeptIDs waits for release or its context, and counts its calls.
type slowKeeper struct {
	keeperStore
	calls   *atomic.Int32
	release chan struct{}
}

func (s slowKeeper) KeptIDs(ctx context.Context) ([]string, error) {
	s.calls.Add(1)
	select {
	case <-s.release:
		return s.kept, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// The re-read of the kept list in a request: one request at a time reads it, the others answer from the copy they
// have; a read that doesn't answer ends after keptReadTimeout and the last list stays (#41 L-1).
func TestKeptReadOnceAndBounded(t *testing.T) {
	calls := &atomic.Int32{}
	release := make(chan struct{})
	store := slowKeeper{keeperStore: keeperStore{memStore: newMemStore()}, calls: calls, release: release}
	b := ctxFor(tenantB)
	store.put(t, tenantB, New(t).ID("late").DisconnectedDuration(2*hour).Logger(testLog).Build())
	old, oldTimeout := keptMaxAge, keptReadTimeout
	keptMaxAge, keptReadTimeout = time.Hour, 300*time.Millisecond
	t.Cleanup(func() { keptMaxAge, keptReadTimeout = old, oldTimeout })
	repo := NewClientRepositoryWithDB(nil, &hour, KeepConnectionStateOnLoad(store), testLog)
	// the load's read waits for the timeout: nothing kept
	start := time.Now()
	got, err := repo.GetByID(b, "late")
	require.NoError(t, err)
	assert.Nil(t, got)
	assert.Less(t, time.Since(start), 3*time.Second, "the load's read is bounded too")

	keptMaxAge = 0
	store.kept = []string{"late"}
	calls.Store(0)
	var wg sync.WaitGroup
	results := make([]time.Duration, 10)
	for i := range results {
		wg.Go(func() {
			s := time.Now()
			_, _ = repo.GetByID(b, "late")
			results[i] = time.Since(s)
		})
	}
	wg.Wait()
	assert.Equal(t, int32(1), calls.Load(), "one re-read at a time")
	fast := 0
	for _, d := range results {
		if d < 100*time.Millisecond {
			fast++
		}
	}
	assert.GreaterOrEqual(t, fast, 9, "the others don't wait for it: %v", results)
	for _, d := range results {
		assert.Less(t, d, 2*time.Second, "bounded")
	}
	got, err = repo.GetByID(b, "late")
	require.NoError(t, err)
	assert.Nil(t, got, "a failed re-read keeps the last list")
}
