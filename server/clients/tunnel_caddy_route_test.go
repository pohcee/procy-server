package clients

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/caddy"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/share/models"
)

// fakeCaddy is caddy's admin API on a unix socket, as the server's caddy client reaches it: it adds a route (PUT) and
// deletes one by its id (DELETE /id/ID; 404 when it has none). While failing it answers each delete with 500; while
// stalled it answers a delete only when the request's context ends.
type fakeCaddy struct {
	mu      sync.Mutex
	routes  map[string]string // route id -> the host:port it leads to
	failing atomic.Bool
	stalled atomic.Bool
}

func newFakeCaddy(t *testing.T) (*fakeCaddy, caddy.API) {
	t.Helper()
	dir, err := os.MkdirTemp("", "cdy")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "admin.sock")
	l, err := net.Listen("unix", sock)
	require.NoError(t, err)
	f := &fakeCaddy{routes: map[string]string{}}
	srv := &http.Server{Handler: f, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return f, caddy.NewAPIClient(sock)
}

func (f *fakeCaddy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPut && r.URL.Path == caddy.NewRoutePath:
		var route struct {
			ID     string `json:"@id"`
			Handle []struct {
				Routes []struct {
					Handle []struct {
						Upstreams []struct {
							Dial string `json:"dial"`
						} `json:"upstreams"`
					} `json:"handle"`
				} `json:"routes"`
			} `json:"handle"`
		}
		if err := json.NewDecoder(r.Body).Decode(&route); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, ok := f.routes[route.ID]; ok {
			http.Error(w, "duplicate ID", http.StatusBadRequest) // as caddy
			return
		}
		f.routes[route.ID] = route.Handle[0].Routes[0].Handle[0].Upstreams[0].Dial
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/id/"):
		if f.stalled.Load() {
			<-r.Context().Done()
			return
		}
		if f.failing.Load() {
			http.Error(w, "caddy is busy", http.StatusInternalServerError)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/id/")
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, ok := f.routes[id]; !ok {
			http.Error(w, "unknown object ID", http.StatusNotFound)
			return
		}
		delete(f.routes, id)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

// leadsTo are the targets of the routes of subdomain.
func (f *fakeCaddy) leadsTo(subdomain string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for id, dial := range f.routes {
		if strings.HasPrefix(id, subdomain+"-") {
			out = append(out, dial)
		}
	}
	return out
}

// subdomainEnv is a ports env whose tunnels have HTTPS proxies and caddy routes, through a fake caddy.
func subdomainEnv(t *testing.T, nPorts int) (*portsEnv, *fakeCaddy) {
	t.Helper()
	env := newPortsEnv(t, publicports.Open, nPorts)
	env.s.tunnelProxyConfig = &clienttunnel.InternalTunnelProxyConfig{Enabled: true,
		CertFile: "../../testdata/certs/tunnels.rport.test.crt", KeyFile: "../../testdata/certs/tunnels.rport.test.key"}
	f, api := newFakeCaddy(t)
	env.s.caddyAPI = api
	env.s.caddyRetryEvery = 50 * time.Millisecond
	return env, f
}

// startSubdomainTunnel starts a tunnel of subdomain 12345678 on a free port of the pool (returned) for a new connected
// client id whose context ends with the returned cancel (the device leaves). At the test's end the device leaves, and its route
// is gone before the fake caddy stops.
func startSubdomainTunnel(t *testing.T, env *portsEnv, f *fakeCaddy, id string) (context.CancelFunc, int) {
	t.Helper()
	port := 0
	for _, p := range env.pool {
		if !portBusy(env, p) && portFree(p) {
			port = p
			break
		}
	}
	require.NotZero(t, port, "a free port")
	c := connectedClient(t, id)
	ctx, cancel := context.WithCancel(ctxFor(portsOrg))
	t.Cleanup(func() {
		cancel()
		assert.Eventually(t, func() bool { return len(f.leadsTo("12345678")) == 0 }, 15*time.Second, 10*time.Millisecond)
	})
	c.Context = ctx
	require.NoError(t, env.s.repo.Save(ctx, c))
	scheme := "http"
	r := remoteOn(t, port, "", func(r *models.Remote) {
		r.Scheme, r.HTTPProxy, r.TunnelURL = &scheme, true, "https://12345678.tunnels.rport.test"
	})
	_, err := env.s.StartClientTunnels(ctx, c, []*models.Remote{r})
	require.NoError(t, err)
	return cancel, port
}

func portBusy(env *portsEnv, port int) bool {
	_ = env.s.portDistributor.Refresh()
	return env.s.portDistributor.IsPortBusy(models.ProtocolTCP, port)
}

// When the device leaves, its tunnel's route is removed although the client's context has ended.
func TestSubdomainRouteGoesWhenTheDeviceLeaves(t *testing.T) {
	env, f := subdomainEnv(t, 2)
	leave, port := startSubdomainTunnel(t, env, f, "c1")
	require.Len(t, f.leadsTo("12345678"), 1)
	leave()
	require.Eventually(t, func() bool { return len(f.leadsTo("12345678")) == 0 }, 5*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return !portBusy(env, port) }, 5*time.Second, 10*time.Millisecond,
		"the port is back once the route is gone")
}

// The end of an older tunnel of a subdomain leaves the route of the newer one.
func TestOldTunnelLeavesTheNewRouteOfItsSubdomain(t *testing.T) {
	env, f := subdomainEnv(t, 4)
	leaveOld, _ := startSubdomainTunnel(t, env, f, "c1")
	_, newPort := startSubdomainTunnel(t, env, f, "c2")
	require.Len(t, f.leadsTo("12345678"), 2)
	leaveOld()
	require.Eventually(t, func() bool { return len(f.leadsTo("12345678")) == 1 }, 5*time.Second, 10*time.Millisecond)
	time.Sleep(100 * time.Millisecond)
	routes := f.leadsTo("12345678")
	require.Len(t, routes, 1)
	assert.True(t, strings.HasSuffix(routes[0], ":"+strconv.Itoa(newPort)), "the newer tunnel's route stays: %v", routes)
}

// While caddy can't remove the route of a tunnel that ended, the proxy's port is not given to another tunnel; the
// removal is tried again, and the port is back once the route is gone. A delete that caddy doesn't answer is given up
// after a while, not waited for forever.
func TestPortHeldUntilTheRouteIsGone(t *testing.T) {
	for _, how := range []string{"failing", "stalled"} {
		t.Run(how, func(t *testing.T) {
			env, f := subdomainEnv(t, 2)
			if how == "failing" {
				f.failing.Store(true)
			} else {
				f.stalled.Store(true)
			}
			leave, port := startSubdomainTunnel(t, env, f, "c1")
			leave()
			wait := 300 * time.Millisecond
			if how == "stalled" {
				wait = caddyCallFor + 500*time.Millisecond
			}
			time.Sleep(wait)
			assert.Len(t, f.leadsTo("12345678"), 1, "caddy still has the route")
			assert.True(t, portBusy(env, port), "the port stays taken while the route leads to it")
			for {
				p, err := env.s.portDistributor.GetRandomPort(models.ProtocolTCP)
				if err != nil {
					break
				}
				assert.NotEqual(t, port, p, "the held port isn't given out")
			}

			f.failing.Store(false)
			f.stalled.Store(false)
			require.Eventually(t, func() bool { return len(f.leadsTo("12345678")) == 0 }, 15*time.Second, 10*time.Millisecond)
			require.Eventually(t, func() bool { return !portBusy(env, port) }, 5*time.Second, 10*time.Millisecond)
		})
	}
}
