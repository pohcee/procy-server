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
)

// place is an SSH server.
type place struct {
	tenant   tenant.ID
	clientID string
	target   Target
}

// turns lets the connections that offer personal keys to a server go one at a time, as each may learn something that
// saves the next one a failure, and counts those that ended without a sign-in.
type turns struct {
	mu sync.Mutex
	at map[place]*queue
}

type queue struct {
	users  int // who waits or has the turn
	turn   chan struct{}
	failed []time.Time
}

// get returns the queue of p. It also drops those that nobody needs any more.
func (t *turns) get(p place) *queue {
	now := time.Now()
	for other, q := range t.at {
		q.failed = slices.DeleteFunc(q.failed, func(at time.Time) bool { return now.Sub(at) >= failureWindow })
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

// wait waits for the turn at p until ctx ends. done gives it back, and may be called again.
func (t *turns) wait(ctx context.Context, p place) (done func(), err error) {
	t.mu.Lock()
	q := t.get(p)
	q.users++
	t.mu.Unlock()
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

// fail counts a connection that ended without a sign-in.
func (t *turns) fail(p place) {
	t.mu.Lock()
	defer t.mu.Unlock()
	q := t.get(p)
	q.failed = append(q.failed, time.Now())
}

// mayFail reports whether another one now would do no harm.
func (t *turns) mayFail(p place) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.get(p).failed) < failuresAtATime
}
