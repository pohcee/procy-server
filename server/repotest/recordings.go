package repotest

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/share/tenant"
)

var recT0 = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

func newRecording(id, clientID, username string, started time.Time) recordings.Recording {
	return recordings.Recording{ID: id, SessionID: "s-" + id, ClientID: clientID, ClientName: clientID + " name",
		Username: username, Login: "ubuntu", Kind: "ssh", Host: "127.0.0.1", Port: 22, Cols: 80, Rows: 24,
		StartedAt: started, SeenAt: started, State: recordings.StateRecording, Required: true, DataKey: "wrapped"}
}

func chunk(seq int, n int) recordings.Chunk {
	return recordings.Chunk{Seq: seq, AtMs: int64(seq) * 1000, OutputBytes: n * 4, Data: make([]byte, n)}
}

// Recordings checks a recordings.Store. Neither tenant may have rows yet.
func Recordings(t *testing.T, newRepo Factory[recordings.Store]) {
	a, b := Ctx(TenantA), Ctx(TenantB)
	none := recordings.Limits{}

	t.Run("requires tenant", func(t *testing.T) {
		s := newRepo(t)
		ctx := context.Background()
		_, _, err := s.Setting(ctx)
		assert.ErrorIs(t, err, tenant.ErrMissing)
		assert.ErrorIs(t, s.PutSetting(ctx, recordings.Setting{Mode: recordings.On, RetentionDays: 1}), tenant.ErrMissing)
		assert.ErrorIs(t, s.Create(ctx, newRecording("r", "c", "u", recT0)), tenant.ErrMissing)
		assert.ErrorIs(t, s.Append(ctx, "r", chunk(0, 1), none, recT0), tenant.ErrMissing)
		_, err = s.Get(ctx, "r")
		assert.ErrorIs(t, err, tenant.ErrMissing)
		_, _, err = s.List(ctx, recordings.Filter{Limit: 10})
		assert.ErrorIs(t, err, tenant.ErrMissing)
		_, err = s.Used(ctx)
		assert.ErrorIs(t, err, tenant.ErrMissing)
		_, err = s.Expire(ctx, recT0)
		assert.ErrorIs(t, err, tenant.ErrMissing)
		assert.ErrorIs(t, s.Delete(ctx, "r"), tenant.ErrMissing)
	})

	t.Run("settings", func(t *testing.T) {
		s := newRepo(t)
		_, found, err := s.Setting(a)
		require.NoError(t, err)
		assert.False(t, found)

		st := recordings.Setting{Mode: recordings.Required, RetentionDays: 30, UpdatedAt: recT0, UpdatedBy: "jason"}
		require.NoError(t, s.PutSetting(a, st))
		got, found, err := s.Setting(a)
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, recordings.Required, got.Mode)
		assert.Equal(t, 30, got.RetentionDays)
		assert.Equal(t, "jason", got.UpdatedBy)
		assert.True(t, recT0.Equal(got.UpdatedAt))

		require.NoError(t, s.PutSetting(a, recordings.Setting{Mode: recordings.Off, RetentionDays: 7, UpdatedAt: recT0, UpdatedBy: "ida"}))
		got, _, err = s.Setting(a)
		require.NoError(t, err)
		assert.Equal(t, recordings.Off, got.Mode)
		assert.Equal(t, 7, got.RetentionDays)

		_, found, err = s.Setting(b)
		require.NoError(t, err)
		assert.False(t, found, "another organization's setting")
		assert.Error(t, s.PutSetting(a, recordings.Setting{Mode: "always", RetentionDays: 1}))
	})

	t.Run("record", func(t *testing.T) {
		s := newRepo(t)
		require.NoError(t, s.Create(a, newRecording("r1", "c1", "alice", recT0)))
		require.NoError(t, s.Append(a, "r1", chunk(0, 100), none, recT0.Add(time.Second)))
		require.NoError(t, s.Append(a, "r1", chunk(1, 50), none, recT0.Add(2*time.Second)))
		assert.Error(t, s.Append(a, "r1", chunk(1, 50), none, recT0), "a chunk twice")
		assert.Error(t, s.Append(a, "r1", chunk(5, 50), none, recT0), "a chunk out of order")
		require.NoError(t, s.Touch(a, "r1", recT0.Add(time.Minute)))

		got, err := s.Get(a, "r1")
		require.NoError(t, err)
		assert.Equal(t, recordings.StateRecording, got.State)
		assert.Equal(t, 2, got.Chunks)
		assert.EqualValues(t, 150, got.StoredBytes)
		assert.EqualValues(t, 600, got.OutputBytes)
		assert.Nil(t, got.EndedAt)
		assert.True(t, got.Required)
		assert.Equal(t, "wrapped", got.DataKey)
		assert.Equal(t, "c1 name", got.ClientName)
		assert.True(t, recT0.Add(time.Minute).Equal(got.SeenAt), got.SeenAt)

		chunks, err := s.Chunks(a, "r1", 0, 10)
		require.NoError(t, err)
		require.Len(t, chunks, 2)
		assert.Equal(t, 0, chunks[0].Seq)
		assert.Len(t, chunks[0].Data, 100)
		assert.EqualValues(t, 1000, chunks[1].AtMs)
		chunks, err = s.Chunks(a, "r1", 1, 10)
		require.NoError(t, err)
		require.Len(t, chunks, 1)
		chunks, err = s.Chunks(a, "r1", 0, 1)
		require.NoError(t, err)
		require.Len(t, chunks, 1)

		used, err := s.Used(a)
		require.NoError(t, err)
		assert.EqualValues(t, 150, used)

		assert.ErrorIs(t, s.Delete(a, "r1"), recordings.ErrInProgress)
		end := recT0.Add(time.Hour)
		require.NoError(t, s.Finish(a, "r1", recordings.StateComplete, "exited", end, 3600000))
		assert.ErrorIs(t, s.Append(a, "r1", chunk(2, 1), none, end), recordings.ErrEnded)
		require.NoError(t, s.Finish(a, "r1", recordings.StateFailed, "again", end.Add(time.Hour), 1), "a second end changes nothing")
		got, err = s.Get(a, "r1")
		require.NoError(t, err)
		assert.Equal(t, recordings.StateComplete, got.State)
		assert.Equal(t, "exited", got.EndReason)
		require.NotNil(t, got.EndedAt)
		assert.True(t, end.Equal(*got.EndedAt))
		assert.EqualValues(t, 3600000, got.DurationMs)

		require.NoError(t, s.Delete(a, "r1"))
		_, err = s.Get(a, "r1")
		assert.ErrorIs(t, err, recordings.ErrNotFound)
		chunks, err = s.Chunks(a, "r1", 0, 10)
		require.NoError(t, err)
		assert.Empty(t, chunks, "the chunks are gone too")
		assert.ErrorIs(t, s.Delete(a, "r1"), recordings.ErrNotFound)
		assert.ErrorIs(t, s.Append(a, "gone", chunk(0, 1), none, end), recordings.ErrEnded)
	})

	t.Run("limits", func(t *testing.T) {
		s := newRepo(t)
		require.NoError(t, s.Create(a, newRecording("r1", "c1", "alice", recT0)))
		require.NoError(t, s.Create(a, newRecording("r2", "c1", "alice", recT0)))
		require.NoError(t, s.Create(b, newRecording("r3", "c1", "alice", recT0)))
		limits := recordings.Limits{Session: 100, Organization: 150}
		require.NoError(t, s.Append(a, "r1", chunk(0, 100), limits, recT0))
		assert.ErrorIs(t, s.Append(a, "r1", chunk(1, 1), limits, recT0), recordings.ErrSessionFull)
		require.NoError(t, s.Append(a, "r2", chunk(0, 50), limits, recT0))
		assert.ErrorIs(t, s.Append(a, "r2", chunk(1, 1), limits, recT0), recordings.ErrOrganizationFull)
		require.NoError(t, s.Append(b, "r3", chunk(0, 100), limits, recT0), "another organization counts on its own")
		got, err := s.Get(a, "r2")
		require.NoError(t, err)
		assert.Equal(t, 1, got.Chunks, "nothing stored when refused")
	})

	t.Run("organizations", func(t *testing.T) {
		s := newRepo(t)
		require.NoError(t, s.Create(a, newRecording("r1", "c1", "alice", recT0)))
		require.NoError(t, s.Append(a, "r1", chunk(0, 10), none, recT0))

		_, err := s.Get(b, "r1")
		assert.ErrorIs(t, err, recordings.ErrNotFound)
		list, count, err := s.List(b, recordings.Filter{Limit: 10})
		require.NoError(t, err)
		assert.Empty(t, list)
		assert.Zero(t, count)
		chunks, err := s.Chunks(b, "r1", 0, 10)
		require.NoError(t, err)
		assert.Empty(t, chunks)
		assert.ErrorIs(t, s.Append(b, "r1", chunk(1, 10), none, recT0), recordings.ErrEnded)
		require.NoError(t, s.Finish(b, "r1", recordings.StateComplete, "x", recT0, 0))
		require.NoError(t, s.Touch(b, "r1", recT0))
		assert.ErrorIs(t, s.Delete(b, "r1"), recordings.ErrNotFound)
		n, err := s.Interrupt(b, recT0.Add(time.Hour))
		require.NoError(t, err)
		assert.Zero(t, n)
		used, err := s.Used(b)
		require.NoError(t, err)
		assert.Zero(t, used)

		got, err := s.Get(a, "r1")
		require.NoError(t, err)
		assert.Equal(t, recordings.StateRecording, got.State, "untouched by the other organization")
		assert.Equal(t, 1, got.Chunks)
	})

	t.Run("list", func(t *testing.T) {
		s := newRepo(t)
		for i, r := range []recordings.Recording{
			newRecording("r1", "c1", "alice", recT0),
			newRecording("r2", "c2", "alice", recT0.Add(time.Hour)),
			newRecording("r3", "c1", "bob", recT0.Add(2*time.Hour)),
		} {
			require.NoError(t, s.Create(a, r), i)
		}
		ids := func(f recordings.Filter) ([]string, int) {
			t.Helper()
			if f.Limit == 0 {
				f.Limit = 10
			}
			list, count, err := s.List(a, f)
			require.NoError(t, err)
			var res []string
			for _, r := range list {
				res = append(res, r.ID)
			}
			return res, count
		}
		got, count := ids(recordings.Filter{})
		assert.Equal(t, []string{"r3", "r2", "r1"}, got, "newest first")
		assert.Equal(t, 3, count)
		got, _ = ids(recordings.Filter{ClientID: "c1"})
		assert.Equal(t, []string{"r3", "r1"}, got)
		got, _ = ids(recordings.Filter{Username: "alice"})
		assert.Equal(t, []string{"r2", "r1"}, got)
		got, _ = ids(recordings.Filter{Since: recT0.Add(time.Hour), Until: recT0.Add(2 * time.Hour)})
		assert.Equal(t, []string{"r2"}, got)
		got, count = ids(recordings.Filter{Limit: 1, Offset: 1})
		assert.Equal(t, []string{"r2"}, got)
		assert.Equal(t, 3, count, "the count ignores paging")
	})

	t.Run("interrupt and expire", func(t *testing.T) {
		s := newRepo(t)
		live := newRecording("live", "c1", "alice", recT0)
		require.NoError(t, s.Create(a, live))
		stale := newRecording("stale", "c1", "alice", recT0)
		require.NoError(t, s.Create(a, stale))
		require.NoError(t, s.Append(a, "stale", chunk(0, 10), none, recT0.Add(time.Minute)))
		require.NoError(t, s.Touch(a, "live", recT0.Add(10*time.Minute)))
		old := newRecording("old", "c1", "alice", recT0.Add(-48*time.Hour))
		require.NoError(t, s.Create(a, old))
		require.NoError(t, s.Append(a, "old", chunk(0, 10), none, recT0))
		require.NoError(t, s.Finish(a, "old", recordings.StateComplete, "exited", recT0.Add(-47*time.Hour), 1))
		require.NoError(t, s.Create(b, newRecording("other", "c1", "alice", recT0.Add(-48*time.Hour))))
		require.NoError(t, s.Finish(b, "other", recordings.StateComplete, "exited", recT0.Add(-47*time.Hour), 1))

		n, err := s.Interrupt(a, recT0.Add(5*time.Minute))
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		got, err := s.Get(a, "stale")
		require.NoError(t, err)
		assert.Equal(t, recordings.StateInterrupted, got.State)
		require.NotNil(t, got.EndedAt)
		assert.True(t, recT0.Add(time.Minute).Equal(*got.EndedAt), "ended when last seen")
		assert.EqualValues(t, time.Minute.Milliseconds(), got.DurationMs)
		got, err = s.Get(a, "live")
		require.NoError(t, err)
		assert.Equal(t, recordings.StateRecording, got.State)

		// a recorder that comes back takes it up again
		require.NoError(t, s.Append(a, "stale", chunk(1, 10), none, recT0.Add(6*time.Minute)))
		got, err = s.Get(a, "stale")
		require.NoError(t, err)
		assert.Equal(t, recordings.StateRecording, got.State)
		assert.Nil(t, got.EndedAt)

		n, err = s.Expire(a, recT0.Add(-24*time.Hour))
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		_, err = s.Get(a, "old")
		assert.ErrorIs(t, err, recordings.ErrNotFound)
		chunks, err := s.Chunks(a, "old", 0, 10)
		require.NoError(t, err)
		assert.Empty(t, chunks)
		_, err = s.Get(a, "live")
		require.NoError(t, err, "a recording that hasn't ended is kept")
		_, err = s.Get(b, "other")
		require.NoError(t, err, "another organization's are its own business")

		tenants, err := s.Tenants(context.Background())
		require.NoError(t, err)
		assert.Subset(t, tenants, []tenant.ID{TenantA, TenantB})
	})
}
