package connect

import (
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/tenant"
)

// Attempts bounds the attempts to continue one stream (/ws/resume) in this process: at most perMinute per stream and
// minute. Its memory is bounded: per minute at most attemptsPerTenant streams of one organization and attemptsMax in
// all are counted; attempts beyond those are refused (limit) until the minute ends.
type Attempts struct {
	perMinute int
	now       func() time.Time

	mu      sync.Mutex
	window  time.Time
	counts  map[attemptKey]int
	tenants map[tenant.ID]int // streams counted per organization this minute
}

type attemptKey struct {
	tenant tenant.ID
	stream string
}

// DefaultAttemptsPerMinute is [connect] resume_attempts_per_minute's default.
const DefaultAttemptsPerMinute = 30

const (
	attemptsPerTenant = 4096
	attemptsMax       = 65536
)

// NewAttempts returns a bound of perMinute attempts per stream and minute (0 or less: DefaultAttemptsPerMinute).
func NewAttempts(perMinute int) *Attempts {
	if perMinute <= 0 {
		perMinute = DefaultAttemptsPerMinute
	}
	return &Attempts{perMinute: perMinute, now: time.Now}
}

// allow counts an attempt to continue stream of tid; false: too many.
func (a *Attempts) allow(tid tenant.ID, stream string) bool {
	if a == nil {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if a.counts == nil || now.Sub(a.window) >= time.Minute {
		a.window = now
		a.counts = map[attemptKey]int{}
		a.tenants = map[tenant.ID]int{}
	}
	k := attemptKey{tid, stream}
	n, known := a.counts[k]
	if !known && (len(a.counts) >= attemptsMax || a.tenants[tid] >= attemptsPerTenant) {
		return false
	}
	if n >= a.perMinute {
		return false
	}
	if !known {
		a.tenants[tid]++
	}
	a.counts[k] = n + 1
	return true
}

// Stopper ends the connections when the server stops, and lets it wait until they said so to procy (pause or end)
// and procy closed, before the network goes away.
type Stopper struct {
	ch      chan struct{}
	mu      sync.Mutex
	stopped bool
	wg      sync.WaitGroup
}

// NewStopper returns a stopper of running connections.
func NewStopper() *Stopper { return &Stopper{ch: make(chan struct{})} }

// Stop ends the connections and waits, at most wait, until each said so and closed.
func (s *Stopper) Stop(wait time.Duration) {
	s.mu.Lock()
	if !s.stopped {
		s.stopped = true
		close(s.ch)
	}
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
}

// enter counts a connection in; false: the server is stopping. leave once it is over.
func (s *Stopper) enter() (leave func(), ok bool) {
	if s == nil {
		return func() {}, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil, false
	}
	s.wg.Add(1)
	var once sync.Once
	return func() { once.Do(s.wg.Done) }, true
}

func (s *Stopper) stopping() <-chan struct{} {
	if s == nil {
		return nil
	}
	return s.ch
}
