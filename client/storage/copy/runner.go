package copy

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/storage"
)

const (
	defaultInterval = 5 * time.Minute
	retryAfterError = 5 * time.Minute // at most, after a run that failed
)

// Runner runs an Engine on the copy's schedule: every IntervalS seconds, only inside the window, not while paused, and
// at once when Run now or Continue is pressed (a new RunRequested or ContinueRequested; each value is acted on once,
// also across restarts).
type Runner struct {
	e      *Engine
	wake   chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	stopMu sync.Mutex
	closed bool
}

// Start makes the engine and starts its schedule. The first run is at once (unless paused or outside the window).
func Start(cfg Config) (*Runner, error) {
	e, err := New(cfg)
	if err != nil {
		return nil, err
	}
	return startEngine(e), nil
}

func startEngine(e *Engine) *Runner {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{e: e, wake: make(chan struct{}, 1), ctx: ctx, cancel: cancel, done: make(chan struct{})}
	go r.loop()
	return r
}

// Engine is the runner's engine.
func (r *Runner) Engine() *Engine { return r.e }

// Status is the engine's status, with NextRun.
func (r *Runner) Status() storage.CopyStatus { return r.e.Status() }

// Update gives new settings (see Engine.Update) and lets the schedule look at them at once. Pausing doesn't stop a
// run that is under way; Stop does.
func (r *Runner) Update(cfg Config) error {
	if err := r.e.Update(cfg); err != nil {
		return err
	}
	r.poke()
	return nil
}

func (r *Runner) poke() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Stop ends a run under way (files in flight are abandoned and resume or restart next time) and closes the engine.
func (r *Runner) Stop() error {
	r.stopMu.Lock()
	defer r.stopMu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	r.cancel()
	<-r.done
	return r.e.Close()
}

func interval(c storage.Copy) time.Duration {
	if c.IntervalS <= 0 {
		return defaultInterval
	}
	return time.Duration(c.IntervalS) * time.Second
}

func (r *Runner) loop() {
	defer close(r.done)
	e := r.e
	next := e.now() // first run at once
	for r.ctx.Err() == nil {
		cfg := e.config()
		now := e.now()
		if t := cfg.Copy.RunRequested; !t.IsZero() && t.After(e.ix.metaTime(keySeenRun)) {
			_ = e.ix.setMetaTime(keySeenRun, t)
			next = now
		}
		if t := cfg.Copy.ContinueRequested; !t.IsZero() && t.After(e.ix.metaTime(keySeenCont)) {
			_ = e.ix.setMetaTime(keySeenCont, t)
			e.Continue()
			next = now
		}
		if cfg.Copy.Paused {
			e.setStatus(func(st *storage.CopyStatus) { st.State, st.NextRun = storage.StatePaused, time.Time{} })
			if !r.sleep(time.Hour) {
				return
			}
			continue
		}
		win, _ := parseWindow(cfg.Copy.WindowFrom, cfg.Copy.WindowTo) // checked by Update
		at := win.next(next)
		e.setStatus(func(st *storage.CopyStatus) {
			st.NextRun = at
			if st.State == storage.StatePaused {
				st.State = storage.StateWaiting
			}
		})
		if wait := at.Sub(now); wait > 0 {
			if !r.sleep(wait) {
				return
			}
			if e.now().Before(at) {
				continue // woken early: look at the settings again
			}
		}
		err := e.Run(r.ctx)
		next = e.now().Add(interval(cfg.Copy))
		switch {
		case r.ctx.Err() != nil:
			return
		case err != nil && !errors.Is(err, ErrHeld) && !errors.Is(err, ErrOutsideWindow):
			next = e.now().Add(min(interval(cfg.Copy), retryAfterError))
		}
	}
}

// sleep waits for d, a poke or Stop; false on Stop.
func (r *Runner) sleep(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-r.wake:
		return true
	case <-r.ctx.Done():
		return false
	}
}
