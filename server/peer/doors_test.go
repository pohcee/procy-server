package peer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/doors"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
	"github.com/pohcee/procy-server/share/ws"
)

// fakeNode is a doors.Node that records what it is asked.
type fakeNode struct {
	mu      sync.Mutex
	opens   []doors.PeerOpen
	changed []string
	asked   [][]string
	open    func(ctx context.Context) (io.ReadWriteCloser, error)
	states  func(ctx context.Context, ids []string) map[string]doors.EntryState
}

func (f *fakeNode) OpenForPeer(ctx context.Context, o doors.PeerOpen) (io.ReadWriteCloser, error) {
	f.mu.Lock()
	f.opens = append(f.opens, o)
	f.mu.Unlock()
	return f.open(ctx)
}

func (f *fakeNode) PeerChanged(ctx context.Context, id string) {
	tid, _ := tenant.FromContext(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changed = append(f.changed, string(tid)+"/"+id)
}

func (f *fakeNode) StatesHere(ctx context.Context, ids []string) map[string]doors.EntryState {
	f.mu.Lock()
	f.asked = append(f.asked, ids)
	f.mu.Unlock()
	if f.states != nil {
		return f.states(ctx, ids)
	}
	out := map[string]doors.EntryState{}
	for _, id := range ids {
		out[id] = doors.EntryState{Reply: &sharedoors.Status{ID: id, State: sharedoors.StateListening}, Open: 3}
	}
	return out
}

func (f *fakeNode) calls() (opens, changed, asked int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.opens), len(f.changed), len(f.asked)
}

// startDoorNode starts the peer listener of a node with doors (nil: [doors] off); change, when set, changes its server.
func startDoorNode(t *testing.T, auth *Auth, node doors.Node, log *logger.Logger, change func(*Server)) *Server {
	t.Helper()
	streams := ws.NewWebSocketCache()
	srv, err := NewServer(ServerOptions{Auth: auth, Local: &fakeLocal{streams: &streams}, UIJobStreams: &streams,
		UploadDir: t.TempDir(), Doors: node, Log: log})
	require.NoError(t, err)
	if change != nil {
		change(srv)
	}
	require.NoError(t, srv.Start("127.0.0.1:0"))
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

// previousRelease makes s answer as a node of the release before doors: only api processes may call at all, and the
// paths of doors don't exist.
func previousRelease(s *Server) {
	old := http.NewServeMux()
	old.HandleFunc("POST "+pathCall, s.handleCall)
	old.HandleFunc("POST "+pathStream, s.handleStream)
	old.HandleFunc("POST "+pathSession, s.handleSession)
	s.paths = map[string][]Role{}
	s.http.Handler = s.authorized(old)
}

func opener(srv *Server, auth *Auth) *DoorOpener {
	return NewDoorOpener(staticLocator{&Location{NodeID: "node-b", PeerAddress: srv.Addr()}}, NewClient(auth), "node-a")
}

var (
	testDoor = doors.Door{TenantID: "acme", ID: "d1", EntryClientID: "entry", ExitClientID: "exit", Enabled: true}
	lanIP    = netip.MustParseAddr("192.0.2.31")
	exitOpen = sharedoors.ExitOpen{V: 1, DoorID: "d1", EntryName: "warehouse", ConnectionID: "door-1"}
)

// forDoorCallers runs fn with a node over mutual TLS, called by a device process, and one with the development secret.
func forDoorCallers(t *testing.T, fn func(t *testing.T, deviceAuth, callerAuth *Auth)) {
	t.Run("mTLS", func(t *testing.T) {
		p := newPKI(t)
		fn(t, p.auth(t, "node-b", false, RoleDevice), p.auth(t, "node-a", false, RoleDevice))
	})
	t.Run("secret", func(t *testing.T) {
		fn(t, NewInsecureSecretAuth("a-long-dev-secret-1"), NewInsecureSecretAuth("a-long-dev-secret-1"))
	})
}

// Every path the server has, and every one it doesn't, refuses a device certificate, except /peer/v1/door. The paths
// come from the server itself and from the package's source, so one that is added later is covered.
func TestOnlyDoorTakesDeviceProcesses(t *testing.T) {
	p := newPKI(t)
	node := &fakeNode{open: func(context.Context) (io.ReadWriteCloser, error) { return nil, doors.ErrRefused }}
	srv := startDoorNode(t, p.auth(t, "node-b", false, RoleDevice), node, nil, nil)
	device, api := p.auth(t, "node-c", false, RoleDevice), p.auth(t, "node-a", false, RoleAPI)

	paths := map[string]bool{}
	for path := range srv.paths {
		paths[path] = true
	}
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	inSource := regexp.MustCompile(`"(/peer/[^"]*)"`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		for _, m := range inSource.FindAllStringSubmatch(string(b), -1) {
			assert.Contains(t, srv.paths, m[1], "a path that isn't registered with its roles")
			paths[m[1]] = true
		}
	}
	require.Len(t, paths, 12, "%v", paths)
	for _, other := range []string{"/peer/v1/later", "/", "/peer/v1/door/", "/peer/v1//door", "/peer/v1/x/../door", "/peer/v1/doors"} {
		paths[other] = true
	}

	status := func(auth *Auth, path string) int {
		client := NewClient(auth).httpClient(&Location{NodeID: "node-b", PeerAddress: srv.Addr()})
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		resp, err := client.Post("https://"+srv.Addr()+path, "application/json", strings.NewReader("{}"))
		require.NoError(t, err)
		resp.Body.Close()
		return resp.StatusCode
	}
	for path := range paths {
		if path == pathDoor {
			assert.Equal(t, http.StatusBadRequest, status(device, path), "taken, and refused for its missing request")
			continue
		}
		assert.Equal(t, http.StatusForbidden, status(device, path), path)
		assert.NotEqual(t, http.StatusForbidden, status(api, path), path)
	}
	opens, changed, asked := node.calls()
	assert.Equal(t, []int{0, 0}, []int{opens, changed})
	assert.Equal(t, 0, asked, "the api process's calls named no tenant")
}

func TestDoorStream(t *testing.T) {
	const marker = "INVOICE-MARKER"
	forDoorCallers(t, func(t *testing.T, deviceAuth, callerAuth *Auth) {
		logFile := filepath.Join(t.TempDir(), "peer.log")
		f, err := os.Create(logFile)
		require.NoError(t, err)
		defer f.Close()
		ends := make(chan *net.TCPConn, 1)
		node := &fakeNode{open: func(context.Context) (io.ReadWriteCloser, error) {
			a, b := tcpPair(t)
			ends <- b
			return a, nil
		}}
		srv := startDoorNode(t, deviceAuth, node, logger.NewLogger("peer", logger.LogOutput{File: f}, logger.LogLevelDebug), nil)

		setup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		s, err := opener(srv, callerAuth).OpenExit(setup, testDoor, lanIP, exitOpen)
		require.NoError(t, err)
		cancel() // the end of the setup isn't the stream's
		defer s.Close()
		assert.Equal(t, []doors.PeerOpen{{Tenant: "acme", DoorID: "d1", EntryClientID: "entry", ExitClientID: "exit", ConnectionID: "door-1", SourceIP: "192.0.2.31"}}, node.opens)
		exit := <-ends

		big := bytes.Repeat([]byte(marker+" "), 70_000) // 1 MiB each way at once
		got := make(chan []byte, 1)
		go func() {
			b := make([]byte, len(big))
			_, _ = io.ReadFull(exit, b)
			got <- b
		}()
		go func() { _, _ = exit.Write(big) }()
		go func() { _, _ = s.Write(big) }()
		back := make([]byte, len(big))
		_, err = io.ReadFull(s, back)
		require.NoError(t, err)
		assert.True(t, bytes.Equal(big, back))
		assert.True(t, bytes.Equal(big, <-got))

		// the end of the entry's direction reaches the exit, which still answers
		require.NoError(t, s.(interface{ CloseWrite() error }).CloseWrite())
		_ = exit.SetReadDeadline(time.Now().Add(5 * time.Second))
		rest, err := io.ReadAll(exit)
		require.NoError(t, err)
		assert.Empty(t, rest)
		_, err = exit.Write([]byte("last answer"))
		require.NoError(t, err)
		_ = exit.Close()
		rest, err = io.ReadAll(s)
		require.NoError(t, err)
		assert.Equal(t, "last answer", string(rest))

		log, err := os.ReadFile(logFile)
		require.NoError(t, err)
		assert.NotEmpty(t, log, "the log is written")
		assert.NotContains(t, string(log), marker)
	})
}

// A stream whose one side closes ends on the other within a second, also when an exit client ignores it.
func TestDoorStreamEnds(t *testing.T) {
	forDoorCallers(t, func(t *testing.T, deviceAuth, callerAuth *Auth) {
		ends := make(chan *net.TCPConn, 1)
		node := &fakeNode{open: func(context.Context) (io.ReadWriteCloser, error) {
			a, b := tcpPair(t)
			ends <- b
			return a, nil
		}}
		srv := startDoorNode(t, deviceAuth, node, nil, nil)
		open := func() (io.ReadWriteCloser, *net.TCPConn) {
			s, err := opener(srv, callerAuth).OpenExit(context.Background(), testDoor, lanIP, exitOpen)
			require.NoError(t, err)
			return s, <-ends
		}
		// the exit closes
		s, exit := open()
		_ = exit.Close()
		start := time.Now()
		_, err := s.Read(make([]byte, 1))
		require.ErrorIs(t, err, io.EOF, "an end without a byte is an end")
		assert.Less(t, time.Since(start), time.Second)
		_ = s.Close()

		// the entry closes; this exit doesn't react to the end of its input
		s, exit = open()
		start = time.Now()
		_ = s.Close()
		_ = exit.SetDeadline(time.Now().Add(5 * time.Second))
		for err = nil; err == nil; time.Sleep(5 * time.Millisecond) {
			_, err = exit.Write([]byte("x"))
		}
		assert.Less(t, time.Since(start), time.Second)

		// and neither does this one, which sends nothing either
		silent := &silentExit{closed: make(chan struct{})}
		node.open = func(context.Context) (io.ReadWriteCloser, error) { return silent, nil }
		s, err = opener(srv, callerAuth).OpenExit(context.Background(), testDoor, lanIP, exitOpen)
		require.NoError(t, err)
		start = time.Now()
		_ = s.Close()
		waitClosed(t, "the exit's channel", silent.closed)
		assert.Less(t, time.Since(start), time.Second)
	})
}

// silentExit is an exit's channel that ignores the end of its input and sends nothing.
type silentExit struct {
	once   sync.Once
	closed chan struct{}
}

func (s *silentExit) Read([]byte) (int, error)    { <-s.closed; return 0, io.EOF }
func (s *silentExit) Write(p []byte) (int, error) { return len(p), nil }
func (s *silentExit) CloseWrite() error           { return nil }
func (s *silentExit) Close() error                { s.once.Do(func() { close(s.closed) }); return nil }

// A probe that leaves while the exit client hasn't answered yet ends the opening on the exit's node.
func TestDoorOpeningAbandoned(t *testing.T) {
	forDoorCallers(t, func(t *testing.T, deviceAuth, callerAuth *Auth) {
		waiting, ended := make(chan struct{}), make(chan struct{})
		node := &fakeNode{open: func(ctx context.Context) (io.ReadWriteCloser, error) {
			close(waiting)
			<-ctx.Done()
			close(ended)
			return nil, ctx.Err()
		}}
		srv := startDoorNode(t, deviceAuth, node, nil, nil)
		ctx, cancel := context.WithCancel(context.Background())
		go func() { <-waiting; cancel() }()
		_, err := opener(srv, callerAuth).OpenExit(ctx, testDoor, lanIP, exitOpen)
		require.ErrorIs(t, err, doors.ErrExitOffline)
		waitClosed(t, "the opening", ended)
	})
}

func TestDoorErrors(t *testing.T) {
	forDoorCallers(t, func(t *testing.T, deviceAuth, callerAuth *Auth) {
		var answer error
		node := &fakeNode{open: func(context.Context) (io.ReadWriteCloser, error) { return nil, answer }}
		srv := startDoorNode(t, deviceAuth, node, nil, nil)
		o := opener(srv, callerAuth)
		for _, tc := range []struct{ answer, want error }{
			{doors.ErrExitOffline, doors.ErrExitOffline},
			{fmt.Errorf("%w: gone", doors.ErrExitOffline), doors.ErrExitOffline},
			{doors.ErrExitOld, doors.ErrExitOld},
			{doors.ErrExitNotReady, doors.ErrExitNotReady},
			{fmt.Errorf("%w: no", doors.ErrRefused), doors.ErrRefused},
			{errors.New("anything else"), doors.ErrExitOffline},
		} {
			answer = tc.answer
			_, err := o.OpenExit(context.Background(), testDoor, lanIP, exitOpen)
			assert.ErrorIs(t, err, tc.want, "%v", tc.answer)
		}
		// a node that can't be reached, isn't known, or is this one: no call, no other way
		before, _, _ := node.calls()
		gone := freeAddr(t)
		for name, loc := range map[string]*Location{"gone": {NodeID: "node-b", PeerAddress: gone}, "unknown": nil,
			"this node": {NodeID: "node-a", PeerAddress: srv.Addr()}, "no peer address": {NodeID: "node-b"}} {
			_, err := NewDoorOpener(staticLocator{loc}, o.client, "node-a").OpenExit(context.Background(), testDoor, lanIP, exitOpen)
			assert.ErrorIs(t, err, doors.ErrExitOffline, name)
		}
		after, _, _ := node.calls()
		assert.Equal(t, before, after)
	})
}

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().String()
}

// A node of the previous release, or with [doors] off: exit_needs_update, and nothing reaches its clients. It answers an
// api process 404, and a device process 403, since it refuses those on every path.
func TestDoorOldNode(t *testing.T) {
	p := newPKI(t)
	deviceAuth := p.auth(t, "node-b", false, RoleDevice)
	for name, srv := range map[string]*Server{
		"previous release": startDoorNode(t, deviceAuth, nil, nil, previousRelease),
		"doors off":        startDoorNode(t, deviceAuth, nil, nil, nil),
	} {
		for caller, auth := range map[string]*Auth{
			"device": p.auth(t, "node-a", false, RoleDevice), "all": p.auth(t, "node-a", false, RoleAPI, RoleDevice)} {
			_, err := opener(srv, auth).OpenExit(context.Background(), testDoor, lanIP, exitOpen)
			assert.ErrorIs(t, err, doors.ErrExitOld, "%s, called by %s", name, caller)
			assert.ErrorContains(t, err, "node updating")
		}
		c := cluster(p.auth(t, "node-a", false, RoleAPI), map[string]*Server{"node-b": srv}, nil)
		c.Changed(ctxA(), "d1")
		assert.Empty(t, c.EntryStates(ctxA(), []doors.Door{testDoor}), name)
	}
	secret := NewInsecureSecretAuth("a-long-dev-secret-1")
	_, err := opener(startDoorNode(t, secret, nil, nil, previousRelease), secret).OpenExit(context.Background(), testDoor, lanIP, exitOpen)
	assert.ErrorIs(t, err, doors.ErrExitOld)
}

// staticRegistry has nodes, and every client of where on its node.
type staticRegistry struct {
	nodes []Location
	where map[string]Location
}

func (r staticRegistry) DeviceNodes(context.Context) ([]Location, error) { return r.nodes, nil }
func (r staticRegistry) LocateAll(_ context.Context, ids []string) (map[string]Location, error) {
	out := map[string]Location{}
	for _, id := range ids {
		if l, ok := r.where[id]; ok {
			out[id] = l
		}
	}
	return out, nil
}

// cluster is the DoorsCluster of node-a with the nodes of servers; where names the node of each client (nil: "entry" is
// on node-b).
func cluster(auth *Auth, servers map[string]*Server, where map[string]string) *DoorsCluster {
	if where == nil {
		where = map[string]string{"entry": "node-b"}
	}
	r := staticRegistry{where: map[string]Location{}}
	at := map[string]Location{"node-a": {NodeID: "node-a", PeerAddress: "192.0.2.1:1"}}
	for id, s := range servers {
		at[id] = Location{NodeID: id, PeerAddress: s.Addr()}
	}
	for _, l := range at {
		r.nodes = append(r.nodes, l)
	}
	for client, node := range where {
		r.where[client] = at[node]
	}
	return NewDoorsCluster(r, NewClient(auth), "node-a", testLog)
}

// stuck is a peer address that takes connections and never answers.
func stuck(t *testing.T) Location {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	return Location{NodeID: "node-stuck", PeerAddress: l.Addr().String()}
}

// A change goes to every live node except this one, at the same time: a node that doesn't answer holds up no other, and
// the call only for its bound.
func TestDoorsChangedTellsEveryNode(t *testing.T) {
	p := newPKI(t)
	b, c := &fakeNode{}, &fakeNode{}
	cl := cluster(p.auth(t, "node-a", false, RoleAPI), map[string]*Server{
		"node-b": startDoorNode(t, p.auth(t, "node-b", false, RoleDevice), b, nil, nil),
		"node-c": startDoorNode(t, p.auth(t, "node-c", false, RoleDevice), c, nil, nil),
	}, nil)
	r := cl.registry.(staticRegistry)
	r.nodes = append([]Location{stuck(t)}, r.nodes...)
	cl.registry = r

	start := time.Now()
	done := make(chan struct{})
	go func() { cl.Changed(ctxA(), "d1"); close(done) }()
	require.Eventually(t, func() bool {
		_, nb, _ := b.calls()
		_, nc, _ := c.calls()
		return nb == 1 && nc == 1
	}, 2*time.Second, 5*time.Millisecond)
	waitClosed(t, "the bounded wait", done)
	assert.Less(t, time.Since(start), doorsChangedWait+time.Second)
	assert.Equal(t, []string{"acme/d1"}, b.changed)
}

// Fifty doors on two nodes are one question to each; a node that doesn't answer costs StateWait and only its own doors,
// and a node can't answer for doors it wasn't asked about.
func TestEntryStates(t *testing.T) {
	p := newPKI(t)
	b, c := &fakeNode{}, &fakeNode{}
	b.states = func(_ context.Context, ids []string) map[string]doors.EntryState {
		out := map[string]doors.EntryState{"of-c-01": {Open: 99}}
		for _, id := range ids {
			out[id] = doors.EntryState{Open: 1}
		}
		return out
	}
	servers := map[string]*Server{
		"node-b": startDoorNode(t, p.auth(t, "node-b", false, RoleDevice), b, nil, nil),
		"node-c": startDoorNode(t, p.auth(t, "node-c", false, RoleDevice), c, nil, nil),
	}
	cl := cluster(p.auth(t, "node-a", false, RoleAPI), servers,
		map[string]string{"b1": "node-b", "b2": "node-b", "c1": "node-c", "here": "node-a"})
	var list []doors.Door
	for i := range 25 {
		list = append(list, doors.Door{ID: fmt.Sprintf("of-b-%02d", i), EntryClientID: fmt.Sprintf("b%d", 1+i%2)},
			doors.Door{ID: fmt.Sprintf("of-c-%02d", i), EntryClientID: "c1"})
	}
	list = append(list, doors.Door{ID: "offline", EntryClientID: "nowhere"}, doors.Door{ID: "here", EntryClientID: "here"})
	got := cl.EntryStates(ctxA(), list)
	assert.Len(t, got, 50)
	assert.Equal(t, 1, got["of-b-03"].Open)
	assert.Equal(t, 3, got["of-c-01"].Open, "node-c's answer, not node-b's")
	assert.Equal(t, sharedoors.StateListening, got["of-c-01"].Reply.State)
	for _, n := range []*fakeNode{b, c} {
		_, _, asked := n.calls()
		assert.Equal(t, 1, asked)
	}

	cl.registry.(staticRegistry).where["b1"] = stuck(t)
	cl.registry.(staticRegistry).where["b2"] = stuck(t)
	start := time.Now()
	got = cl.EntryStates(ctxA(), list)
	assert.Less(t, time.Since(start), doors.StateWait+time.Second)
	assert.Len(t, got, 25, "the doors of the node that answered")

	// more doors on one node than a question may name
	var many []doors.Door
	for i := range doors.MaxStateDoors + 1 {
		many = append(many, doors.Door{ID: fmt.Sprint(i), EntryClientID: "c1"})
	}
	assert.Len(t, cl.EntryStates(ctxA(), many), len(many))
	for _, ids := range c.asked {
		assert.LessOrEqual(t, len(ids), doors.MaxStateDoors)
	}
}

func TestDoorsCallsCheckTheirInput(t *testing.T) {
	node := &fakeNode{open: func(context.Context) (io.ReadWriteCloser, error) { return nil, doors.ErrRefused }}
	secret := NewInsecureSecretAuth("a-long-dev-secret-1")
	srv := startDoorNode(t, secret, node, nil, nil)
	post := func(path, body, door string) int {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.ProtoMajor, req.ProtoMinor = 2, 0
		req.Header.Set(headerDoor, door)
		secret.addSecret(req)
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		return w.Code
	}
	ids := strings.Repeat(`"x",`, doors.MaxStateDoors) + `"x"`
	for _, tc := range []struct{ path, body, door string }{
		{pathDoorsChanged, `{"door_id":"d1"}`, ""},
		{pathDoorsChanged, `{"tenant":"acme"}`, ""},
		{pathDoorsChanged, `no`, ""},
		{pathDoorsState, `{"door_ids":["d1"]}`, ""},
		{pathDoorsState, `{"tenant":"acme","door_ids":[` + ids + `]}`, ""},
		{pathDoor, "", `{"door_id":"d1","entry_client_id":"e","connection_id":"c","source_ip":"192.0.2.1"}`},
		{pathDoor, "", `{"tenant":"acme","door_id":"d1","entry_client_id":"e","connection_id":"c","source_ip":"lan"}`},
		{pathDoor, "", `{"tenant":"acme","door_id":"d1","entry_client_id":"e","connection_id":"a\nb","source_ip":"192.0.2.1"}`},
	} {
		assert.Equal(t, http.StatusBadRequest, post(tc.path, tc.body, tc.door), "%+v", tc)
	}
	assert.Equal(t, http.StatusNoContent, post(pathDoorsChanged, `{"tenant":"acme","door_id":"d1"}`, ""))
	opens, _, asked := node.calls()
	assert.Equal(t, 0, opens+asked)
}
