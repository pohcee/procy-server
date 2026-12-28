package storage

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"sync"
	"time"

	storagecopy "github.com/pohcee/procy-server/client/storage/copy"
	"github.com/pohcee/procy-server/client/storage/copy/source/smbsource"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/storage"
)

// Engine runs one copy (client/storage/copy). Run does one run and returns when it is done, held or ctx ends;
// Status may be called at any time, from any goroutine.
type Engine interface {
	Run(ctx context.Context) error
	Status() storage.CopyStatus
	// Continue lets the next run do what a held run would have done.
	Continue()
	// SetFull says whether the copy's location is full (storage.Location.Full); a run in progress keeps the old value.
	SetFull(full bool)
	Close() error
}

// EngineSpec is what an engine needs.
type EngineSpec struct {
	Copy     storage.Copy
	Location storage.Location
	DataDir  string // the copy's own folder, for its index: <data_dir>/storage/copies/<id>
	// MaxParallel is [storage] max_parallel.
	MaxParallel int
	// Tokens serves tokens for AccessKey locations; nil for AccessDevice (the device's own credentials).
	Tokens TokenSource
	// HTTP is the client for Google; it tells the client when a token is refused.
	HTTP *http.Client
	// SharePassword is the password of Copy.Share.
	SharePassword string
}

// EngineFactory makes an engine.
type EngineFactory func(EngineSpec) (Engine, error)

// engineRetry is when a copy whose engine couldn't start is tried again.
const engineRetry = time.Minute

// recentRetry is when a copy runs again after a run that left files because they had just changed
// (storagecopy.Engine.RecentFiles): once they have settled, not after the copy's interval.
const recentRetry = storagecopy.SettleTime + 5*time.Second

// recentFiles is what an engine tells of files left to settle; storagecopy.Engine has it.
type recentFiles interface{ RecentFiles() int64 }

// requested is how a backup's engine, kept across changes of the schedule, learns the copy's RunRequested;
// storagecopy.Engine has it.
type requested interface{ SetRequested(t time.Time) }

// signInRefusedMessage is the copy's error after the shared drive refused the saved account. The copy isn't tried
// again with the same password (that could lock the account): only a new password, an edit of the copy or Run now
// try again.
const signInRefusedMessage = "The shared drive refused the sign-in; check the saved password"

// engineFields are the parts of a copy whose change needs a new engine; the others are the schedule.
func engineFields(c storage.Copy) storage.Copy {
	c.IntervalS, c.WindowFrom, c.WindowTo, c.Paused = 0, "", "", false
	c.RunRequested, c.ContinueRequested = time.Time{}, time.Time{}
	return c
}

// locationFields are the parts of a location whose change needs a new engine: all but Full, which only matters to
// copies that write to the bucket.
func locationFields(l storage.Location) storage.Location {
	l.Full = false
	return l
}

// copyRunner schedules one copy's runs: every interval after the last run ended, inside its window, not while
// paused; at once for Run now and Continue. A backup (Copy.Backup) has no interval or window: its engine is run at
// start, for a new RunRequested and when it is resumed, and decides itself whether there is a run to do or go on with
// (it keeps that across restarts); then again when it said to wait (storagecopy.BackupWait).
type copyRunner struct {
	m   *Manager
	log *logger.Logger

	mu       sync.Mutex
	spec     EngineSpec
	engine   Engine
	gen      int // spec generation: a change of engine fields
	engineAt int // gen of engine
	runNow   bool
	cont     bool
	running  bool
	lastEnd  time.Time
	nextRun  time.Time
	errMsg   string
	waitMsg  string
	last     storage.CopyStatus // the engine's last status, kept when it is closed
	retry    time.Time          // a run that couldn't start is tried again then
	// recentRetried: the last run was a quick rerun for files that had just changed (recentRetry); the next such
	// rerun waits for a run without them
	recentRetried bool
	// needPassword: next asks for the share's password once it has released mu
	needPassword bool
	// signInRefused: the share refused the sign-in; no run until the spec changes or Run now is pressed
	signInRefused bool

	prev   *copyRunner // a removed runner of the same ID: this one starts when it is done (one index, one user)
	wake   chan struct{}
	cancel context.CancelFunc // of the current run
	done   chan struct{}
	stopc  chan struct{}
}

func newCopyRunner(m *Manager, spec EngineSpec, prev *copyRunner) *copyRunner {
	r := &copyRunner{
		m: m, log: m.log, spec: spec, runNow: true,
		wake: make(chan struct{}, 1), done: make(chan struct{}), stopc: make(chan struct{}), prev: prev,
	}
	return r
}

// checkFailed shows why the folder couldn't be checked until the next run checks it again.
// The run is due at once, so that the check is made again soon.
func (r *copyRunner) checkFailed(err error) {
	r.mu.Lock()
	r.errMsg = err.Error()
	r.runNow = true
	r.mu.Unlock()
	r.poke()
}

// sameSpec: nothing the person or the server can change differs (the copy, its location, the password, the
// parallelism); the HTTP client and token source are made anew for each spec and aren't compared.
func sameSpec(a, b EngineSpec) bool {
	return reflect.DeepEqual(a.Copy, b.Copy) && locationFields(a.Location) == locationFields(b.Location) &&
		a.SharePassword == b.SharePassword &&
		a.MaxParallel == b.MaxParallel && a.DataDir == b.DataDir
}

func (r *copyRunner) poke() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// update takes a new spec of the same copy: Run now and Continue are acted on once per new value, a change of the
// engine's fields makes a new engine before the next run (and ends the run under way).
func (r *copyRunner) update(spec EngineSpec) {
	r.mu.Lock()
	old := r.spec
	if spec.Copy.RunRequested.After(old.Copy.RunRequested) {
		r.runNow = true
	}
	if spec.Copy.ContinueRequested.After(old.Copy.ContinueRequested) {
		r.cont = true
	}
	changed := !reflect.DeepEqual(engineFields(old.Copy), engineFields(spec.Copy)) ||
		locationFields(old.Location) != locationFields(spec.Location) ||
		old.SharePassword != spec.SharePassword || old.MaxParallel != spec.MaxParallel
	// Full is told to the engine, which is kept (with a Continue it was given). A location that becomes full ends
	// the run of a copy that writes to it (it may be uploading), and the next run, at once, only deletes and downloads
	// and is then held with storage_full; one that is no longer full lets it run at once,
	// unless the shared drive refused the saved password. A download copy goes on as it was.
	fullChanged := old.Location.Full != spec.Location.Full
	if fullChanged && r.engine != nil {
		r.engine.SetFull(spec.Location.Full)
	}
	writingFull := fullChanged && spec.Copy.Direction != storage.Download
	if writingFull && !r.signInRefused {
		r.runNow = true
	}
	if changed {
		r.gen++
		r.runNow = true
	}
	if spec.Copy.Backup != nil && old.Copy.Paused && !spec.Copy.Paused {
		r.runNow = true // a run that was stopped by the pause goes on
	}
	if !sameSpec(old, spec) {
		r.signInRefused = false // a new password, an edit or Run now: try again
	}
	r.spec = spec
	cancel := r.cancel
	stopRun := changed || (writingFull && spec.Location.Full) || (spec.Copy.Paused && !old.Copy.Paused)
	r.mu.Unlock()
	if stopRun && cancel != nil {
		cancel()
	}
	r.poke()
}

func (r *copyRunner) stop() {
	select {
	case <-r.stopc:
	default:
		close(r.stopc)
	}
	r.mu.Lock()
	cancel := r.cancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// run is the copy's goroutine.
func (r *copyRunner) run(ctx context.Context) {
	defer close(r.done)
	if r.prev != nil {
		select {
		case <-r.prev.done:
		case <-ctx.Done():
			return
		}
		r.prev = nil
	}
	defer func() {
		r.mu.Lock()
		e := r.engine
		r.engine = nil
		if e != nil {
			r.last = e.Status()
		}
		r.mu.Unlock()
		if e != nil {
			_ = e.Close()
		}
	}()
	for {
		wait, ok := r.next()
		if ok {
			r.once(ctx)
			continue
		}
		var timer <-chan time.Time
		if wait > 0 {
			timer = r.m.clock.After(wait)
		}
		select {
		case <-ctx.Done():
			return
		case <-r.stopc:
			return
		case <-r.wake:
		case <-timer:
		}
	}
}

// next says whether to run now, else how long to wait (0: until woken).
func (r *copyRunner) next() (time.Duration, bool) {
	d, ok := r.nextLocked()
	r.mu.Lock()
	ask := r.needPassword
	r.needPassword = false
	r.mu.Unlock()
	if ask {
		r.m.needSecrets(ReasonStart)
	}
	return d, ok
}

func (r *copyRunner) nextLocked() (time.Duration, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	select {
	case <-r.stopc:
		return 0, false
	default:
	}
	c := r.spec.Copy
	now := r.m.clock.Now()
	r.waitMsg = ""
	if c.Paused {
		r.nextRun = time.Time{}
		return 0, false
	}
	if r.cont {
		r.runNow = true // once acts on it
	}
	if r.signInRefused && !r.runNow {
		r.nextRun = time.Time{}
		return 0, false
	}
	if c.Backup != nil {
		switch {
		case r.runNow:
			r.nextRun = now
		case r.retry.IsZero():
			r.nextRun = time.Time{}
			return 0, false
		default:
			r.nextRun = r.retry
		}
		if r.nextRun.After(now) {
			return r.nextRun.Sub(now), false
		}
		return 0, true
	}
	if !r.lastEnd.IsZero() && !r.runNow {
		r.nextRun = r.lastEnd.Add(time.Duration(c.IntervalS) * time.Second)
		if !r.retry.IsZero() && r.retry.Before(r.nextRun) {
			r.nextRun = r.retry
		}
	} else {
		r.nextRun = now
	}
	if open, at := inWindow(c, r.nextRun); !open {
		r.nextRun = at
	}
	if r.nextRun.After(now) {
		return r.nextRun.Sub(now), false
	}
	if c.SourceKind == storage.SourceShare && r.spec.SharePassword == "" {
		r.waitMsg = "waiting for the shared drive's password from Procy"
		r.needPassword = true // asked after the lock is released
		return time.Minute, false
	}
	return 0, true
}

// once does one run.
func (r *copyRunner) once(ctx context.Context) {
	r.mu.Lock()
	var stale Engine
	if r.engine != nil && r.engineAt != r.gen {
		r.last = r.engine.Status()
		stale, r.engine = r.engine, nil
	}
	spec, gen, e := r.spec, r.gen, r.engine
	r.mu.Unlock()
	if stale != nil {
		_ = stale.Close()
	}
	// The folder is checked again before every run: a part of it that didn't exist when it was accepted may have
	// become a link since.
	err := r.m.recheck(spec.Copy)
	if err == nil && e == nil {
		e, err = r.m.newEngine(spec)
	}
	r.mu.Lock()
	if err != nil {
		r.errMsg = err.Error()
		r.runNow = false
		r.cont = false
		r.lastEnd = r.m.clock.Now()
		r.retry = r.lastEnd.Add(engineRetry)
		r.mu.Unlock()
		r.log.Errorf("Copy %s can't start: %v", spec.Copy.ID, err)
		r.m.changed()
		return
	}
	r.engine, r.engineAt = e, gen
	r.retry = time.Time{}
	r.signInRefused = false
	if r.cont {
		e.Continue()
		r.cont = false
	}
	if rq, ok := e.(requested); ok && spec.Copy.Backup != nil {
		rq.SetRequested(spec.Copy.RunRequested)
	}
	// The engine itself stops starting files when the window closes during the run.
	runCtx, cancel := context.WithCancel(ctx)
	r.cancel = cancel
	r.running = true
	r.runNow = false
	r.errMsg = ""
	r.mu.Unlock()
	r.m.changed()

	err = e.Run(runCtx)
	stoppedByUs := runCtx.Err() != nil && ctx.Err() == nil
	cancel()

	r.mu.Lock()
	r.cancel = nil
	r.running = false
	r.lastEnd = r.m.clock.Now()
	// once per streak: a file that changes all the time (a log, a database) is recent at every run
	if rf, ok := e.(recentFiles); ok && err == nil && rf.RecentFiles() > 0 {
		if !r.recentRetried {
			r.retry, r.recentRetried = r.lastEnd.Add(recentRetry), true
		}
	} else if err == nil {
		r.recentRetried = false
	}
	var wait *storagecopy.BackupWait
	switch {
	case spec.Copy.Backup != nil && errors.As(err, &wait):
		r.retry = r.lastEnd.Add(wait.After) // its status says why
	case spec.Copy.Backup != nil && err != nil && !(stoppedByUs && errors.Is(err, context.Canceled)):
		r.retry = r.lastEnd.Add(storagecopy.BackupRetry)
	}
	switch {
	case wait != nil, err == nil, stoppedByUs && errors.Is(err, context.Canceled):
	case errors.Is(err, smbsource.ErrWrongPassword) || errors.Is(err, smbsource.ErrSignIn):
		r.errMsg = signInRefusedMessage
		r.signInRefused = sameSpec(r.spec, spec) // a new password or an edit came meanwhile: try it
		r.log.Errorf("Copy %s: %v; not tried again with this password", r.spec.Copy.ID, err)
	default:
		r.errMsg = err.Error()
		r.log.Errorf("Copy %s: %v", r.spec.Copy.ID, err)
	}
	r.mu.Unlock()
	r.m.changed()
}

// status is the copy's state for the server.
func (r *copyRunner) status() storage.CopyStatus {
	r.mu.Lock()
	e, running := r.engine, r.running
	c := r.spec.Copy
	s := r.last
	errMsg, waitMsg, next := r.errMsg, r.waitMsg, r.nextRun
	r.mu.Unlock()
	if e != nil {
		s = e.Status()
	}
	s.ID = c.ID
	switch {
	case running:
		if s.State == "" || s.State == storage.StateWaiting || s.State == storage.StateUpToDate {
			s.State = storage.StateScanning
		}
	case c.Paused:
		s.State = storage.StatePaused
	case errMsg != "":
		s.State, s.Message = storage.StateError, errMsg
	case s.State == storage.StateHeld:
	case waitMsg != "":
		s.State, s.Message = storage.StateWaiting, waitMsg
	case s.State == "" || s.State == storage.StateScanning || s.State == storage.StateCopying:
		s.State = storage.StateWaiting
	}
	if !running && !c.Paused {
		s.NextRun = next
	} else {
		s.NextRun = time.Time{}
	}
	return s
}

// active reports whether the copy is running now.
func (r *copyRunner) active() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// inWindow reports whether now is inside c's daily window and, if not, when it opens next; if it is, the time it
// closes. Without a window it is always open (zero time).
func inWindow(c storage.Copy, now time.Time) (bool, time.Time) {
	if c.WindowFrom == "" || c.WindowTo == "" {
		return true, time.Time{}
	}
	from, err1 := parseClock(c.WindowFrom)
	to, err2 := parseClock(c.WindowTo)
	if err1 != nil || err2 != nil || from == to {
		return true, time.Time{}
	}
	local := now.Local()
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	at := func(day, minute int) time.Time {
		return midnight.AddDate(0, 0, day).Add(time.Duration(minute) * time.Minute)
	}
	m := local.Hour()*60 + local.Minute()
	if from < to { // e.g. 08:00–18:00
		switch {
		case m < from:
			return false, at(0, from)
		case m >= to:
			return false, at(1, from)
		}
		return true, at(0, to)
	}
	// over midnight, e.g. 20:00–06:00
	switch {
	case m >= from:
		return true, at(1, to)
	case m < to:
		return true, at(0, to)
	}
	return false, at(0, from)
}
