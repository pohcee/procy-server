package doors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/logger/logtest"
	"github.com/pohcee/procy-server/share/session"
)

func newKey(t *testing.T) session.Key {
	t.Helper()
	k, err := session.LoadOrCreateKey(filepath.Join(t.TempDir(), "device.key"))
	require.NoError(t, err)
	return k
}

// testLog is a logger and what it logged.
func testLog(t *testing.T) (*logger.Logger, func() string) {
	t.Helper()
	var log logtest.Log
	return logger.NewLogger("doors", log.Output(), logger.LogLevelDebug), log.String
}

func newManager(t *testing.T, cfg clientconfig.DoorsConfig, key session.Key) (*Manager, func() string) {
	t.Helper()
	l, log := testLog(t)
	m, err := NewManager(cfg, key, l)
	require.NoError(t, err)
	t.Cleanup(func() {
		m.mu.Lock()
		m.stopAllLocked()
		m.mu.Unlock()
	})
	return m, log
}

// echoTarget is a TCP echo service that counts its connections and keeps what it received.
type echoTarget struct {
	addr  string
	conns atomic.Int32
	mu    sync.Mutex
	got   bytes.Buffer
}

func newEchoTarget(t *testing.T) *echoTarget {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	e := &echoTarget{addr: l.Addr().String()}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			e.conns.Add(1)
			go func() {
				defer c.Close()
				buf := make([]byte, 32<<10)
				for {
					n, err := c.Read(buf)
					if n > 0 {
						e.mu.Lock()
						e.got.Write(buf[:n])
						e.mu.Unlock()
						if _, werr := c.Write(buf[:n]); werr != nil {
							return
						}
					}
					if err != nil {
						if tc, ok := c.(*net.TCPConn); ok {
							_ = tc.CloseWrite()
						}
						return
					}
				}
			}()
		}
	}()
	return e
}

// freeAddr is a free TCP address on host. Its port is below the system's ephemeral range (Linux: 32768 and up,
// Windows and macOS: 49152 and up), so no outgoing connection, here or in a test of another package running at the
// same time, takes it between this check and the test's own listen.
func freeAddr(t *testing.T, host string) string {
	t.Helper()
	for range 200 {
		a := net.JoinHostPort(host, strconv.Itoa(20000+rand.IntN(12000)))
		l, err := net.Listen("tcp", a)
		if err != nil {
			continue
		}
		require.NoError(t, l.Close())
		return a
	}
	t.Fatalf("no free port on %s", host)
	return ""
}

// fakeChannel is the entry's end of a procy-door channel: a loopback TCP connection to the exit side, counting the
// bytes the entry writes.
type fakeChannel struct {
	c       net.Conn
	written atomic.Int64
	results chan session.Result
	paths   chan session.PathReport
	closed  chan struct{}
	once    sync.Once
}

func (f *fakeChannel) Read(b []byte) (int, error) { return f.c.Read(b) }
func (f *fakeChannel) Write(b []byte) (int, error) {
	n, err := f.c.Write(b)
	f.written.Add(int64(n))
	return n, err
}
func (f *fakeChannel) Close() error {
	f.once.Do(func() { close(f.closed) })
	return f.c.Close()
}
func (f *fakeChannel) CloseWrite() error { return f.c.(*net.TCPConn).CloseWrite() }
func (f *fakeChannel) SendRequest(name string, _ bool, payload []byte) (bool, error) {
	select {
	case <-f.closed:
		return false, io.EOF
	default:
	}
	if name == doors.ResultRequest {
		var r session.Result
		if err := json.Unmarshal(payload, &r); err != nil {
			return false, err
		}
		f.results <- r
	}
	if name == session.PathRequest {
		var r session.PathReport
		if err := json.Unmarshal(payload, &r); err != nil {
			return false, err
		}
		f.paths <- r
	}
	return false, nil
}
func (f *fakeChannel) Stderr() io.ReadWriter { return &bytes.Buffer{} }

func (f *fakeChannel) result(t *testing.T) session.Result {
	t.Helper()
	select {
	case r := <-f.results:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no procy-door-result")
		return session.Result{}
	}
}

func (f *fakeChannel) waitClosed(t *testing.T, within time.Duration) {
	t.Helper()
	select {
	case <-f.closed:
	case <-time.After(within):
		t.Fatalf("the channel wasn't closed within %s", within)
	}
}

// fakeConn is the server, as the entry sees it: each procy-door channel goes to exit over loopback TCP.
type fakeConn struct {
	t    *testing.T
	exit func(raw net.Conn)

	mu       sync.Mutex
	opened   []doors.EntryOpen
	chans    []*fakeChannel
	requests []fakeRequest
	reject   bool
}

type fakeRequest struct {
	name    string
	payload []byte
}

func newFakeConn(t *testing.T, exit func(raw net.Conn)) *fakeConn {
	return &fakeConn{t: t, exit: exit}
}

func (f *fakeConn) OpenChannel(name string, data []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	if name != doors.ChannelEntry {
		return nil, nil, errors.New("not a door channel")
	}
	var o doors.EntryOpen
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&o); err != nil {
		return nil, nil, err
	}
	f.mu.Lock()
	f.opened = append(f.opened, o)
	reject := f.reject
	f.mu.Unlock()
	if reject {
		return nil, nil, errors.New("rejected by the test")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	defer l.Close()
	a, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		return nil, nil, err
	}
	b, err := l.Accept()
	if err != nil {
		return nil, nil, err
	}
	ch := &fakeChannel{c: a, results: make(chan session.Result, 4), paths: make(chan session.PathReport, 64), closed: make(chan struct{})}
	f.mu.Lock()
	f.chans = append(f.chans, ch)
	f.mu.Unlock()
	go f.exit(b)
	reqs := make(chan *ssh.Request)
	close(reqs)
	return ch, reqs, nil
}

func (f *fakeConn) SendRequest(name string, _ bool, payload []byte) (bool, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, fakeRequest{name, payload})
	return true, nil, nil
}

func (f *fakeConn) openedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.opened)
}

func (f *fakeConn) lastChannel(t *testing.T) *fakeChannel {
	t.Helper()
	require.Eventually(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.chans) > 0
	}, 5*time.Second, 5*time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.chans[len(f.chans)-1]
}

// fakeExit is the exit client, played with session.Accept: it trusts entryKeys and dials target.
type fakeExit struct {
	key       session.Key
	entryKeys []string
	target    string
	hold      chan struct{} // when set, Check waits for it
	checked   chan struct{} // gets a value when Check is called
	hellos    chan session.Hello
	links     session.Links
}

func newFakeExit(key session.Key, target string, entryKeys ...string) *fakeExit {
	return &fakeExit{key: key, entryKeys: entryKeys, target: target, checked: make(chan struct{}, 16),
		hellos: make(chan session.Hello, 16)}
}

func (x *fakeExit) serve(raw net.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	inner, up, err := session.Accept(ctx, raw, session.AcceptOptions{
		Key:   x.key,
		ALPN:  session.ALPNDoor,
		Links: x.links,
		Check: func(fp string, h session.Hello) *session.Refused {
			x.hellos <- h
			x.checked <- struct{}{}
			if x.hold != nil {
				<-x.hold
			}
			for _, k := range x.entryKeys {
				if k == fp {
					return nil
				}
			}
			return &session.Refused{Code: doors.CodeNotConfigured}
		},
		Dial: func(ctx context.Context, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", x.target)
		},
	})
	cancel()
	if err != nil {
		return
	}
	session.Relay(inner, up.(*net.TCPConn))
}

// lanEcho connects to addr, sends msg, half-closes and returns what came back.
func lanEcho(t *testing.T, addr string, msg []byte) []byte {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	require.NoError(t, err)
	defer c.Close()
	require.NoError(t, c.SetDeadline(time.Now().Add(10*time.Second)))
	go func() {
		_, _ = c.Write(msg)
		_ = c.(*net.TCPConn).CloseWrite()
	}()
	got, _ := io.ReadAll(c)
	return got
}

// refused says whether a LAN connection to addr is refused or ended at once without data.
func lanClosed(t *testing.T, addr string) bool {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return true
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _ = c.Write([]byte("x"))
	_, err = c.Read(make([]byte, 1))
	var ne net.Error
	return err != nil && !(errors.As(err, &ne) && ne.Timeout())
}

func logLines(log, substr string) int {
	n := 0
	for _, l := range strings.Split(log, "\n") {
		if strings.Contains(l, substr) {
			n++
		}
	}
	return n
}

func dialLAN(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	require.NoError(t, c.SetDeadline(time.Now().Add(10*time.Second)))
	return c
}
