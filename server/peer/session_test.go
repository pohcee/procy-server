package peer

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/dispatch"
)

var sessionReq = dispatch.SessionRequest{
	StreamRequest: streamReq, Username: "jason", PersonKey: "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU",
	ConnectionID: "conn-1",
}

// serveSessions makes pr's device process open sessions served by serve, as encrypted when encrypted; it records the
// requests.
func serveSessions(pr *pair, encrypted bool, serve func(d deviceEnd)) *[]dispatch.SessionRequest {
	var mu sync.Mutex
	var seen []dispatch.SessionRequest
	pr.local.session = func(ctx context.Context, _ string, req dispatch.SessionRequest) (*dispatch.Session, error) {
		mu.Lock()
		seen = append(seen, req)
		mu.Unlock()
		if req.EndToEnd && !encrypted {
			return nil, dispatch.ErrDeviceOld
		}
		a, b := net.Pipe()
		s := deviceStream{Conn: a, once: &sync.Once{}, closed: make(chan struct{})}
		context.AfterFunc(ctx, func() { s.Close() })
		go serve(deviceEnd{Conn: b, closed: s.closed})
		if encrypted {
			return &dispatch.Session{ReadWriteCloser: s, Encrypted: true, DeviceKey: "SHA256:dev"}, nil
		}
		return &dispatch.Session{ReadWriteCloser: s, Reason: "device_old"}, nil
	}
	return &seen
}

func TestPeerSession(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		seen := serveSessions(pr, true, echo)
		s, err := pr.dispatcher.OpenSession(ctxA(), "c1", sessionReq)
		require.NoError(t, err)
		defer s.Close()
		assert.True(t, s.Encrypted)
		assert.Equal(t, "SHA256:dev", s.DeviceKey)
		assert.NoError(t, roundTrip(s, 1<<20))
		require.Len(t, *seen, 1)
		assert.Equal(t, sessionReq, (*seen)[0], "the whole request reaches the device's node")

		serveSessions(pr, false, echo)
		plain, err := pr.dispatcher.OpenSession(ctxA(), "c1", sessionReq)
		require.NoError(t, err)
		defer plain.Close()
		assert.False(t, plain.Encrypted)
		assert.Equal(t, "device_old", plain.Reason)
		assert.NoError(t, roundTrip(plain, 100))
	})
}

func TestPeerSessionErrors(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		serveSessions(pr, false, echo)
		e2e := sessionReq
		e2e.EndToEnd = true
		_, err := pr.dispatcher.OpenSession(ctxA(), "c1", e2e)
		assert.ErrorIs(t, err, dispatch.ErrDeviceOld)
		pr.local.err = dispatch.ErrTargetNotAllowed
		_, err = pr.dispatcher.OpenSession(ctxA(), "c1", sessionReq)
		assert.ErrorIs(t, err, dispatch.ErrTargetNotAllowed)
	})
}

// A device session that ends without a byte isn't an unreachable target: the device said so inside its TLS.
func TestPeerSessionEmptyIsNotUnreachable(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		serveSessions(pr, true, func(d deviceEnd) { d.Close() })
		s, err := pr.dispatcher.OpenSession(ctxA(), "c1", sessionReq)
		require.NoError(t, err)
		defer s.Close()
		_, err = s.Read(make([]byte, 10))
		assert.ErrorIs(t, err, io.EOF)
	})
}

func TestPeerSessionOldNode(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		seen := serveSessions(pr, true, echo)
		old := http.NewServeMux()
		old.HandleFunc("POST "+pathCall, pr.srv.handleCall)
		old.HandleFunc("POST "+pathStream, pr.srv.handleStream)
		pr.reconfigure(t, func(h *http.Server) { h.Handler = pr.srv.authorized(old) })
		e2e := sessionReq
		e2e.EndToEnd = true
		_, err := pr.dispatcher.OpenSession(ctxA(), "c1", e2e)
		assert.ErrorIs(t, err, dispatch.ErrStreamUnsupported)
		assert.Empty(t, *seen, "nothing was opened on the device")
	})
}

func TestPeerSessionAuth(t *testing.T) {
	p := newPKI(t)
	pr := startPair(t, p.auth(t, "node-b", false, RoleDevice), p.auth(t, "node-c", false, RoleDevice))
	seen := serveSessions(pr, true, echo)
	_, err := pr.dispatcher.OpenSession(ctxA(), "c1", sessionReq)
	require.ErrorContains(t, err, "403")
	assert.NotErrorIs(t, err, dispatch.ErrStreamUnsupported)
	assert.Empty(t, *seen)
}

func TestPeerSessionEnds(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		ends := make(chan deviceEnd, 1)
		serveSessions(pr, true, func(d deviceEnd) { ends <- d })
		s, err := pr.dispatcher.OpenSession(ctxA(), "c1", sessionReq)
		require.NoError(t, err)
		d := <-ends
		start := time.Now()
		require.NoError(t, s.Close())
		waitClosed(t, "the device's end", d.closed)
		assert.Less(t, time.Since(start), 2*time.Second)

		// and the reverse
		s, err = pr.dispatcher.OpenSession(ctxA(), "c1", sessionReq)
		require.NoError(t, err)
		defer s.Close()
		d = <-ends
		_ = d.Close()
		done := make(chan error, 1)
		go func() { _, err := io.ReadAll(s); done <- err }()
		select {
		case err := <-done:
			assert.NoError(t, err, "a clean end")
		case <-time.After(time.Second):
			t.Fatal("the api process's end didn't end")
		}
	})
}
