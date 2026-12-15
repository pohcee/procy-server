package peer

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/tenant"
)

var streamReq = dispatch.StreamRequest{Host: "127.0.0.1", Port: 22, Scheme: "ssh", SourceIP: "203.0.113.9", SourcePort: 4711}

// forBothTransports runs fn with a pair over mutual TLS and one with the development secret.
func forBothTransports(t *testing.T, fn func(t *testing.T, pr *pair)) {
	t.Run("mTLS", func(t *testing.T) {
		p := newPKI(t)
		fn(t, startPair(t, p.auth(t, "node-b", false, RoleDevice), p.auth(t, "node-a", false, RoleAPI)))
	})
	t.Run("secret", func(t *testing.T) {
		fn(t, startPair(t, NewInsecureSecretAuth("a-long-dev-secret-1"), NewInsecureSecretAuth("a-long-dev-secret-1")))
	})
}

// deviceEnd is the device's side of an open stream. As the local dispatcher's, the stream ends with ctx.
type deviceEnd struct {
	net.Conn
	closed chan struct{} // the stream was closed by the device process
}

type deviceStream struct {
	net.Conn
	once   *sync.Once
	closed chan struct{}
}

func (s deviceStream) Close() error {
	s.once.Do(func() { close(s.closed) })
	return s.Conn.Close()
}

// reconfigure replaces pr's listener by one with other settings.
func (pr *pair) reconfigure(t *testing.T, change func(h *http.Server)) {
	t.Helper()
	srv, err := NewServer(pr.srv.o)
	require.NoError(t, err)
	change(srv.http)
	require.NoError(t, srv.Start("127.0.0.1:0"))
	t.Cleanup(func() { _ = srv.Close() })
	pr.srv, pr.addr = srv, srv.Addr()
	pr.dispatcher.locator = staticLocator{&Location{NodeID: "node-b", PeerAddress: pr.addr}}
}

// serveStreams makes pr's device process hand out streams served by serve.
func serveStreams(pr *pair, serve func(d deviceEnd)) {
	pr.local.stream = func(ctx context.Context, _ string, _ dispatch.StreamRequest) (io.ReadWriteCloser, error) {
		a, b := net.Pipe()
		s := deviceStream{Conn: a, once: &sync.Once{}, closed: make(chan struct{})}
		context.AfterFunc(ctx, func() { s.Close() })
		go serve(deviceEnd{Conn: b, closed: s.closed})
		return s, nil
	}
}

func echo(d deviceEnd) {
	defer d.Close()
	_, _ = io.Copy(d, d)
}

func openStream(t *testing.T, ctx context.Context, pr *pair) io.ReadWriteCloser { //nolint:revive // t first
	t.Helper()
	s, err := pr.dispatcher.OpenStream(ctx, "c1", streamReq)
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

func roundTrip(s io.ReadWriter, n int) error {
	sent, got := make([]byte, n), make([]byte, n)
	_, _ = rand.Read(sent)
	werr := make(chan error, 1)
	go func() {
		_, err := s.Write(sent)
		werr <- err
	}()
	if _, err := io.ReadFull(s, got); err != nil {
		return err
	}
	if !bytes.Equal(sent, got) {
		return fmt.Errorf("other bytes came back")
	}
	return <-werr
}

func waitClosed(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: not closed", what)
	}
}

// noLeaks fails when goroutines started by fn don't go away.
func noLeaks(t *testing.T, fn func()) {
	t.Helper()
	before := runtime.NumGoroutine()
	fn()
	for deadline := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > before; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			b := make([]byte, 1<<20)
			t.Fatalf("%d goroutines, %d before; all:\n%s", runtime.NumGoroutine(), before, b[:runtime.Stack(b, true)])
		}
	}
}

func TestStreamCarriesBytesBothWaysAtOnce(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		serveStreams(pr, echo)
		inner := pr.local.stream
		var got dispatch.StreamRequest
		var client string
		pr.local.stream = func(ctx context.Context, id string, req dispatch.StreamRequest) (io.ReadWriteCloser, error) {
			client, got = id, req
			return inner(ctx, id, req)
		}
		s := openStream(t, ctxA(), pr)
		assert.Equal(t, streamReq, got)
		assert.Equal(t, "c1", client)
		assert.Equal(t, []tenant.ID{"acme"}, pr.local.tenants)

		// typing: each byte comes back before the next is sent, so nothing may wait for more
		for i := 0; i < 50; i++ {
			require.NoError(t, roundTrip(s, 1))
		}
		require.NoError(t, roundTrip(s, 5<<20))
	})
}

func TestStreamOutlivesHeaderTimeout(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		serveStreams(pr, echo)
		pr.reconfigure(t, func(h *http.Server) { h.ReadHeaderTimeout = 100 * time.Millisecond })
		s := openStream(t, ctxA(), pr)
		time.Sleep(300 * time.Millisecond)
		require.NoError(t, roundTrip(s, 10))
	})
}

func TestManyStreamsAndStalledOnes(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		// devices that take nothing: these streams' writers block for good
		serveStreams(pr, func(deviceEnd) {})
		noLeaks(t, func() {
			var stalled []io.ReadWriteCloser
			var blocked sync.WaitGroup
			for i := 0; i < 5; i++ {
				s := openStream(t, ctxA(), pr)
				stalled = append(stalled, s)
				blocked.Add(1)
				go func() {
					defer blocked.Done()
					_, err := s.Write(make([]byte, 64<<20))
					assert.Error(t, err)
				}()
			}
			// a user who reads nothing
			serveStreams(pr, func(d deviceEnd) { _, _ = d.Write(make([]byte, 64<<20)) })
			stalled = append(stalled, openStream(t, ctxA(), pr))
			time.Sleep(200 * time.Millisecond)

			serveStreams(pr, echo)
			var wg sync.WaitGroup
			for i := 0; i < 20; i++ {
				s := openStream(t, ctxA(), pr)
				wg.Add(1)
				go func() {
					defer wg.Done()
					assert.NoError(t, roundTrip(s, 1<<20))
					s.Close()
				}()
			}
			wg.Wait()
			// other calls aren't held up either
			_, err := pr.dispatcher.CheckPort(ctxA(), "c1", &comm.CheckPortRequest{HostPort: "x:1"})
			assert.NoError(t, err)
			for _, s := range stalled {
				s.Close()
			}
			blocked.Wait()
			pr.dispatcher.client.httpClient(&Location{NodeID: "node-b", PeerAddress: pr.addr}).CloseIdleConnections()
		})
	})
}

func TestStreamDeliversEverythingBeforeTheEnd(t *testing.T) {
	data := make([]byte, 3<<20)
	_, _ = rand.Read(data)
	forBothTransports(t, func(t *testing.T, pr *pair) {
		serveStreams(pr, func(d deviceEnd) {
			_, _ = d.Write(data)
			d.Close()
		})
		noLeaks(t, func() {
			s := openStream(t, ctxA(), pr)
			time.Sleep(200 * time.Millisecond)
			got, err := io.ReadAll(s)
			require.NoError(t, err, "the end of the target is a clean end")
			assert.True(t, bytes.Equal(data, got))
			require.Eventually(t, func() bool { _, err := s.Write([]byte("x")); return err != nil }, time.Second, time.Millisecond)
			s.Close()
		})
	})
}

func TestStreamCloseDeliversWhatWasWritten(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		got := make(chan []byte, 1)
		serveStreams(pr, func(d deviceEnd) {
			time.Sleep(50 * time.Millisecond)
			b, _ := io.ReadAll(d)
			got <- b
		})
		noLeaks(t, func() {
			s := openStream(t, ctxA(), pr)
			_, err := s.Write([]byte("exit\n"))
			require.NoError(t, err)
			require.NoError(t, s.Close())
			require.NoError(t, s.Close())
			assert.Equal(t, "exit\n", string(<-got))
			_, err = s.Read(make([]byte, 1))
			assert.ErrorIs(t, err, io.ErrClosedPipe)
			_, err = s.Write([]byte("x"))
			assert.ErrorIs(t, err, io.ErrClosedPipe)
		})
	})
}

// Whatever ends a stream frees a blocked Read, and the device's end.
func TestStreamEnds(t *testing.T) {
	for name, c := range map[string]struct {
		end  func(pr *pair, s io.Closer, cancel func())
		want error
	}{
		"close":     {func(_ *pair, s io.Closer, _ func()) { s.Close() }, io.ErrClosedPipe},
		"context":   {func(_ *pair, _ io.Closer, cancel func()) { cancel() }, context.Canceled},
		"node gone": {func(pr *pair, _ io.Closer, _ func()) { _ = pr.srv.Close() }, dispatch.ErrClientNotConnected},
	} {
		t.Run(name, func(t *testing.T) {
			forBothTransports(t, func(t *testing.T, pr *pair) {
				deviceClosed := make(chan (<-chan struct{}), 1)
				serveStreams(pr, func(d deviceEnd) {
					_, _ = d.Write([]byte("hello"))
					deviceClosed <- d.closed
				})
				noLeaks(t, func() {
					ctx, cancel := context.WithCancel(ctxA())
					defer cancel()
					s := openStream(t, ctx, pr)
					_, err := io.ReadFull(s, make([]byte, 5))
					require.NoError(t, err)
					rerr, werr := make(chan error, 1), make(chan error, 1)
					go func() { _, err := s.Read(make([]byte, 5)); rerr <- err }()
					go func() { _, err := s.Write(make([]byte, 16<<20)); werr <- err }() // the device takes none
					time.Sleep(50 * time.Millisecond)
					c.end(pr, s, cancel)
					for _, ch := range []chan error{rerr, werr} {
						select {
						case err := <-ch:
							assert.Error(t, err)
							if ch == rerr {
								assert.ErrorIs(t, err, c.want)
							}
						case <-time.After(5 * time.Second):
							t.Fatal("Read and Write must return")
						}
					}
					waitClosed(t, "the device's end", <-deviceClosed)
					s.Close()
				})
			})
		})
	}
}

// freezer is a TCP proxy that stops passing anything on, without closing: a node that vanished.
func freezer(t *testing.T, to string) (addr string, freeze func()) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	frozen, done := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(done); l.Close() })
	pass := func(dst, src net.Conn) {
		b := make([]byte, 32<<10)
		for {
			n, err := src.Read(b)
			select {
			case <-frozen:
				<-done
				return
			default:
			}
			if err != nil {
				dst.Close()
				return
			}
			_, _ = dst.Write(b[:n])
		}
	}
	go func() {
		for {
			a, err := l.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", to)
			if err != nil {
				a.Close()
				continue
			}
			go pass(a, b)
			go pass(b, a)
		}
	}()
	return l.Addr().String(), func() { close(frozen) }
}

func TestStreamNoticesAVanishedNode(t *testing.T) {
	p := newPKI(t)
	pr := startPair(t, p.auth(t, "node-b", false, RoleDevice), p.auth(t, "node-a", false, RoleAPI))
	pr.reconfigure(t, func(h *http.Server) {
		h.HTTP2 = &http.HTTP2Config{SendPingTimeout: 100 * time.Millisecond, PingTimeout: 100 * time.Millisecond}
	})
	addr, freeze := freezer(t, pr.addr)
	cl := NewClient(p.auth(t, "node-a", false, RoleAPI))
	cl.streamPingAfter, cl.streamPingTimeout = 100*time.Millisecond, 100*time.Millisecond
	pr.dispatcher = NewDispatcher(staticLocator{&Location{NodeID: "node-b", PeerAddress: addr}}, cl, "node-a", nil)
	deviceClosed := make(chan (<-chan struct{}), 1)
	serveStreams(pr, func(d deviceEnd) {
		deviceClosed <- d.closed
		echo(d)
	})
	s := openStream(t, ctxA(), pr)
	require.NoError(t, roundTrip(s, 10))
	time.Sleep(400 * time.Millisecond) // pings are answered
	require.NoError(t, roundTrip(s, 10))

	freeze()
	rerr := make(chan error, 1)
	go func() { _, err := s.Read(make([]byte, 1)); rerr <- err }()
	select {
	case err := <-rerr:
		assert.ErrorIs(t, err, dispatch.ErrClientNotConnected)
	case <-time.After(5 * time.Second):
		t.Fatal("the api process didn't notice")
	}
	waitClosed(t, "the device's end", <-deviceClosed)
}

func TestStreamErrorsKeepTheirMeaning(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		noLeaks(t, func() {
			for _, want := range []error{dispatch.ErrTargetNotAllowed, dispatch.ErrTargetUnreachable, dispatch.ErrClientNotConnected} {
				pr.local.err = fmt.Errorf("%w: details", want)
				_, err := pr.dispatcher.OpenStream(ctxA(), "c1", streamReq)
				assert.ErrorIs(t, err, want)
			}
			pr.local.err = errors2.APIError{Message: "transfer limit reached", HTTPStatus: http.StatusForbidden, ErrCode: "ERR_CODE_TRANSFER_LIMIT"}
			_, err := pr.dispatcher.OpenStream(ctxA(), "c1", streamReq)
			var ae errors2.APIError
			require.ErrorAs(t, err, &ae)
			assert.Equal(t, http.StatusForbidden, ae.HTTPStatus)
			assert.Equal(t, "ERR_CODE_TRANSFER_LIMIT", ae.ErrCode)

			// refused after the stream was handed out
			pr.local.err = nil
			serveStreams(pr, func(d deviceEnd) { d.Close() })
			s := openStream(t, ctxA(), pr)
			_, err = s.Read(make([]byte, 1))
			assert.ErrorIs(t, err, dispatch.ErrTargetUnreachable)
			s.Close()

			_, err = pr.dispatcher.OpenStream(context.Background(), "c1", streamReq)
			assert.ErrorIs(t, err, tenant.ErrMissing)
		})
	})
}

func TestStreamToANodeWithoutStreams(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		old := http.NewServeMux()
		old.HandleFunc("POST "+pathCall, pr.srv.handleCall)
		pr.reconfigure(t, func(h *http.Server) {
			h.Handler = pr.srv.authorized(old)
			h.Protocols = nil
		})
		_, err := pr.dispatcher.OpenStream(ctxA(), "c1", streamReq)
		assert.ErrorIs(t, err, dispatch.ErrStreamUnsupported)
		assert.NotErrorIs(t, err, dispatch.ErrClientNotConnected)
	})
}

func TestStreamOnlyForAPIProcesses(t *testing.T) {
	p := newPKI(t)
	pr := startPair(t, p.auth(t, "node-b", false, RoleDevice), p.auth(t, "node-c", false, RoleDevice))
	serveStreams(pr, echo)
	_, err := pr.dispatcher.OpenStream(ctxA(), "c1", streamReq)
	require.ErrorContains(t, err, "403")
	assert.NotErrorIs(t, err, dispatch.ErrStreamUnsupported)

	wrong := startPair(t, NewInsecureSecretAuth("a-long-dev-secret-1"), NewInsecureSecretAuth("another-secret-22"))
	serveStreams(wrong, echo)
	_, err = wrong.dispatcher.OpenStream(ctxA(), "c1", streamReq)
	require.ErrorContains(t, err, "401")
	assert.Empty(t, pr.local.tenants)
	assert.Empty(t, wrong.local.tenants, "nothing was opened")

	// the api process checks which node it talks to
	other := startPair(t, p.auth(t, "node-x", false, RoleDevice), p.auth(t, "node-a", false, RoleAPI))
	_, err = other.dispatcher.OpenStream(ctxA(), "c1", streamReq)
	require.ErrorContains(t, err, `expected "node-b"`)
	assert.Empty(t, other.local.tenants)
}

func TestStreamOpeningEnds(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		noLeaks(t, func() {
			release := make(chan struct{})
			pr.local.stream = func(context.Context, string, dispatch.StreamRequest) (io.ReadWriteCloser, error) {
				<-release
				return nil, dispatch.ErrClientNotConnected
			}
			ctx, cancel := context.WithTimeout(ctxA(), 50*time.Millisecond)
			defer cancel()
			_, err := pr.dispatcher.OpenStream(ctx, "c1", streamReq)
			assert.ErrorIs(t, err, context.DeadlineExceeded)
			pr.dispatcher.client.streamAnswer = 50 * time.Millisecond
			_, err = pr.dispatcher.OpenStream(ctxA(), "c1", streamReq)
			assert.ErrorIs(t, err, dispatch.ErrClientNotConnected, "the node doesn't answer")
			close(release)
		})
	})
}

func TestStreamLocalWhenHeldHere(t *testing.T) {
	pr := startPair(t, NewInsecureSecretAuth("a-long-dev-secret-1"), NewInsecureSecretAuth("a-long-dev-secret-1"))
	serveStreams(pr, echo)
	d := NewDispatcher(staticLocator{&Location{NodeID: "node-a"}}, nil, "node-a", nil)
	d.Bind(Binding{Local: pr.local, HasClientListener: true})
	s, err := d.OpenStream(ctxA(), "c1", streamReq)
	require.NoError(t, err)
	defer s.Close()
	assert.NoError(t, roundTrip(s, 100))
}
