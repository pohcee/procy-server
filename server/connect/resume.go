package connect

import (
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/tenant"
)

// Attempts bounds the attempts of one person to continue one stream (/ws/resume) in this process: at most perMinute
// per organization, person and stream and minute, counted only once the person passed the checks of a new connection,
// so nobody else can use up someone's attempts. A person may try at most perUser streams a minute: twice
// the open connections a person may have, at least attemptsPerUser, so that all of a person's connections can come
// back after a restart. Its memory
// is bounded by attemptsMax entries a minute; when they are used up, attempts are let through uncounted (the limits of
// open connections still bound the load).
type Attempts struct {
	perMinute int
	perUser   int
	now       func() time.Time

	mu     sync.Mutex
	window time.Time
	counts map[attemptKey]int
	users  map[attemptUser]int // streams counted per person this minute
}

type attemptUser struct {
	tenant tenant.ID
	user   string
}

type attemptKey struct {
	attemptUser
	stream string
}

// DefaultAttemptsPerMinute is [connect] resume_attempts_per_minute's default.
const DefaultAttemptsPerMinute = 30

const (
	attemptsPerUser = 64 // the least of perUser
	attemptsMax     = 65536
)

// NewAttempts returns a bound of perMinute attempts per stream and minute (0 or less: DefaultAttemptsPerMinute), for
// people who may have maxPerUser open connections each ([connect] max_per_user).
func NewAttempts(perMinute, maxPerUser int) *Attempts {
	if perMinute <= 0 {
		perMinute = DefaultAttemptsPerMinute
	}
	return &Attempts{perMinute: perMinute, perUser: max(attemptsPerUser, 2*maxPerUser), now: time.Now}
}

// allow counts user's attempt to continue stream of tid; false: too many.
func (a *Attempts) allow(tid tenant.ID, user, stream string) bool {
	if a == nil {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if a.counts == nil || now.Sub(a.window) >= time.Minute {
		a.window = now
		a.counts = map[attemptKey]int{}
		a.users = map[attemptUser]int{}
	}
	u := attemptUser{tid, user}
	k := attemptKey{u, stream}
	n, known := a.counts[k]
	switch {
	case known && n >= a.perMinute:
		return false
	case known:
	case a.users[u] >= a.perUser:
		return false
	case len(a.counts) >= attemptsMax:
		return true // full: not counted
	default:
		a.users[u]++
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
