package chclient

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/test"
)

// pathProxy is a TCP proxy between the client and the server whose connections can freeze, as a middlebox that
// silently stops forwarding (no RST, no FIN), or be throttled.
type pathProxy struct {
	addr string
	mu   sync.Mutex
	legs []*proxyLeg
	// upBytes counts bytes client → server, downBytes server → client, over every connection.
	upBytes, downBytes atomic.Int64
	// bytesPerSecond, if set, throttles each direction of new connections.
	upRate, downRate int64
}

type proxyLeg struct {
	frozen     atomic.Bool
	a, b       net.Conn
	closedOnce sync.Once
}

func (l *proxyLeg) close() {
	l.closedOnce.Do(func() { l.a.Close(); l.b.Close() })
}

func newPathProxy(t *testing.T, upstream string, upRate, downRate int64) *pathProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	p := &pathProxy{addr: ln.Addr().String(), upRate: upRate, downRate: downRate}
	go func() {
		for {
			a, err := ln.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", upstream)
			if err != nil {
				a.Close()
				continue
			}
			leg := &proxyLeg{a: a, b: b}
			p.mu.Lock()
			p.legs = append(p.legs, leg)
			p.mu.Unlock()
			go p.pipe(leg, b, a, &p.upBytes, p.upRate)
			go p.pipe(leg, a, b, &p.downBytes, p.downRate)
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, l := range p.legs {
			l.close()
		}
	})
	return p
}

// pipe copies src to dst in small pieces; while the leg is frozen it neither reads nor writes, so the kernel's
// buffers fill and both ends see silence.
func (p *pathProxy) pipe(leg *proxyLeg, dst, src net.Conn, count *atomic.Int64, rate int64) {
	defer leg.close()
	buf := make([]byte, 4096)
	start := time.Now()
	var sent int64
	for {
		for leg.frozen.Load() {
			time.Sleep(10 * time.Millisecond)
		}
		n, err := src.Read(buf)
		for leg.frozen.Load() {
			time.Sleep(10 * time.Millisecond)
		}
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
			count.Add(int64(n))
			sent += int64(n)
			if rate > 0 {
				if ahead := time.Duration(sent*int64(time.Second)/rate) - time.Since(start); ahead > 0 {
					time.Sleep(ahead)
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// freeze freezes every connection made so far; new ones pass.
func (p *pathProxy) freeze() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, l := range p.legs {
		l.frozen.Store(true)
	}
}

// livenessServer is a server that takes the client's connections, routes attachments, and answers pings and held
// requests. conns gets each new SSH connection after its connection request.
type livenessServer struct {
	conns chan ssh.Conn
	pings atomic.Int32
}

func newLivenessServer(t *testing.T) (*livenessServer, string) {
	t.Helper()
	key, err := chshare.GenerateKey("test")
	require.NoError(t, err)
	private, err := ssh.ParsePrivateKey(key)
	require.NoError(t, err)
	conf := &ssh.ServerConfig{NoClientAuth: true}
	conf.AddHostKey(private)
	s := &livenessServer{conns: make(chan ssh.Conn, 8)}
	up := websocket.Upgrader{ReadBufferSize: 64 << 10, WriteBufferSize: 64 << 10}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		conn, chans, reqs, err := ssh.NewServerConn(chshare.NewWebSocketConn(ws), conf)
		if err != nil {
			return
		}
		defer conn.Close()
		go func() {
			for ch := range chans {
				_ = ch.Reject(ssh.Prohibited, "test server")
			}
		}()
		for req := range reqs {
			switch req.Type {
			case "new_connection":
				_ = req.Reply(true, []byte("[]"))
				caps, _ := json.Marshal(models.Capabilities{ResumeVersion: session.ResumeVersion})
				go func() {
					_, _, _ = conn.SendRequest(comm.RequestTypePutCapabilities, true, caps)
					s.conns <- conn
				}()
			case comm.RequestTypePing:
				s.pings.Add(1)
				_ = req.Reply(true, nil)
			case session.HeldRequest:
				_ = req.Reply(true, []byte(`{"drops":[]}`))
			default:
				if req.WantReply {
					_ = req.Reply(false, nil)
				}
			}
		}
	}))
	t.Cleanup(ts.Close)
	return s, ts.Listener.Addr().String()
}

func (s *livenessServer) next(t *testing.T) ssh.Conn {
	t.Helper()
	select {
	case c := <-s.conns:
		return c
	case <-time.After(30 * time.Second):
		t.Fatal("the client didn't connect")
		return nil
	}
}

// livenessClient runs a client with resuming on through the real connection loop.
func livenessClient(t *testing.T, server string, keepAlive time.Duration) *Client {
	t.Helper()
	config := ClientConfigHolder{Config: &clientconfig.Config{
		Client: clientconfig.ClientConfig{Server: "http://" + server, DataDir: t.TempDir(), ID: "dev"},
		Connection: clientconfig.ConnectionConfig{KeepAlive: keepAlive, KeepAliveTimeout: 30 * time.Second,
			MaxRetryCount: -1, MaxRetryInterval: time.Minute},
		RemoteCommands: clientconfig.CommandsConfig{Order: allowDenyOrder},
		Logging:        clientconfig.LogConfig{LogOutput: logger.LogOutput{File: discardLog()}, LogLevel: logger.LogLevelDebug},
	}}
	require.NoError(t, config.ParseAndValidate(true))
	c, err := NewClient(&config, test.NewFileAPIMock())
	require.NoError(t, err)
	require.NotNil(t, c.resume.holder)
	ctx, cancel := context.WithCancel(context.Background())
	go c.connectionLoop(ctx, false)
	go c.heldLoop(ctx)
	if keepAlive > 0 {
		go c.keepAliveLoop(ctx)
	}
	t.Cleanup(func() { cancel(); _ = c.Close() })
	return c
}

// openResumable is the person's resumable connection to target over the server's conn.
func openResumable(t *testing.T, c *Client, conn ssh.Conn, person session.Key, target, id string) *session.Stream {
	t.Helper()
	req := channelRequest(target, person.Fingerprint())
	req.ConnectionID, req.Resume = id, true
	data, _ := json.Marshal(req)
	ch, reqs, err := conn.OpenChannel(session.ChannelType, data)
	require.NoError(t, err)
	go ssh.DiscardRequests(reqs)
	s, err := session.Dial(context.Background(), keepOpen{ch}, session.DialOptions{Key: person,
		PeerKey: c.deviceKey.Fingerprint(), ALPN: session.ALPNPerson, Hello: session.Hello{Target: target}, Resume: true})
	require.NoError(t, err)
	stream, ok := s.(*session.Stream)
	require.True(t, ok, "not resumable")
	t.Cleanup(stream.Abort)
	return stream
}

// waitHeld is how long until the client holds a stream: it noticed that its path is gone.
func waitHeld(t *testing.T, c *Client, within time.Duration) time.Duration {
	t.Helper()
	start := time.Now()
	for !c.holdingStreams() {
		if time.Since(start) > within {
			t.Fatalf("the client didn't notice the dead connection within %s", within)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return time.Since(start)
}

// F1: a path that freezes without RST or FIN while a person's resumable connection is open is noticed in about
// 20 s, and the connection continues through a new one.
func TestResumeNoticesFrozenPath(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 30 s")
	}
	target := newHoldTarget(t)
	srv, addr := newLivenessServer(t)
	proxy := newPathProxy(t, addr, 0, 0)
	c := livenessClient(t, proxy.addr, 3*time.Minute)
	conn := srv.next(t)
	person := personKey(t)
	s := openResumable(t, c, conn, person, target.addr, "c1")
	echo(t, s, []byte("before"))

	proxy.freeze()
	took := waitHeld(t, c, 35*time.Second)
	t.Logf("from the freeze to the stream held: %s", took.Round(100*time.Millisecond))
	require.Less(t, took, 26*time.Second)
	require.Equal(t, int32(0), target.closed.Load())

	// the client connects again through a new path, while the server still has the old connection
	conn2 := srv.next(t)
	req := channelRequest(target.addr, person.Fingerprint())
	req.ConnectionID, req.ResumeOf = "c2", "c1"
	data, _ := json.Marshal(req)
	ch, reqs, err := conn2.OpenChannel(session.ChannelType, data)
	require.NoError(t, err)
	go ssh.DiscardRequests(reqs)
	require.NoError(t, s.Reattach(context.Background(), keepOpen{ch}, session.DialOptions{Key: person,
		PeerKey: c.deviceKey.Fingerprint(), ALPN: session.ALPNPerson, Hello: session.Hello{Target: target.addr}}))
	echo(t, s, []byte("after"))

	// and again on the new connection: every connection is watched
	proxy.freeze()
	took = waitHeld(t, c, 35*time.Second)
	t.Logf("second freeze to held: %s", took.Round(100*time.Millisecond))
	require.Less(t, took, 26*time.Second)
	require.Equal(t, int32(0), target.closed.Load())
}

// Upload only over a slow line: the client sends a lot, the server little, and a ping's answer may wait behind the
// data. As long as bytes arrive, the connection is alive.
func TestResumeSlowUploadIsAlive(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 45 s")
	}
	srv, addr := newLivenessServer(t)
	// 16 KiB/s up, nothing slowed down: a ping waits behind seconds of data queued in the client and the kernel;
	// what the server sends back is little (window adjustments, the person's acknowledgements)
	proxy := newPathProxy(t, addr, 16<<10, 0)
	c := livenessClient(t, proxy.addr, 3*time.Minute)
	conn := srv.next(t)
	person := personKey(t)

	// the target sends a lot (device → person, the upload), and reads nothing back
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	go func() {
		tc, err := l.Accept()
		if err != nil {
			return
		}
		defer tc.Close()
		buf := make([]byte, 32<<10)
		for {
			if _, err := tc.Write(buf); err != nil {
				return
			}
		}
	}()
	s := openResumable(t, c, conn, person, l.Addr().String(), "c1")
	var got atomic.Int64
	go func() {
		n, _ := io.Copy(io.Discard, s)
		got.Add(n)
	}()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		require.False(t, c.holdingStreams(), "a slow, live link was taken as dead after %s",
			45*time.Second-time.Until(deadline))
		time.Sleep(200 * time.Millisecond)
	}
	t.Logf("up %d KiB, down %d KiB, %d pings answered in 45 s", proxy.upBytes.Load()>>10, proxy.downBytes.Load()>>10,
		srv.pings.Load())
	require.Positive(t, srv.pings.Load(), "no ping got through")
}

// The extra bytes the liveness check costs while a resumable connection is attached and idle, and that nothing is
// sent without one (MEASURE=1).
func TestResumeLivenessCost(t *testing.T) {
	if os.Getenv("MEASURE") == "" {
		t.Skip("MEASURE=1")
	}
	target := newHoldTarget(t)
	srv, addr := newLivenessServer(t)
	proxy := newPathProxy(t, addr, 0, 0)
	c := livenessClient(t, proxy.addr, 3*time.Minute)
	conn := srv.next(t)
	time.Sleep(2 * time.Second)
	const span = 60 * time.Second
	up, down, pings := proxy.upBytes.Load(), proxy.downBytes.Load(), srv.pings.Load()
	time.Sleep(span)
	t.Logf("idle, nothing attached: %d bytes up, %d down, %d pings per minute", proxy.upBytes.Load()-up,
		proxy.downBytes.Load()-down, srv.pings.Load()-pings)

	s := openResumable(t, c, conn, personKey(t), target.addr, "c1")
	echo(t, s, []byte("x"))
	time.Sleep(2 * time.Second)
	up, down, pings = proxy.upBytes.Load(), proxy.downBytes.Load(), srv.pings.Load()
	time.Sleep(span)
	t.Logf("idle, one resumable attached: %d bytes up, %d down, %d pings per minute", proxy.upBytes.Load()-up,
		proxy.downBytes.Load()-down, srv.pings.Load()-pings)
}

// Without a resumable connection attached, pings are keep_alive's as before: none in between with the default, and a
// shorter keep_alive set by the user still pings at its interval.
func TestResumeKeepAliveUnchanged(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 15 s")
	}
	srv, addr := newLivenessServer(t)
	livenessClient(t, addr, 3*time.Minute)
	srv.next(t)
	time.Sleep(12 * time.Second)
	require.Equal(t, int32(0), srv.pings.Load(), "pings of an idle device")

	srv2, addr2 := newLivenessServer(t)
	livenessClient(t, addr2, time.Second)
	srv2.next(t)
	time.Sleep(12 * time.Second) // keep_alive 1 s plus up to 5 s of jitter
	require.GreaterOrEqual(t, srv2.pings.Load(), int32(2))
}
