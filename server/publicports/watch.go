package publicports

import (
	"context"
	"sync"

	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Entity is the change feed's entity of the setting (the table public_ports).
const Entity = "public_ports"

// Watcher applies the changes of the setting that any node makes (the change feed) on this process: it drops the
// changed tenant's cached mode at once, so that a port started from then on sees the new mode, and enforces it in
// the background (Run), so that the feed's goroutine never waits for tunnels to close.
type Watcher struct {
	e   *ProcessEnforcer
	log *logger.Logger

	mu      sync.Mutex
	pending map[tenant.ID]bool
	all     bool
	wake    chan struct{}
}

var _ cluster.Watcher = (*Watcher)(nil)

// NewWatcher enforces with e what the changes say.
func NewWatcher(e *ProcessEnforcer, log *logger.Logger) *Watcher {
	return &Watcher{e: e, log: log, pending: map[tenant.ID]bool{}, wake: make(chan struct{}, 1)}
}

// OnChanges implements cluster.Watcher.
func (w *Watcher) OnChanges(_ context.Context, changes []cluster.Change) {
	for _, c := range changes {
		if c.Entity != Entity || c.Tenant == "" {
			continue
		}
		w.e.Policy().Forget(c.Tenant)
		w.mu.Lock()
		w.pending[c.Tenant] = true
		w.mu.Unlock()
		w.signal()
	}
}

// OnReset implements cluster.Watcher: every mode is read again and every tenant enforced.
func (w *Watcher) OnReset(_ context.Context) {
	w.e.Policy().Forget("")
	w.mu.Lock()
	w.all = true
	w.mu.Unlock()
	w.signal()
}

func (w *Watcher) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Run enforces what the changes asked for until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		}
		w.mu.Lock()
		all, pending := w.all, w.pending
		w.all, w.pending = false, map[tenant.ID]bool{}
		w.mu.Unlock()
		if all {
			w.e.EnforceAll(ctx)
			continue
		}
		for tid := range pending {
			if _, err := w.e.Enforce(ctx, tid); err != nil && w.log != nil {
				w.log.Errorf("public ports of %q not enforced: %v", tid, err)
			}
		}
	}
}
