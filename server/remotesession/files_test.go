package remotesession

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/sessionfiles"
)

func serveFiles(ch ssh.Channel) {
	s, err := sftp.NewServer(ch)
	if err == nil {
		_ = s.Serve()
	}
	_ = ch.Close()
}

func requireNoSession(t *testing.T, err error) {
	t.Helper()
	var e *sessionfiles.Error
	require.ErrorAs(t, err, &e)
	require.Equal(t, ErrNoSession, e)
}

func TestFilesBelongToTheSession(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.sftp = serveFiles
		p, ready := s.open()
		id, token := ready["session_id"].(string), ready["files_token"].(string)
		require.NotEmpty(t, token)
		require.NotEqual(t, ready["resume_token"], token)
		ctx := s.t.Context()

		a, err := s.m.Files(ctx, testOwner, id, token)
		require.NoError(t, err)
		_, err = a.List(ctx, "/")
		require.NoError(t, err)
		assert.Equal(t, "client-1", a.Info.ClientID)
		a.Done()
		p.typed("still here\r")
		p.expectOutput("<still here>")

		for _, o := range []Owner{{Tenant: "acme", Username: "joe"}, {Tenant: "other", Username: "jane"}, {}} {
			_, err = s.m.Files(ctx, o, id, token)
			requireNoSession(t, err)
			_, err = s.m.FilesOfOwner(ctx, o, id)
			requireNoSession(t, err)
		}
		for _, bad := range []string{"", "x", ready["resume_token"].(string)} {
			_, err = s.m.Files(ctx, testOwner, id, bad)
			requireNoSession(t, err)
		}
		_, err = s.m.Files(ctx, testOwner, "other", token)
		requireNoSession(t, err)
		_, err = s.m.FilesForTicket(ctx, "other", id)
		requireNoSession(t, err)
		a, err = s.m.FilesForTicket(ctx, "acme", id)
		require.NoError(t, err)
		a.Done()

		// The page that has the session now has the files too, and only that one.
		_, again := s.resume(ready, p.count())
		_, err = s.m.Files(ctx, testOwner, id, token)
		requireNoSession(t, err)
		token = again["files_token"].(string)
		a, err = s.m.Files(ctx, testOwner, id, token)
		require.NoError(t, err)
		a.Done()

		s.backend.setAuthorize(ErrCheckFailed) // not known: goes on, as the terminal does
		other := s.m.sessions[id].backend.(*fakeBackend)
		other.setAuthorize(ErrCheckFailed)
		a, err = s.m.Files(ctx, testOwner, id, token)
		require.NoError(t, err)
		a.Done()
		other.setAuthorize(errors.New("no tunnels permission"))
		_, err = s.m.Files(ctx, testOwner, id, token)
		require.ErrorIs(t, err, error(errAccessLost))
	})
}

// waiting is the body of an upload that gives a byte now and then, until it is unblocked.
type waiting struct {
	every time.Duration
	stop  chan struct{}
}

func (w *waiting) Read(p []byte) (int, error) {
	select {
	case <-time.After(w.every):
		return copy(p, strings.Repeat("x", 32<<10)), nil
	case <-w.stop:
		return 0, os.ErrDeadlineExceeded
	}
}

func TestTransferAndTheLimitsOfTheSession(t *testing.T) {
	for name, c := range map[string]struct {
		every  time.Duration // of the body
		lose   bool
		lasts  time.Duration
		reason string
	}{
		"traffic keeps it":    {every: 10 * time.Minute, lasts: 3 * time.Hour, reason: ReasonIdle},
		"a stuck one doesn't": {every: 24 * time.Hour, lasts: 30 * time.Minute, reason: ReasonIdle},
		"access lost":         {every: 5 * time.Second, lose: true, lasts: DefaultAuthorizeEvery, reason: ReasonAccessLost},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			run(t, Options{}, func(s *setup) {
				s.device.sftp = serveFiles
				p, ready := s.open()
				id := ready["session_id"].(string)
				a, err := s.m.Files(s.t.Context(), testOwner, id, ready["files_token"].(string))
				require.NoError(t, err)
				defer a.Done()
				size := int64(3*6) * 32 << 10 // three hours at one chunk in ten minutes
				upload, err := a.PrepareUpload(s.t.Context(), sessionfiles.Path(dir+"/f"), size, false)
				require.NoError(t, err)
				if c.lose {
					s.backend.setAuthorize(errors.New("no"))
				}
				body := &waiting{every: c.every, stop: make(chan struct{})}
				start := time.Now()
				_, err = a.Upload(s.t.Context(), upload, io.LimitReader(body, size), func() { close(body.stop) })
				took := time.Since(start)
				if name == "traffic keeps it" {
					require.NoError(t, err)
					assert.InDelta(t, c.lasts, took, float64(time.Minute))
				} else {
					require.ErrorContains(t, err, "The terminal session has ended.")
					assert.InDelta(t, c.lasts, took, float64(time.Minute))
				}
				p.expectExit(c.reason)
			})
		})
	}
}
