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

// maxRetries is the most attempts of one LAN connection that count as one; further ones count as new connections.
const maxRetries = 32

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
	// waited: one of its failures was one the entry waits out, so it may try again after a pause
	waited bool
	// the last failure, recorded when no attempt follows within retryKeep
	failure func()
	timer   *time.Timer
}

// attempt notes an attempt of the LAN connection k and returns its state; first when it is the first (or the attempts
// before it were too many or too long ago).
func (s *Service) attempt(k retryKey) *retry {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.retries[k]
	if r == nil || r.tries >= maxRetries {
		if r != nil {
			s.dropRetryLocked(k, r, true)
		}
		r = &retry{key: newConnectionID()}
		s.retries[k] = r
	}
	r.tries++
	r.first = r.tries == 1
	r.k = k
	s.keepRetryLocked(r, s.retryKeep)
	return r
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
	delete(s.retries, k)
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
	r.failure = rec
	r.waited = r.waited || waitedOut(code)
	if s.retries[r.k] == r {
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
	for k, v := range s.retries {
		if v == r {
			s.dropRetryLocked(k, r, false)
			return
		}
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
