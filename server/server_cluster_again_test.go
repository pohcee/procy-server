package chserver

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

var errAway = errors.New("database away")

// cacheOf is a cache of rows (both kinds: clients and schedules) that reads what a test says is stored.
type cacheOf struct {
	mu     sync.Mutex
	stored map[string]string // "tenant/id" to value
	cached map[string]string
	fails  map[string]int // the next reads of a key ("" for a whole reload) that fail
	calls  []string
	// slow, when set, is called between the read and the write of a key
	slow func(key string)
}

func newCacheOf() *cacheOf {
	return &cacheOf{stored: map[string]string{}, cached: map[string]string{}, fails: map[string]int{}}
}

func (c *cacheOf) read(call string) (map[string]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, call)
	if c.fails[call] > 0 {
		c.fails[call]--
		return nil, errAway
	}
	out := map[string]string{}
	for k, v := range c.stored {
		out[k] = v
	}
	return out, nil
}

func (c *cacheOf) one(ctx context.Context, id string) error {
	tid, _ := tenant.FromContext(ctx)
	k := string(tid) + "/" + id
	rows, err := c.read(k)
	if err != nil {
		return err
	}
	if c.slow != nil {
		c.slow(k)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cached[k] = rows[k]
	return nil
}

func (c *cacheOf) all(call string) error {
	rows, err := c.read(call)
	if err != nil {
		return err
	}
	if c.slow != nil {
		c.slow(call)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cached = rows
	return nil
}

func (c *cacheOf) set(k, v string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stored[k] = v
}

func (c *cacheOf) get(k string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cached[k]
}

func (c *cacheOf) callsOf(k string) (n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.calls {
		if s == k {
			n++
		}
	}
	return n
}

type fakeClients struct{ *cacheOf }

func (f fakeClients) Refresh(ctx context.Context, id string) error { return f.one(ctx, id) }
func (f fakeClients) Reload(context.Context) error                 { return f.all("") }

type fakeSchedules struct{ *cacheOf }

func (f fakeSchedules) Reload(ctx context.Context, id string) error { return f.one(ctx, id) }
func (f fakeSchedules) Load(ctx context.Context) error {
	tid, _ := tenant.FromContext(ctx)
	return f.all("load " + string(tid))
}

func newTestWatcher(t *testing.T) (*cacheWatcher, *cacheOf, *cacheOf, context.Context) {
	t.Helper()
	interval, longest := refreshAgainInterval, refreshAgainMaxPause
	refreshAgainInterval, refreshAgainMaxPause = 10*time.Millisecond, 20*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	cl, sch := newCacheOf(), newCacheOf()
	w := &cacheWatcher{log: logger.NewLogger("t", logger.LogOutput{}, logger.LogLevelError), cluster: &fakeCluster{tenants: []tenant.ID{"a", "b"}},
		clients: fakeClients{cl}, schedules: fakeSchedules{sch}}
	done := make(chan struct{})
	// the watcher's goroutine, started here so the test can wait for its end
	w.startAgain.Do(func() {
		go func() {
			defer close(done)
			w.refreshFailedAgain(ctx)
		}()
	})
	t.Cleanup(func() {
		cancel()
		<-done
		refreshAgainInterval, refreshAgainMaxPause = interval, longest
	})
	return w, cl, sch, ctx
}

func (f *failedRefreshes) len() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.failed)
}

func clientChange(key string) cluster.Change {
	return cluster.Change{Tenant: "a", Entity: cluster.EntityClients, Key: key, Op: cluster.OpUpdate}
}

func TestFailedRefreshIsTriedAgain(t *testing.T) {
	w, cl, sch, ctx := newTestWatcher(t)
	cl.set("a/c1", "new")
	cl.set("a/c2", "new")
	cl.fails["a/c1"] = 3
	sch.set("a/s1", "new")
	w.OnChanges(ctx, []cluster.Change{clientChange("c1"), clientChange("c2"),
		{Tenant: "a", Entity: cluster.EntitySchedules, Key: "s1", Op: cluster.OpUpdate}})
	assert.Equal(t, 1, cl.callsOf("a/c1"))
	assert.Eventually(t, func() bool { return cl.get("a/c1") == "new" && cl.get("a/c2") == "new" && sch.get("a/s1") == "new" }, 5*time.Second, time.Millisecond)
	assert.Eventually(t, func() bool { return w.failed.len() == 0 }, 5*time.Second, time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, 4, cl.callsOf("a/c1"), "not again once it worked")
}

// The database doesn't answer: the feed waits for it once, not for every change (session revocations come through it).
func TestFailingRefreshesDoNotHoldUpTheFeed(t *testing.T) {
	w, cl, _, ctx := newTestWatcher(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	cl.fails["a/c0"] = 1
	cl.slow = func(string) { <-release }
	changes := []cluster.Change{}
	for i := range 100 {
		changes = append(changes, clientChange(fmt.Sprint("c", i)))
	}
	done := make(chan struct{})
	go func() { w.OnChanges(ctx, changes); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the feed waits for the refreshes")
	}
}

// A newer change makes the failed refresh obsolete.
func TestNewerChangeReplacesFailedRefresh(t *testing.T) {
	w, cl, _, ctx := newTestWatcher(t)
	k := refreshKey{entity: cluster.EntityClients, tenant: "a", key: "c1"}
	w.failed.mu.Lock()
	w.failed.failed = map[refreshKey]failedRefresh{k: {tries: 1, due: time.Now().Add(time.Hour)}}
	w.failed.mu.Unlock()
	w.OnChanges(ctx, []cluster.Change{clientChange("c1")})
	assert.Zero(t, w.failed.len())
	assert.Equal(t, 1, cl.callsOf("a/c1"))
}

// A try that read the old row and writes it after the feed wrote the new one doesn't leave the old one in the cache.
func TestSlowRetryDoesNotUndoANewerChange(t *testing.T) {
	for name, whole := range map[string]bool{"of the client": false, "of every client": true} {
		t.Run(name, func(t *testing.T) {
			w, cl, _, ctx := newTestWatcher(t)
			key := "a/c1"
			if whole {
				key = ""
			}
			read, write := make(chan struct{}), make(chan struct{})
			var once sync.Once
			cl.slow = func(k string) {
				slow := false
				if k == key {
					once.Do(func() { slow = true })
				}
				if slow {
					close(read)
					<-write
				}
			}
			cl.set("a/c1", "old")
			cl.fails[key] = 1
			if whole {
				w.OnReset(ctx)
			} else {
				w.OnChanges(ctx, []cluster.Change{clientChange("c1")})
			}
			<-read // the retry has read "old"
			cl.set("a/c1", "new")
			w.OnChanges(ctx, []cluster.Change{clientChange("c1")})
			require.Equal(t, "new", cl.get("a/c1"))
			close(write)
			assert.Eventually(t, func() bool { return w.failed.len() == 0 && cl.callsOf("a/c1") >= 2 && cl.get("a/c1") == "new" }, 5*time.Second, time.Millisecond)
			time.Sleep(50 * time.Millisecond)
			assert.Equal(t, "new", cl.get("a/c1"))
		})
	}
}

func TestFailedResetIsTriedAgain(t *testing.T) {
	w, cl, sch, ctx := newTestWatcher(t)
	cl.set("a/c1", "new")
	cl.fails[""] = 2
	sch.set("b/s1", "new")
	sch.fails["load b"] = 2
	w.OnReset(ctx)
	// The failed map is empty while a retry runs (begin takes it out), so wait for the third tries themselves.
	assert.Eventually(t, func() bool {
		return cl.callsOf("") >= 3 && sch.callsOf("load b") >= 3 && w.failed.len() == 0
	}, 5*time.Second, time.Millisecond)
	assert.Equal(t, "new", cl.get("a/c1"))
	assert.Equal(t, "new", sch.get("b/s1"))
	assert.Equal(t, 3, cl.callsOf(""))
	assert.Equal(t, 1, sch.callsOf("load a"), "only the tenant that failed")
	assert.Equal(t, 3, sch.callsOf("load b"))
}

func TestFailedRefreshesAreBounded(t *testing.T) {
	f := &failedRefreshes{}
	for i := range maxFailedRefreshes + 50 {
		f.add(refreshKey{entity: cluster.EntityClients, tenant: "a", key: fmt.Sprint(i)}, 1)
		f.add(refreshKey{entity: cluster.EntityClients, tenant: "a", key: "0"}, 1)
	}
	f.add(refreshKey{entity: cluster.EntitySchedules, tenant: "a", key: "s"}, 1)
	assert.Len(t, f.failed, 2)
	assert.Contains(t, f.failed, refreshKey{entity: cluster.EntityClients}, "everything is reloaded instead")
}

// told records what a watcher is told.
type told struct {
	mu   sync.Mutex
	keys []string
}

func (w *told) OnChanges(_ context.Context, changes []cluster.Change) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range changes {
		w.keys = append(w.keys, c.Key)
	}
}

func (w *told) OnReset(context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.keys = append(w.keys, "all")
}

func (w *told) get() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string{}, w.keys...)
}

// Who reads the refreshed clients is told of one that was refreshed late, and not of schedules.
func TestLateRefreshOfAClientIsPassedOn(t *testing.T) {
	w, cl, sch, ctx := newTestWatcher(t)
	after := &told{}
	w.afterClients = after
	cl.set("a/c1", "new")
	cl.fails["a/c1"], sch.fails["a/s1"] = 2, 1
	w.OnChanges(ctx, []cluster.Change{clientChange("c1"), clientChange("c2"),
		{Tenant: "a", Entity: cluster.EntitySchedules, Key: "s1", Op: cluster.OpUpdate}})
	assert.Eventually(t, func() bool { return len(after.get()) == 2 && w.failed.len() == 0 }, 5*time.Second, time.Millisecond)
	assert.ElementsMatch(t, []string{"c1", "c2"}, after.get())
	assert.Equal(t, "new", cl.get("a/c1"))
	cl.fails[""] = 1
	w.OnReset(ctx)
	assert.Eventually(t, func() bool { return len(after.get()) == 3 }, 5*time.Second, time.Millisecond)
	assert.Equal(t, "all", after.get()[2])
}
