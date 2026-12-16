package remotesession

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/tenant"
)

// OpenSSH (9.8 and newer) adds 5 seconds to an address for each connection that ends without a sign-in, 10 if it was
// open for longer than LoginGraceTime (2 minutes), and locks the address out at more than 15. The address is that of
// the device itself, for everybody.
const (
	failuresAtATime = 2
	failureWindow   = 15 * time.Second
	turnTimeout     = 15 * time.Second // in all, for one that opens a terminal
	// One more failure than that does no harm if the last one was this long ago: the address has got over it. Who is
	// asked to wait for that waits no longer than paceTimeout.
	failurePace = 5 * time.Second
	paceTimeout = 15 * time.Second // for five at once: two, then one every failurePace
	paceCheck   = 200 * time.Millisecond
)

// place is an SSH server.
type place struct {
	tenant   tenant.ID
	clientID string
	target   Target
}

// turns lets the connections that offer personal keys to a server go one at a time, as each may learn something that
// saves the next one a failure, and counts those that ended without a sign-in, or may do so.
type turns struct {
	mu sync.Mutex
	at map[place]*queue
}

type queue struct {
	users  int // who waits or has the turn
	turn   chan struct{}
	failed []*failure
}

// failure is a connection that ended without a sign-in, or may do so: whoever reserved it isn't done yet.
type failure struct{ at time.Time }

// get returns the queue of p. It also drops those that nobody needs any more.
func (t *turns) get(p place) *queue {
	now := time.Now()
	for other, q := range t.at {
		q.failed = slices.DeleteFunc(q.failed, func(f *failure) bool { return now.Sub(f.at) >= failureWindow })
		if other != p && q.users == 0 && len(q.failed) == 0 {
			delete(t.at, other)
		}
	}
	q := t.at[p]
	if q == nil {
		q = &queue{turn: make(chan struct{}, 1)}
		if t.at == nil {
			t.at = map[place]*queue{}
		}
		t.at[p] = q
	}
	return q
}

func (t *turns) enter(p place) *queue {
	t.mu.Lock()
	defer t.mu.Unlock()
	q := t.get(p)
	q.users++
	return q
}

// wait waits for the turn at p until ctx ends. done gives it back, and may be called again.
func (t *turns) wait(ctx context.Context, p place) (done func(), err error) {
	q := t.enter(p)
	leave := func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		q.users--
	}
	select {
	case q.turn <- struct{}{}:
		return sync.OnceFunc(func() { <-q.turn; leave() }), nil
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}

// pace says when a connection may fail.
type pace int

const (
	few     pace = iota // if there were few failures lately
	spaced              // also if the last one was a while ago
	anytime             // whatever happened
)

// reserve counts a connection before it fails, so that others that start meanwhile know of it. It returns nil if there
// were too many.
func (t *turns) reserve(p place, when pace) *failure {
	t.mu.Lock()
	defer t.mu.Unlock()
	q, now := t.get(p), time.Now()
	recent := func(f *failure) bool { return now.Sub(f.at) < failurePace }
	if len(q.failed) >= failuresAtATime && when != anytime && (when == few || slices.ContainsFunc(q.failed, recent)) {
		return nil
	}
	f := &failure{now}
	q.failed = append(q.failed, f)
	return f
}

// finish tells how a connection ended. reserved is nil if nothing was.
func (t *turns) finish(p place, reserved *failure, failed bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	q := t.get(p)
	q.failed = slices.DeleteFunc(q.failed, func(f *failure) bool { return f == reserved })
	if failed {
		q.failed = append(q.failed, &failure{time.Now()})
	}
}
