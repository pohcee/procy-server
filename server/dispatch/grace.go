package dispatch

import (
	"context"
	"errors"
	"math/rand"
	"time"
)

var (
	// ErrOutcomeUnknown is returned when the work was sent to the node holding the client and the connection to that
	// node broke before the answer came: it may have been carried out, so it must not be repeated. Such an error is
	// an ErrClientNotConnected, too, as the caller can't do more with either.
	ErrOutcomeUnknown = errors.New("the connection to the server holding the client broke before the answer, so it is unknown whether this was carried out")
	// ErrLookupFailed is returned when it couldn't be looked up which node holds the client (the database didn't
	// answer). Nothing was done.
	ErrLookupFailed = errors.New("failed to look up where the client is connected")
)

// RecentlyConnected is how long after the end of its connection a client is expected back soon: the server it was
// connected to restarts, and the client connects again, perhaps to another one.
const RecentlyConnected = 30 * time.Second

// Grace is how long work on a client that lost its connection a moment ago waits for the client to come back.
type Grace struct {
	// For is the whole wait, Every the pause between two looks. The zero Grace doesn't wait.
	For, Every time.Duration
}

// DefaultGrace is for work a person may be waiting for. It covers nearly every client that comes back: after its
// connection broke, a client pauses for 5 to 6 seconds and then for up to 10 more before its connection request (see
// connectionLoop in client/client.go), so that the clients of a restarted server don't all come at once.
var DefaultGrace = Grace{For: 20 * time.Second, Every: 500 * time.Millisecond}

// Retry calls try, and again after a pause while it returns true, until the time is over or ctx ends.
func (g Grace) Retry(ctx context.Context, try func() (again bool)) {
	end := time.Now().Add(g.For)
	for try() {
		// a run on many clients doesn't ask for all of them at the same moment
		pause := g.Every + time.Duration(rand.Int63n(int64(g.Every/4)+1)) //nolint:gosec // G404: only spreads the retries
		if time.Now().Add(pause).After(end) {
			return
		}
		timer := time.NewTimer(pause)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
