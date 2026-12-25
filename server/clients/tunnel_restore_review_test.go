package clients

import (
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// REVIEW: a restored tunnel whose server-chosen port is taken and no other port is free makes the whole connect
// fail (GetRandomPort's error is returned from startClientTunnels), so the device can't connect at all.
func TestReviewRestoreNoFreePortFailsTheConnect(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	stored := storedClient(&away, apiTunnel(t, "1", env.pool[0], time.Now(), nil))
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)
	l, err := net.Listen("tcp", "0.0.0.0:"+strconv.Itoa(env.pool[0]))
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })

	connMock := test.NewConnMock()
	connMock.ReturnOk = true
	connMock.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
	c, err := env.s.StartClient(ctxFor(portsOrg), "c1-auth", "c1", echoDevice{connMock}, "", false,
		&chshare.ConnectionRequest{Name: "c1", Version: "0.6.0"}, testLog)
	require.NoError(t, err, "the connect must not fail because a tunnel of the previous session can't come back")
	closeAll(t, env.s, c)
}

// REVIEW: a process that still caches the client from an earlier session (the device was here, moved to another node,
// a person closed the tunnel there, the device comes back here) restores its cached tunnels and never looks at the
// stored client: the closed tunnel comes back.
func TestReviewRestoreStaleCacheBringsBackAClosedTunnel(t *testing.T) {
	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	leftHere := time.Now().Add(-10 * time.Minute)
	cached := storedClient(&leftHere, apiTunnel(t, "1", env.pool[0], time.Now().Add(-time.Hour), nil))
	// the later state another node wrote: the tunnel was closed there, then the device left it
	leftThere := time.Now().Add(-time.Minute)
	later := storedClient(&leftThere)
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: later}, testLog)
	require.NoError(t, env.s.repo.Save(ctxFor(portsOrg), cached))

	c, logs := startWith(t, env, "0.6.0", true)
	assert.Empty(t, c.GetTunnels(), "closed on the other node: %s", logs())
}

// REVIEW: the idle time before the device's disconnection is not counted (the stored tunnel has no last activity):
// a tunnel nobody used for an hour, with an idle timeout of a minute, comes back after any disconnection shorter
// than a minute, with a fresh idle budget. A device that reconnects more often than the idle timeout (a flaky link,
// NAT timeouts) keeps it open for ever.
func TestReviewRestoreIdleBeforeTheDisconnectionIsForgotten(t *testing.T) {
	away := time.Now().Add(-30 * time.Second)
	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	stored := storedClient(&away, apiTunnel(t, "1", env.pool[0], time.Now().Add(-time.Hour), func(r *models.Remote) { r.IdleTimeoutMinutes = 1 }))
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)
	c, logs := startWith(t, env, "0.6.0", true)
	assert.Empty(t, c.GetTunnels(), "unused for an hour with an idle timeout of a minute: %s", logs())
}

// REVIEW: a device disconnected longer than keep_disconnected_clients is a new device (GetByID returns nil), but its
// stored record (not purged yet) is read and its tunnels come back: on a single server with Postgres too, which
// didn't do this before.
func TestReviewRestoreObsoleteClient(t *testing.T) {
	away := time.Now().Add(-3 * time.Hour) // keep_disconnected_clients is an hour in restoreEnv
	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	stored := storedClient(&away, apiTunnel(t, "1", env.pool[0], time.Now().Add(-4*time.Hour), nil))
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)
	c, logs := startWith(t, env, "0.6.0", true)
	assert.Empty(t, c.GetTunnels(), "a device gone longer than keep_disconnected_clients is new: %s", logs())
}

var _ = clientdata.Client{}
var _ = clienttunnel.Tunnel{}
var _ = logger.LogLevelInfo
