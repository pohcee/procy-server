package clienttunnel

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
)

// device is the client's end of an SSH connection; handle gets the channels the server opens.
type device struct {
	conn ssh.Conn // the server's end
	cl   ssh.Conn
}

// newDevice connects a client to a server over TCP. A nil handle does what rport clients do: refuse what
// tunnel_allowed doesn't allow (here: port 1), accept the channel, connect to the target, and close the channel when
// that fails.
func newDevice(t *testing.T, handle func(ssh.NewChannel)) *device {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()

	type client struct {
		conn  ssh.Conn
		chans <-chan ssh.NewChannel
		err   error
	}
	connected := make(chan client, 1)
	go func() {
		nc, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			connected <- client{err: err}
			return
		}
		c, chans, reqs, err := ssh.NewClientConn(nc, "", &ssh.ClientConfig{HostKeyCallback: ssh.InsecureIgnoreHostKey()}) //nolint:gosec // test
		if err == nil {
			go ssh.DiscardRequests(reqs)
		}
		connected <- client{c, chans, err}
	}()
	nc, err := l.Accept()
	require.NoError(t, err)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	timed, clock := TimeReads(nc) // as the client listener does
	srv, schans, sreqs, err := ssh.NewServerConn(timed, cfg)
	require.NoError(t, err)
	forget := Register(srv, clock, nil)
	t.Cleanup(forget)
	go ssh.DiscardRequests(sreqs)
	go func() {
		for range schans { //nolint:revive // none expected
		}
	}()
	c := <-connected
	require.NoError(t, c.err)
	if handle == nil {
		log := logger.NewLogger("device", logger.LogOutput{File: os.Stdout}, logger.LogLevelError)
		handle = func(ch ssh.NewChannel) {
			remote := string(ch.ExtraData())
			if _, port, _ := net.SplitHostPort(remote); port == "1" {
				_ = ch.Reject(ssh.Prohibited, `not allowed with "tunnel_allowed" config`)
				return
			}
			s, reqs, err := ch.Accept()
			if err != nil {
				return
			}
			go ssh.DiscardRequests(reqs)
			go chshare.HandleTCPStream(log, &chshare.ConnStats{}, s, remote)
		}
	}
	go func() {
		for ch := range c.chans {
			handle(ch)
		}
	}()
	t.Cleanup(func() {
		srv.Close()
		c.conn.Close()
	})
	return &device{conn: srv, cl: c.conn}
}

// target serves each connection with serve, then closes it; it returns the request for it.
func target(t *testing.T, serve func(net.Conn)) StreamRequest {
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
				serve(c)
			}()
		}
	}()
	return StreamRequest{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Scheme: "ssh", SourceIP: "203.0.113.9", SourcePort: 4711}
}

// greetAndEcho speaks first, as an SSH server does.
func greetAndEcho(c net.Conn) {
	_, _ = c.Write([]byte("hello"))
	_, _ = io.Copy(c, c)
}

func readGreeting(t *testing.T, s io.Reader) {
	t.Helper()
	b := make([]byte, 5)
	_, err := io.ReadFull(s, b)
	require.NoError(t, err)
	require.Equal(t, "hello", string(b))
}

// noLeaks fails when the goroutines there are now don't go away again by the end of fn. The watchers of device
// connections (connGone) live as long as the connection and aren't counted.
func noLeaks(t *testing.T, fn func()) {
	t.Helper()
	before := goroutines()
	fn()
	for deadline := time.Now().Add(5 * time.Second); goroutines() > before; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			b := make([]byte, 1<<20)
			t.Fatalf("%d goroutines, %d before; all:\n%s", goroutines(), before, b[:runtime.Stack(b, true)])
		}
	}
}

func goroutines() int {
	b := make([]byte, 1<<20)
	all := string(b[:runtime.Stack(b, true)])
	return runtime.NumGoroutine() - strings.Count(all, "clienttunnel.connGone.func")
}

func within(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s didn't return", what)
	}
}

func proxyActivity() (*tunnelactivity.Recorder, *activityWriter, *tunnelactivity.Tunnel) {
	rec, w, act := newActivity()
	return rec, w, act.WithProtocol(tunnelactivity.ProtocolProxy)
}

func TestStreamCarriesBytesBothWaysAndIsAccounted(t *testing.T) {
	d := newDevice(t, nil)
	req := target(t, greetAndEcho)
	rec, w, act := proxyActivity()
	count := &metering.TunnelBytes{}

	noLeaks(t, func() {
		s, err := OpenStream(context.Background(), d.conn, req, StreamOptions{Bytes: count, Activity: act})
		require.NoError(t, err)
		readGreeting(t, s)

		sent := make([]byte, 5<<20)
		_, _ = rand.Read(sent)
		werr := make(chan error, 1)
		go func() {
			_, err := s.Write(sent)
			werr <- err
		}()
		got := make([]byte, len(sent))
		_, err = io.ReadFull(s, got)
		require.NoError(t, err)
		require.NoError(t, <-werr)
		assert.True(t, bytes.Equal(sent, got))

		toUser, toDevice := count.Totals()
		assert.EqualValues(t, len(sent)+5, toUser, "counted while the stream runs")
		assert.EqualValues(t, len(sent), toDevice)
		assert.Empty(t, w.ended(rec), "recorded as open")

		require.NoError(t, s.Close())
		require.NoError(t, s.Close())
		_, err = s.Read(got)
		assert.ErrorIs(t, err, io.ErrClosedPipe)
		_, err = s.Write(got)
		assert.ErrorIs(t, err, io.ErrClosedPipe)
	})

	ended := w.ended(rec)
	require.Len(t, ended, 1)
	g := ended[0]
	assert.Equal(t, tunnelactivity.StatusAllowed, g.Status)
	assert.Equal(t, tunnelactivity.ProtocolProxy, g.Protocol)
	assert.Equal(t, "203.0.113.9", g.SourceIP)
	assert.Equal(t, 4711, g.SourcePort)
	assert.EqualValues(t, 5<<20, g.BytesToDevice)
	assert.EqualValues(t, 5<<20+5, g.BytesToUser)
}

func TestStreamErrors(t *testing.T) {
	d := newDevice(t, nil)
	closedPort := target(t, nil)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	closedPort.Port = l.Addr().(*net.TCPAddr).Port
	l.Close()
	gone := newDevice(t, nil)
	gone.cl.Close()
	_ = gone.conn.Wait()
	silent := newDevice(t, func(ssh.NewChannel) {}) // never answers

	for name, c := range map[string]struct {
		d    *device
		req  StreamRequest
		want error
	}{
		"not allowed":       {d, StreamRequest{Host: "127.0.0.1", Port: 1, SourceIP: "203.0.113.9"}, ErrTargetNotAllowed},
		"closed port":       {d, closedPort, ErrTargetUnreachable},
		"closes at once":    {d, target(t, func(net.Conn) {}), ErrTargetUnreachable},
		"device gone":       {gone, closedPort, ErrDeviceGone},
		"device not moving": {silent, closedPort, ErrDeviceGone},
	} {
		t.Run(name, func(t *testing.T) {
			rec, w, act := proxyActivity()
			start := time.Now()
			_, err := OpenStream(context.Background(), c.d.conn, c.req, StreamOptions{Activity: act, openTimeout: 300 * time.Millisecond, firstAnswer: 5 * time.Second})
			require.ErrorIs(t, err, c.want)
			assert.Less(t, time.Since(start), 4*time.Second, "known at once, not after the wait")
			ended := w.ended(rec)
			require.Len(t, ended, 1)
			assert.Equal(t, tunnelactivity.StatusFailed, ended[0].Status)
			assert.NotEmpty(t, ended[0].Reason)
			assert.Equal(t, "203.0.113.9", ended[0].SourceIP)
		})
	}
}

// A target that takes long to refuse is reported by Read.
func TestStreamLateRefusal(t *testing.T) {
	refuse := make(chan struct{})
	d := newDevice(t, func(ch ssh.NewChannel) {
		s, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		go func() {
			<-refuse
			s.Close()
		}()
	})
	rec, w, act := proxyActivity()
	s, err := OpenStream(context.Background(), d.conn, StreamRequest{Host: "192.0.2.1", Port: 22}, StreamOptions{Activity: act, firstAnswer: 10 * time.Millisecond})
	require.NoError(t, err)
	defer s.Close()
	_, err = s.Write([]byte("SSH-2.0-x\r\n"))
	require.NoError(t, err)
	close(refuse)
	_, err = s.Read(make([]byte, 10))
	assert.ErrorIs(t, err, ErrTargetUnreachable)
	ended := w.ended(rec)
	require.Len(t, ended, 1)
	assert.Equal(t, tunnelactivity.StatusFailed, ended[0].Status)
	assert.Equal(t, "0.0.0.0", ended[0].SourceIP, "an unknown source is recorded all the same")
}

// A remote desktop waits for the first message, so nothing is gained by waiting for it.
func TestStreamForRDPIsThereAtOnce(t *testing.T) {
	d := newDevice(t, func(ch ssh.NewChannel) {
		s, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		go func() { _, _ = io.Copy(s, s) }()
	})
	start := time.Now()
	s, err := OpenStream(context.Background(), d.conn, StreamRequest{Host: "127.0.0.1", Port: 3389, Scheme: "rdp"}, StreamOptions{firstAnswer: time.Minute})
	require.NoError(t, err)
	defer s.Close()
	assert.Less(t, time.Since(start), 10*time.Second)
	_, err = s.Write([]byte("hello"))
	require.NoError(t, err)
	b := make([]byte, 5)
	_, err = io.ReadFull(s, b)
	require.NoError(t, err)
	assert.Equal(t, "hello", string(b))
}

// What the target sent before it closed arrives, also when it is read later.
func TestStreamDeliversEverythingBeforeTheEnd(t *testing.T) {
	d := newDevice(t, nil)
	data := make([]byte, 1<<20)
	_, _ = rand.Read(data)
	req := target(t, func(c net.Conn) { _, _ = c.Write(data) })
	noLeaks(t, func() {
		s, err := OpenStream(context.Background(), d.conn, req, StreamOptions{})
		require.NoError(t, err)
		time.Sleep(200 * time.Millisecond) // the target is gone by now
		got, err := io.ReadAll(s)
		require.NoError(t, err)
		assert.True(t, bytes.Equal(data, got))
		_, err = s.Write([]byte("x"))
		assert.ErrorIs(t, err, io.ErrClosedPipe)
		s.Close()
	})
}

// Whatever ends the stream frees a blocked Read and Write and ends the record, also when the device doesn't answer.
func TestStreamEnds(t *testing.T) {
	stuck := func(ch ssh.NewChannel) { // takes nothing, but speaks first
		s, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		_, _ = s.Write([]byte("hello"))
	}
	for name, c := range map[string]struct {
		end  func(d *device, s io.Closer, cancel func())
		want error
	}{
		"close":       {func(_ *device, s io.Closer, _ func()) { s.Close() }, io.ErrClosedPipe},
		"context":     {func(_ *device, _ io.Closer, cancel func()) { cancel() }, context.Canceled},
		"lost device": {func(d *device, _ io.Closer, _ func()) { d.cl.Close() }, ErrDeviceConnectionLost},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDevice(t, stuck)
			rec, w, act := proxyActivity()
			noLeaks(t, func() {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				s, err := OpenStream(ctx, d.conn, StreamRequest{Host: "127.0.0.1", Port: 22}, StreamOptions{Activity: act})
				require.NoError(t, err)
				readGreeting(t, s)
				rerr, werr := make(chan error, 1), make(chan error, 1)
				go func() {
					_, err := s.Read(make([]byte, 10))
					rerr <- err
				}()
				go func() {
					_, err := s.Write(make([]byte, 10<<20)) // more than the channel's window
					werr <- err
				}()
				time.Sleep(50 * time.Millisecond)
				c.end(d, s, cancel)
				within(t, "Read", func() { assert.ErrorIs(t, <-rerr, c.want) })
				within(t, "Write", func() { assert.Error(t, <-werr) })
				require.Eventually(t, func() bool { return len(w.ended(rec)) == 1 }, time.Second, 5*time.Millisecond)
				s.Close()
			})
		})
	}
}

// deafSSH opens channels that block until the connection ends, whatever is done with them.
type deafSSH struct {
	ssh.Conn
	end chan struct{}
}

// Wait: the connection lasts until the test ends it.
func (s deafSSH) Wait() error { <-s.end; return nil }

type deafChannel struct {
	ssh.Channel
	end chan struct{}
}

func (c deafChannel) Read([]byte) (int, error)  { <-c.end; return 0, io.EOF }
func (c deafChannel) Write([]byte) (int, error) { <-c.end; return 0, io.EOF }
func (c deafChannel) Close() error              { <-c.end; return io.EOF }

func (s deafSSH) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	reqs := make(chan *ssh.Request)
	close(reqs)
	return deafChannel{end: s.end}, reqs, nil
}

func TestStreamOfADeadDeviceIsFreedAtOnce(t *testing.T) {
	conn := deafSSH{end: make(chan struct{})}
	noLeaks(t, func() {
		s, err := OpenStream(context.Background(), conn, StreamRequest{Host: "127.0.0.1", Port: 22}, StreamOptions{firstAnswer: time.Millisecond})
		require.NoError(t, err)
		errs := make(chan error, 2)
		go func() { _, err := s.Read(make([]byte, 1)); errs <- err }()
		go func() { _, err := s.Write(make([]byte, 1)); errs <- err }()
		time.Sleep(20 * time.Millisecond)
		within(t, "Close", func() { s.Close() })
		within(t, "Read and Write", func() {
			assert.ErrorIs(t, <-errs, io.ErrClosedPipe)
			assert.ErrorIs(t, <-errs, io.ErrClosedPipe)
		})
		close(conn.end) // the server notices that the connection is dead
	})
}

func TestStreamOpeningIsCancelled(t *testing.T) {
	accept := make(chan struct{})
	d := newDevice(t, func(ch ssh.NewChannel) {
		<-accept
		_, reqs, err := ch.Accept()
		if err == nil {
			go ssh.DiscardRequests(reqs)
		}
	})
	rec, w, act := proxyActivity()
	noLeaks(t, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		_, err := OpenStream(ctx, d.conn, StreamRequest{Host: "127.0.0.1", Port: 22}, StreamOptions{Activity: act})
		require.ErrorIs(t, err, context.DeadlineExceeded)
		close(accept) // the late channel is closed
	})
	assert.Len(t, w.ended(rec), 1)
}

func TestStreamIsLimited(t *testing.T) {
	d := newDevice(t, nil)
	const rate = 100 << 10
	s, err := OpenStream(context.Background(), d.conn, target(t, greetAndEcho), StreamOptions{Rate: func() int64 { return rate }})
	require.NoError(t, err)
	defer s.Close()
	readGreeting(t, s)
	start := time.Now()
	go func() { _, _ = s.Write(make([]byte, rate*3/2)) }()
	_, err = io.ReadFull(s, make([]byte, rate*3/2))
	require.NoError(t, err)
	assert.Greater(t, time.Since(start), 400*time.Millisecond, "a burst of one second's bytes, then the rate")
}

func TestStreamRequestSource(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.9": "203.0.113.9", "::ffff:203.0.113.9": "203.0.113.9", "fe80::1%eth0": "fe80::1", "": "0.0.0.0", "x": "0.0.0.0",
	} {
		ip, port := StreamRequest{SourceIP: in, SourcePort: 70000}.source()
		assert.Equal(t, want, ip.String(), in)
		assert.Zero(t, port)
	}
	assert.False(t, errors.Is(ErrTargetNotAllowed, ErrTargetUnreachable))
}

// Person is additive: a request without it (an older node's) reads as before, and one with it is ignored by an older
// node.
func TestStreamRequestPersonJSON(t *testing.T) {
	b, err := json.Marshal(StreamRequest{Host: "h", Port: 22})
	require.NoError(t, err)
	assert.NotContains(t, string(b), "person")
	var r StreamRequest
	require.NoError(t, json.Unmarshal([]byte(`{"host":"h","port":22,"person":"ann"}`), &r))
	assert.Equal(t, "ann", r.Person)
}

// Without options, a stream still waits up to streamFirstAnswer for the outcome.
func TestStreamDefaultWaitsForTheFirstAnswer(t *testing.T) {
	d := newDevice(t, nil)
	slow := target(t, func(c net.Conn) {
		time.Sleep(200 * time.Millisecond)
		greetAndEcho(c)
	})
	s, err := OpenStream(context.Background(), d.conn, slow, StreamOptions{})
	require.NoError(t, err)
	defer s.Close()
	st := s.(*stream)
	st.readMu.Lock()
	defer st.readMu.Unlock()
	assert.Equal(t, "hello", string(st.rest), "the greeting was waited for")
}
