package peer

import (
	"context"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// resumableSessions makes pr's device process open encrypted sessions the device reports as resumable (result).
func resumableSessions(pr *pair, result bool) *[]dispatch.SessionRequest {
	var mu sync.Mutex
	var seen []dispatch.SessionRequest
	pr.local.session = func(ctx context.Context, _ string, req dispatch.SessionRequest) (*dispatch.Session, error) {
		mu.Lock()
		seen = append(seen, req)
		mu.Unlock()
		a, b := net.Pipe()
		s := deviceStream{Conn: a, once: &sync.Once{}, closed: make(chan struct{})}
		context.AfterFunc(ctx, func() { s.Close() })
		go echo(deviceEnd{Conn: b, closed: s.closed})
		sess := &dispatch.Session{ReadWriteCloser: s, Encrypted: true, DeviceKey: "SHA256:dev", Resume: true}
		ch := make(chan bool, 1)
		go func() {
			time.Sleep(50 * time.Millisecond) // after the TLS handshake
			ch <- result
			close(ch)
		}()
		sess.SetResumeResult(ch)
		return sess, nil
	}
	return &seen
}

func resultOf(t *testing.T, s *dispatch.Session) bool {
	t.Helper()
	select {
	case r := <-s.ResumeResult():
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no result")
		return false
	}
}

// The device's result of a resumable session crosses nodes with a call of its own.
func TestPeerSessionResumeResult(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		resumableSessions(pr, true)
		req := sessionReq
		req.Resumable = true
		s, err := pr.dispatcher.OpenSession(ctxA(), "c1", req)
		require.NoError(t, err)
		defer s.Close()
		assert.True(t, s.Resume)
		assert.True(t, resultOf(t, s))
		assert.NoError(t, roundTrip(s, 100))

		resumableSessions(pr, false)
		s2, err := pr.dispatcher.OpenSession(ctxA(), "c1", req)
		require.NoError(t, err)
		defer s2.Close()
		assert.False(t, resultOf(t, s2), "the device didn't make it resumable")

		// a session that isn't resumable has no result to ask for
		serveSessions(pr, true, echo)
		plain, err := pr.dispatcher.OpenSession(ctxA(), "c1", sessionReq)
		require.NoError(t, err)
		defer plain.Close()
		assert.False(t, plain.Resume)
		assert.False(t, resultOf(t, plain))
	})
}

// Another tenant's or connection's result is never given: the answer is false.
func TestPeerResumeResultOtherTenant(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		resumableSessions(pr, true)
		s, err := pr.dispatcher.OpenSession(ctxA(), "c1", sessionReq)
		require.NoError(t, err)
		defer s.Close()
		loc := &Location{NodeID: "node-b", PeerAddress: pr.addr}
		other := tenant.WithID(context.Background(), "other")
		for _, req := range []resultRequest{
			{target: targetOf(other, "c1"), ConnectionID: sessionReq.ConnectionID},
			{target: targetOf(ctxA(), "c2"), ConnectionID: sessionReq.ConnectionID},
			{target: targetOf(ctxA(), "c1"), ConnectionID: "conn-other"},
		} {
			select {
			case r, ok := <-pr.dispatcher.client.resumeResult(context.Background(), loc, req):
				assert.False(t, r && ok, "%+v", req)
			case <-time.After(5 * time.Second):
				t.Fatal("no answer")
			}
		}
	})
}

// An attachment goes on its own path, and only there; a node before resuming answers ErrStreamUnsupported and opens
// nothing.
func TestPeerAttachment(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		seen := resumableSessions(pr, true)
		att := sessionReq
		att.ConnectionID = "conn-2"
		att.ResumeOf = "conn-1"
		s, err := pr.dispatcher.OpenSession(ctxA(), "c1", att)
		require.NoError(t, err)
		defer s.Close()
		assert.NoError(t, roundTrip(s, 1000))
		require.Len(t, *seen, 1)
		assert.Equal(t, "conn-1", (*seen)[0].ResumeOf)
		assert.True(t, resultOf(t, s))

		loc := &Location{NodeID: "node-b", PeerAddress: pr.addr}
		_, err = pr.dispatcher.client.openSession(ctxA(), loc, sessionRequest{target: targetOf(ctxA(), "c1"), Session: att})
		assert.Error(t, err, "an attachment is never read as a new connection")
		_, err = pr.dispatcher.client.openSessionAt(ctxA(), loc, pathResume, sessionRequest{target: targetOf(ctxA(), "c1"), Session: sessionReq})
		assert.Error(t, err, "the resume path opens attachments only")
		assert.Len(t, *seen, 1)

		pr.local.err = dispatch.ErrResumeUnknown
		_, err = pr.dispatcher.OpenSession(ctxA(), "c1", att)
		assert.ErrorIs(t, err, dispatch.ErrResumeUnknown)
		pr.local.err = nil

		old := http.NewServeMux()
		old.HandleFunc("POST "+pathStream, pr.srv.handleStream)
		old.HandleFunc("POST "+pathSession, pr.srv.handleSession)
		pr.reconfigure(t, func(h *http.Server) { h.Handler = pr.srv.authorized(old) })
		_, err = pr.dispatcher.OpenSession(ctxA(), "c1", att)
		assert.ErrorIs(t, err, dispatch.ErrStreamUnsupported)
		assert.Len(t, *seen, 1, "nothing was opened on the device")
	})
}

func TestPeerDropHeld(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		drops := []session.Drop{{ConnectionID: "conn-1", Code: "access_lost"}}
		require.NoError(t, pr.dispatcher.DropHeld(ctxA(), "c1", "jason", drops))
		require.NoError(t, pr.dispatcher.DropHeld(ctxA(), "c1", "", nil), "nothing to drop: no call")
		many := make([]session.Drop, session.MaxDrops+3)
		for i := range many {
			many[i] = session.Drop{ConnectionID: "c", Code: "access_lost"}
		}
		require.NoError(t, pr.dispatcher.DropHeld(ctxA(), "c1", "", many))
		pr.local.mu.Lock()
		got := append([]droppedHeld(nil), pr.local.drops...)
		pr.local.mu.Unlock()
		require.Len(t, got, 3)
		assert.Equal(t, droppedHeld{clientID: "c1", person: "jason", drops: drops}, got[0])
		assert.Len(t, got[1].drops, session.MaxDrops, "in parts the device takes")
		assert.Len(t, got[2].drops, 3)
		assert.Equal(t, "", got[1].person)

		// a node before resuming: ignored
		old := http.NewServeMux()
		old.HandleFunc("POST "+pathStream, pr.srv.handleStream)
		pr.reconfigure(t, func(h *http.Server) { h.Handler = pr.srv.authorized(old) })
		assert.NoError(t, pr.dispatcher.DropHeld(ctxA(), "c1", "jason", drops))
	})
}

// Only api processes drop, attach and ask for results.
func TestPeerResumeRoles(t *testing.T) {
	p := newPKI(t)
	pr := startPair(t, p.auth(t, "node-b", false, RoleDevice), p.auth(t, "node-c", false, RoleDevice))
	seen := resumableSessions(pr, true)
	require.NoError(t, pr.dispatcher.DropHeld(ctxA(), "c1", "jason", []session.Drop{{ConnectionID: "x", Code: "access_lost"}}))
	assert.Empty(t, pr.local.drops)
	att := sessionReq
	att.ResumeOf = "conn-0"
	_, err := pr.dispatcher.OpenSession(ctxA(), "c1", att)
	assert.ErrorContains(t, err, "403")
	assert.Empty(t, *seen)
}

type fakeHeldChecker struct {
	mu      sync.Mutex
	tenants []tenant.ID
	clients []string
	drops   []session.Drop
}

func (f *fakeHeldChecker) CheckHeld(ctx context.Context, clientID string, held []session.HeldStream) ([]session.Drop, error) {
	tid, _ := tenant.FromContext(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tenants = append(f.tenants, tid)
	f.clients = append(f.clients, clientID)
	return f.drops, nil
}

type quietLog struct{}

func (quietLog) Infof(string, ...any)  {}
func (quietLog) Debugf(string, ...any) {}

// A device process asks api processes about held streams through the offers they keep open.
func TestPeerHeldChecks(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		hub := NewHeldHub()
		_, err := hub.CheckHeld(ctxA(), "c1", nil)
		assert.ErrorIs(t, err, ErrNoHeldChecker, "no api process yet: the device keeps its streams")

		pr.srv.o.Held = hub
		pr.reconfigure(t, func(*http.Server) {})
		checker := &fakeHeldChecker{drops: []session.Drop{{ConnectionID: "conn-1", Code: "access_lost"}}}
		reg := staticRegistry{nodes: []Location{{NodeID: "node-b", PeerAddress: pr.addr}}}
		sub := NewHeldSubscriber(reg, pr.dispatcher.client, checker, "", quietLog{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go sub.Run(ctx)
		require.Eventually(t, func() bool {
			hub.mu.Lock()
			defer hub.mu.Unlock()
			return len(hub.subs) == 1
		}, 5*time.Second, 20*time.Millisecond)

		held := []session.HeldStream{{ConnectionID: "conn-1", Person: "jason", Target: "127.0.0.1:22"}}
		drops, err := hub.CheckHeld(ctxA(), "c1", held)
		require.NoError(t, err)
		assert.Equal(t, checker.drops, drops)
		checker.mu.Lock()
		assert.Equal(t, []tenant.ID{"acme"}, checker.tenants, "the device's tenant travels with the question")
		assert.Equal(t, []string{"c1"}, checker.clients)
		checker.mu.Unlock()

		// the api process going away ends its offer
		cancel()
		require.Eventually(t, func() bool {
			hub.mu.Lock()
			defer hub.mu.Unlock()
			return len(hub.subs) == 0
		}, 5*time.Second, 20*time.Millisecond)
	})
}

// A node without held checks is left alone.
func TestPeerHeldOldNode(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		sub := NewHeldSubscriber(staticRegistry{}, pr.dispatcher.client, &fakeHeldChecker{}, "", quietLog{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		assert.True(t, sub.serve(ctx, Location{NodeID: "node-b", PeerAddress: pr.addr}), "404: an old node")
	})
}
