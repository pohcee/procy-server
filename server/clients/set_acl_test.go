package clients

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// from dials a connection to 127.0.0.1:port from the loopback address src.
func from(t *testing.T, src string, port int) net.Conn {
	t.Helper()
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(src)}, Timeout: 2 * time.Second}
	conn, err := d.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	return conn
}

func aclTunnel(t *testing.T, env *portsEnv, acl string) (*clienttunnel.Tunnel, func(string, string) error) {
	t.Helper()
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	tunnels := startTunnels(t, env, c, remoteOn(t, env.pool[0], acl, nil))
	set := func(acl, _ string) error {
		var p *string
		if acl != "" {
			p = &acl
		}
		return env.s.SetTunnelACL(context.Background(), c, tunnels[0], p)
	}
	return tunnels[0], set
}

func TestACLChangeCutsTCP(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 1)
	_, set := aclTunnel(t, env, "127.0.0.2,127.0.0.3")
	two, three := from(t, "127.0.0.2", env.pool[0]), from(t, "127.0.0.3", env.pool[0])
	assertEchoes(t, two)
	assertEchoes(t, three)

	require.NoError(t, set("127.0.0.3", ""))
	assertEnds(t, two)
	assertEchoes(t, three)
	assertEchoes(t, three)
}

func TestACLChangeKeepsAllowed(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 1)
	_, set := aclTunnel(t, env, "127.0.0.2")
	two := from(t, "127.0.0.2", env.pool[0])
	assertEchoes(t, two)
	require.NoError(t, set("127.0.0.0/24,192.0.2.1", ""))
	assertEchoes(t, two)
	require.NoError(t, set("", ""), "no list: everyone")
	assertEchoes(t, two)
}

func TestACLInvalidChangesNothing(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 1)
	tun, set := aclTunnel(t, env, "127.0.0.2")
	two := from(t, "127.0.0.2", env.pool[0])
	assertEchoes(t, two)

	require.Error(t, set("not-an-ip", ""))
	require.NotNil(t, tun.ACL)
	assert.Equal(t, "127.0.0.2", *tun.ACL, "Remote.ACL unchanged")
	assertEchoes(t, two)
	assertEchoes(t, from(t, "127.0.0.2", env.pool[0]))
	assertEnds(t, from(t, "127.0.0.3", env.pool[0])) // the list in force is unchanged: .3 is still refused
}

func TestACLChangeRecorded(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 1)
	w := &endsWriter{}
	rec := tunnelactivity.New(tunnelactivity.Options{Writer: w})
	env.s.SetTunnelActivity(rec)
	_, set := aclTunnel(t, env, "127.0.0.2,127.0.0.3")
	two, three := from(t, "127.0.0.2", env.pool[0]), from(t, "127.0.0.3", env.pool[0])
	assertEchoes(t, two)
	assertEchoes(t, three)
	require.NoError(t, set("127.0.0.3", ""))
	assertEnds(t, two)
	require.Eventually(t, func() bool {
		rec.Flush(context.Background(), false)
		return len(w.ended()) == 1
	}, 2*time.Second, 10*time.Millisecond)
	for _, e := range w.ended() {
		assert.Equal(t, "127.0.0.2", e.SourceIP)
		assert.Equal(t, clienttunnel.EndACLChanged, e.Reason)
		assert.Equal(t, tunnelactivity.StatusAllowed, e.Status)
		assert.EqualValues(t, 5, e.BytesToDevice)
		assert.EqualValues(t, 5, e.BytesToUser)
	}
}

// dialingDevice is a device that connects each channel to the address it names (TCP), as the client does.
type dialingDevice struct{ *test.ConnMock }

func (dialingDevice) OpenChannel(_ string, payload []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	conn, err := net.Dial("tcp", string(payload))
	if err != nil {
		return nil, nil, err
	}
	reqs := make(chan *ssh.Request)
	close(reqs)
	return &pipeChannel{Conn: conn}, reqs, nil
}

// proxyEnv is an HTTP-proxy tunnel to a web server with a websocket echo at /ws, its public list acl.
func proxyEnv(t *testing.T, acl string, mods ...func(r *models.Remote)) (*portsEnv, *clienttunnel.Tunnel, func(acl string) error) {
	t.Helper()
	upgrader := websocket.Upgrader{}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws" {
			ws, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer ws.Close()
			for {
				mt, m, err := ws.ReadMessage()
				if err != nil {
					return
				}
				_ = ws.WriteMessage(mt, m)
			}
		}
		// each request comes through a new connection of the inner tunnel
		w.Header().Set("Connection", "close")
		_, _ = io.WriteString(w, "hello")
	}))
	t.Cleanup(web.Close)
	webPort := web.Listener.Addr().(*net.TCPAddr).Port

	env := newPortsEnv(t, publicports.Open, 2)
	env.s.tunnelProxyConfig = &clienttunnel.InternalTunnelProxyConfig{Enabled: true,
		CertFile: "../../testdata/certs/tunnels.rport.test.crt", KeyFile: "../../testdata/certs/tunnels.rport.test.key"}
	c := connectedClient(t, "c1")
	c.Connection = dialingDevice{test.NewConnMock()}
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	// both ports at random from the pool: the proxy's, then the inner tunnel's
	scheme := "http"
	r := &models.Remote{Protocol: models.ProtocolTCP, RemoteHost: "127.0.0.1", RemotePort: strconv.Itoa(webPort),
		Scheme: &scheme, HTTPProxy: true, ACL: &acl}
	for _, mod := range mods {
		mod(r)
	}
	tunnels := startTunnels(t, env, c, r)
	port, err := strconv.Atoi(tunnels[0].LocalPort)
	require.NoError(t, err)
	env.pool[0] = port // the public port
	require.Eventually(t, func() bool { return !portFree(port) }, 10*time.Second, 10*time.Millisecond)
	return env, tunnels[0], func(acl string) error { return env.s.SetTunnelACL(context.Background(), c, tunnels[0], &acl) }
}

// httpsFrom is an HTTPS client whose connections come from the loopback address src.
func httpsFrom(src string) *http.Client {
	d := &net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(src)}}
	return &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DialContext: d.DialContext,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec // the test certificate
}

func get(t *testing.T, c *http.Client, port int) int {
	t.Helper()
	res, err := c.Get("https://127.0.0.1:" + strconv.Itoa(port) + "/")
	require.NoError(t, err)
	defer res.Body.Close()
	_, _ = io.ReadAll(res.Body)
	return res.StatusCode
}

func TestACLProxyStillWorks(t *testing.T) {
	env, tun, set := proxyEnv(t, "127.0.0.2,127.0.0.3")
	two, three := httpsFrom("127.0.0.2"), httpsFrom("127.0.0.3")
	assert.Equal(t, http.StatusOK, get(t, two, env.pool[0]))

	require.NoError(t, set("127.0.0.3"))
	assert.Equal(t, "127.0.0.3", *tun.ACL)
	assert.Equal(t, http.StatusOK, get(t, three, env.pool[0]), "the proxy still reaches the device")
	assert.Equal(t, http.StatusForbidden, get(t, httpsFrom("127.0.0.2"), env.pool[0]), "the removed address is refused")
	two.CloseIdleConnections()
}

func TestACLProxyWebsocketCut(t *testing.T) {
	env, _, set := proxyEnv(t, "127.0.0.2,127.0.0.3")
	dial := func(src string) *websocket.Conn {
		d := websocket.Dialer{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // the test certificate
			NetDial: (&net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(src)}}).Dial}
		ws, res, err := d.Dial("wss://127.0.0.1:"+strconv.Itoa(env.pool[0])+"/ws", nil)
		require.NoError(t, err)
		res.Body.Close()
		t.Cleanup(func() { ws.Close() })
		require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte("hi")))
		require.NoError(t, ws.SetReadDeadline(time.Now().Add(2*time.Second)))
		_, m, err := ws.ReadMessage()
		require.NoError(t, err)
		require.Equal(t, "hi", string(m))
		return ws
	}
	two, three := dial("127.0.0.2"), dial("127.0.0.3")

	require.NoError(t, set("127.0.0.3"))
	require.NoError(t, two.SetReadDeadline(time.Now().Add(time.Second)))
	_, _, err := two.ReadMessage()
	require.Error(t, err)
	var ne net.Error
	assert.False(t, assertTimeout(err, &ne), "ended, not timed out: %v", err)

	require.NoError(t, three.WriteMessage(websocket.TextMessage, []byte("still")))
	require.NoError(t, three.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, m, err := three.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, "still", string(m))
}

func assertTimeout(err error, ne *net.Error) bool {
	if e, ok := err.(net.Error); ok {
		*ne = e
		return e.Timeout()
	}
	return false
}

// The password of a tunnel's web page stays out of the log, also at the debug level.
func TestTunnelPasswordIsNotLogged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	out := logger.NewLogOutput(path)
	require.NoError(t, out.Start())
	old := testLog
	testLog = logger.NewLogger("server", out, logger.LogLevelDebug)
	t.Cleanup(func() { testLog = old; out.Shutdown() })

	env, tunnel, _ := proxyEnv(t, "127.0.0.1", func(r *models.Remote) {
		r.AuthUser, r.AuthPassword = "alice", "s3cret-page-pw"
	})
	require.Equal(t, "s3cret-page-pw", tunnel.Remote.AuthPassword)
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(b), "with proxy on 0.0.0.0:"+strconv.Itoa(env.pool[0]), "the debug log was read")
	assert.NotContains(t, string(b), "s3cret-page-pw")
}
