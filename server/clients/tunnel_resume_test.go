package clients

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// stuckConn is a device connection whose Close doesn't return until release is closed: a dead TCP connection.
type stuckConn struct {
	echoDevice
	release chan struct{}
	closing chan struct{}
}

func newStuckConn(t *testing.T) *stuckConn {
	c := test.NewConnMock()
	c.ReturnOk = true
	c.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
	s := &stuckConn{echoDevice: echoDevice{c}, release: make(chan struct{}), closing: make(chan struct{}, 1)}
	t.Cleanup(func() { close(s.release) })
	return s
}

func (s *stuckConn) Close() error {
	select {
	case s.closing <- struct{}{}:
	default:
	}
	<-s.release
	return s.echoDevice.Close()
}

func resumeConn() echoDevice {
	c := test.NewConnMock()
	c.ReturnOk = true
	c.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
	return echoDevice{c}
}

func resumeReq() *chshare.ConnectionRequest {
	return &chshare.ConnectionRequest{Name: "c1", Version: "0.6.0", SessionID: "s1"}
}

// connectWithTunnel connects c1 through conn (session s1) with a tunnel on port, chosen by the server when random,
// stores it, and returns the client.
func connectWithTunnel(t *testing.T, env *portsEnv, store *deviceStore, conn ssh.Conn, port int, random bool) *clientdata.Client {
	t.Helper()
	ctx, cancel := context.WithCancel(ctxFor(portsOrg))
	t.Cleanup(cancel)
	c, err := env.s.StartClient(ctx, "c1-auth", "c1", conn, "", false, resumeReq(), testLog)
	require.NoError(t, err)
	r := remoteOn(t, port, "", func(r *models.Remote) { r.LocalPortRandom = random })
	_, err = env.s.StartClientTunnels(ctx, c, []*models.Remote{r})
	require.NoError(t, err)
	store.mu.Lock()
	store.stored = c
	store.mu.Unlock()
	return c
}

func tunnelPorts(c *clientdata.Client) []string {
	var ports []string
	for _, t := range c.GetTunnels() {
		ports = append(ports, t.LocalPort)
	}
	return ports
}

// A resumed session whose old connection is dead: closing that doesn't hold the connect, and the tunnel the server
// chose a port for keeps it.
func TestResumeKeepsTheServerChosenPortWithADeadOldConnection(t *testing.T) {
	env, store := restoreEnv(t, publicports.Open, 2, nil)
	old := newStuckConn(t)
	connectWithTunnel(t, env, store, old, env.pool[1], true)

	start := time.Now()
	c2, err := env.s.StartClient(ctxFor(portsOrg), "c1-auth", "c1", resumeConn(), "", false, resumeReq(), testLog)
	require.NoError(t, err)
	assert.Less(t, time.Since(start), time.Second, "the dead connection's Close didn't hold the connect")
	closeAll(t, env.s, c2)
	select {
	case <-old.closing:
	case <-time.After(time.Second):
		t.Fatal("the old connection was not closed")
	}
	assert.Equal(t, []string{strconv.Itoa(env.pool[1])}, tunnelPorts(c2), "the same port")
}

// A connection that is refused leaves the connection it would replace, and that one's tunnels, as they are.
func TestRefusedResumeLeavesTheOldConnection(t *testing.T) {
	env, store := restoreEnv(t, publicports.Open, 2, nil)
	oldConn := resumeConn()
	connectWithTunnel(t, env, store, oldConn, env.pool[0], false)
	other := connectedClient(t, "c2")
	other.ClientAuthID = "c1-auth"
	require.NoError(t, env.s.repo.Save(other.GetContext(), other))

	_, err := env.s.StartClient(ctxFor(portsOrg), "c1-auth", "c1", resumeConn(), "", false, resumeReq(), testLog)
	require.ErrorContains(t, err, "client auth ID is already in use")
	assert.False(t, oldConn.Closed(), "the old connection stays")
	assert.False(t, portFree(env.pool[0]), "its tunnel still listens")
}

// When the old tunnels take longer than the limit to stop, the connect goes on without them.
func TestResumeWaitsForTheOldTunnelsOnlyUpToALimit(t *testing.T) {
	env, _ := restoreEnv(t, publicports.Open, 3, nil)
	env.s.replacedStopFor = 100 * time.Millisecond
	env.s.tunnelProxyConfig = &clienttunnel.InternalTunnelProxyConfig{Enabled: true,
		CertFile: "../../testdata/certs/tunnels.rport.test.crt", KeyFile: "../../testdata/certs/tunnels.rport.test.key"}
	ctx, cancel := context.WithCancel(ctxFor(portsOrg))
	defer cancel()
	c, err := env.s.StartClient(ctx, "c1-auth", "c1", resumeConn(), "", false, resumeReq(), testLog)
	require.NoError(t, err)
	scheme := "http"
	_, err = env.s.StartClientTunnels(ctx, c, []*models.Remote{remoteOn(t, env.pool[0], "", func(r *models.Remote) {
		r.Scheme, r.HTTPProxy = &scheme, true
	})})
	require.NoError(t, err)
	env.s.beforeInnerRelease = func(*clienttunnel.Tunnel) { time.Sleep(time.Second) }

	start := time.Now()
	_, err = env.s.StartClient(ctxFor(portsOrg), "c1-auth", "c1", resumeConn(), "", false, resumeReq(), testLog)
	require.NoError(t, err)
	took := time.Since(start)
	assert.GreaterOrEqual(t, took, 100*time.Millisecond)
	assert.Less(t, took, 800*time.Millisecond, "the connect went on after the limit")
	time.Sleep(time.Second) // the old tunnel's stop ends
}

// gateConn is a device connection whose tunnel_allowed checks (allowing) wait until gate is closed.
type gateConn struct {
	echoDevice
	gate    chan struct{}
	asked   chan struct{}
	askOnce sync.Once
}

func newGateConn() *gateConn {
	return &gateConn{echoDevice: resumeConn(), gate: make(chan struct{}), asked: make(chan struct{})}
}

func (g *gateConn) SendRequest(name string, _ bool, _ []byte) (bool, []byte, error) {
	if name == "ping" {
		return true, nil, nil
	}
	g.askOnce.Do(func() { close(g.asked) })
	<-g.gate
	return true, []byte(`{"IsAllowed":true}`), nil
}

func newerReq() *chshare.ConnectionRequest {
	return &chshare.ConnectionRequest{Name: "c1", Version: "0.9.14", SessionID: "s1"}
}

// startAt starts c1 through conn, accepted at.
func startAt(env *portsEnv, conn ssh.Conn, at time.Time) (*clientdata.Client, error) {
	ctx := WithConnectAcceptedAt(ctxFor(portsOrg), at)
	return env.s.StartClient(ctx, "c1-auth", "c1", conn, "", false, newerReq(), testLog)
}

// Two overlapping starts of one client session: the older one stalls (its tunnel checks) while the newer one gets in.
// The older one is then refused: it neither closes nor replaces the newer connection.
func TestStaleStartNeverReplacesTheNewerConnection(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	env, store := restoreEnv(t, publicports.Open, 2, storedClient(&away, apiTunnel(t, "1", 0, time.Now(), nil)))
	store.stored.SessionID = "s1"
	older := newGateConn()
	t0 := time.Now()
	type result struct {
		c   *clientdata.Client
		err error
	}
	done := make(chan result, 1)
	go func() {
		c, err := startAt(env, older, t0)
		done <- result{c, err}
	}()
	<-older.asked // the older start stalls in its checks

	newer := resumeConn()
	c, err := startAt(env, newer, t0.Add(time.Millisecond))
	require.NoError(t, err)
	closeAll(t, env.s, c)

	close(older.gate)
	r := <-done
	require.ErrorIs(t, r.err, errNewerConnection)
	assert.False(t, newer.Closed(), "the newer connection stays open")
	assert.Same(t, newer.ConnMock, c.GetConnection().(echoDevice).ConnMock, "the client keeps the newer connection")
	assert.True(t, c.IsConnected())
}

// A newer start waits for an older one that holds the client's start lock, then replaces it; another client's start
// doesn't wait.
func TestNewerStartWaitsForTheOlderThenReplacesIt(t *testing.T) {
	env, _ := restoreEnv(t, publicports.Open, 2, nil)
	older := resumeConn()
	held, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	env.s.afterStartLocked = func(conn ssh.Conn) {
		if d, ok := conn.(echoDevice); ok && d.ConnMock == older.ConnMock {
			once.Do(func() { close(held) })
			<-release
		}
	}
	t0 := time.Now()
	olderDone := make(chan error, 1)
	go func() {
		_, err := startAt(env, older, t0)
		olderDone <- err
	}()
	<-held

	// another client isn't held up
	start := time.Now()
	_, err := env.s.StartClient(ctxFor(portsOrg), "c2-auth", "c2", resumeConn(), "", false,
		&chshare.ConnectionRequest{Name: "c2", Version: "0.9.14"}, testLog)
	require.NoError(t, err)
	assert.Less(t, time.Since(start), time.Second)

	newer := resumeConn()
	newerDone := make(chan *clientdata.Client, 1)
	go func() {
		c, err := startAt(env, newer, t0.Add(time.Millisecond))
		assert.NoError(t, err)
		newerDone <- c
	}()
	select {
	case <-newerDone:
		t.Fatal("the newer start didn't wait for the older one")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	require.NoError(t, <-olderDone)
	c := <-newerDone
	require.NotNil(t, c)
	closeAll(t, env.s, c)
	assert.True(t, older.Closed(), "the older connection is closed")
	assert.False(t, newer.Closed())
	assert.Same(t, newer.ConnMock, c.GetConnection().(echoDevice).ConnMock)
}

// failingSaves is a deviceStore whose saves fail while fail is set.
type failingSaves struct {
	*deviceStore
	fail atomic.Bool
}

func (f *failingSaves) Save(ctx context.Context, c *clientdata.Client) error {
	if f.fail.Load() {
		return errors.New("the database can't be reached")
	}
	return f.deviceStore.Save(ctx, c)
}

// A resume that fails at its save leaves the client disconnected, with nothing of the refused connection listening:
// the device starting again with a new session is accepted, not refused as already connected.
func TestFailedResumeLeavesTheClientDisconnected(t *testing.T) {
	env, store := restoreEnv(t, publicports.Open, 2, nil)
	fs := &failingSaves{deviceStore: store}
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, fs, testLog)
	connectWithTunnel(t, env, store, resumeConn(), env.pool[0], false)

	fs.fail.Store(true)
	refused := resumeConn()
	_, err := env.s.StartClient(ctxFor(portsOrg), "c1-auth", "c1", refused, "", false, resumeReq(), testLog)
	require.Error(t, err)
	assert.True(t, portFree(env.pool[0]), "nothing of the refused connection listens")

	fs.fail.Store(false)
	c, err := env.s.StartClient(ctxFor(portsOrg), "c1-auth", "c1", resumeConn(), "", false,
		&chshare.ConnectionRequest{Name: "c1", Version: "0.6.0", SessionID: "s2"}, testLog)
	require.NoError(t, err, "a new session is accepted")
	closeAll(t, env.s, c)
	assert.True(t, c.IsConnected())
}
