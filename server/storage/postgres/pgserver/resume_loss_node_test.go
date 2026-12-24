package pgserver

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/peer"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// lossProxy is the network between a device and the server's nodes. The first connection goes to the first
// backend, each later one to the next (the last one stays). Its connections can go silent (no end either side sees)
// or be cut (a reset).
type lossProxy struct {
	addr     string
	backends []string
	n        atomic.Int32

	mu    sync.Mutex
	pairs []*lossPair
}

type lossPair struct {
	in, out net.Conn
	frozen  atomic.Bool
}

func newLossProxy(t *testing.T, backends ...string) *lossProxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	p := &lossProxy{addr: l.Addr().String(), backends: backends}
	t.Cleanup(func() {
		l.Close()
		p.cut()
	})
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			i := min(int(p.n.Add(1))-1, len(p.backends)-1)
			out, err := net.Dial("tcp", p.backends[i])
			if err != nil {
				in.Close()
				continue
			}
			pair := &lossPair{in: in, out: out}
			p.mu.Lock()
			p.pairs = append(p.pairs, pair)
			p.mu.Unlock()
			go pair.pipe(out, in)
			go pair.pipe(in, out)
		}
	}()
	return p
}

func (p *lossPair) pipe(dst, src net.Conn) {
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		for n > 0 && p.frozen.Load() {
			time.Sleep(10 * time.Millisecond) // swallowed: neither side learns anything
		}
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			_ = dst.Close()
			return
		}
	}
}

// freeze silences the connections made so far; later ones pass.
func (p *lossProxy) freeze() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.pairs {
		c.frozen.Store(true)
	}
}

// cut resets the connections made so far, both sides.
func (p *lossProxy) cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.pairs {
		for _, nc := range []net.Conn{c.in, c.out} {
			if tc, ok := nc.(*net.TCPConn); ok {
				_ = tc.SetLinger(0)
			}
			_ = nc.Close()
		}
	}
	p.pairs = nil
}

// lossCluster is a database with admin and a client credential, an api process A, and device processes on the
// given listeners (with [connect] resume on everywhere).
func lossCluster(t *testing.T, devices int) (a *nodeFixture, admin string, listens []string) {
	t.Helper()
	d := pgtest.New(t)
	ctx := tenant.WithID(context.Background(), tenant.Default)
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, peerAdmin, testPassword, []string{"Administrators"}))
	_, err := pgclientauth.New(d.App).Add(ctx, &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)
	resume := "[connect]\n  resume = true\n"
	if devices == 0 { // one process, everything
		listen := freeAddr(t)
		a = startNodeOn(t, d, nodeSettings{role: "all", listen: listen, extra: resume})
		return a, a.login(t, peerAdmin), []string{listen}
	}
	certs := newPeerCerts(t)
	a = startNodeOn(t, d, nodeSettings{nodeID: "node-a", extra: resume, cluster: certs.cluster(t, "node-a", "", peer.RoleAPI)})
	for i := range devices {
		node := []string{"node-b", "node-c"}[i]
		listen := freeAddr(t)
		startNodeOn(t, d, nodeSettings{nodeID: node, role: "device", listen: listen, extra: resume,
			cluster: certs.cluster(t, node, freeAddr(t), peer.RoleDevice)})
		listens = append(listens, listen)
	}
	return a, a.login(t, peerAdmin), listens
}

// personDial opens a connection through a's /ws/connect (resume_of set: /ws/resume) and reads the answer; nil when
// it wasn't ok.
func personDial(t *testing.T, a *nodeFixture, token, target string, key session.Key, resumeOf string) (*websocket.Conn, map[string]any) {
	t.Helper()
	host, port, err := net.SplitHostPort(target)
	require.NoError(t, err)
	q := url.Values{"client_id": {peerClientID}, "host": {host}, "port": {port}, "key": {key.Fingerprint()}}
	path := "/ws/connect?"
	if resumeOf != "" {
		q.Set("resume_of", resumeOf)
		path = "/ws/resume?"
	}
	c, res, err := websocket.DefaultDialer.Dial(strings.Replace(a.base, "http://", "ws://", 1)+path+q.Encode(),
		http.Header{"Authorization": {"Bearer " + token}})
	if res != nil {
		res.Body.Close()
	}
	if err != nil {
		return nil, map[string]any{"error": err.Error()}
	}
	_ = c.SetReadDeadline(time.Now().Add(15 * time.Second))
	m := map[string]any{}
	if err := c.ReadJSON(&m); err != nil || m["ok"] != true {
		c.Close()
		return nil, m
	}
	_ = c.SetReadDeadline(time.Time{})
	return c, m
}

func echoes(t *testing.T, c io.ReadWriter, msg string) {
	t.Helper()
	_, err := c.Write([]byte(msg))
	require.NoError(t, err)
	got := make([]byte, len(msg))
	_, err = io.ReadFull(c, got)
	require.NoError(t, err)
	require.Equal(t, msg, string(got))
}

// The device's connection goes silent (no reset, no end) during a resumable connection. The device connects again
// (to the same node, or to another), the server takes the new connection for the old one, procy's stream gets a
// pause, and procy continues it through the new connection.
func TestSilentDeviceConnectionPausesAndResumes(t *testing.T) {
	for name, devices := range map[string]int{"one node": 1, "two nodes": 2} {
		t.Run(name, func(t *testing.T) {
			a, admin, listens := lossCluster(t, devices)
			proxy := newLossProxy(t, listens...)
			connectClient(t, proxy.addr)
			require.Eventually(t, func() bool { return clientState(t, a, admin) == "connected" }, 20*time.Second, 100*time.Millisecond)

			target, _ := closingEcho(t)
			key, err := session.LoadOrCreateKey(t.TempDir() + "/k")
			require.NoError(t, err)
			var ws *websocket.Conn
			var answer map[string]any
			require.Eventually(t, func() bool {
				ws, answer = personDial(t, a, admin, target, key, "")
				return ws != nil && answer["resume"] != nil
			}, 20*time.Second, 500*time.Millisecond, "a resumable connection")
			defer ws.Close()
			raw := &resumeWS{ws: ws}
			deviceKey, _ := answer["device_key"].(string)
			opts := session.DialOptions{Key: key, PeerKey: deviceKey, ALPN: session.ALPNPerson,
				Hello: session.Hello{Target: target}, Resume: true}
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			conn, err := session.Dial(ctx, raw, opts)
			require.NoError(t, err)
			s, ok := conn.(*session.Stream)
			require.True(t, ok, "resumable")
			defer s.Close()
			echoes(t, s, "before")

			proxy.freeze()
			select {
			case <-s.Detached():
			case <-time.After(60 * time.Second):
				t.Fatalf("procy's stream wasn't paused (controls %v)", raw.controls())
			}
			controls := raw.controls()
			require.NotEmpty(t, controls)
			assert.True(t, strings.HasPrefix(controls[len(controls)-1], "pause device_reconnecting "), "a pause, not an end: %v", controls)

			connID, _ := answer["connection_id"].(string)
			require.Eventually(t, func() bool {
				c, ans := personDial(t, a, admin, target, key, connID)
				if c == nil {
					t.Logf("attach: %v", ans)
					return false
				}
				if err := s.Reattach(ctx, &resumeWS{ws: c}, opts); err != nil {
					t.Logf("reattach: %v", err)
					return false
				}
				return true
			}, 45*time.Second, time.Second, "procy continues the stream through the device's new connection")
			echoes(t, s, "after")
		})
	}
}

// A device that can't resume, whose connection is cut (a reset): procy is told the connection through the device
// broke (end device_offline, as at a restart of the device), not a clean end. A target that ends is a clean end.
func TestCutDeviceConnectionWithoutResume(t *testing.T) {
	for name, devices := range map[string]int{"one process": 0, "api and device processes": 1} {
		t.Run(name, func(t *testing.T) {
			a, admin, listens := lossCluster(t, devices)
			proxy := newLossProxy(t, listens...)
			connectClientConfig(t, proxy.addr, func(c *clientconfig.Config) { c.Connections.Resume = false })
			require.Eventually(t, func() bool { return clientState(t, a, admin) == "connected" }, 20*time.Second, 100*time.Millisecond)
			key, err := session.LoadOrCreateKey(t.TempDir() + "/k")
			require.NoError(t, err)
			dial := func(target string) (session.Conn, *resumeWS) {
				var ws *websocket.Conn
				var answer map[string]any
				require.Eventually(t, func() bool {
					ws, answer = personDial(t, a, admin, target, key, "")
					return ws != nil
				}, 20*time.Second, 500*time.Millisecond)
				t.Cleanup(func() { ws.Close() })
				assert.Nil(t, answer["resume"], "the device can't resume")
				deviceKey, _ := answer["device_key"].(string)
				raw := &resumeWS{ws: ws}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				conn, err := session.Dial(ctx, raw, session.DialOptions{Key: key, PeerKey: deviceKey, ALPN: session.ALPNPerson,
					Hello: session.Hello{Target: target}})
				require.NoError(t, err)
				return conn, raw
			}

			// a target that ends: a clean end
			bye := byeServer(t)
			conn, raw := dial(bye)
			got, err := io.ReadAll(conn)
			require.NoError(t, err, "controls %v", raw.controls())
			assert.Equal(t, "bye", string(got))

			target, _ := closingEcho(t)
			conn, raw = dial(target)
			echoes(t, conn, "before")
			proxy.cut()
			errc := make(chan error, 1)
			go func() {
				_, err := io.ReadAll(conn)
				errc <- err
			}()
			select {
			case err := <-errc:
				assert.Error(t, err, "not a clean end")
			case <-time.After(20 * time.Second):
				t.Fatal("procy wasn't told")
			}
			var ends []string
			for _, c := range raw.controls() {
				if strings.HasPrefix(c, "end ") || c == "eof" {
					ends = append(ends, c)
				}
			}
			require.Len(t, ends, 1, "controls %v", raw.controls())
			assert.True(t, strings.HasPrefix(ends[0], "end device_offline "), ends[0])
		})
	}
}

// byeServer sends "bye" to each connection and closes it.
func byeServer(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("bye"))
			_ = c.Close()
		}
	}()
	return l.Addr().String()
}
