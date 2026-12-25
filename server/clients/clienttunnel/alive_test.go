package clienttunnel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/session"
)

// link is the network between a device and the server: it can go silent (no end either side sees) or slow.
type link struct {
	pings   atomic.Int32 // pings from the server that the device got, wanting an answer
	noReply atomic.Int32 // and wanting none
	frozen  atomic.Bool
	rate    atomic.Int64 // bytes per second each way; 0: as fast as it goes
	moved   atomic.Int64 // bytes passed on, both ways
}

func (l *link) pipe(dst, src net.Conn) {
	buf := make([]byte, 1024)
	for {
		n, err := src.Read(buf)
		for n > 0 && l.frozen.Load() {
			time.Sleep(5 * time.Millisecond) // swallowed, as by a NAT that forgot the connection
		}
		if r := l.rate.Load(); n > 0 && r > 0 {
			time.Sleep(time.Duration(int64(n) * int64(time.Second) / r))
		}
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
			l.moved.Add(int64(n))
		}
		if err != nil {
			_ = dst.Close()
			return
		}
	}
}

// linkedDevice is newDevice over a link; the server's end times its reads and is registered, as the client
// listener does. dead is called when the server closes the connection as lost.
func linkedDevice(t *testing.T, handle func(ssh.NewChannel), dead func()) (*device, *link) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	lk := &link{}
	devSide, proxyIn := net.Pipe()
	go func() {
		out, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			_ = proxyIn.Close()
			return
		}
		go lk.pipe(out, proxyIn)
		lk.pipe(proxyIn, out)
	}()
	type client struct {
		conn  ssh.Conn
		chans <-chan ssh.NewChannel
		err   error
	}
	connected := make(chan client, 1)
	go func() {
		c, chans, reqs, err := ssh.NewClientConn(devSide, "", &ssh.ClientConfig{HostKeyCallback: ssh.InsecureIgnoreHostKey()}) //nolint:gosec // test
		if err == nil {
			go func() {
				for r := range reqs { // answers the server's pings (false), as a device answers what it doesn't know
					if r.WantReply {
						lk.pings.Add(1)
						_ = r.Reply(false, nil)
					} else {
						lk.noReply.Add(1)
					}
				}
			}()
		}
		connected <- client{c, chans, err}
	}()
	nc, err := l.Accept()
	require.NoError(t, err)
	timed, clock := TimeReads(nc)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	srv, schans, sreqs, err := ssh.NewServerConn(timed, cfg)
	require.NoError(t, err)
	forget := Register(srv, clock, func(time.Duration) { dead() })
	go ssh.DiscardRequests(sreqs)
	go func() {
		for range schans { //nolint:revive // none expected
		}
	}()
	c := <-connected
	require.NoError(t, c.err)
	go func() {
		for ch := range c.chans {
			go handle(ch)
		}
	}()
	t.Cleanup(func() {
		forget()
		srv.Close()
		c.conn.Close()
	})
	return &device{conn: srv, cl: c.conn}, lk
}

// shortAlive makes the watch's timings short for a test.
func shortAlive(t *testing.T, every, dead time.Duration) {
	aliveMu.Lock()
	oldEvery, oldDead := aliveEvery, aliveDead
	aliveEvery, aliveDead = every, dead
	aliveMu.Unlock()
	t.Cleanup(func() {
		aliveMu.Lock()
		aliveEvery, aliveDead = oldEvery, oldDead
		aliveMu.Unlock()
	})
}

func watched() int {
	aliveMu.Lock()
	defer aliveMu.Unlock()
	return len(alive)
}

func resumableSession(t *testing.T, d *device) *Session {
	t.Helper()
	r := sessionRequest(target(t, nil), testPersonKey, false)
	r.Resumable = true
	s, err := OpenSession(context.Background(), d.conn, resumeDevice, r, StreamOptions{})
	require.NoError(t, err)
	require.True(t, <-s.ResumeResult())
	_, err = s.Write([]byte("12345"))
	require.NoError(t, err)
	_, err = io.ReadFull(s, make([]byte, 5))
	require.NoError(t, err)
	return s
}

// A device connection that goes silent while a resumable connection runs over it is closed as lost after aliveDead:
// the stream reports ErrDeviceConnectionLost (procy gets a pause), not a hang.
func TestSilentDeviceConnectionIsLost(t *testing.T) {
	shortAlive(t, 100*time.Millisecond, 300*time.Millisecond)
	var dead atomic.Bool
	d, lk := linkedDevice(t, holdingDevice(session.Result{OK: true, Resume: true}, false), func() { dead.Store(true) })
	s := resumableSession(t, d)
	defer s.Close()

	lk.frozen.Store(true)
	start := time.Now()
	errc := make(chan error, 1)
	go func() {
		_, err := io.ReadAll(s)
		errc <- err
	}()
	select {
	case err := <-errc:
		assert.ErrorIs(t, err, ErrDeviceConnectionLost)
		assert.GreaterOrEqual(t, time.Since(start), 250*time.Millisecond, "not before nothing came for aliveDead")
	case <-time.After(5 * time.Second):
		t.Fatal("a silent device connection wasn't noticed")
	}
	assert.True(t, dead.Load(), "the server said why it closed the connection")
	require.Eventually(t, func() bool { return watched() == 0 }, 2*time.Second, 10*time.Millisecond)
}

// Without a resumable connection the server doesn't watch: a silent connection stays as before.
func TestSilentDeviceConnectionWithoutResumable(t *testing.T) {
	shortAlive(t, 100*time.Millisecond, 300*time.Millisecond)
	d, lk := linkedDevice(t, holdingDevice(session.Result{OK: true}, false), func() {})
	r := sessionRequest(target(t, nil), testPersonKey, false)
	s, err := OpenSession(context.Background(), d.conn, resumeDevice, r, StreamOptions{}) // not Resumable
	require.NoError(t, err)
	defer s.Close()
	assert.Zero(t, watched())
	lk.frozen.Store(true)
	ended := make(chan struct{})
	go func() { _ = d.conn.Wait(); close(ended) }()
	select {
	case <-ended:
		t.Fatal("closed although nothing resumable runs over it")
	case <-time.After(time.Second):
	}
}

// A slow link busy with a download to the device stays alive: the device's window adjustments are signs of life
// while the server's ping waits behind the data. x/crypto/ssh adjusts after about 96 KiB read, every 1.5 s at the
// link's rate here, so the timings are a little longer than that (in use: 20 s, and the device pings every 5 s).
func TestSlowDeviceConnectionIsAlive(t *testing.T) {
	shortAlive(t, time.Second, 2500*time.Millisecond)
	var dead atomic.Bool
	d, lk := linkedDevice(t, holdingDevice(session.Result{OK: true, Resume: true}, false), func() { dead.Store(true) })
	s := resumableSession(t, d)
	defer s.Close()

	lk.rate.Store(64 << 10)
	before := lk.moved.Load()
	data := make([]byte, 320<<10) // five seconds at the link's rate: twice aliveDead with the link busy
	n, err := s.Write(data)
	require.NoError(t, err)
	require.Equal(t, len(data), n)
	start := time.Now()
	for lk.moved.Load()-before < int64(len(data)) && time.Since(start) < 10*time.Second {
		require.False(t, dead.Load(), "a busy slow link isn't lost (%d bytes through after %s)", lk.moved.Load()-before, time.Since(start))
		time.Sleep(50 * time.Millisecond)
	}
	assert.Greater(t, time.Since(start), 4*time.Second, "the link is slow")
	assert.GreaterOrEqual(t, lk.moved.Load()-before, int64(len(data)), "everything got through")
	assert.False(t, dead.Load())
	select {
	case <-connGone(d.conn):
		t.Fatal("the connection was closed")
	default:
	}
}

// Every stream that wanted the watch releases it; the watch ends with the last.
func TestAliveWatchReleased(t *testing.T) {
	shortAlive(t, 100*time.Millisecond, 300*time.Millisecond)
	d, _ := linkedDevice(t, holdingDevice(session.Result{OK: true, Resume: true}, false), func() {})
	a, b := resumableSession(t, d), resumableSession(t, d)
	assert.Equal(t, 1, watched(), "one watch per connection")
	require.NoError(t, a.Close())
	assert.Equal(t, 1, watched())
	require.NoError(t, b.Close())
	require.Eventually(t, func() bool { return watched() == 0 }, time.Second, 10*time.Millisecond)
}

// The server sends the device something every aliveEvery while it hears the device all the time (an upload from
// the device): the device's side needs it on a slow line.
func TestAliveSendsWhileHearing(t *testing.T) {
	shortAlive(t, 100*time.Millisecond, 2*time.Second)
	d, lk := linkedDevice(t, holdingDevice(session.Result{OK: true, Resume: true}, false), func() {})
	s := resumableSession(t, d)
	defer s.Close()
	stop := make(chan struct{})
	defer close(stop)
	go func() { // the device talks all the time
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				_, _, _ = d.cl.SendRequest("noise", false, nil)
			}
		}
	}()
	before := lk.pings.Load() + lk.noReply.Load()
	time.Sleep(time.Second)
	got := lk.pings.Load() + lk.noReply.Load() - before
	assert.GreaterOrEqual(t, got, int32(7), "about one every aliveEvery")
	assert.LessOrEqual(t, got, int32(12))
}

// blockedConn is a device connection whose writes block (a full send buffer) and that never ends by itself.
type blockedConn struct {
	ssh.Conn
	inFlight, sent atomic.Int32
	closed         chan struct{}
	once           sync.Once
}

func (c *blockedConn) SendRequest(string, bool, []byte) (bool, []byte, error) {
	c.sent.Add(1)
	c.inFlight.Add(1)
	defer c.inFlight.Add(-1)
	<-c.closed
	return false, nil, io.EOF
}

func (c *blockedConn) Wait() error { <-c.closed; return nil }

func (c *blockedConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

// A blocked write holds back at most one ping that wants an answer and one that doesn't: nothing piles up. The
// connection is still closed when nothing came for aliveDead.
func TestAliveBlockedWritesDontPileUp(t *testing.T) {
	shortAlive(t, 50*time.Millisecond, 600*time.Millisecond)
	conn := &blockedConn{closed: make(chan struct{})}
	release := keepAlive(conn)
	defer release()
	time.Sleep(400 * time.Millisecond)
	assert.Equal(t, int32(2), conn.inFlight.Load(), "one of each kind on its way")
	assert.Equal(t, int32(2), conn.sent.Load())
	select {
	case <-conn.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("a silent connection whose writes block wasn't closed")
	}
}
