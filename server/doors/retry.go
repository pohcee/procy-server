package doors

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"time"

	"github.com/pohcee/procy-server/server/tunnelactivity"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/tenant"
)

const (
	// retryRounds is the most rounds over a door's exits that count as one LAN connection: the entry's rounds within
	// its setup time (waits of 0.5, 1, 2 and then 4 s within 30 s: 10) and a margin. Attempts beyond it count as a new
	// connection.
	retryRounds = 12
	// maxRetriesPerEntry is the most LAN connections of one entry device whose attempts the server keeps as retries;
	// beyond it, attempts are ordinary connections.
	maxRetriesPerEntry = 256
)

// retryKey is one LAN connection of an entry client: EntryOpen.ConnID.
type retryKey struct {
	tid   tenant.ID
	door  string
	entry string
	lan   string
}

// retry is what the server keeps of a LAN connection's attempts until retryKeep after the last one.
type retry struct {
	k     retryKey
	key   string // the connection's key in the activity, the same for all its attempts
	tries int
	first bool // this attempt is its first: it counts against the door's rate
	// inFlight: an attempt is under way; failed: the last attempt failed. Only an attempt after a failed one, with
	// none under way, is a retry; any other with the same conn_id counts as a connection of its own.
	inFlight, failed bool
	// waited: one of its failures was one the entry waits out, so it may try again after a pause
	waited bool
	// the last failure, recorded when no attempt follows within retryKeep
	failure func()
	timer   *time.Timer
}

// attempt notes an attempt of the LAN connection k of a door with exits exit devices, and returns its state, first
// when it counts against the door's rate; nil when the attempt is a connection of its own, not kept as a retry
// (another attempt of k is under way, or the entry device has too many kept).
func (s *Service) attempt(k retryKey, exits int) *retry {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.retries[k]
	if r != nil && r.inFlight {
		return nil
	}
	if r != nil && (!r.failed || r.tries >= retryRounds*max(exits, 1)) {
		s.dropRetryLocked(k, r, true)
		r = nil
	}
	if r == nil {
		ek := clientKey{k.tid, k.entry}
		if s.retryCount[ek] >= maxRetriesPerEntry {
			return nil
		}
		r = &retry{k: k, key: newConnectionID()}
		s.retries[k] = r
		s.retryCount[ek]++
	}
	r.tries++
	r.first = r.tries == 1
	r.inFlight, r.failed = true, false
	s.keepRetryLocked(r, s.retryKeep)
	return r
}

// settle ends r's attempt under way when it ended without failed or forgetRetry (refused by the server): the next
// attempt counts.
func (s *Service) settle(r *retry) {
	if r == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r.inFlight = false
}

// keepRetryLocked takes further attempts of r as its retries for keep from now; with s.mu held.
func (s *Service) keepRetryLocked(r *retry, keep time.Duration) {
	if r.timer != nil {
		r.timer.Stop()
	}
	r.timer = time.AfterFunc(keep, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.retries[r.k] == r {
			s.dropRetryLocked(r.k, r, true)
		}
	})
}

// waitedOut is whether the entry tries again later after a failure with code (client/doors passing): a failure of
// another kind makes it try its other exits at once, or close the LAN connection.
func waitedOut(code string) bool {
	switch code {
	case CodeExitOffline, sharedoors.CodeSetupFailed, CodeNoResult:
		return true
	}
	return false
}

// dropRetryLocked forgets r, recording its last failure when record is set; with s.mu held.
func (s *Service) dropRetryLocked(k retryKey, r *retry, record bool) {
	if s.retries[k] == r {
		delete(s.retries, k)
		ek := clientKey{k.tid, k.entry}
		if s.retryCount[ek]--; s.retryCount[ek] <= 0 {
			delete(s.retryCount, ek)
		}
	}
	if r.timer != nil {
		r.timer.Stop()
	}
	if record && r.failure != nil {
		go r.failure()
	}
	r.failure = nil
}

// failed records a failed attempt: at once without a retry, else when no other attempt follows within retryPause
// (the entry waits a failure of this connection out and tries again after a pause) or retryQuiet (it tries its other
// exits at once, or gives up).
func (s *Service) failed(r *retry, act *tunnelactivity.Tunnel, ip net.IP, port int, key, code string) {
	rec := func() { act.OpenKey(ip, port, key).Fail(code) }
	if r == nil {
		rec()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r.inFlight, r.failed = false, true
	if s.retries[r.k] != r { // no longer kept (its time ran out meanwhile): recorded now
		go rec()
		return
	}
	r.failure = rec
	r.waited = r.waited || waitedOut(code)
	{
		keep := s.retryQuiet
		if r.waited {
			keep = s.retryPause
		}
		s.keepRetryLocked(r, min(keep, s.retryKeep))
	}
}

// forgetRetry ends r without recording its failures: the attempt worked (the connection is recorded as it goes on), or
// wasn't counted.
func (s *Service) forgetRetry(r *retry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.inFlight = false
	if s.retries[r.k] == r {
		s.dropRetryLocked(r.k, r, false)
	}
}

// openExit opens d's exit within ExitOpenTimeout. An exit found offline is answered as offline for offlineFor
// without asking again: in a cluster each open looks up the exit's node.
func (s *Service) openExit(ctx context.Context, tid tenant.ID, d Door, source netip.Addr, req sharedoors.ExitOpen) (io.ReadWriteCloser, error) {
	ck := clientKey{tid, d.ExitClientID}
	s.mu.Lock()
	at, ok := s.offline[ck]
	s.mu.Unlock()
	if ok && time.Since(at) < s.offlineFor {
		return nil, ErrExitOffline
	}
	opening, opened := context.WithTimeout(ctx, ExitOpenTimeout)
	defer opened()
	exit, err := s.opts.Opener.OpenExit(opening, d, source, req)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case errors.Is(err, ErrExitOffline) && s.offlineFor > 0:
		for k, at := range s.offline { // keep it small
			if time.Since(at) >= s.offlineFor {
				delete(s.offline, k)
			}
		}
		s.offline[ck] = time.Now()
	case err == nil:
		delete(s.offline, ck)
	}
	return exit, err
}
