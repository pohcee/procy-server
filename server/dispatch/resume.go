package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// ErrResumeUnknown: the device holds no such stream (or not for this person, key and target), or the device or the
// process holding it can't continue streams. OpenSession with SessionRequest.ResumeOf returns it.
var ErrResumeUnknown = clienttunnel.ErrResumeUnknown

// HeldChecker decides which of the streams a device holds detached must end (share/session HeldRequest): it runs the
// checks of a new connection for each person and target. The tenant is ctx's, the device is clientID; what held names
// is the device's word and is checked as such.
type HeldChecker interface {
	CheckHeld(ctx context.Context, clientID string, held []session.HeldStream) ([]session.Drop, error)
}

// Limits of the streams Local remembers the person of.
const (
	// streamOwnersKeep is how long a stream's person is remembered after its last attachment here ended: longer than
	// any device holds a stream (resume_hold is at most 10 minutes).
	streamOwnersKeep = 15 * time.Minute
	// streamOwnersMax bounds how many streams are remembered; past it, new ones aren't (a refused attempt to continue
	// them then leaves the drop to the held check).
	streamOwnersMax = 100_000
	// streamOwnersSweep is how often forgotten streams are removed at most.
	streamOwnersSweep = time.Minute
)

// SetResume says whether this process routes attachments of resumable streams ([connect] resume): only then may a
// session be made resumable. Set during initialization.
func (d *Local) SetResume(on bool) { d.resume = on }

// streamKey names a stream: its first connection id, of a client of a tenant.
type streamKey struct {
	tenant tenant.ID
	client string
	stream string
}

// streamOwner is what this process knows of a stream from the sessions it opened for it.
type streamOwner struct {
	person string
	open   map[*clienttunnel.Session]struct{}
	seen   time.Time // when the last session of it here ended, or started
}

// streamOwners remembers the person of each resumable stream this process opened a session for: the server vouched
// for that person on the channel, so a drop asked for by that person (and nobody else) is safe.
type streamOwners struct {
	mu    sync.Mutex
	m     map[streamKey]*streamOwner
	swept time.Time
	now   func() time.Time
}

func (o *streamOwners) init() {
	if o.m == nil {
		o.m = map[streamKey]*streamOwner{}
		o.now = time.Now
	}
}

// add records s as a session of stream k for person; release forgets it again (call it once, when s ends). ok false:
// the table is full, nothing was recorded.
func (o *streamOwners) add(k streamKey, person string, s *clienttunnel.Session) (release func(), ok bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.init()
	now := o.now()
	if now.Sub(o.swept) >= streamOwnersSweep || len(o.m) >= streamOwnersMax {
		o.sweep(now)
	}
	e := o.m[k]
	switch {
	case e == nil && len(o.m) >= streamOwnersMax:
		return func() {}, false
	case e == nil:
		e = &streamOwner{person: person, open: map[*clienttunnel.Session]struct{}{}}
		o.m[k] = e
	case e.person != person:
		// a stream id is the server's own random connection id: another person's session under it is not possible;
		// keep the first, and don't vouch for either
		e.person = ""
	}
	e.open[s] = struct{}{}
	e.seen = now
	var once sync.Once
	return func() {
		once.Do(func() {
			o.mu.Lock()
			defer o.mu.Unlock()
			delete(e.open, s)
			e.seen = o.now()
		})
	}, true
}

func (o *streamOwners) sweep(now time.Time) {
	o.swept = now
	for k, e := range o.m {
		if len(e.open) == 0 && now.Sub(e.seen) > streamOwnersKeep {
			delete(o.m, k)
		}
	}
}

// owned keeps the drops of streams that person is known to own (all of them when person is ""), and marks their
// sessions here as ended for good.
func (o *streamOwners) owned(tid tenant.ID, clientID, person string, drops []session.Drop) []session.Drop {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.init()
	var out []session.Drop
	for _, dr := range drops {
		e := o.m[streamKey{tid, clientID, dr.ConnectionID}]
		if person != "" && (e == nil || e.person != person) {
			continue
		}
		if e != nil {
			for s := range e.open {
				s.MarkFinal()
			}
		}
		out = append(out, dr)
	}
	return out
}

// ownedSession is a resumable session's stream, which forgets the session when it is closed.
type ownedSession struct {
	io.ReadWriteCloser
	mu      *sync.Mutex
	closed  *bool
	release *func()
}

func (s ownedSession) CloseWrite() error {
	if hc, ok := s.ReadWriteCloser.(interface{ CloseWrite() error }); ok {
		return hc.CloseWrite()
	}
	return nil
}

func (s ownedSession) Close() error {
	err := s.ReadWriteCloser.Close()
	s.mu.Lock()
	*s.closed = true
	release := *s.release
	*s.release = nil
	s.mu.Unlock()
	if release != nil {
		release()
	}
	return err
}

// remember records a resumable session for DropHeld, once the device's result said that the stream is this
// session's (made resumable, or continued): a session the device refused vouches for nobody.
func (d *Local) remember(ctx context.Context, clientID string, req SessionRequest, s *Session) {
	if !s.Resume {
		return
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return
	}
	stream := req.ResumeOf
	if stream == "" {
		stream = req.ConnectionID
	}
	o := ownedSession{ReadWriteCloser: s.ReadWriteCloser, mu: &sync.Mutex{}, closed: new(bool), release: new(func())}
	s.ReadWriteCloser = o
	device := s.ResumeResult()
	out := make(chan bool, 1)
	s.SetResumeResult(out)
	go func() {
		defer close(out)
		r, ok := <-device
		if !ok || !r {
			return
		}
		o.mu.Lock()
		if !*o.closed {
			if release, ok := d.owners.add(streamKey{tid, clientID, stream}, req.Username, s); ok {
				*o.release = release
			}
		}
		o.mu.Unlock()
		out <- true
	}()
}

// DropHeld ends held streams at the device (share/session DropRequest), when the device holds streams (only then is
// anything sent). With person, only the streams that this process opened a session of for that person are dropped;
// without, all of drops. A client that isn't here is ErrClientNotConnected.
func (d *Local) DropHeld(ctx context.Context, clientID, person string, drops []session.Drop) error {
	client, _, err := d.client(ctx, clientID)
	if err != nil {
		return err
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return err
	}
	drops = d.owners.owned(tid, clientID, person, drops)
	conn, ok := client.ResumeConnection()
	if !ok || conn == nil || len(drops) == 0 {
		return nil
	}
	for len(drops) > 0 {
		part := drops[:min(len(drops), session.MaxDrops)]
		drops = drops[len(part):]
		b, err := json.Marshal(session.Drops{Drops: part})
		if err != nil {
			return err
		}
		if _, _, err := conn.SendRequest(session.DropRequest, false, b); err != nil {
			return fmt.Errorf("%w: %w", ErrClientNotConnected, err)
		}
	}
	return nil
}
