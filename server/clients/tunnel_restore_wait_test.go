package clients

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiErrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// guardUnknownUntil is a port guard that can't tell whether a device needs approved access requests until known is
// set, and lets it through then.
func guardUnknownUntil(known *atomic.Bool) func(*clientdata.Client) error {
	return func(*clientdata.Client) error {
		if !known.Load() {
			return apiErrors.APIError{HTTPStatus: http.StatusServiceUnavailable, ErrCode: ErrCodeAccessRequestUnknown, Message: "can't know"}
		}
		return nil
	}
}

func shortRetries(t *testing.T, env *portsEnv, giveUp time.Duration) {
	every := guardRetryEvery
	guardRetryEvery = 20 * time.Millisecond
	t.Cleanup(func() { guardRetryEvery = every })
	env.s.restoreRetryFor = giveUp
}

// A tunnel started again that waits for its device's access check is given up after s.restoreRetryFor: it doesn't open
// long after the device connected, unlisted all that time.
func TestRestoreWaitingForTheAccessCheckIsGivenUp(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	shortRetries(t, env, 150*time.Millisecond)
	stored := storedClient(&away, apiTunnel(t, "1", env.pool[0], time.Now(), nil))
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)
	var known atomic.Bool
	env.s.SetPortGuard(guardUnknownUntil(&known))

	c, logs := startWith(t, env, "0.6.0", true)
	assert.Empty(t, c.GetTunnels())
	// Wait for the give-up itself, not a fixed time: under load the retries can run late.
	gaveUp := "tunnel 1 (127.0.0.1:22) is not started again: its device's access check didn't answer in time"
	require.Eventually(t, func() bool { return strings.Contains(logs(), gaveUp) }, 10*time.Second, 10*time.Millisecond)
	known.Store(true)
	time.Sleep(200 * time.Millisecond)
	assert.Empty(t, c.GetTunnels(), "given up")
	assert.True(t, portFree(env.pool[0]))
}

// A tunnel started again that waits for its device's access check never opens after its end time.
func TestRestoreWaitingNeverOpensAfterItsEnd(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	shortRetries(t, env, time.Hour)
	stored := storedClient(&away, apiTunnel(t, "1", env.pool[0], time.Now().Add(-time.Hour+150*time.Millisecond),
		func(r *models.Remote) { r.AutoClose = time.Hour }))
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)
	var known atomic.Bool
	env.s.SetPortGuard(guardUnknownUntil(&known))

	c, logs := startWith(t, env, "0.6.0", true)
	time.Sleep(300 * time.Millisecond)
	known.Store(true)
	time.Sleep(200 * time.Millisecond)
	assert.Empty(t, c.GetTunnels(), "its end time passed while it waited")
	assert.Contains(t, logs(), "tunnel 1 (127.0.0.1:22) is not started again: its auto-close time passed")
}

// flusher is a StateFlusher counting its calls; err makes them fail.
type flusher struct {
	calls atomic.Int32
	err   error
}

func (f *flusher) FlushClientStates(context.Context) error {
	f.calls.Add(1)
	return f.err
}

// A close of a tunnel, and a change of its IP list, are written to the database before they are answered; when the
// database can't be reached, they are answered as before.
func TestCloseIsFlushed(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 2)
	f := &flusher{}
	env.s.SetStateFlusher(f)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	tunnels := startTunnels(t, env, c, remoteOn(t, env.pool[0], "", nil), remoteOn(t, env.pool[1], "", nil))

	acl := "127.0.0.1"
	require.NoError(t, env.s.SetTunnelACL(context.Background(), c, tunnels[0], &acl))
	assert.Equal(t, int32(1), f.calls.Load(), "a change of the IP list")
	require.NoError(t, env.s.TerminateTunnel(context.Background(), c, tunnels[0], true))
	assert.Equal(t, int32(2), f.calls.Load(), "a close")

	f.err = errors.New("database down")
	require.NoError(t, env.s.TerminateTunnel(context.Background(), c, tunnels[1], true), "answered as before")
	assert.Equal(t, int32(3), f.calls.Load())
	assert.Empty(t, c.GetTunnels())
}

// The activity of a tunnel with an idle timeout is saved now and then while it is used, not on every connection.
func TestActivityIsSavedWhileUsed(t *testing.T) {
	env, store := restoreEnv(t, publicports.Open, 1, nil)
	env.s.activitySaveEvery = 100 * time.Millisecond
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	startTunnels(t, env, c, remoteOn(t, env.pool[0], "", func(r *models.Remote) { r.IdleTimeoutMinutes = 1 }))
	before := store.saves.Load()
	time.Sleep(300 * time.Millisecond)
	assert.Equal(t, before, store.saves.Load(), "unused: nothing to save")

	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(env.pool[0]))
	require.NoError(t, err)
	defer conn.Close()
	require.Eventually(t, func() bool { return store.saves.Load() > before }, 5*time.Second, 10*time.Millisecond, "in use: saved")
	n := store.saves.Load()
	time.Sleep(250 * time.Millisecond)
	assert.LessOrEqual(t, store.saves.Load()-n, int32(4), "at most every activitySaveEvery")
}

// The inner tunnel of an HTTPS proxy never takes the port asked for the proxy, which nothing listens on yet.
func TestProxyPortNotGivenToItsInnerTunnel(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 2)
	env.s.tunnelProxyConfig = &clienttunnel.InternalTunnelProxyConfig{Enabled: true,
		CertFile: "../../testdata/certs/tunnels.rport.test.crt", KeyFile: "../../testdata/certs/tunnels.rport.test.key"}
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	scheme := "http"
	for i := 0; i < 20; i++ {
		r := remoteOn(t, env.pool[0], "", func(r *models.Remote) { r.Scheme, r.HTTPProxy = &scheme, true })
		started, err := env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{r})
		require.NoError(t, err, "attempt %d", i)
		require.Equal(t, strconv.Itoa(env.pool[0]), started[0].InternalTunnelProxy.Port)
		require.NoError(t, env.s.TerminateTunnel(c.GetContext(), c, started[0], true))
	}
}

// slowDevice answers each tunnel_allowed check after delay (allowing it), counting how many it answers at once.
type slowDevice struct {
	echoDevice
	delay       time.Duration
	now, most   atomic.Int32
	calls       atomic.Int32
	panicOnNext bool
	// err, when set, is the device's answer instead
	err error
}

func (d *slowDevice) SendRequest(name string, _ bool, _ []byte) (bool, []byte, error) {
	if name == "ping" {
		return true, nil, nil
	}
	d.calls.Add(1)
	n := d.now.Add(1)
	defer d.now.Add(-1)
	for {
		m := d.most.Load()
		if n <= m || d.most.CompareAndSwap(m, n) {
			break
		}
	}
	time.Sleep(d.delay)
	if d.panicOnNext {
		panic("the device's answer can't be read")
	}
	if d.err != nil {
		return false, nil, d.err
	}
	return true, []byte(`{"IsAllowed":true}`), nil
}

// startSlow connects c1 (version 0.9.14, which supports tunnel_allowed) to env through d.
func startSlow(t *testing.T, env *portsEnv, d *slowDevice) (*clientdata.Client, time.Duration) {
	t.Helper()
	d.ConnMock.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
	start := time.Now()
	c, err := env.s.StartClient(ctxFor(portsOrg), "c1-auth", "c1", d, "", false,
		&chshare.ConnectionRequest{Name: "c1", Version: "0.9.14"}, testLog)
	took := time.Since(start)
	require.NoError(t, err)
	closeAll(t, env.s, c)
	return c, took
}

// The device's tunnel_allowed checks run one after another within the limit: once it passed, no further check is
// sent, so that at most the one under way is still outstanding.
func TestRestoreChecksStopAtTheLimit(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	env, _ := restoreEnv(t, publicports.Open, 16, nil)
	env.s.restoreCheckFor = 250 * time.Millisecond
	var tunnels []*clienttunnel.Tunnel
	for i, p := range env.pool {
		tunnels = append(tunnels, apiTunnel(t, strconv.Itoa(i+1), p, time.Now(), func(r *models.Remote) { r.RemotePort = strconv.Itoa(1000 + i) }))
	}
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: storedClient(&away, tunnels...)}, testLog)
	d := &slowDevice{echoDevice: echoDevice{test.NewConnMock()}, delay: 100 * time.Millisecond}
	c, took := startSlow(t, env, d)
	assert.Less(t, took, time.Second, "the connect didn't wait for all the checks")
	n := len(c.GetTunnels())
	assert.True(t, n >= 1 && n <= 3, "the tunnels checked within the limit come back: %d", n)
	time.Sleep(300 * time.Millisecond)
	assert.Equal(t, int32(1), d.most.Load(), "one check at a time")
	assert.LessOrEqual(t, int(d.calls.Load()), n+1, "at most the check under way was sent after the limit")
}

// Checks that take longer than the limit don't hold the connect: those tunnels don't come back, and say why.
func TestRestoreChecksHaveATimeLimit(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	env.s.restoreCheckFor = 100 * time.Millisecond
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: storedClient(&away, apiTunnel(t, "1", env.pool[0], time.Now(), nil))}, testLog)
	d := &slowDevice{echoDevice: echoDevice{test.NewConnMock()}, delay: 2 * time.Second}
	c, took := startSlow(t, env, d)
	assert.Empty(t, c.GetTunnels())
	assert.Less(t, took, time.Second, "the connect didn't wait for the check")
}

// No step of restoring fails the connect: a store that fails or panics, a check that panics.
func TestRestoreNeverFailsTheConnect(t *testing.T) {
	away := time.Now().Add(-time.Minute)

	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	store := &panickingStore{}
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, store, testLog)
	c, _ := startWith(t, env, "0.6.0", true)
	assert.True(t, store.panicked)
	assert.True(t, c.IsConnected(), "a store that panics")

	env, _ = restoreEnv(t, publicports.Open, 1, nil)
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: storedClient(&away, apiTunnel(t, "1", env.pool[0], time.Now(), nil))}, testLog)
	d := &slowDevice{echoDevice: echoDevice{test.NewConnMock()}, panicOnNext: true}
	c, _ = startSlow(t, env, d)
	assert.True(t, c.IsConnected(), "a check that panics")
	assert.Empty(t, c.GetTunnels())
}

// A device that doesn't know the tunnel_allowed request allows its tunnels, as before; any other error of the check
// means the tunnel isn't started again.
func TestRestoreCheckErrors(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	for _, tc := range []struct {
		err  string
		want int
	}{{"unknown request", 1}, {"the device broke", 0}} {
		env, _ := restoreEnv(t, publicports.Open, 1, nil)
		env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: storedClient(&away, apiTunnel(t, "1", env.pool[0], time.Now(), nil))}, testLog)
		d := &slowDevice{echoDevice: echoDevice{test.NewConnMock()}, err: errors.New(tc.err)}
		c, _ := startSlow(t, env, d)
		assert.True(t, c.IsConnected(), tc.err)
		assert.Len(t, c.GetTunnels(), tc.want, tc.err)
	}
}

// panickingStore is a deviceStore whose first Get, the one for the tunnels to restore, panics (the connect reads the
// stored tags with a later one).
type panickingStore struct {
	deviceStore
	panicked bool
}

func (p *panickingStore) Get(ctx context.Context, id string, l *logger.Logger) (*clientdata.Client, error) {
	if !p.panicked {
		p.panicked = true
		panic("the stored client can't be read")
	}
	return p.deviceStore.Get(ctx, id, l)
}
