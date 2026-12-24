package clients

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// REVIEW2: the device answers the tunnel_allowed check of a stored tunnel with an error (its tunnel_allowed is set
// and the tunnel's target is a name it can't resolve right now: client/tunnel_allowed.go lookupIP). The whole connect
// is refused (tunnelsToRestore -> excludeNotAllowedTunnels error -> StartClient returns it). The stored tunnel stays
// in the database (the connect never saved), so every retry of the device fails the same way: the device can't
// connect at all while the name doesn't resolve.
func TestReview2TunnelAllowedErrorRefusesTheConnect(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	stored := storedClient(&away, apiTunnel(t, "1", env.pool[0], time.Now(), nil))
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)

	connMock := test.NewConnMock()
	connMock.ReturnOk = false // the client's ReplyError
	connMock.ReturnResponsePayload = []byte("lookup nas.lan: no such host")
	connMock.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
	c, err := env.s.StartClient(ctxFor(portsOrg), "c1-auth", "c1", echoDevice{connMock}, "", false,
		&chshare.ConnectionRequest{Name: "c1", Version: "0.9.14"}, testLog)
	require.NoError(t, err, "a failure to restore a tunnel must never stop a device from connecting")
	closeAll(t, env.s, c)
}

// REVIEW2: a device whose version can't be parsed connects fine without stored tunnels (a fresh process has no cached
// client, so the version isn't parsed), but is refused once the store has a tunnel of its previous session.
func TestReview2UnparsableVersionRefusesTheConnectOnlyWithStoredTunnels(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	for _, withTunnel := range []bool{false, true} {
		env, _ := restoreEnv(t, publicports.Open, 1, nil)
		var tunnels []*clienttunnel.Tunnel
		if withTunnel {
			tunnels = append(tunnels, apiTunnel(t, "1", env.pool[0], time.Now(), nil))
		}
		env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: storedClient(&away, tunnels...)}, testLog)
		connMock := test.NewConnMock()
		connMock.ReturnOk = true
		connMock.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
		c, err := env.s.StartClient(ctxFor(portsOrg), "c1-auth", "c1", echoDevice{connMock}, "", false,
			&chshare.ConnectionRequest{Name: "c1", Version: "dev"}, testLog)
		require.NoError(t, err, "stored tunnel: %v", withTunnel)
		closeAll(t, env.s, c)
	}
}

// REVIEW2: this process still caches the client from an earlier session; meanwhile, on another node, a person
// narrowed the tunnel's IP list (SetTunnelACL keeps the tunnel's id and creation time). previousTunnels keeps the
// tunnels both have, but takes them from the cache (CommonTunnels returns copies of its first argument): the tunnel
// comes back with the old, wider IP list.
func TestReview2StaleCacheRestoresTheOldIPList(t *testing.T) {
	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	created := time.Now().Add(-time.Hour).Truncate(time.Second)
	leftHere := time.Now().Add(-10 * time.Minute)
	wide := apiTunnel(t, "1", env.pool[0], created, func(r *models.Remote) { acl := "192.0.2.0/24"; r.ACL = &acl })
	cached := storedClient(&leftHere, wide)
	leftThere := time.Now().Add(-time.Minute)
	narrow := apiTunnel(t, "1", env.pool[0], created, func(r *models.Remote) { acl := "127.0.0.1"; r.ACL = &acl })
	later := storedClient(&leftThere, narrow)
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: later}, testLog)
	require.NoError(t, env.s.repo.Save(ctxFor(portsOrg), cached))

	c, logs := startWith(t, env, "0.6.0", true)
	require.Len(t, c.GetTunnels(), 1, logs())
	require.NotNil(t, c.GetTunnels()[0].ACL)
	assert.Equal(t, "127.0.0.1", *c.GetTunnels()[0].ACL, "the IP list a person set last")
}

// REVIEW2: the same in the device store's Get (server/storage/postgres/device/stores.go:188): the outbox holds the
// newer state (a narrowed IP list not shipped yet) and the database the older one; CommonTunnels(stored, pending)
// keeps the database's, wider list.
func TestReview2CommonTunnelsKeepsTheOlderCopy(t *testing.T) {
	created := time.Now().Truncate(time.Second)
	older := apiTunnel(t, "1", 0, created, func(r *models.Remote) { acl := "192.0.2.0/24"; r.ACL = &acl })
	newer := apiTunnel(t, "1", 0, created, func(r *models.Remote) { acl := "127.0.0.1"; r.ACL = &acl })
	got := CommonTunnels([]*clienttunnel.Tunnel{older}, []*clienttunnel.Tunnel{newer}, true)
	require.Len(t, got, 1)
	assert.Equal(t, newer.Remote.String(), got[0].Remote.String(), "a tunnel whose two copies differ must not come back as the older one")
}

var _ = clientdata.Client{}
