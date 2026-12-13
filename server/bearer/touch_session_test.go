package bearer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/session"
)

type recordingUpdater struct {
	saved []session.APISession
	err   error
}

func (u *recordingUpdater) Save(_ context.Context, s session.APISession) (int64, error) {
	u.saved = append(u.saved, s)
	return s.SessionID, u.err
}

func TestTouchSession(t *testing.T) {
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	a := Access{At: now, UserAgent: "ua/2", RemoteAddr: "198.51.100.7:4711"}

	t.Run("extends a session about to expire and records the access in one save", func(t *testing.T) {
		u := &recordingUpdater{}
		s := session.APISession{SessionID: 7, Username: "jo", ExpiresAt: now.Add(time.Minute), UserAgent: "ua/1", IPAddress: "old"}
		require.NoError(t, TouchSession(context.Background(), u, s, a))
		require.Len(t, u.saved, 1)
		got := u.saved[0]
		assert.Equal(t, now.Add(DefaultTokenLifetime), got.ExpiresAt)
		assert.Equal(t, now, got.LastAccessAt)
		assert.Equal(t, "ua/2", got.UserAgent)
		assert.Equal(t, "198.51.100.7:4711", got.IPAddress)
		assert.Equal(t, int64(7), got.SessionID)
	})

	t.Run("never shortens a longer session", func(t *testing.T) {
		u := &recordingUpdater{}
		later := now.Add(30 * 24 * time.Hour)
		require.NoError(t, TouchSession(context.Background(), u, session.APISession{SessionID: 1, ExpiresAt: later}, a))
		assert.Equal(t, later, u.saved[0].ExpiresAt)
	})

	t.Run("a session deleted meanwhile is not an error", func(t *testing.T) {
		u := &recordingUpdater{err: session.ErrNotFound}
		assert.NoError(t, TouchSession(context.Background(), u, session.APISession{SessionID: 1}, a))
	})

	t.Run("other errors are returned", func(t *testing.T) {
		u := &recordingUpdater{err: errors.New("db down")}
		assert.Error(t, TouchSession(context.Background(), u, session.APISession{SessionID: 1}, a))
	})
}
