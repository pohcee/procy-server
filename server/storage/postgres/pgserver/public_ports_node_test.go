package pgserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chserver "github.com/pohcee/procy-server/server"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/peer"
	"github.com/pohcee/procy-server/server/publicports"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	pgpublicports "github.com/pohcee/procy-server/server/storage/postgres/publicports"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/tenant"
)

// portsCluster runs an api process A and a process B that holds the devices (storage role, no API, peer calls over
// mTLS) on one database, with a real client connected to B. It returns A and the admin's token on A.
func portsCluster(t *testing.T, d *pgtest.DB, roleB, dsnB string) (*nodeFixture, string) {
	t.Helper()
	a, token, _ := portsClusterAt(t, d, roleB, dsnB)
	return a, token
}

// portsClusterAt is portsCluster that also returns the address B takes devices at.
func portsClusterAt(t *testing.T, d *pgtest.DB, roleB, dsnB string) (*nodeFixture, string, string) {
	t.Helper()
	ctx := tenant.WithID(context.Background(), tenant.Default)
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, peerAdmin, testPassword, []string{"Administrators"}))
	_, err := pgclientauth.New(d.App).Add(ctx, &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)

	certs := newPeerCerts(t)
	listenB := freeAddr(t)
	a := startNodeOn(t, d, nodeSettings{nodeID: "node-a", cluster: certs.cluster(t, "node-a", "", peer.RoleAPI)})
	bRoles := []peer.Role{peer.RoleAPI, peer.RoleDevice}
	vault := ""
	if roleB == "device" {
		bRoles, vault = []peer.Role{peer.RoleDevice}, "-"
	}
	b := nodeSettings{vault: vault,
		nodeID: "node-b", role: roleB, apiOff: true, listen: listenB,
		server:  `  used_ports = ["20000-30000"]`,
		cluster: certs.cluster(t, "node-b", freeAddr(t), bRoles...),
	}
	if dsnB != "" {
		startNodeOnDSN(t, d, b, dsnB)
	} else {
		startNodeOn(t, d, b)
	}
	token := a.login(t, peerAdmin)
	connectClient(t, listenB)
	require.Eventually(t, func() bool { return clientState(t, a, token) == "connected" }, 20*time.Second, 100*time.Millisecond)
	return a, token, listenB
}

// startNodeOnDSN is startNodeOn with the node logging in to the database as dsn (the device role).
func startNodeOnDSN(t *testing.T, d *pgtest.DB, s nodeSettings, dsn string) {
	t.Helper()
	dd := *d
	dd.AppURL = dsn
	startNodeOn(t, &dd, s)
}

// openTunnel opens a tunnel without an IP list through h to an echo server, and a connection through it that
// carries bytes.
//
// It returns once h lists the tunnel: one opened on another node reaches h's list a moment later, and what h does
// with the tunnels it knows (the impact of a setting, the tunnels it lists as closed) would otherwise miss it.
func openTunnel(t *testing.T, h *nodeFixture, token string) (id string, port string, conn net.Conn) {
	t.Helper()
	id, port, conn = openTunnelNoWait(t, h, token)
	require.Eventually(t, func() bool { return tunnelCount(t, h, token) >= 1 }, 15*time.Second, 50*time.Millisecond,
		"the node lists the tunnel")
	return id, port, conn
}

// openTunnelNoWait is openTunnel that returns as soon as the tunnel carries data, whether h lists it yet or not.
func openTunnelNoWait(t *testing.T, h *nodeFixture, token string) (id string, port string, conn net.Conn) {
	t.Helper()
	code, out := h.do(t, http.MethodPut, "/clients/"+peerClientID+"/tunnels?remote="+echoServer(t)+"&scheme=other", token, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	tun := out["data"].(map[string]any)
	port = fmt.Sprint(tun["lport"])
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 5*time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { c.Close() })
	_, err = c.Write([]byte("ping"))
	require.NoError(t, err)
	got := make([]byte, 4)
	require.NoError(t, c.SetReadDeadline(time.Now().Add(5*time.Second)))
	_, err = io.ReadFull(c, got)
	require.NoError(t, err)
	require.Equal(t, "ping", string(got))
	return fmt.Sprint(tun["id"]), port, c
}

// assertClosed waits until conn ends and nothing listens on port.
func assertClosed(t *testing.T, conn net.Conn, port string, within time.Duration) {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(within)))
	_, err := conn.Read(make([]byte, 1))
	require.Error(t, err)
	var ne net.Error
	require.False(t, errors.As(err, &ne) && ne.Timeout(), "the connection through the tunnel ended: %v", err)
	assert.Eventually(t, func() bool {
		c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), time.Second)
		if err != nil {
			return true
		}
		c.Close()
		return false
	}, 5*time.Second, 100*time.Millisecond, "nothing listens on the port")
}

func tunnelCount(t *testing.T, h *nodeFixture, token string) int {
	t.Helper()
	code, out := h.do(t, http.MethodGet, "/clients/"+peerClientID, token, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	tunnels, _ := out["data"].(map[string]any)["tunnels"].([]any)
	return len(tunnels)
}

// tunnelAudits counts the audit entries of tunnel id closed for public ports.
func tunnelAudits(t *testing.T, d *pgtest.DB, id string) int {
	t.Helper()
	var n int
	require.NoError(t, d.Owner.Get(&n, `SELECT count(*) FROM auditlog WHERE application = 'client.tunnel' AND action = 'delete'
		AND affected_id = $1 AND request::text LIKE '%public_ports%'`, id))
	return n
}

// The setting lowered on node 1 (written to the database, as node 1's Set does, without the API's own closing)
// reaches node 2 through the change feed: node 2 closes its tunnel without a list, with its connection, audits it
// once, and refuses the next one. The device stays connected.
func TestPublicPortsLoweredOnOneNodeClosesTunnelsOnAnother(t *testing.T) {
	d := pgtest.New(t)
	a, token := portsCluster(t, d, "all", "")
	id, port, conn := openTunnel(t, a, token)

	ctx := tenant.WithID(context.Background(), tenant.Default)
	_, err := pgpublicports.NewPostgresStore(d.App).Set(ctx, publicports.Off, peerAdmin)
	require.NoError(t, err)

	assertClosed(t, conn, port, 15*time.Second)
	assert.Eventually(t, func() bool { return tunnelCount(t, a, token) == 0 }, 15*time.Second, 100*time.Millisecond,
		"node A sees the tunnel gone")
	assert.Eventually(t, func() bool { return tunnelAudits(t, d, id) == 1 }, 15*time.Second, 100*time.Millisecond,
		"node B audits the tunnel it closed")
	assert.Equal(t, "connected", clientState(t, a, token), "the device stays connected")

	code, out := a.do(t, http.MethodPut, "/clients/"+peerClientID+"/tunnels?remote="+echoServer(t)+"&scheme=other", token, nil)
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])
	assert.Contains(t, out["_raw"], publicports.ErrCodeOff)
	assert.Equal(t, 1, tunnelAudits(t, d, id), "audited once")
}

// Through the API: lowering needs the confirmation, closes the listed tunnel on the other node at once, lists it in
// "closed", and the tunnel is audited once although both the API and node B's change feed close what is refused.
func TestPublicPortsAPILoweringAcrossNodes(t *testing.T) {
	d := pgtest.New(t)
	a, token := portsCluster(t, d, "all", "")
	id, port, conn := openTunnel(t, a, token)

	code, out := a.do(t, http.MethodPut, "/organization/public-ports", token, map[string]any{"mode": "list"})
	require.Equal(t, http.StatusConflict, code, out["_raw"])
	impact := out["meta"].(map[string]any)["impact"].(map[string]any)
	tunnels := impact["tunnels"].([]any)
	require.Len(t, tunnels, 1, out["_raw"])
	assert.Equal(t, id, tunnels[0].(map[string]any)["tunnel_id"])
	assert.Equal(t, 1, tunnelCount(t, a, token), "nothing closed without the confirmation")

	code, out = a.do(t, http.MethodPut, "/organization/public-ports", token, map[string]any{"mode": "list", "confirm": impact["etag"]})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	data := out["data"].(map[string]any)
	assert.Equal(t, "list", data["mode"])
	closed := data["closed"].([]any)
	require.Len(t, closed, 1, out["_raw"])
	assert.Equal(t, id, closed[0].(map[string]any)["tunnel_id"])

	assertClosed(t, conn, port, 15*time.Second)
	// let node B consume the change (its watcher finds nothing left to close), then count
	waitConsumed(t, d, a, publicports.Entity)
	time.Sleep(time.Second)
	assert.Equal(t, 1, tunnelAudits(t, d, id), "one audit entry for the closed tunnel")
	var n int
	require.NoError(t, d.Owner.Get(&n, `SELECT count(*) FROM auditlog WHERE application = 'organization.public_ports' AND action = 'update'`))
	assert.Equal(t, 1, n)
	assert.Equal(t, "connected", clientState(t, a, token))
}

// A device process (storage role "device") sees no change feed: it reads the setting again every
// PublicPortsRecheck and closes what it no longer allows.
func TestPublicPortsDeviceProcessRechecks(t *testing.T) {
	old := chserver.PublicPortsRecheck
	chserver.PublicPortsRecheck = 500 * time.Millisecond
	t.Cleanup(func() { chserver.PublicPortsRecheck = old })

	d := pgtest.New(t)
	a, token := portsCluster(t, d, "device", d.DeviceURL)
	id, port, conn := openTunnel(t, a, token)

	ctx := tenant.WithID(context.Background(), tenant.Default)
	_, err := pgpublicports.NewPostgresStore(d.App).Set(ctx, publicports.Off, peerAdmin)
	require.NoError(t, err)

	assertClosed(t, conn, port, 15*time.Second)
	assert.Eventually(t, func() bool { return tunnelAudits(t, d, id) == 1 }, 15*time.Second, 100*time.Millisecond)
	code, out := a.do(t, http.MethodPut, "/clients/"+peerClientID+"/tunnels?remote="+echoServer(t)+"&scheme=other", token, nil)
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])
	assert.Equal(t, "connected", clientState(t, a, token))
}

// A change of the setting applies at once to the ports a device process opens, long before its recheck: nobody tells
// the process, so it must not go by a mode it read earlier. After a lowering, a device that connects with its own
// "remotes" gets no port; after a raising, it does.
func TestPublicPortsDeviceProcessOpensByTheCurrentSetting(t *testing.T) {
	old := chserver.PublicPortsRecheck
	chserver.PublicPortsRecheck = time.Hour
	t.Cleanup(func() { chserver.PublicPortsRecheck = old })

	d := pgtest.New(t)
	a, token, devices := portsClusterAt(t, d, "device", d.DeviceURL)
	_, port, conn := openTunnel(t, a, token) // the device process has read "open"

	set := func(body map[string]any) (int, map[string]any) {
		return a.do(t, http.MethodPut, "/organization/public-ports", token, body)
	}
	code, out := set(map[string]any{"mode": "off"})
	require.Equal(t, http.StatusConflict, code, out["_raw"])
	etag := out["meta"].(map[string]any)["impact"].(map[string]any)["etag"]
	code, out = set(map[string]any{"mode": "off", "confirm": etag})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assertClosed(t, conn, port, 5*time.Second)

	// connect connects a device with a port of its own and returns its tunnels once it is connected (they are
	// started before that)
	connect := func(id string) []any {
		t.Helper()
		_, err := pgclientauth.New(d.App).Add(tenant.WithID(context.Background(), tenant.Default),
			&clientsauth.ClientAuth{ID: id + "-auth", Password: peerAuthPass})
		require.NoError(t, err)
		connectClientWith(t, devices, func(c *clientconfig.ClientConfig) {
			c.ID, c.Name, c.Auth = id, id, id+"-auth:"+peerAuthPass
			c.Remotes = []string{echoServer(t)} // the server chooses the public port
		})
		var tunnels []any
		require.Eventually(t, func() bool {
			status, client := a.do(t, http.MethodGet, "/clients/"+id, token, nil)
			if status != http.StatusOK {
				return false
			}
			data := client["data"].(map[string]any)
			tunnels, _ = data["tunnels"].([]any)
			return data["connection_state"] == "connected"
		}, 20*time.Second, 100*time.Millisecond)
		return tunnels
	}
	assert.Empty(t, connect("own-off"), "public ports are off")

	code, out = set(map[string]any{"mode": "open"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Len(t, connect("own-open"), 1, "public ports are open again")
	_, _, _ = openTunnel(t, a, token)
}
