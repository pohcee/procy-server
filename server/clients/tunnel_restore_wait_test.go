package clients

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiErrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/share/models"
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
	time.Sleep(300 * time.Millisecond)
	known.Store(true)
	time.Sleep(200 * time.Millisecond)
	assert.Empty(t, c.GetTunnels(), "given up")
	assert.Contains(t, logs(), "tunnel 1 (127.0.0.1:22) is not started again: its device's access check didn't answer in time")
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
