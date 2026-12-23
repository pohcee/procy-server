package clients

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiErrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/share/models"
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
