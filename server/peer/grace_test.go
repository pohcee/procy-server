package peer

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/ws"
)

// graceNode is a node whose local dispatcher calls before (when set) ahead of each piece of work and counts the work
// that got past it.
type graceNode struct {
	*fakeLocal
	srv  *Server
	runs atomic.Int32

	mu        sync.Mutex
	before    func() error // an error is the answer
	connected func() error // what Connected answers
}

func (n *graceNode) work() error {
	n.mu.Lock()
	before := n.before
	n.mu.Unlock()
	if before != nil {
		if err := before(); err != nil {
			return err
		}
	}
	n.runs.Add(1)
	return nil
}

func (n *graceNode) Connected(context.Context, string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.connected == nil {
		return nil
	}
	return n.connected()
}

func (n *graceNode) RunJob(ctx context.Context, id string, job *models.Job) (*comm.RunCmdResponse, error) {
	if err := n.work(); err != nil {
		return nil, err
	}
	return n.fakeLocal.RunJob(ctx, id, job)
}

func (n *graceNode) StartTunnels(ctx context.Context, id string, remotes []*models.Remote) ([]*clienttunnel.Tunnel, error) {
	if err := n.work(); err != nil {
		return nil, err
	}
	return n.fakeLocal.StartTunnels(ctx, id, remotes)
}

func (n *graceNode) Upload(ctx context.Context, id string, file *models.UploadedFile) (*models.UploadResponse, error) {
	if err := n.work(); err != nil {
		return nil, err
	}
	return n.fakeLocal.Upload(ctx, id, file)
}

func (n *graceNode) IsTunnelAllowed(ctx context.Context, id, remote string) (bool, error) {
	if err := n.work(); err != nil {
		return false, err
	}
	return n.fakeLocal.IsTunnelAllowed(ctx, id, remote)
}

func (n *graceNode) CloseTunnel(context.Context, string, string, bool) error { return n.work() }

func startGraceNode(t *testing.T, auth *Auth) *graceNode {
	t.Helper()
	streams := ws.NewWebSocketCache()
	n := &graceNode{fakeLocal: &fakeLocal{streams: &streams}}
	srv, err := NewServer(ServerOptions{Auth: auth, Local: n, UIJobStreams: &streams, UploadDir: t.TempDir()})
	require.NoError(t, err)
	require.NoError(t, srv.Start("127.0.0.1:0"))
	t.Cleanup(func() { _ = srv.Close() })
	n.srv = srv
	return n
}

// registry is a Locator whose answer the test changes.
type registry struct {
	mu    sync.Mutex
	loc   *Location
	err   error
	looks int
	// onLook is called with the number of each look, before it is answered
	onLook func(n int)
}

func (r *registry) set(loc *Location, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loc, r.err = loc, err
}

func (r *registry) Locate(context.Context, string) (*Location, error) {
	r.mu.Lock()
	r.looks++
	n, f := r.looks, r.onLook
	r.mu.Unlock()
	if f != nil {
		f(n)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.loc, r.err
}

func (r *registry) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.looks
}

func at(n *graceNode, id string) *Location { return &Location{NodeID: id, PeerAddress: n.srv.Addr()} }

// graceDispatcher waits up to a second, looking every 20 ms, for clients that were just connected.
func graceDispatcher(reg *registry, auth *Auth, just bool) *Dispatcher {
	d := NewDispatcher(reg, NewClient(auth), "node-a", nil)
	d.grace = dispatch.Grace{For: time.Second, Every: 20 * time.Millisecond}
	d.Bind(Binding{JustConnected: func(context.Context, string) bool { return just }})
	return d
}

// graceWork is the work that must never be done twice.
func graceWork(t *testing.T) map[string]func(ctx context.Context, d *Dispatcher) error {
	src := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(src, []byte(strings.Repeat("file content", 10000)), 0o600))
	return map[string]func(ctx context.Context, d *Dispatcher) error{
		"job": func(ctx context.Context, d *Dispatcher) error {
			_, err := d.RunJob(ctx, "c1", &models.Job{JID: "j", ClientID: "c1", TimeoutSec: 5})
			return err
		},
		"tunnel": func(ctx context.Context, d *Dispatcher) error {
			_, err := d.StartTunnels(ctx, "c1", []*models.Remote{{RemoteHost: "127.0.0.1", RemotePort: "22"}})
			return err
		},
		"upload": func(ctx context.Context, d *Dispatcher) error {
			_, err := d.Upload(ctx, "c1", &models.UploadedFile{ID: "u", SourceFilePath: src, DestinationPath: "/tmp/x"})
			return err
		},
	}
}

// graceAuths are the two ways nodes talk: HTTP/2 over mutual TLS, and HTTP/1.1 with the development secret.
func graceAuths(t *testing.T) map[string]struct{ device, api *Auth } {
	p := newPKI(t)
	secret := NewInsecureSecretAuth("a-long-dev-secret-1")
	return map[string]struct{ device, api *Auth }{
		"tls":    {p.auth(t, "node-b", false, RoleDevice), p.auth(t, "node-a", false, RoleAPI)},
		"secret": {secret, secret},
	}
}

// closedAddr is an address nobody listens on.
func closedAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().String()
}

func TestWorkWaitsForAClientThatWasJustConnected(t *testing.T) {
	for mode, auth := range graceAuths(t) {
		for work, do := range graceWork(t) {
			// what the dispatcher meets until the client is connected again
			for name, setup := range map[string]func(t *testing.T, n *graceNode, reg *registry) (back func()){
				"no node has it": func(_ *testing.T, n *graceNode, reg *registry) func() {
					return func() { reg.set(at(n, "node-b"), nil) }
				},
				"its node is down": func(t *testing.T, n *graceNode, reg *registry) func() {
					reg.set(&Location{NodeID: "node-b", PeerAddress: closedAddr(t)}, nil)
					return func() { reg.set(at(n, "node-b"), nil) }
				},
				"its node doesn't have it": func(_ *testing.T, n *graceNode, reg *registry) func() {
					reg.set(at(n, "node-b"), nil)
					n.before = func() error { return dispatch.ErrClientNotConnected }
					return func() {
						n.mu.Lock()
						n.before = nil
						n.mu.Unlock()
					}
				},
				"the registry fails": func(_ *testing.T, n *graceNode, reg *registry) func() {
					reg.set(nil, errors.New("database restarting"))
					return func() { reg.set(at(n, "node-b"), nil) }
				},
			} {
				t.Run(mode+"/"+work+"/"+name, func(t *testing.T) {
					n := startGraceNode(t, auth.device)
					reg := &registry{}
					back := setup(t, n, reg)
					reg.onLook = func(look int) {
						if look == 4 {
							back()
						}
					}
					require.NoError(t, do(ctxA(), graceDispatcher(reg, auth.api, true)))
					assert.EqualValues(t, 1, n.runs.Load())
					assert.Equal(t, 4, reg.count())
					if work == "upload" {
						assert.Len(t, n.upload, 120000, "the whole file")
					}
				})
			}
		}
	}
}

// The connection kept from an earlier call is dead when its node was stopped: nothing is sent on it, and the work goes
// to the node the client is on now.
func TestWorkFollowsTheClientFromAStoppedNode(t *testing.T) {
	p := newPKI(t)
	api := p.auth(t, "node-a", false, RoleAPI)
	for work, do := range graceWork(t) {
		t.Run(work, func(t *testing.T) {
			b, c := startGraceNode(t, p.auth(t, "node-b", false, RoleDevice)), startGraceNode(t, p.auth(t, "node-c", false, RoleDevice))
			reg := &registry{loc: at(b, "node-b")}
			d := graceDispatcher(reg, api, true)
			require.NoError(t, do(ctxA(), d))
			require.NoError(t, b.srv.Close())
			time.Sleep(50 * time.Millisecond) // the kept connection's end arrives
			reg.onLook = func(look int) {
				if look == 4 {
					reg.set(at(c, "node-c"), nil)
				}
			}
			require.NoError(t, do(ctxA(), d))
			assert.EqualValues(t, 1, b.runs.Load())
			assert.EqualValues(t, 1, c.runs.Load())
		})
	}
}

// The request reached the node, which did the work, and then the connection broke: the work is done exactly once, and
// the error says that the outcome is unknown.
func TestWorkIsNotRepeatedWhenItMayHaveBeenDone(t *testing.T) {
	breaks := map[string]func(n *graceNode){
		"the call is cut":  func(*graceNode) { panic(http.ErrAbortHandler) },
		"the node stopped": func(n *graceNode) { _ = n.srv.Close() },
	}
	for mode, auth := range graceAuths(t) {
		for work, do := range graceWork(t) {
			for name, cut := range breaks {
				for _, kept := range []bool{false, true} {
					t.Run(mode+"/"+work+"/"+name+map[bool]string{true: "/on a kept connection"}[kept], func(t *testing.T) {
						n := startGraceNode(t, auth.device)
						reg := &registry{loc: at(n, "node-b")}
						d := graceDispatcher(reg, auth.api, true)
						var want int32 = 1
						if kept {
							require.NoError(t, do(ctxA(), d))
							want++
						}
						looks := reg.count()
						n.mu.Lock()
						n.before = func() error {
							n.runs.Add(1)
							cut(n)
							return errors.New("the node is gone")
						}
						n.mu.Unlock()

						err := do(ctxA(), d)
						require.ErrorIs(t, err, dispatch.ErrOutcomeUnknown)
						assert.ErrorIs(t, err, dispatch.ErrClientNotConnected, "callers treat it as an offline client")
						assert.Contains(t, err.Error(), "unknown whether this was carried out")
						assert.Equal(t, looks+1, reg.count(), "not looked up again")
						time.Sleep(100 * time.Millisecond)
						assert.Equal(t, want, n.runs.Load())
					})
				}
			}
		}
	}
}

// A node that took the job and was gone before it said that the job started.
func TestJobIsNotRepeatedWithoutTheFirstFrame(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
	}))
	defer srv.Close()
	reg := &registry{loc: &Location{NodeID: "node-b", PeerAddress: strings.TrimPrefix(srv.URL, "http://")}}
	for work, do := range graceWork(t) {
		calls.Store(0)
		err := do(ctxA(), graceDispatcher(reg, NewInsecureSecretAuth("a-long-dev-secret-1"), true))
		assert.ErrorIs(t, err, dispatch.ErrOutcomeUnknown, work)
		assert.EqualValues(t, 1, calls.Load(), work)
	}
}

func TestQuestionsAreRepeatedWhenTheConnectionBreaks(t *testing.T) {
	for mode, auth := range graceAuths(t) {
		t.Run(mode, func(t *testing.T) {
			n := startGraceNode(t, auth.device)
			var asked atomic.Int32
			n.before = func() error {
				if asked.Add(1) < 3 {
					panic(http.ErrAbortHandler)
				}
				return nil
			}
			ok, err := graceDispatcher(&registry{loc: at(n, "node-b")}, auth.api, true).IsTunnelAllowed(ctxA(), "c1", "127.0.0.1:22")
			require.NoError(t, err)
			assert.True(t, ok)
			assert.EqualValues(t, 3, asked.Load())
		})
	}
}

// Many devices that are long offline don't slow a run down.
func TestWorkDoesNotWaitForAClientThatIsLongOffline(t *testing.T) {
	_, api := func() (*Auth, *Auth) { a := graceAuths(t)["tls"]; return a.device, a.api }()
	for name, loc := range map[string]*Location{"no node has it": nil, "its node is down": {NodeID: "node-b", PeerAddress: closedAddr(t)}} {
		for work, do := range graceWork(t) {
			reg := &registry{loc: loc}
			start := time.Now()
			assert.ErrorIs(t, do(ctxA(), graceDispatcher(reg, api, false)), dispatch.ErrClientNotConnected, name+"/"+work)
			assert.Equal(t, 1, reg.count(), name+"/"+work)
			assert.Less(t, time.Since(start), 500*time.Millisecond, name+"/"+work)
		}
	}
}

func TestWaitingEnds(t *testing.T) {
	auth := NewInsecureSecretAuth("a-long-dev-secret-1")
	for work, do := range graceWork(t) {
		d := graceDispatcher(&registry{}, auth, true)
		d.grace.For = 200 * time.Millisecond
		start := time.Now()
		assert.ErrorIs(t, do(ctxA(), d), dispatch.ErrClientNotConnected, work)
		assert.InDelta(t, 200, time.Since(start).Milliseconds(), 150, work)

		// the caller gives up
		d.grace.For = time.Minute
		ctx, cancel := context.WithTimeout(ctxA(), 100*time.Millisecond)
		start = time.Now()
		assert.ErrorIs(t, do(ctx, d), dispatch.ErrClientNotConnected, work)
		assert.Less(t, time.Since(start), 2*time.Second, work)
		cancel()
	}
	// the last real error
	d := graceDispatcher(&registry{err: errors.New("no route to the database")}, auth, true)
	d.grace.For = 50 * time.Millisecond
	_, err := d.RunJob(ctxA(), "c1", &models.Job{JID: "j"})
	require.ErrorIs(t, err, dispatch.ErrLookupFailed)
	assert.NotErrorIs(t, err, dispatch.ErrClientNotConnected)
	assert.ErrorContains(t, err, "no route to the database")
}

// The ids of tunnels may start over on the client's next connection.
func TestWorkOnATunnelIsNotRepeated(t *testing.T) {
	reg := &registry{}
	d := graceDispatcher(reg, NewInsecureSecretAuth("a-long-dev-secret-1"), true)
	assert.ErrorIs(t, d.CloseTunnel(ctxA(), "c1", "1", true), dispatch.ErrClientNotConnected)
	assert.ErrorIs(t, d.SetTunnelACL(ctxA(), "c1", "1", nil), dispatch.ErrClientNotConnected)
	assert.Equal(t, 2, reg.count())
}

func TestWrongCertificateIsNotTriedAgain(t *testing.T) {
	p := newPKI(t)
	n := startGraceNode(t, p.auth(t, "node-x", false, RoleDevice))
	reg := &registry{loc: at(n, "node-b")}
	_, err := graceDispatcher(reg, p.auth(t, "node-a", false, RoleAPI), true).RunJob(ctxA(), "c1", &models.Job{JID: "j"})
	require.ErrorContains(t, err, `expected "node-b"`)
	assert.Equal(t, 1, reg.count())
	assert.Zero(t, n.runs.Load())
}

// A node without the client says so before it takes the file.
func TestUploadIsRefusedBeforeTheFileIsTaken(t *testing.T) {
	auth := graceAuths(t)["tls"]
	n := startGraceNode(t, auth.device)
	var asked atomic.Int32
	n.connected = func() error {
		if asked.Add(1) < 3 {
			return dispatch.ErrClientNotConnected
		}
		return nil
	}
	n.before = func() error {
		assert.EqualValues(t, 3, asked.Load())
		return nil
	}
	require.NoError(t, graceWork(t)["upload"](ctxA(), graceDispatcher(&registry{loc: at(n, "node-b")}, auth.api, true)))
	assert.EqualValues(t, 1, n.runs.Load())
	assert.Len(t, n.upload, 120000)
}

// A client that this process took as its own, whose connection just ended.
func TestWorkHereWaitsToo(t *testing.T) {
	streams := ws.NewWebSocketCache()
	n := &graceNode{fakeLocal: &fakeLocal{streams: &streams}}
	tries := 0
	n.before = func() error {
		if tries++; tries < 3 {
			return dispatch.ErrClientNotConnected
		}
		return nil
	}
	d := graceDispatcher(&registry{loc: &Location{NodeID: "node-a"}}, nil, true)
	d.Bind(Binding{Local: n, HasClientListener: true, JustConnected: func(context.Context, string) bool { return true }})
	_, err := d.RunJob(ctxA(), "c1", &models.Job{JID: "j"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, n.runs.Load())
}

// graceStore is a fakeStore whose Renew fails, too, a number of times.
type graceStore struct {
	fakeStore
	renewals, renewFails int
	asked                []int // sessions of each renewal
}

func (s *graceStore) Renew(ctx context.Context, node string, held []Session, lease time.Duration) ([]string, error) {
	s.mu.Lock()
	s.renewals++
	s.asked = append(s.asked, len(held))
	fail := s.renewals <= s.renewFails
	s.mu.Unlock()
	if fail {
		return nil, errors.New("database down")
	}
	return s.fakeStore.Renew(ctx, node, held, lease)
}

func (s *graceStore) state() (renewals int, sessions map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sessions = map[string]string{}
	for k, v := range s.sessions {
		sessions[k] = v
	}
	return s.renewals, sessions
}

func (s *graceStore) setFail(v bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = v
}

func graceTracker(s *graceStore) *Tracker {
	s.sessions = map[string]string{}
	tr := NewTracker(s, NodeInfo{NodeID: "n1"}, time.Minute, time.Hour, nil)
	tr.recordPauses = []time.Duration{20 * time.Millisecond, 40 * time.Millisecond, 80 * time.Millisecond}
	return tr
}

func TestTrackerRecordsSoonAfterAFailure(t *testing.T) {
	assert.Equal(t, []time.Duration{time.Second, 2 * time.Second, 4 * time.Second},
		NewTracker(&fakeStore{}, NodeInfo{}, 0, 0, nil).recordPauses)

	s := &graceStore{renewFails: 1}
	tr := graceTracker(s)
	_, err := tr.Connected(ctxA(), "good", nil)
	require.NoError(t, err)
	s.setFail(true)
	for _, c := range []string{"c1", "c2"} {
		_, err := tr.Connected(ctxA(), c, nil)
		require.NoError(t, err)
	}
	require.Eventually(t, func() bool { _, m := s.state(); return len(m) == 3 }, 2*time.Second, 5*time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	n, _ := s.state()
	assert.Equal(t, 2, n, "one call for all of them, and none after it worked")
	assert.Equal(t, []int{2, 2}, s.asked, "only the sessions not recorded")

	// and once more for a later failure
	_, err = tr.Connected(ctxA(), "c3", nil)
	require.NoError(t, err)
	require.Eventually(t, func() bool { _, m := s.state(); return len(m) == 4 }, 2*time.Second, 5*time.Millisecond)
}

func TestTrackerStopsRecordingAgain(t *testing.T) {
	s := &graceStore{renewFails: 100}
	tr := graceTracker(s)
	s.setFail(true)
	end, err := tr.Connected(ctxA(), "c1", nil)
	require.NoError(t, err)
	require.Eventually(t, func() bool { n, _ := s.state(); return n == 3 }, 2*time.Second, 5*time.Millisecond)
	time.Sleep(150 * time.Millisecond)
	n, _ := s.state()
	assert.Equal(t, 3, n, "the rest is left to the renewals")
	end()

	// a connection that ended isn't recorded any more
	end, err = tr.Connected(ctxA(), "c2", nil)
	require.NoError(t, err)
	end()
	time.Sleep(150 * time.Millisecond)
	_, m := s.state()
	assert.Empty(t, m)
	assert.LessOrEqual(t, len(s.asked), 3)

	// nor after the process stopped
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tr.Run(ctx)
	before, _ := s.state()
	_, err = tr.Connected(ctxA(), "c3", nil)
	require.NoError(t, err)
	time.Sleep(150 * time.Millisecond)
	after, _ := s.state()
	assert.Equal(t, before, after)
}

// A client that went on to another node while its session here couldn't be recorded is closed here soon.
func TestTrackerRecordingAgainKeepsANewerSession(t *testing.T) {
	s := &graceStore{}
	tr := graceTracker(s)
	s.sessions["c1"] = "session-on-n2"
	s.setFail(true)
	closed := make(chan struct{})
	_, err := tr.Connected(ctxA(), "c1", func() { close(closed) })
	require.NoError(t, err)
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("the replaced connection stays open")
	}
	_, m := s.state()
	assert.Equal(t, "session-on-n2", m["c1"])
}
