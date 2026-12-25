package pgserver

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/peer"
	"github.com/pohcee/procy-server/server/publicports"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	pgpublicports "github.com/pohcee/procy-server/server/storage/postgres/publicports"
	"github.com/pohcee/procy-server/share/tenant"
)

// restoreCluster runs an api process A and a device process (storage role "device") behind a balancer, with a real
// client connected through the balancer. restart stops the device process and starts it again on the same data
// directory, as an update does; the client comes back to the new process.
type restoreCluster struct {
	a       *nodeFixture
	token   string
	device  *nodeFixture
	restart func()
	// move connects the client to another device process (node-c), node-b still running; moveBack to node-b again
	move, moveBack func()
}

func newRestoreCluster(t *testing.T, d *pgtest.DB) *restoreCluster {
	t.Helper()
	ctx := tenant.WithID(context.Background(), tenant.Default)
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, peerAdmin, testPassword, []string{"Administrators"}))
	_, err := pgclientauth.New(d.App).Add(ctx, &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)

	certs := newPeerCerts(t)
	a := startNodeOn(t, d, nodeSettings{nodeID: "node-a", cluster: certs.cluster(t, "node-a", "", peer.RoleAPI)})
	dataDir := t.TempDir()
	peerAddr := freeAddr(t)
	cluster := certs.cluster(t, "node-b", peerAddr, peer.RoleDevice)
	startDeviceOn := func(node, dataDir, cluster string) (*nodeFixture, string) {
		listen := freeAddr(t)
		return startNodeOn(t, d, nodeSettings{nodeID: node, role: "device", listen: listen, dataDir: dataDir,
			server: `  used_ports = ["20000-30000"]`, cluster: cluster}), listen
	}
	startDevice := func() (*nodeFixture, string) { return startDeviceOn("node-b", dataDir, cluster) }
	b, firstListen := startDevice()
	lb := newBalancer(t, firstListen)
	c := &restoreCluster{a: a, device: b, token: a.login(t, peerAdmin)}
	back := func(since time.Time) {
		// the client reconnected and the process it connected to reported it
		require.Eventually(t, func() bool {
			var n int
			_ = d.Owner.Get(&n, `SELECT count(*) FROM client_state WHERE client_id = $1 AND disconnected_at IS NULL
				AND reported_at > $2`, peerClientID, since)
			return n == 1
		}, 30*time.Second, 100*time.Millisecond, "the client is back")
	}
	c.restart = func() {
		stopped := time.Now()
		c.device.stop()
		var listen string
		c.device, listen = startDevice()
		lb.set(listen)
		back(stopped)
	}
	first := b
	c.move = func() {
		other, listen := startDeviceOn("node-c", t.TempDir(), certs.cluster(t, "node-c", freeAddr(t), peer.RoleDevice))
		moved := time.Now()
		lb.set(listen)
		c.device = other
		back(moved)
	}
	c.moveBack = func() {
		moved := time.Now()
		lb.set(firstListen)
		c.device = first
		back(moved)
	}
	connectClient(t, lb.ln.Addr().String())
	require.Eventually(t, func() bool { return clientState(t, a, c.token) == "connected" }, 20*time.Second, 100*time.Millisecond)
	return c
}

// tunnels returns the tunnels A lists for the client.
func (c *restoreCluster) tunnels(t *testing.T) []map[string]any {
	t.Helper()
	code, out := c.a.do(t, http.MethodGet, "/clients/"+peerClientID, c.token, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	list, _ := out["data"].(map[string]any)["tunnels"].([]any)
	res := make([]map[string]any, 0, len(list))
	for _, x := range list {
		res = append(res, x.(map[string]any))
	}
	return res
}

// portEchoes says whether a connection to port gets its bytes back.
func portEchoes(port string) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), time.Second)
	if err != nil {
		return false
	}
	defer c.Close()
	if _, err := c.Write([]byte("ping")); err != nil {
		return false
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	got := make([]byte, 4)
	if _, err := io.ReadFull(c, got); err != nil {
		return false
	}
	return string(got) == "ping"
}

// A public port opened through the API on a cluster is open again, on the same port and with the same id, once the
// device came back to the device process restarted under it (#96).
func TestTunnelComesBackAfterTheDeviceProcessRestarts(t *testing.T) {
	d := pgtest.New(t)
	c := newRestoreCluster(t, d)
	target := echoServer(t)
	code, out := c.a.do(t, http.MethodPut, "/clients/"+peerClientID+"/tunnels?remote="+target+"&scheme=other&acl=127.0.0.1", c.token, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	tun := out["data"].(map[string]any)
	id, port := fmt.Sprint(tun["id"]), fmt.Sprint(tun["lport"])
	require.True(t, portEchoes(port))
	require.Eventually(t, func() bool { return len(c.tunnels(t)) == 1 }, 15*time.Second, 50*time.Millisecond)

	c.restart()

	require.Eventually(t, func() bool {
		list := c.tunnels(t)
		return clientState(t, c.a, c.token) == "connected" && len(list) == 1 && fmt.Sprint(list[0]["lport"]) == port
	}, 30*time.Second, 100*time.Millisecond, "the tunnel is listed again on its port: %v", c.tunnels(t))
	list := c.tunnels(t)
	assert.Equal(t, id, fmt.Sprint(list[0]["id"]), "same id")
	assert.Equal(t, "127.0.0.1", fmt.Sprint(list[0]["acl"]), "same IP list")
	assert.Equal(t, peerAdmin, fmt.Sprint(list[0]["owner"]))
	assert.Eventually(t, func() bool { return portEchoes(port) }, 10*time.Second, 100*time.Millisecond, "the port carries traffic")
}

// openVia opens a tunnel through A to target with the query extra and returns its id and port.
func (c *restoreCluster) open(t *testing.T, target, extra string) (id, port string) {
	t.Helper()
	code, out := c.a.do(t, http.MethodPut, "/clients/"+peerClientID+"/tunnels?remote="+target+"&scheme=other"+extra, c.token, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	tun := out["data"].(map[string]any)
	return fmt.Sprint(tun["id"]), fmt.Sprint(tun["lport"])
}

// ids are the ids of the tunnels A lists.
func (c *restoreCluster) ids(t *testing.T) []string {
	t.Helper()
	var ids []string
	for _, x := range c.tunnels(t) {
		ids = append(ids, fmt.Sprint(x["id"]))
	}
	return ids
}

// A tunnel a person closed doesn't come back, nor one the organization's public ports no longer allow (lowered
// while the device process was down); the others do.
func TestTunnelsClosedOrRefusedMeanwhileStayClosed(t *testing.T) {
	d := pgtest.New(t)
	c := newRestoreCluster(t, d)
	closed, _ := c.open(t, echoServer(t), "&acl=127.0.0.1")
	refused, _ := c.open(t, echoServer(t), "")
	kept, port := c.open(t, echoServer(t), "&acl=127.0.0.1")
	require.Eventually(t, func() bool { return len(c.tunnels(t)) == 3 }, 15*time.Second, 50*time.Millisecond)
	code, out := c.a.do(t, http.MethodDelete, "/clients/"+peerClientID+"/tunnels/"+closed, c.token, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	require.Eventually(t, func() bool { return len(c.tunnels(t)) == 2 }, 15*time.Second, 50*time.Millisecond)

	c.device.stop()
	ctx := tenant.WithID(context.Background(), tenant.Default)
	_, err := pgpublicports.NewPostgresStore(d.App).Set(ctx, publicports.List, peerAdmin)
	require.NoError(t, err)
	c.restart()

	require.Eventually(t, func() bool { ids := c.ids(t); return len(ids) == 1 && ids[0] == kept }, 30*time.Second,
		100*time.Millisecond, "only the kept tunnel: %v (closed %s, refused %s)", c.ids(t), closed, refused)
	assert.Eventually(t, func() bool { return portEchoes(port) }, 10*time.Second, 100*time.Millisecond)
}

// The device moves to another device process while the first one still runs: its tunnels come back there once,
// and work.
func TestTunnelFollowsTheDeviceToAnotherNode(t *testing.T) {
	d := pgtest.New(t)
	c := newRestoreCluster(t, d)
	id, _ := c.open(t, echoServer(t), "&acl=127.0.0.1")
	require.Eventually(t, func() bool { return len(c.tunnels(t)) == 1 }, 15*time.Second, 50*time.Millisecond)

	c.move()

	require.Eventually(t, func() bool { ids := c.ids(t); return len(ids) == 1 && ids[0] == id }, 30*time.Second,
		100*time.Millisecond, "once: %v", c.ids(t))
	var port string
	assert.Eventually(t, func() bool {
		list := c.tunnels(t)
		if len(list) != 1 {
			return false
		}
		port = fmt.Sprint(list[0]["lport"])
		return portEchoes(port)
	}, 10*time.Second, 100*time.Millisecond)
	time.Sleep(2 * time.Second) // the first process's late report of the disconnection doesn't take it away
	assert.Equal(t, []string{id}, c.ids(t))
}

// A close is in the database when it is answered: a device process that ends right after doesn't bring the tunnel
// back from what it hadn't shipped yet.
func TestTunnelCloseIsInTheDatabaseWhenAnswered(t *testing.T) {
	d := pgtest.New(t)
	c := newRestoreCluster(t, d)
	id, _ := c.open(t, echoServer(t), "&acl=127.0.0.1")
	require.Eventually(t, func() bool { return len(c.tunnels(t)) == 1 }, 15*time.Second, 50*time.Millisecond)
	code, out := c.a.do(t, http.MethodDelete, "/clients/"+peerClientID+"/tunnels/"+id, c.token, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	var n int
	require.NoError(t, d.Owner.Get(&n, `SELECT coalesce(jsonb_array_length(details->'tunnels'), 0) FROM client_state
		WHERE client_id = $1`, peerClientID))
	assert.Equal(t, 0, n, "the database has the close at once")
}

// A device process that still holds the device from an earlier session doesn't bring back a tunnel closed on the
// process the device was on since.
func TestTunnelClosedOnAnotherNodeStaysClosed(t *testing.T) {
	d := pgtest.New(t)
	c := newRestoreCluster(t, d)
	id, _ := c.open(t, echoServer(t), "&acl=127.0.0.1")
	require.Eventually(t, func() bool { return len(c.tunnels(t)) == 1 }, 15*time.Second, 50*time.Millisecond)
	c.move()
	require.Eventually(t, func() bool { ids := c.ids(t); return len(ids) == 1 && ids[0] == id }, 30*time.Second, 100*time.Millisecond)
	code, out := c.a.do(t, http.MethodDelete, "/clients/"+peerClientID+"/tunnels/"+id, c.token, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])

	c.moveBack()
	time.Sleep(2 * time.Second)
	assert.Empty(t, c.ids(t), "closed on node-c, not back from node-b's cache")
}
