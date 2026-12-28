package chserver

import (
	"context"
	"math/rand"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/share/tenant"
)

// How often the watcher looks for failed refreshes to try again (as often as the change feed is polled), and the
// longest pause of one that keeps failing.
var (
	refreshAgainInterval = 3 * time.Second
	refreshAgainMaxPause = 30 * time.Second
)

// How long one try may take, of a single client or schedule and of a whole reload.
const (
	refreshAgainTimeout = 10 * time.Second
	reloadAgainTimeout  = 2 * time.Minute
)

// maxFailedRefreshes is how many failed refreshes of single clients or schedules are kept per entity; with more, the
// whole entity is reloaded instead.
const maxFailedRefreshes = 1000

// refreshKey is what is refreshed from the database: the client or schedule (entity) key of a tenant, all of a
// tenant's with key "", or all of every tenant's with tenant "" too.
type refreshKey struct {
	entity string
	tenant tenant.ID
	key    string
}

// covers reports whether refreshing k refreshes o.
func (k refreshKey) covers(o refreshKey) bool {
	return k.entity == o.entity && (k.tenant == "" || k.tenant == o.tenant && (k.key == "" || k.key == o.key))
}

type failedRefresh struct {
	tries int
	due   time.Time
}

// failedRefreshes are the refreshes that failed and have to be tried again. The feed's goroutine refreshes what
// changed and one other goroutine tries the failed ones again, so the feed never waits for them. Both may refresh the
// same thing at once, and the one that read the database first may finish last and leave the older state: what the
// feed refreshes while the other goroutine is at it (touched) is therefore refreshed once more afterwards.
type failedRefreshes struct {
	mu      sync.Mutex
	failed  map[refreshKey]failedRefresh
	running *refreshKey
	touched map[refreshKey]bool
}

// changed is called before the feed refreshes k: a failed refresh of it is obsolete.
func (f *failedRefreshes) changed(k refreshKey) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for o := range f.failed {
		if o == k || k.key == "" && k.covers(o) {
			delete(f.failed, o)
		}
	}
	if f.running != nil && (f.running.covers(k) || k.covers(*f.running)) {
		f.touch(k)
	}
}

func (f *failedRefreshes) touch(k refreshKey) {
	if len(f.touched) >= maxFailedRefreshes {
		k = refreshKey{entity: k.entity}
	}
	if f.touched == nil {
		f.touched = map[refreshKey]bool{}
	}
	f.touched[k] = true
}

// add keeps k to be refreshed again after a pause that grows with tries, the times it failed.
func (f *failedRefreshes) add(k refreshKey, tries int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addLocked(k, tries)
}

func (f *failedRefreshes) addLocked(k refreshKey, tries int) {
	if f.failed == nil {
		f.failed = map[refreshKey]failedRefresh{}
	}
	if _, ok := f.failed[k]; !ok {
		same := 0
		for o := range f.failed {
			if o.covers(k) {
				return // refreshed with o
			}
			if o.entity == k.entity {
				same++
			}
		}
		if same >= maxFailedRefreshes {
			k = refreshKey{entity: k.entity}
		}
		for o := range f.failed {
			if k.covers(o) {
				delete(f.failed, o)
			}
		}
	}
	pause := refreshAgainInterval
	for i := 1; i < tries && pause < refreshAgainMaxPause; i++ {
		pause *= 2
	}
	pause = min(pause, refreshAgainMaxPause)
	if tries == 0 {
		pause = 0
	}
	pause -= time.Duration(rand.Int63n(int64(pause/4) + 1)) //nolint:gosec // G404: only spreads the tries
	f.failed[k] = failedRefresh{tries: tries, due: time.Now().Add(pause)}
}

// begin takes the failed refresh that has been due longest, if any; end must follow.
func (f *failedRefreshes) begin() (k refreshKey, tries int, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var due time.Time
	for o, r := range f.failed {
		if !r.due.After(time.Now()) && (!ok || r.due.Before(due)) {
			k, tries, due, ok = o, r.tries, r.due, true
		}
	}
	if ok {
		delete(f.failed, k)
		f.running = &k
	}
	return k, tries, ok
}

// end ends the try of k that begin returned: it is kept when it failed again, and what changed meanwhile is refreshed
// again at once.
func (f *failedRefreshes) end(k refreshKey, tries int, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running = nil
	if err != nil {
		f.addLocked(k, tries+1)
	}
	for t := range f.touched {
		f.addLocked(t, 0)
	}
	f.touched = nil
}

// refresh reads k from the database into the cache.
func (w *cacheWatcher) refresh(ctx context.Context, k refreshKey) error {
	tctx := tenant.WithID(ctx, k.tenant)
	switch {
	case k.entity == cluster.EntityClients && w.clients != nil:
		if k.key == "" {
			return w.clients.Reload(ctx)
		}
		return w.clients.Refresh(tctx, k.key)
	case k.entity == cluster.EntitySchedules && w.schedules != nil:
		switch {
		case k.tenant == "":
			return w.reloadSchedules(ctx)
		case k.key == "":
			// schedules deleted meanwhile stay in the cron, but their runs find nothing and do nothing
			return w.schedules.Load(tctx)
		}
		return w.schedules.Reload(tctx, k.key)
	}
	return nil
}

// again keeps k, whose refresh failed tries times, to be tried again. ctx is the one the feed runs with.
func (w *cacheWatcher) again(ctx context.Context, k refreshKey, tries int) {
	w.failed.add(k, tries)
	w.startAgain.Do(func() { go w.refreshFailedAgain(ctx) })
}

// refreshFailedAgain tries the failed refreshes again until ctx is done.
func (w *cacheWatcher) refreshFailedAgain(ctx context.Context) {
	tick := time.NewTicker(refreshAgainInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		for ctx.Err() == nil {
			k, tries, ok := w.failed.begin()
			if !ok {
				break
			}
			timeout := refreshAgainTimeout
			if k.key == "" {
				timeout = reloadAgainTimeout
			}
			tryCtx, cancel := context.WithTimeout(ctx, timeout)
			err := w.refresh(tryCtx, k)
			cancel()
			w.failed.end(k, tries, err)
			if err == nil {
				w.refreshedLate(ctx, k)
			}
			switch {
			case err != nil && tries == 0:
				w.log.Errorf("%s: %v; trying again", k, err)
			case err != nil:
				w.log.Debugf("%s: still failing, trying again: %v", k, err)
			case tries > 0:
				w.log.Infof("%s: refreshed after %d failed tries", k, tries)
			}
		}
	}
}

func (w *cacheWatcher) refreshedLate(ctx context.Context, k refreshKey) {
	switch {
	case w.afterClients == nil || k.entity != cluster.EntityClients:
	case k.key == "":
		w.afterClients.OnReset(ctx)
	default:
		w.afterClients.OnChanges(ctx, []cluster.Change{{Tenant: k.tenant, Entity: k.entity, Key: k.key, Op: cluster.OpUpdate}})
	}
}

func (k refreshKey) String() string {
	switch {
	case k.tenant == "":
		return k.entity + " of every tenant"
	case k.key == "":
		return k.entity + " of tenant " + string(k.tenant)
	}
	return k.entity + " " + k.key + " of tenant " + string(k.tenant)
}
