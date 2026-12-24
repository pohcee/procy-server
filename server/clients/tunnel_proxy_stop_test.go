package clients

import (
	"context"
	"crypto/tls"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/share/models"
)

// At every end of an HTTPS proxy tunnel, the proxy stops accepting and closes its connections before the inner
// tunnel's port goes back to the pool: another device's tunnel taking that port is never reached through the proxy.
func TestProxyStopsBeforeItsInnerPortIsReleased(t *testing.T) {
	for _, end := range []string{"disconnect", "terminate", "auto-close"} {
		t.Run(end, func(t *testing.T) {
			env := newPortsEnv(t, publicports.Open, 2)
			env.s.tunnelProxyConfig = &clienttunnel.InternalTunnelProxyConfig{Enabled: true,
				CertFile: "../../testdata/certs/tunnels.rport.test.crt", KeyFile: "../../testdata/certs/tunnels.rport.test.key"}
			type seen struct{ proxyFree, innerFree, connClosed bool }
			at := make(chan seen, 1)
			var mu sync.Mutex
			var conn net.Conn
			env.s.beforeInnerRelease = func(tun *clienttunnel.Tunnel) {
				inner, _ := strconv.Atoi(tun.InternalTunnelProxy.TunnelPort)
				mu.Lock()
				defer mu.Unlock()
				_ = conn.SetReadDeadline(time.Now().Add(time.Second))
				_, err := conn.Read(make([]byte, 1))
				at <- seen{proxyFree: portFree(env.pool[0]), innerFree: portFree(inner), connClosed: err != nil && !isTimeout(err)}
			}
			c := connectedClient(t, "c1")
			ctx, cancel := context.WithCancel(ctxFor(portsOrg))
			defer cancel()
			c.Context = ctx
			require.NoError(t, env.s.repo.Save(ctx, c))
			scheme := "http"
			r := remoteOn(t, env.pool[0], "", func(r *models.Remote) {
				r.Scheme, r.HTTPProxy = &scheme, true
				if end == "auto-close" {
					r.AutoClose = 2 * time.Second
				}
			})
			started, err := env.s.StartClientTunnels(ctx, c, []*models.Remote{r})
			require.NoError(t, err)
			// an open connection to the proxy
			mu.Lock()
			conn, err = tls.Dial("tcp", "127.0.0.1:"+strconv.Itoa(env.pool[0]), &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // the test certificate
			mu.Unlock()
			require.NoError(t, err)
			defer conn.Close()

			switch end {
			case "disconnect":
				cancel()
			case "terminate":
				require.NoError(t, env.s.TerminateTunnel(ctx, c, started[0], true))
			}
			select {
			case got := <-at:
				assert.True(t, got.proxyFree, "the proxy no longer listens")
				assert.True(t, got.connClosed, "its open connection was closed")
				assert.False(t, got.innerFree, "the inner port is still taken")
			case <-time.After(10 * time.Second):
				t.Fatal("the proxy wasn't stopped")
			}
			inner, _ := strconv.Atoi(started[0].InternalTunnelProxy.TunnelPort)
			assert.Eventually(t, func() bool { return portFree(inner) }, 5*time.Second, 10*time.Millisecond, "then the inner port is free")
		})
	}
}

func isTimeout(err error) bool {
	ne, ok := err.(net.Error)
	return ok && ne.Timeout()
}
