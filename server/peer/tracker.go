package peer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	mathrand "math/rand"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Default timings of a Tracker: sessions are renewed (and the node's heartbeat written) every RenewInterval, and a
// session not renewed for SessionLease is no longer located.
const (
	DefaultRenewInterval = 20 * time.Second
	DefaultSessionLease  = 60 * time.Second
)

// Tracker records the client connections of a device process in the session registry (dispatch.Sessions). It
// renews their leases and the node's heartbeat on a timer, and closes the connections another node took over. It
// learns about those by polling (each renewal returns them); Lost is the hook for a change feed to report them
// sooner.
type Tracker struct {
	store    SessionStore
	node     NodeInfo
	lease    time.Duration
	interval time.Duration
	log      *logger.Logger

	// recordPauses are the pauses before trying again to record sessions that couldn't be recorded; tests shorten them
	recordPauses []time.Duration
	stopped      chan struct{} // closed at the end of Run

	mu   sync.Mutex
	held map[string]*heldConn // by session id
	// recording: recordAgain runs; recordTry is the number of its next try
	recording bool
	recordTry int
}

type heldConn struct {
	session   Session
	closeConn func()
	recorded  bool // guarded by Tracker.mu
}

var _ dispatch.Sessions = (*Tracker)(nil)

// NewTracker returns a tracker for the device process of node. Zero lease or interval take the defaults.
func NewTracker(store SessionStore, node NodeInfo, lease, interval time.Duration, log *logger.Logger) *Tracker {
	if lease <= 0 {
		lease = DefaultSessionLease
	}
	if interval <= 0 {
		interval = DefaultRenewInterval
	}
	if log == nil {
		log = logger.NewLogger("sessions", logger.LogOutput{}, logger.LogLevelError)
	}
	return &Tracker{
		store: store, node: node, lease: lease, interval: interval, log: log, held: map[string]*heldConn{},
		recordPauses: []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}, stopped: make(chan struct{}),
	}
}

func newSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

const storeTimeout = 10 * time.Second

// Connected registers a new connection; the newest session of a client wins everywhere. When the registry can't
// be reached the connection is kept and registered a little later (recordAgain, or a later renewal).
func (t *Tracker) Connected(ctx context.Context, clientID string, closeConn func()) (func(), error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	id, err := newSessionID()
	if err != nil {
		return nil, err
	}
	h := &heldConn{session: Session{Tenant: tid, ClientID: clientID, SessionID: id}, closeConn: closeConn}
	t.mu.Lock()
	t.held[id] = h
	t.mu.Unlock()

	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	if err := t.store.Register(rctx, t.node.NodeID, h.session, t.lease); err != nil {
		t.log.Errorf("client %s: session not registered yet: %v", clientID, err)
		t.recordSoon()
	} else {
		t.setRecorded(h)
	}

	var once sync.Once
	return func() {
		once.Do(func() {
			t.mu.Lock()
			delete(t.held, id)
			t.mu.Unlock()
			ectx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
			defer cancel()
			if err := t.store.End(ectx, id); err != nil {
				t.log.Errorf("client %s: session end not recorded (its lease runs out): %v", clientID, err)
			}
		})
	}, nil
}

func (t *Tracker) setRecorded(conns ...*heldConn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, h := range conns {
		h.recorded = true
	}
}

// recordSoon tries again after a few short pauses to record the sessions not recorded yet: until then no other
// process finds their clients, and the next renewal may be a whole interval away.
func (t *Tracker) recordSoon() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.recordTry = 0 // this session gets all the tries, also when those for an earlier one are under way
	if !t.recording {
		t.recording = true
		go t.recordAgain()
	}
}

func (t *Tracker) recordAgain() {
	for {
		t.mu.Lock()
		left := 0
		for _, h := range t.held {
			if !h.recorded {
				left++
			}
		}
		if left == 0 || t.recordTry >= len(t.recordPauses) {
			t.recording = false
			t.mu.Unlock()
			return
		}
		pause := t.recordPauses[t.recordTry]
		t.recordTry++
		t.mu.Unlock()

		timer := time.NewTimer(pause + time.Duration(mathrand.Int63n(int64(pause/4)+1))) //nolint:gosec // G404: only spreads the tries of several nodes
		select {
		case <-t.stopped:
			timer.Stop()
			return
		case <-timer.C:
		}
		t.renew(context.Background(), true)
	}
}

// Lost closes the connections of the given sessions: newer sessions of their clients replaced them.
func (t *Tracker) Lost(sessionIDs ...string) {
	for _, id := range sessionIDs {
		t.mu.Lock()
		h := t.held[id]
		delete(t.held, id)
		t.mu.Unlock()
		if h == nil {
			continue
		}
		t.log.Infof("client %s connected to another node: closing the connection here", h.session.ClientID)
		if h.closeConn != nil {
			h.closeConn()
		}
	}
}

// Run writes the heartbeat and renews the sessions every interval until ctx is done. Call it once.
func (t *Tracker) Run(ctx context.Context) {
	defer close(t.stopped)
	t.Tick(ctx)
	tk := time.NewTicker(t.interval)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			t.Tick(ctx)
		}
	}
}

// Tick renews the sessions (recording those not recorded yet, unless a newer session of the client exists) and
// writes the heartbeat, each step with its own timeout.
func (t *Tracker) Tick(ctx context.Context) {
	t.renew(ctx, false)

	hctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	if err := t.store.Heartbeat(hctx, t.node); err != nil {
		t.log.Errorf("node heartbeat: %v", err)
	}
}

// renew renews the held sessions, or only those not recorded yet, all in one call.
func (t *Tracker) renew(ctx context.Context, unrecorded bool) {
	t.mu.Lock()
	held := make([]*heldConn, 0, len(t.held))
	for _, h := range t.held {
		if !unrecorded || !h.recorded {
			held = append(held, h)
		}
	}
	t.mu.Unlock()
	if len(held) == 0 {
		return
	}
	sessions := make([]Session, 0, len(held))
	for _, h := range held {
		sessions = append(sessions, h.session)
	}
	rctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	// a session not recorded at connect (the database was down) is recorded by renewing: it doesn't replace a newer
	// session of the client, which register would
	lost, err := t.store.Renew(rctx, t.node.NodeID, sessions, t.lease)
	if err != nil {
		t.log.Errorf("renew client sessions: %v", err)
		return
	}
	t.setRecorded(held...)
	t.Lost(lost...)
}
