package publicports

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/tenant"
)

// fakeStore is a Store in memory that counts its reads; err makes every read fail.
type fakeStore struct {
	mu    sync.Mutex
	modes map[tenant.ID]Mode
	reads map[tenant.ID]int
	err   error
}

func newFakeStore(modes map[tenant.ID]Mode) *fakeStore {
	return &fakeStore{modes: modes, reads: map[tenant.ID]int{}}
}

func (f *fakeStore) Get(ctx context.Context) (Setting, bool, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Setting{}, false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads[tid]++
	if f.err != nil {
		return Setting{}, false, f.err
	}
	m, ok := f.modes[tid]
	return Setting{Mode: m}, ok, nil
}

func (f *fakeStore) Set(ctx context.Context, mode Mode, _ string) (Setting, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Setting{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modes[tid] = mode
	return Setting{Mode: mode}, nil
}

func (f *fakeStore) Init(_ context.Context, tid tenant.ID, mode Mode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.modes[tid]; !ok {
		f.modes[tid] = mode
	}
	return nil
}

func (f *fakeStore) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeStore) readsOf(tid tenant.ID) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads[tid]
}

func TestEffective(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore(map[tenant.ID]Mode{"off": Off, "list": List, "open": Open})
	for _, tc := range []struct {
		max  Mode
		tid  tenant.ID
		want Mode
	}{
		{Open, "off", Off}, {Open, "list", List}, {Open, "open", Open},
		{List, "off", Off}, {List, "list", List}, {List, "open", List},
		{Off, "off", Off}, {Off, "list", Off}, {Off, "open", Off},
		{Open, "none", Open}, // no row: an organization made before this release
		{List, "none", List},
	} {
		p := NewPolicy(store, tc.max, nil)
		got, err := p.Effective(ctx, tc.tid)
		require.NoError(t, err)
		assert.Equal(t, tc.want, got, "max %s, tenant %s", tc.max, tc.tid)
	}

	down := newFakeStore(map[tenant.ID]Mode{"a": Open})
	p := NewPolicy(down, Open, nil)
	got, err := p.Effective(ctx, "a")
	require.NoError(t, err)
	assert.Equal(t, Open, got)
	down.setErr(errors.New("database down"))
	got, err = p.Effective(ctx, "a")
	require.NoError(t, err, "something cached: the cached value")
	assert.Equal(t, Open, got)
	p.Forget("a")
	_, err = p.Effective(ctx, "a")
	require.Error(t, err, "nothing cached and the store down")
}

func TestEffectiveWithoutStore(t *testing.T) {
	var p *Policy
	got, err := p.Effective(context.Background(), "a")
	require.NoError(t, err)
	assert.Equal(t, Open, got, "no policy: every organization open")
	got, err = NewPolicy(nil, List, nil).Effective(context.Background(), "a")
	require.NoError(t, err)
	assert.Equal(t, List, got, "no store: the server's max")
}

func TestPolicyCache(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore(map[tenant.ID]Mode{"a": Open, "b": List})
	p := NewPolicy(store, Open, nil)
	for i := 0; i < 3; i++ {
		_, err := p.Effective(ctx, "a")
		require.NoError(t, err)
		_, err = p.Effective(ctx, "b")
		require.NoError(t, err)
	}
	assert.Equal(t, 1, store.readsOf("a"))
	assert.Equal(t, 1, store.readsOf("b"))

	_, _ = store.Set(tenant.WithID(ctx, "a"), Off, "")
	got, _ := p.Effective(ctx, "a")
	assert.Equal(t, Open, got, "cached until Forget")
	p.Forget("a")
	got, _ = p.Effective(ctx, "a")
	assert.Equal(t, Off, got)
	_, _ = p.Effective(ctx, "b")
	assert.Equal(t, 2, store.readsOf("a"))
	assert.Equal(t, 1, store.readsOf("b"), "Forget(a) keeps b")

	p.Forget("")
	_, _ = p.Effective(ctx, "a")
	_, _ = p.Effective(ctx, "b")
	assert.Equal(t, 3, store.readsOf("a"))
	assert.Equal(t, 2, store.readsOf("b"), "Forget(\"\") forgets all")
}

// a read that started before Forget doesn't put its older value back into the cache
type slowStore struct {
	*fakeStore
	reading chan struct{}
	release chan struct{}
}

func (s *slowStore) Get(ctx context.Context) (Setting, bool, error) {
	st, ok, err := s.fakeStore.Get(ctx)
	s.reading <- struct{}{}
	<-s.release
	return st, ok, err
}

func TestPolicyForgetDuringRead(t *testing.T) {
	ctx := context.Background()
	store := &slowStore{fakeStore: newFakeStore(map[tenant.ID]Mode{"a": Open}), reading: make(chan struct{}, 10), release: make(chan struct{})}
	p := NewPolicy(store, Open, nil)
	done := make(chan Mode)
	go func() {
		m, _ := p.Effective(ctx, "a")
		done <- m
	}()
	<-store.reading
	_, _ = store.Set(tenant.WithID(ctx, "a"), Off, "")
	p.Forget("a")
	close(store.release)
	assert.Equal(t, Open, <-done, "the read itself answers what it read")
	got, err := p.Effective(ctx, "a")
	require.NoError(t, err)
	assert.Equal(t, Off, got, "but its value wasn't cached over the Forget")
}

// A failed read answers the last mode read for the tenant when nothing changed since (Expire), so that a database
// blip doesn't refuse every port of organizations whose setting is known; never after a change (Forget).
func TestEffectiveFallsBackToLastKnown(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore(map[tenant.ID]Mode{"a": Open, "b": Open})
	p := NewPolicy(store, List, nil)
	got, err := p.Effective(ctx, "a")
	require.NoError(t, err)
	assert.Equal(t, List, got, "capped")

	store.setErr(errors.New("database down"))
	p.Expire("")
	got, err = p.Effective(ctx, "a")
	require.NoError(t, err, "expired, not changed: the last known mode")
	assert.Equal(t, List, got)
	p.Expire("a")
	got, err = p.Effective(ctx, "a")
	require.NoError(t, err)
	assert.Equal(t, List, got)
	assert.Equal(t, 3, store.readsOf("a"), "a fallback isn't cached: each call reads again")

	_, err = p.Effective(ctx, "b")
	require.Error(t, err, "never known: unknown")

	p.Forget("a") // the setting changed: what was known may be what it was lowered from
	_, err = p.Effective(ctx, "a")
	require.Error(t, err, "changed and unreadable: unknown")

	store.setErr(nil)
	_, err = p.Effective(ctx, "a")
	require.NoError(t, err)
	store.setErr(errors.New("database down"))
	p.Forget("") // a reset of the change feed: changes may have been missed
	_, err = p.Effective(ctx, "a")
	require.Error(t, err, "after a reset: unknown")
}

// A read that began before a change doesn't become the fallback either.
func TestPolicyForgetDuringReadNoFallback(t *testing.T) {
	ctx := context.Background()
	store := &slowStore{fakeStore: newFakeStore(map[tenant.ID]Mode{"a": Open}), reading: make(chan struct{}, 10), release: make(chan struct{})}
	p := NewPolicy(store, Open, nil)
	done := make(chan Mode)
	go func() {
		m, _ := p.Effective(ctx, "a")
		done <- m
	}()
	<-store.reading
	_, _ = store.Set(tenant.WithID(ctx, "a"), Off, "")
	p.Forget("a")
	close(store.release)
	assert.Equal(t, Open, <-done)
	store.setErr(errors.New("database down"))
	_, err := p.Effective(ctx, "a")
	require.Error(t, err, "the open read before the change isn't the fallback")
}

// A process that isn't told of changes: every read is the store's, and the last one answers when the store is down.
func TestPolicyDontCache(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore(map[tenant.ID]Mode{"a": Open})
	p := NewPolicy(store, Open, nil)
	p.DontCache()
	for _, m := range []Mode{Open, Off, Open, List} {
		_, _ = store.Set(tenant.WithID(ctx, "a"), m, "")
		got, err := p.Effective(ctx, "a")
		require.NoError(t, err)
		assert.Equal(t, m, got, "the change applies at once, without Forget")
	}
	store.setErr(errors.New("database down"))
	got, err := p.Effective(ctx, "a")
	require.NoError(t, err)
	assert.Equal(t, List, got, "the last mode read")
	_, err = p.fresh(ctx, "a")
	require.Error(t, err, "an enforcement acts on nothing older")
}
