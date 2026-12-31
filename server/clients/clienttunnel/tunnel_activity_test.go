package clienttunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

type activityWriter struct {
	mu sync.Mutex
	cs []tunnelactivity.Connection
}

func (w *activityWriter) Write(_ context.Context, cs []tunnelactivity.Connection) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cs = append(w.cs, cs...)
	return nil
}

func (w *activityWriter) all() []tunnelactivity.Connection {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]tunnelactivity.Connection(nil), w.cs...)
}

// ended returns the records that ended, after flushing rec.
func (w *activityWriter) ended(rec *tunnelactivity.Recorder) []tunnelactivity.Connection {
	rec.Flush(context.Background(), true)
	var out []tunnelactivity.Connection
	for _, c := range w.all() {
		if c.EndedAt != nil {
			out = append(out, c)
		}
	}
	return out
}

func newActivity() (*tunnelactivity.Recorder, *activityWriter, *tunnelactivity.Tunnel) {
	w := &activityWriter{}
	rec := tunnelactivity.New(tunnelactivity.Options{NodeID: "node-1", Writer: w, FlushInterval: time.Hour})
	return rec, w, rec.Tunnel(tunnelactivity.Target{TenantID: "org-a", ClientID: "c1", TunnelID: "3", Scheme: "ssh", LocalPort: 20005, Remote: "127.0.0.1:22"})
}

// echoSSH is an ssh.Conn whose channels echo what they are sent, or fail to open with openErr.
type echoSSH struct {
	ssh.Conn
	openErr error
}

type pipeChannel struct {
	ssh.Channel
	net.Conn
}

func (c pipeChannel) Read(p []byte) (int, error)  { return c.Conn.Read(p) }
func (c pipeChannel) Write(p []byte) (int, error) { return c.Conn.Write(p) }
func (c pipeChannel) Close() error                { return c.Conn.Close() }

func (s echoSSH) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	if s.openErr != nil {
		return nil, nil, s.openErr
	}
	a, b := net.Pipe()
	go func() {
		_, _ = io.Copy(b, b)
		b.Close()
	}()
	reqs := make(chan *ssh.Request)
	close(reqs)
	return pipeChannel{Conn: a}, reqs, nil
}

func (echoSSH) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
}

func startTCP(t *testing.T, sshConn ssh.Conn, acl *TunnelACL, act *tunnelactivity.Tunnel) string {
	port := freePort(t)
	l := logger.NewLogger("tcp-activity-test", logger.LogOutput{File: os.Stdout}, logger.LogLevelError)
	var c ssh.Conn
	if sshConn != nil {
		c = sshConn
	}
	tun, err := NewRecordedTunnel(l, c, "3", models.Remote{LocalHost: "127.0.0.1", LocalPort: port, RemoteHost: "127.0.0.1", RemotePort: "22", Protocol: models.ProtocolTCP}, acl, nil, nil, act)
	require.NoError(t, err)
	require.NoError(t, tun.Start(context.Background()))
	t.Cleanup(func() { _ = tun.Terminate(true) })
	return "127.0.0.1:" + port
}

func TestTCPRecordsAllowedConnectionsWithTheirBytes(t *testing.T) {
	rec, w, act := newActivity()
	addr := startTCP(t, echoSSH{}, nil, act)

	conn, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	_, err = conn.Write([]byte("hello"))
	require.NoError(t, err)
	buf := make([]byte, 5)
	_, err = io.ReadFull(conn, buf)
	require.NoError(t, err)
	assert.Equal(t, "hello", string(buf))
	conn.Close()

	var got []tunnelactivity.Connection
	require.Eventually(t, func() bool { got = w.ended(rec); return len(got) == 1 }, 2*time.Second, 10*time.Millisecond)
	g := got[0]
	assert.Equal(t, tunnelactivity.StatusAllowed, g.Status)
	assert.Equal(t, tunnelactivity.ProtocolTCP, g.Protocol)
	assert.Equal(t, "127.0.0.1", g.SourceIP)
	assert.Equal(t, conn.LocalAddr().(*net.TCPAddr).Port, g.SourcePort)
	assert.EqualValues(t, 5, g.BytesToDevice)
	assert.EqualValues(t, 5, g.BytesToUser)
	assert.Equal(t, "node-1", g.NodeID)
}

func TestTCPRecordsDenials(t *testing.T) {
	rec, w, act := newActivity()
	acl, err := ParseTunnelACL("198.51.100.0/24")
	require.NoError(t, err)
	addr := startTCP(t, echoSSH{}, acl, act)
	for i := 0; i < 3; i++ {
		conn, err := net.Dial("tcp", addr)
		require.NoError(t, err)
		_, _ = conn.Read(make([]byte, 1)) // closed by the tunnel
		conn.Close()
	}
	var got []tunnelactivity.Connection
	require.Eventually(t, func() bool {
		rec.Flush(context.Background(), false)
		got = w.ended(rec)
		attempts := 0
		for _, c := range got { // two entries when a new minute began meanwhile (DenyWindow)
			attempts += c.Attempts
		}
		return len(got) <= 2 && attempts == 3
	}, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, tunnelactivity.StatusDenied, got[0].Status)
	assert.Equal(t, "acl", got[0].Reason)
	assert.Equal(t, 0, got[0].SourcePort)
}

func TestTCPRecordsFailures(t *testing.T) {
	for name, c := range map[string]ssh.Conn{"no connection": nil, "open fails": echoSSH{openErr: errors.New("connect: connection refused")}} {
		t.Run(name, func(t *testing.T) {
			rec, w, act := newActivity()
			addr := startTCP(t, c, nil, act)
			conn, err := net.Dial("tcp", addr)
			require.NoError(t, err)
			_, _ = conn.Read(make([]byte, 1))
			conn.Close()
			var got []tunnelactivity.Connection
			require.Eventually(t, func() bool { got = w.ended(rec); return len(got) == 1 }, 2*time.Second, 10*time.Millisecond)
			assert.Equal(t, tunnelactivity.StatusFailed, got[0].Status)
			assert.NotEmpty(t, got[0].Reason)
		})
	}
}

func TestTCPWithoutActivityRecordsNothing(t *testing.T) {
	addr := startTCP(t, echoSSH{}, nil, nil)
	conn, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	_, err = conn.Write([]byte("x"))
	require.NoError(t, err)
	_, err = io.ReadFull(conn, make([]byte, 1))
	require.NoError(t, err)
	conn.Close()
}

func TestUDPRecordsFlows(t *testing.T) {

	rec, w, act := newActivity()
	l := logger.NewLogger("udp-activity-test", logger.LogOutput{File: os.Stdout}, logger.LogLevelError)
	acl, err := ParseTunnelACL("127.0.0.1")
	require.NoError(t, err)
	tun := newTunnelUDP(l, nil, models.Remote{}, acl)
	tun.activity = act.WithProtocol(tunnelactivity.ProtocolUDP)
	tun.flowIdle = 50 * time.Millisecond
	tun.flowSweep = 5 * time.Millisecond
	tun.readTimeout = time.Millisecond
	serverChannel, clientChannel := test.NewMockChannel()
	channel := comm.NewUDPChannel(clientChannel)
	require.NoError(t, tun.start(context.Background(), serverChannel))

	local, err := net.ResolveUDPAddr("udp", "127.0.0.1:0")
	require.NoError(t, err)
	conn, err := net.DialUDP("udp", local, tun.conn.LocalAddr().(*net.UDPAddr))
	require.NoError(t, err)
	defer conn.Close()
	for _, msg := range []string{"abc", "defg"} {
		_, err = conn.Write([]byte(msg))
		require.NoError(t, err)
		_, _, err = channel.Decode()
		require.NoError(t, err)
	}
	require.NoError(t, channel.Encode(conn.LocalAddr().(*net.UDPAddr), []byte("123456")))
	_, err = conn.Read(make([]byte, 16))
	require.NoError(t, err)

	// a denied source
	denied, err := net.DialUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2)}, tun.conn.LocalAddr().(*net.UDPAddr))
	require.NoError(t, err)
	defer denied.Close()
	_, err = denied.Write([]byte("x"))
	require.NoError(t, err)

	// the flow ends once idle
	var flows []tunnelactivity.Connection
	require.Eventually(t, func() bool {
		rec.Flush(context.Background(), false)
		flows = flows[:0]
		for _, c := range w.all() {
			if c.EndedAt != nil && c.Status == tunnelactivity.StatusAllowed {
				flows = append(flows, c)
			}
		}
		return len(flows) == 1
	}, 2*time.Second, 10*time.Millisecond)
	f := flows[0]
	assert.Equal(t, tunnelactivity.ProtocolUDP, f.Protocol)
	assert.Equal(t, "127.0.0.1", f.SourceIP)
	assert.Equal(t, conn.LocalAddr().(*net.UDPAddr).Port, f.SourcePort)
	assert.EqualValues(t, 7, f.BytesToDevice)
	assert.EqualValues(t, 6, f.BytesToUser)

	// a new datagram opens a new flow, ended when the tunnel stops
	_, err = conn.Write([]byte("z"))
	require.NoError(t, err)
	_, _, err = channel.Decode()
	require.NoError(t, err)
	require.NoError(t, tun.Terminate(true))
	ended := w.ended(rec)
	var allowed, deniedRows int
	for _, c := range ended {
		switch c.Status {
		case tunnelactivity.StatusAllowed:
			allowed++
		case tunnelactivity.StatusDenied:
			deniedRows++
			assert.Equal(t, "127.0.0.2", c.SourceIP)
		}
	}
	assert.Equal(t, 2, allowed)
	assert.Equal(t, 1, deniedRows)
}

func TestProxyRecordsEachConnectionAndItsDenials(t *testing.T) {
	rec, w, act := newActivity()
	acl, err := ParseTunnelACL("127.0.0.1")
	require.NoError(t, err)
	tp := &InternalTunnelProxy{Logger: logger.NewLogger("proxy-activity-test", logger.LogOutput{File: os.Stdout}, logger.LogLevelError)}
	tp.SetACL(acl)
	tp.SetActivity(act)
	h := tp.handleACL(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))

	serve := func(remote string) (*proxyConn, int) {
		a, b := net.Pipe()
		t.Cleanup(func() { b.Close() })
		pc := &proxyConn{Conn: a}
		// the server's ConnContext sees the TLS connection over the proxyConn
		ctx := withProxyConn(context.Background(), tls.Server(pc, &tls.Config{}))
		req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
		req.RemoteAddr = remote
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		// a second request of the same source on the same connection opens no second record (denials count)
		h.ServeHTTP(httptest.NewRecorder(), req)
		return pc, rr.Code
	}

	pc, code := serve("127.0.0.1:40000")
	assert.Equal(t, http.StatusOK, code)
	pc.read.Add(300)
	pc.written.Add(4000)
	require.NoError(t, pc.Close())
	_ = pc.Close()

	pc2, code := serve("198.51.100.7:40001")
	assert.Equal(t, http.StatusForbidden, code)
	_ = pc2.Close()

	got := w.ended(rec)
	require.Len(t, got, 2)
	byStatus := map[tunnelactivity.Status]tunnelactivity.Connection{}
	for _, c := range got {
		byStatus[c.Status] = c
	}
	a := byStatus[tunnelactivity.StatusAllowed]
	assert.Equal(t, tunnelactivity.ProtocolProxy, a.Protocol)
	assert.Equal(t, "127.0.0.1", a.SourceIP)
	assert.Equal(t, 40000, a.SourcePort)
	assert.EqualValues(t, 300, a.BytesToDevice)
	assert.EqualValues(t, 4000, a.BytesToUser)
	d := byStatus[tunnelactivity.StatusDenied]
	assert.Equal(t, "198.51.100.7", d.SourceIP)
	assert.Equal(t, 2, d.Attempts, "both denied requests")
}

func TestProxyConnectionOfSeveralSources(t *testing.T) {
	rec, w, act := newActivity()
	acl, err := ParseTunnelACL("203.0.113.0/24")
	require.NoError(t, err)
	tp := &InternalTunnelProxy{Logger: logger.NewLogger("proxy-activity-test", logger.LogOutput{File: os.Stdout}, logger.LogLevelError)}
	tp.SetACL(acl)
	tp.SetActivity(act)
	h := tp.handleACL(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	a, b := net.Pipe()
	defer b.Close()
	pc := &proxyConn{Conn: a}
	ctx := withProxyConn(context.Background(), pc)
	send := func(remote string) {
		req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
		req.RemoteAddr = remote
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	// a pooled connection: denied first, then two users one after the other
	send("198.51.100.7:1")
	send("203.0.113.5:2")
	pc.read.Add(10)
	send("203.0.113.5:2")
	send("203.0.113.6:3")
	pc.read.Add(5)
	_ = pc.Close()
	got := w.ended(rec)
	bySource := map[string]tunnelactivity.Connection{}
	for _, c := range got {
		bySource[c.SourceIP] = c
	}
	require.Len(t, bySource, 3)
	assert.Equal(t, tunnelactivity.StatusDenied, bySource["198.51.100.7"].Status)
	assert.Equal(t, tunnelactivity.StatusAllowed, bySource["203.0.113.5"].Status, "allowed after a denial on the same connection")
	assert.EqualValues(t, 10, bySource["203.0.113.5"].BytesToDevice)
	assert.Equal(t, tunnelactivity.StatusAllowed, bySource["203.0.113.6"].Status)
	assert.EqualValues(t, 5, bySource["203.0.113.6"].BytesToDevice, "bytes since its record opened")
}

func TestProxyWithoutACLRecordsToo(t *testing.T) {
	rec, w, act := newActivity()
	tp := &InternalTunnelProxy{Logger: logger.NewLogger("proxy-activity-test", logger.LogOutput{File: os.Stdout}, logger.LogLevelError)}
	tp.SetActivity(act)
	h := tp.handleACL(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	a, b := net.Pipe()
	defer b.Close()
	pc := &proxyConn{Conn: a}
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(withProxyConn(context.Background(), pc))
	req.RemoteAddr = "203.0.113.5:1234"
	h.ServeHTTP(httptest.NewRecorder(), req)
	_ = pc.Close()
	got := w.ended(rec)
	require.Len(t, got, 1)
	assert.Equal(t, "203.0.113.5", got[0].SourceIP)
	assert.Equal(t, 1234, got[0].SourcePort)
}

func TestProxyListenerWrapsConnections(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	pl := proxyListener{Listener: l}
	defer pl.Close()
	go func() {
		c, err := net.Dial("tcp", l.Addr().String())
		if err == nil {
			c.Close()
		}
	}()
	c, err := pl.Accept()
	require.NoError(t, err)
	defer c.Close()
	assert.NotNil(t, unwrapProxyConn(c))
	assert.Nil(t, unwrapProxyConn(nil))
}
