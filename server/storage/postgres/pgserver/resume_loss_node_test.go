package pgserver

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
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
	// rate, when set, slows each direction of every connection to this many bytes per second; a queue of
	// lossQueue bytes fills before the sender's writes wait, as in a slow line's buffers
	rate atomic.Int64
	// up counts the bytes from the device, down those to it
	up, down atomic.Int64

	mu    sync.Mutex
	pairs []*lossPair
}

type lossPair struct {
	in, out net.Conn
	frozen  atomic.Bool
	proxy   *lossProxy
}

// lossQueue is what a slow line holds before the sender has to wait.
const lossQueue = 48 << 10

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
			pair := &lossPair{in: in, out: out, proxy: p}
			p.mu.Lock()
			p.pairs = append(p.pairs, pair)
			p.mu.Unlock()
			go pair.pipe(out, in, &p.up)
			go pair.pipe(in, out, &p.down)
		}
	}()
	return p
}

func (p *lossPair) pipe(dst, src net.Conn, count *atomic.Int64) {
	const piece = 1 << 10
	queue := make(chan []byte, lossQueue/piece)
	go func() {
		defer close(queue)
		for {
			buf := make([]byte, piece)
			n, err := src.Read(buf)
			if n > 0 {
				queue <- buf[:n]
			}
			if err != nil {
				return
			}
		}
	}()
	defer dst.Close()
	for b := range queue {
		for p.frozen.Load() {
			time.Sleep(10 * time.Millisecond) // held: neither side learns anything
		}
		if r := p.proxy.rate.Load(); r > 0 {
			time.Sleep(time.Duration(int64(len(b)) * int64(time.Second) / r))
		}
		if _, err := dst.Write(b); err != nil {
			return
		}
		count.Add(int64(len(b)))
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
			frozen := time.Now()
			select {
			case <-s.Detached():
			case <-time.After(60 * time.Second):
				t.Fatalf("procy's stream wasn't paused (controls %v)", raw.controls())
			}
			took := time.Since(frozen)
			t.Logf("from the freeze to the pause: %s", took.Round(100*time.Millisecond))
			assert.Less(t, took, 30*time.Second, "noticed in about 20 s")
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

// openThrough opens a resumable connection to target through a's /ws/connect, as procy does.
func openThrough(t *testing.T, a *nodeFixture, token, target string) (*session.Stream, *resumeWS) {
	t.Helper()
	key, err := session.LoadOrCreateKey(t.TempDir() + "/k")
	require.NoError(t, err)
	var ws *websocket.Conn
	var answer map[string]any
	require.Eventually(t, func() bool {
		ws, answer = personDial(t, a, token, target, key, "")
		return ws != nil && answer["resume"] != nil
	}, 20*time.Second, 500*time.Millisecond, "a resumable connection")
	t.Cleanup(func() { ws.Close() })
	raw := &resumeWS{ws: ws}
	deviceKey, _ := answer["device_key"].(string)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := session.Dial(ctx, raw, session.DialOptions{Key: key, PeerKey: deviceKey, ALPN: session.ALPNPerson,
		Hello: session.Hello{Target: target}, Resume: true})
	require.NoError(t, err)
	s, ok := conn.(*session.Stream)
	require.True(t, ok, "resumable")
	t.Cleanup(s.Abort)
	return s, raw
}

// bulkServer reads everything from each connection (sink), or sends to it without end (source).
func bulkServer(t *testing.T, source bool) string {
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
			go func() {
				defer c.Close()
				if source {
					buf := make([]byte, 4<<10)
					for {
						if _, err := c.Write(buf); err != nil {
							return
						}
					}
				}
				_, _ = io.Copy(io.Discard, c)
			}()
		}
	}()
	return l.Addr().String()
}

// A line of 2.5 KB/s, busy with bulk data one way for over a minute, stays up: each side sends the other something
// every few seconds, also while its ping's answer waits behind the data and while it receives. Neither the server
// nor the device takes it as lost: no pause, no new connection of the device.
func TestSlowDeviceLinkStaysUp(t *testing.T) {
	const rate, span = 2500, 65 * time.Second
	for name, toDevice := range map[string]bool{"to the device": true, "from the device": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, admin, listens := lossCluster(t, 1)
			proxy := newLossProxy(t, listens...)
			connectClient(t, proxy.addr)
			require.Eventually(t, func() bool { return clientState(t, a, admin) == "connected" }, 20*time.Second, 100*time.Millisecond)
			s, raw := openThrough(t, a, admin, bulkServer(t, !toDevice))

			proxy.rate.Store(rate)
			up, down := proxy.up.Load(), proxy.down.Load()
			stop := make(chan struct{})
			go func() {
				buf := make([]byte, 4<<10)
				for {
					select {
					case <-stop:
						return
					default:
					}
					var err error
					if toDevice {
						_, err = s.Write(buf)
					} else {
						_, err = s.Read(buf)
					}
					if err != nil {
						return
					}
				}
			}()
			deadline := time.Now().Add(span)
			for time.Now().Before(deadline) {
				select {
				case <-s.Detached():
					t.Fatalf("paused after %s: %v", span-time.Until(deadline), raw.controls())
				case <-s.Done():
					t.Fatalf("ended after %s: %v", span-time.Until(deadline), s.Err())
				case <-time.After(500 * time.Millisecond):
				}
			}
			close(stop)
			assert.Equal(t, int32(1), proxy.n.Load(), "the device didn't connect again")
			assert.Empty(t, raw.controls(), "no pause")
			moved := proxy.down.Load() - down
			if !toDevice {
				moved = proxy.up.Load() - up
			}
			t.Logf("%s: %d KiB of data's direction, %d B up, %d B down in %s", name, moved>>10,
				proxy.up.Load()-up, proxy.down.Load()-down, span)
			assert.Greater(t, moved, int64(rate)*int64(span/time.Second)*3/4, "the line was busy")
		})
	}
}

// The bytes each way for one idle attached resumable connection, and with none (MEASURE=1).
func TestResumeIdleCost(t *testing.T) {
	if os.Getenv("MEASURE") == "" {
		t.Skip("MEASURE=1")
	}
	a, admin, listens := lossCluster(t, 1)
	proxy := newLossProxy(t, listens...)
	connectClient(t, proxy.addr)
	require.Eventually(t, func() bool { return clientState(t, a, admin) == "connected" }, 20*time.Second, 100*time.Millisecond)
	measure := func(what string) {
		time.Sleep(3 * time.Second)
		up, down := proxy.up.Load(), proxy.down.Load()
		time.Sleep(time.Minute)
		t.Logf("%s: %d bytes from the device, %d to it, per minute", what, proxy.up.Load()-up, proxy.down.Load()-down)
	}
	measure("nothing attached")
	target, _ := closingEcho(t)
	s, _ := openThrough(t, a, admin, target)
	echoes(t, s, "x")
	measure("one idle resumable connection attached")
}
