package clients

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiErrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

// guardOn refuses the clients named in ids, as accessrequests.PortGuard refuses devices that need approval.
func guardOn(ids ...string) PortGuard {
	return func(c *clientdata.Client) error {
		for _, id := range ids {
			if c.GetID() == id {
				return apiErrors.APIError{HTTPStatus: http.StatusForbidden, ErrCode: ErrCodeAccessRequestRequired, Message: "needs approval"}
			}
		}
		return nil
	}
}

// A public port to a device that needs approval is refused through the API, whoever asks.
func TestPortGuardRefusesAPI(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 1)
	env.s.SetPortGuard(guardOn("c1"))
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)

	tunnels, err := env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{remoteOn(t, env.pool[0], "192.0.2.0/24", nil)})
	requireCode(t, err, ErrCodeAccessRequestRequired, http.StatusForbidden)
	assert.Nil(t, tunnels)
	assert.True(t, portFree(env.pool[0]), "nothing listens")
	assert.Empty(t, c.GetTunnels())
}

// A device that needs approval still connects; the tunnels of its own configuration aren't started.
func TestPortGuardSkipsAtConnect(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 2)
	env.s.SetPortGuard(guardOn("c1"))
	c, logs := startOwn(t, env, "c1", "0.9.14", []*models.Remote{remoteOn(t, env.pool[0], "", nil)})
	assert.True(t, c.IsConnected(), "the connect never fails because of the guard")
	assert.Empty(t, c.GetTunnels())
	assert.True(t, portFree(env.pool[0]))
	assert.Contains(t, logs(), "not started: needs approval")

	// another device is unaffected
	other, _ := startOwn(t, env, "c2", "0.9.14", []*models.Remote{remoteOn(t, env.pool[1], "", nil)})
	assert.Len(t, other.GetTunnels(), 1)
}

// Without a guard nothing changes.
func TestNoPortGuard(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 1)
	c, _ := startOwn(t, env, "c1", "0.9.14", []*models.Remote{remoteOn(t, env.pool[0], "", nil)})
	assert.Len(t, c.GetTunnels(), 1)
}

// A tunnel of the device's own configuration, skipped because the guard couldn't know, is tried again until it can.
func TestPortGuardUnknownIsRetried(t *testing.T) {
	old := guardRetryEvery
	guardRetryEvery = 20 * time.Millisecond
	t.Cleanup(func() { guardRetryEvery = old })

	env := newPortsEnv(t, publicports.Open, 1)
	var unknown atomic.Bool
	unknown.Store(true)
	env.s.SetPortGuard(func(*clientdata.Client) error {
		if unknown.Load() {
			return apiErrors.APIError{HTTPStatus: http.StatusServiceUnavailable, ErrCode: ErrCodeAccessRequestUnknown, Message: "can't know"}
		}
		return nil
	})
	c, logs := startOwn(t, env, "c1", "0.9.14", []*models.Remote{remoteOn(t, env.pool[0], "", nil)})
	assert.True(t, c.IsConnected())
	assert.Empty(t, c.GetTunnels())
	assert.Contains(t, logs(), "not started: can't know")

	time.Sleep(100 * time.Millisecond)
	assert.Empty(t, c.GetTunnels(), "still unknown")
	unknown.Store(false)
	require.Eventually(t, func() bool { return len(c.GetTunnels()) == 1 }, 5*time.Second, 10*time.Millisecond)
	saved, err := env.s.repo.GetByID(c.GetContext(), "c1")
	require.NoError(t, err)
	assert.Len(t, saved.GetTunnels(), 1, "saved")
}

// Refused for good (needs approval): not tried again.
func TestPortGuardRefusalNotRetried(t *testing.T) {
	old := guardRetryEvery
	guardRetryEvery = 20 * time.Millisecond
	t.Cleanup(func() { guardRetryEvery = old })

	env := newPortsEnv(t, publicports.Open, 1)
	var calls atomic.Int32
	env.s.SetPortGuard(func(c *clientdata.Client) error {
		calls.Add(1)
		return guardOn("c1")(c)
	})
	startOwn(t, env, "c1", "0.9.14", []*models.Remote{remoteOn(t, env.pool[0], "", nil)})
	n := calls.Load()
	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, n, calls.Load())
}

// Each device that connects is told to the connect noter, in its organization, as it reported itself.
func TestConnectNoter(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 1)
	noted := make(chan string, 1)
	env.s.SetConnectNoter(func(ctx context.Context, c *clientdata.Client) {
		tid, _ := tenant.FromContext(ctx)
		noted <- string(tid) + "/" + c.GetID() + "/" + c.GetName()
	})
	startOwn(t, env, "c1", "0.9.14", nil)
	select {
	case got := <-noted:
		assert.Equal(t, string(portsOrg)+"/c1/c1", got)
	case <-time.After(5 * time.Second):
		t.Fatal("not told")
	}
}
