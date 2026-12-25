package clients

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/caddy"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// REVIEW3: a device resumes its session (same session id) before the server noticed its old connection is gone: the
// usual reconnect after a network blip. StartClient restores the tunnels while the old connection's tunnels still
// listen (the replaced connection is closed only at the end of StartClient), so restorePort finds the tunnel's own
// port in use: a tunnel on a port a person chose is dropped for good, and one on a port the server chose moves.
func TestReview3ResumedSessionLosesItsFixedPortTunnel(t *testing.T) {
	env, store := restoreEnv(t, publicports.Open, 2, nil)
	conn := func() echoDevice {
		c := test.NewConnMock()
		c.ReturnOk = true
		c.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
		return echoDevice{c}
	}
	ctx1, cancel1 := context.WithCancel(ctxFor(portsOrg))
	defer cancel1()
	req := func() *chshare.ConnectionRequest {
		return &chshare.ConnectionRequest{Name: "c1", Version: "0.6.0", SessionID: "s1"}
	}
	c, err := env.s.StartClient(ctx1, "c1-auth", "c1", conn(), "", false, req(), testLog)
	require.NoError(t, err)
	fixed := remoteOn(t, env.pool[0], "", nil) // a port a person chose
	_, err = env.s.StartClientTunnels(ctx1, c, []*models.Remote{fixed})
	require.NoError(t, err)
	store.mu.Lock()
	store.stored = c
	store.mu.Unlock()

	ctx2, cancel2 := context.WithCancel(ctxFor(portsOrg))
	defer cancel2()
	c2, err := env.s.StartClient(ctx2, "c1-auth", "c1", conn(), "", false, req(), testLog)
	require.NoError(t, err)
	closeAll(t, env.s, c2)
	cancel1() // the old connection ends after StartClient (replaced.Close)
	ports := []string{}
	for _, tun := range c2.GetTunnels() {
		ports = append(ports, tun.LocalPort)
	}
	assert.Contains(t, ports, strconv.Itoa(env.pool[0]), "the tunnel comes back on its port after a resumed session")
}

// ctxCaddy is a caddy API that, like the real one (http.NewRequestWithContext), fails a call with a done context.
type ctxCaddy struct {
	mu      sync.Mutex
	routes  map[string]string // route id -> target port
	deletes int
}

func (c *ctxCaddy) AddRoute(ctx context.Context, nrr *caddy.NewRouteRequest) (*http.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.routes[nrr.RouteID] = nrr.TargetTunnelPort
	return &http.Response{StatusCode: http.StatusOK}, nil
}

func (c *ctxCaddy) DeleteRoute(ctx context.Context, id string) (*http.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deletes++
	delete(c.routes, id)
	return &http.Response{StatusCode: http.StatusOK}, nil
}

// route is the target port of the route of subdomain id (a route id per tunnel: the subdomain, "-", a suffix).
func (c *ctxCaddy) route(id string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for rid, p := range c.routes {
		if rid == id || strings.HasPrefix(rid, id+"-") {
			return p, true
		}
	}
	return "", false
}

// REVIEW3: when the device disconnects, the proxy of a subdomain tunnel is stopped (client context done) and its caddy
// route is removed with c.GetContext() (removeCaddyDownstreamProxy), the very context that just ended: the delete
// fails and the subdomain keeps pointing at the proxy's old port, which goes back to the pool.
func TestReview3SubdomainRouteStaysAfterTheDeviceLeft(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 2)
	env.s.tunnelProxyConfig = &clienttunnel.InternalTunnelProxyConfig{Enabled: true,
		CertFile: "../../testdata/certs/tunnels.rport.test.crt", KeyFile: "../../testdata/certs/tunnels.rport.test.key"}
	cd := &ctxCaddy{routes: map[string]string{}}
	env.s.caddyAPI = cd
	c := connectedClient(t, "c1")
	ctx, cancel := context.WithCancel(ctxFor(portsOrg))
	c.Context = ctx
	require.NoError(t, env.s.repo.Save(ctx, c))
	scheme := "http"
	r := remoteOn(t, env.pool[0], "", func(r *models.Remote) {
		r.Scheme, r.HTTPProxy, r.TunnelURL = &scheme, true, "https://12345678.tunnels.rport.test"
	})
	_, err := env.s.StartClientTunnels(ctx, c, []*models.Remote{r})
	require.NoError(t, err)
	_, ok := cd.route("12345678")
	require.True(t, ok)

	cancel() // the device left
	time.Sleep(300 * time.Millisecond)
	assert.True(t, portFree(env.pool[0]), "the proxy stopped")
	p, ok := cd.route("12345678")
	assert.False(t, ok, "the subdomain still leads to port %s, which is back in the pool", p)
}
