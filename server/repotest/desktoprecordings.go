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

func newDesktop(id string, started time.Time) recordings.Recording {
	r := newRecording(id, "c1", "alice", started)
	r.Kind, r.Cols, r.Rows, r.Port, r.PictureEveryMs = recordings.KindDesktop, 1280, 800, 3389, 1000
	return r
}

func part(seq int, stored int64) recordings.Part {
	return recordings.Part{Seq: seq, AtMs: int64(seq) * 10000, EndMs: int64(seq)*10000 + 9000, Screen: seq%2 == 0,
		Width: 1280, Height: 800, PlainBytes: int(stored) - recordings.BlobOverhead, StoredBytes: stored,
		Tag: []byte{byte(seq % 256), 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}} //nolint:gosec // G115: below 256
}

func desktopRow(ctx context.Context, t *testing.T, s recordings.Store, id string) (recordings.DesktopRow, bool) {
	t.Helper()
	rows, err := s.DesktopRows(ctx)
	require.NoError(t, err)
	for _, r := range rows {
		if r.ID == id {
			return r, true
		}
	}
	return recordings.DesktopRow{}, false
}

// DesktopRecordings checks the desktop part of a recordings.Store. Neither tenant may have rows yet.
func DesktopRecordings(t *testing.T, newRepo Factory[recordings.Store]) {
	a, b := Ctx(TenantA), Ctx(TenantB)
	none := recordings.Limits{}

	t.Run("requires tenant", func(t *testing.T) {
		s := newRepo(t)
		ctx := context.Background()
		_, err := s.DesktopRows(ctx)
		assert.ErrorIs(t, err, tenant.ErrMissing)
		assert.ErrorIs(t, s.CountBlob(ctx, "d", part(0, 300), none), tenant.ErrMissing)
		_, err = s.Parts(ctx, "d")
		assert.ErrorIs(t, err, tenant.ErrMissing)
		_, err = s.DesktopUsed(ctx)
		assert.ErrorIs(t, err, tenant.ErrMissing)
	})

	t.Run("settings", func(t *testing.T) {
		s := newRepo(t)
		require.NoError(t, s.PutSetting(a, recordings.Setting{Mode: recordings.Off, RetentionDays: 30, DesktopMode: recordings.Required}))
		got, _, err := s.Setting(a)
		require.NoError(t, err)
		assert.Equal(t, recordings.Required, got.DesktopMode)
		assert.Equal(t, recordings.Off, got.Mode, "apart from terminals")
		require.NoError(t, s.PutSetting(a, recordings.Setting{Mode: recordings.On, RetentionDays: 30}))
		got, _, err = s.Setting(a)
		require.NoError(t, err)
		assert.Equal(t, recordings.Off, got.DesktopMode, "none given: off")
		assert.Error(t, s.PutSetting(a, recordings.Setting{Mode: recordings.On, RetentionDays: 1, DesktopMode: "always"}))
	})

	t.Run("record", func(t *testing.T) {
		s := newRepo(t)
		require.NoError(t, s.Create(a, newDesktop("d1", recT0)))
		require.NoError(t, s.Create(a, newRecording("t1", "c1", "alice", recT0)))
		require.NoError(t, s.Append(a, "t1", chunk(0, 100), none))

		require.NoError(t, s.CountBlob(a, "d1", part(0, 1000), none))
		require.NoError(t, s.CountBlob(a, "d1", part(1, 2000), none))
		assert.Error(t, s.CountBlob(a, "d1", part(1, 2000), none), "a part twice")
		assert.Error(t, s.CountBlob(a, "d1", part(3, 2000), none), "a part out of order")
		assert.ErrorIs(t, s.CountBlob(a, "t1", part(0, 1000), none), recordings.ErrEnded, "not a desktop")
		assert.ErrorIs(t, s.CountBlob(a, "gone", part(0, 1000), none), recordings.ErrEnded)

		got, err := s.Get(a, "d1")
		require.NoError(t, err)
		assert.Equal(t, recordings.KindDesktop, got.Kind)
		assert.Equal(t, 2, got.Blobs)
		assert.EqualValues(t, 3000, got.DesktopBytes)
		assert.EqualValues(t, 3000-2*recordings.BlobOverhead, got.OutputBytes)
		assert.EqualValues(t, 1000, got.PictureEveryMs)
		assert.Zero(t, got.Chunks, "what 0.36 reads: nothing of terminals")
		assert.Zero(t, got.StoredBytes)
		assert.Nil(t, got.Seal)

		parts, err := s.Parts(a, "d1")
		require.NoError(t, err)
		require.Len(t, parts, 2)
		assert.Equal(t, part(0, 1000), parts[0])
		assert.Equal(t, part(1, 2000), parts[1])

		used, err := s.DesktopUsed(a)
		require.NoError(t, err)
		assert.EqualValues(t, 3000, used)
		used, err = s.Used(a)
		require.NoError(t, err)
		assert.EqualValues(t, 100+recordings.ChunkOverhead, used, "counted apart from terminals")

		row, ok := desktopRow(a, t, s, "d1")
		require.True(t, ok)
		assert.Equal(t, recordings.DesktopRow{ID: "d1", Blobs: 2}, row)
		_, ok = desktopRow(a, t, s, "t1")
		assert.False(t, ok, "terminals aren't desktop rows")

		// a part that couldn't be written is taken back; only the last one
		require.NoError(t, s.UncountBlob(a, "d1", 0, 1000), "not the last: nothing")
		require.NoError(t, s.UncountBlob(a, "d1", 1, 2000))
		got, err = s.Get(a, "d1")
		require.NoError(t, err)
		assert.Equal(t, 1, got.Blobs)
		assert.EqualValues(t, 1000, got.DesktopBytes)
		assert.EqualValues(t, 1000-recordings.BlobOverhead, got.OutputBytes)
		parts, err = s.Parts(a, "d1")
		require.NoError(t, err)
		assert.Len(t, parts, 1)
		used, err = s.DesktopUsed(a)
		require.NoError(t, err)
		assert.EqualValues(t, 1000, used)
		require.NoError(t, s.CountBlob(a, "d1", part(1, 500), none), "its number again")

		assert.ErrorIs(t, s.StartDelete(a, "d1"), recordings.ErrInProgress)
		end := recT0.Add(time.Minute)
		require.NoError(t, s.FinishDesktop(a, "d1", recordings.StateComplete, "closed", end, 60000, []byte("seal")))
		require.NoError(t, s.FinishDesktop(a, "d1", recordings.StateFailed, "again", end.Add(time.Hour), 1, nil), "a second end changes nothing")
		assert.ErrorIs(t, s.CountBlob(a, "d1", part(2, 500), none), recordings.ErrEnded)
		got, err = s.Get(a, "d1")
		require.NoError(t, err)
		assert.Equal(t, recordings.StateComplete, got.State)
		assert.Equal(t, "closed", got.EndReason)
		assert.EqualValues(t, 60000, got.DurationMs)
		assert.Equal(t, []byte("seal"), got.DesktopSeal)
		assert.Nil(t, got.Seal, "0.36 reads it as unsealed")
		row, _ = desktopRow(a, t, s, "d1")
		assert.True(t, row.Ended)

		require.NoError(t, s.MarkMissing(a, "d1", 1))
		got, err = s.Get(a, "d1")
		require.NoError(t, err)
		assert.Equal(t, 1, got.MissingBlobs)

		// deleting: mark, (blobs go), row
		require.NoError(t, s.DeleteRow(a, "d1"), "not marked: kept")
		_, err = s.Get(a, "d1")
		require.NoError(t, err)
		require.NoError(t, s.StartDelete(a, "d1"))
		require.NoError(t, s.StartDelete(a, "d1"), "marked already")
		_, err = s.Get(a, "d1")
		assert.ErrorIs(t, err, recordings.ErrNotFound, "being deleted: not shown")
		list, count, err := s.List(a, recordings.Filter{Limit: 10})
		require.NoError(t, err)
		assert.Len(t, list, 1)
		assert.Equal(t, 1, count)
		row, ok = desktopRow(a, t, s, "d1")
		require.True(t, ok, "the sweeper still sees it")
		assert.True(t, row.Deleting)
		assert.ErrorIs(t, s.CountBlob(a, "d1", part(2, 500), none), recordings.ErrEnded)

		require.NoError(t, s.DeleteRow(a, "d1"))
		require.NoError(t, s.DeleteRow(a, "d1"), "gone already")
		_, ok = desktopRow(a, t, s, "d1")
		assert.False(t, ok)
		parts, err = s.Parts(a, "d1")
		require.NoError(t, err)
		assert.Empty(t, parts, "the parts go with it")
		used, err = s.DesktopUsed(a)
		require.NoError(t, err)
		assert.Zero(t, used)
		assert.ErrorIs(t, s.StartDelete(a, "d1"), recordings.ErrNotFound)
		assert.ErrorIs(t, s.StartDelete(a, "t1"), recordings.ErrNotFound, "not a desktop")
	})

	t.Run("limits", func(t *testing.T) {
		s := newRepo(t)
		require.NoError(t, s.Create(a, newDesktop("d1", recT0)))
		require.NoError(t, s.Create(a, newDesktop("d2", recT0)))
		require.NoError(t, s.Create(b, newDesktop("d3", recT0)))
		require.NoError(t, s.Create(a, newRecording("t1", "c1", "alice", recT0)))
		require.NoError(t, s.Append(a, "t1", chunk(0, 5000), none))
		limits := recordings.Limits{Session: 1000, Organization: 1500}
		require.NoError(t, s.CountBlob(a, "d1", part(0, 1000), limits), "terminals don't count")
		assert.ErrorIs(t, s.CountBlob(a, "d1", part(1, 300), limits), recordings.ErrSessionFull)
		require.NoError(t, s.CountBlob(a, "d2", part(0, 500), limits))
		assert.ErrorIs(t, s.CountBlob(a, "d2", part(1, 300), limits), recordings.ErrOrganizationFull)
		require.NoError(t, s.CountBlob(b, "d3", part(0, 1000), limits), "another organization counts on its own")
		got, err := s.Get(a, "d2")
		require.NoError(t, err)
		assert.Equal(t, 1, got.Blobs, "nothing counted when refused")
		parts, err := s.Parts(a, "d2")
		require.NoError(t, err)
		assert.Len(t, parts, 1)
		used, err := s.DesktopUsed(a)
		require.NoError(t, err)
		assert.EqualValues(t, 1500, used)
	})

	t.Run("organizations", func(t *testing.T) {
		s := newRepo(t)
		require.NoError(t, s.Create(a, newDesktop("d1", recT0)))
		require.NoError(t, s.CountBlob(a, "d1", part(0, 1000), none))

		assert.ErrorIs(t, s.CountBlob(b, "d1", part(1, 1000), none), recordings.ErrEnded)
		parts, err := s.Parts(b, "d1")
		require.NoError(t, err)
		assert.Empty(t, parts)
		rows, err := s.DesktopRows(b)
		require.NoError(t, err)
		assert.Empty(t, rows)
		require.NoError(t, s.UncountBlob(b, "d1", 0, 1000))
		require.NoError(t, s.FinishDesktop(b, "d1", recordings.StateComplete, "x", recT0, 0, nil))
		assert.ErrorIs(t, s.StartDelete(b, "d1"), recordings.ErrNotFound)
		require.NoError(t, s.MarkMissing(b, "d1", 5))
		used, err := s.DesktopUsed(b)
		require.NoError(t, err)
		assert.Zero(t, used)

		got, err := s.Get(a, "d1")
		require.NoError(t, err)
		assert.Equal(t, recordings.StateRecording, got.State, "untouched by the other organization")
		assert.Equal(t, 1, got.Blobs)
		assert.Zero(t, got.MissingBlobs)
	})

	t.Run("list by kind", func(t *testing.T) {
		s := newRepo(t)
		require.NoError(t, s.Create(a, newRecording("t1", "c1", "alice", recT0)))
		require.NoError(t, s.Create(a, newDesktop("d1", recT0.Add(time.Hour))))
		ids := func(kinds []string) []string {
			t.Helper()
			list, _, err := s.List(a, recordings.Filter{Limit: 10, Kinds: kinds})
			require.NoError(t, err)
			var res []string
			for _, r := range list {
				res = append(res, r.ID)
			}
			return res
		}
		assert.Equal(t, []string{"d1", "t1"}, ids(nil))
		assert.Equal(t, []string{"t1"}, ids([]string{"ssh"}))
		assert.Equal(t, []string{"d1"}, ids([]string{recordings.KindDesktop}))
		assert.Empty(t, ids([]string{}))
	})

	t.Run("interrupt, take up again, expire", func(t *testing.T) {
		s := newRepo(t)
		require.NoError(t, s.Create(a, newDesktop("stale", recT0)))
		require.NoError(t, s.CountBlob(a, "stale", part(0, 1000), none))
		// generous times: another machine may take a while between two statements
		time.Sleep(2100 * time.Millisecond)
		n, err := s.Interrupt(a, 2*time.Second)
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		got, err := s.Get(a, "stale")
		require.NoError(t, err)
		assert.Equal(t, recordings.StateInterrupted, got.State)
		require.NoError(t, s.CountBlob(a, "stale", part(1, 1000), none), "a recorder that comes back takes it up again")
		got, err = s.Get(a, "stale")
		require.NoError(t, err)
		assert.Equal(t, recordings.StateRecording, got.State)
		assert.Nil(t, got.EndedAt)

		old := newDesktop("old", recT0.Add(-48*time.Hour))
		require.NoError(t, s.Create(a, old))
		require.NoError(t, s.CountBlob(a, "old", part(0, 700), none))
		require.NoError(t, s.FinishDesktop(a, "old", recordings.StateComplete, "closed", recT0.Add(-47*time.Hour), 1, nil))
		oldTerm := newRecording("oldterm", "c1", "alice", recT0.Add(-48*time.Hour))
		require.NoError(t, s.Create(a, oldTerm))
		require.NoError(t, s.Finish(a, "oldterm", recordings.StateComplete, "exited", recT0.Add(-47*time.Hour), 1, nil))

		n, err = s.Expire(a, recT0.Add(-24*time.Hour))
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		_, err = s.Get(a, "oldterm")
		assert.ErrorIs(t, err, recordings.ErrNotFound)
		_, err = s.Get(a, "old")
		assert.ErrorIs(t, err, recordings.ErrNotFound, "marked for deletion")
		row, ok := desktopRow(a, t, s, "old")
		require.True(t, ok, "its blobs go first, then the row")
		assert.True(t, row.Deleting)
		used, err := s.DesktopUsed(a)
		require.NoError(t, err)
		assert.EqualValues(t, 2700, used, "counted until its row goes")
		n, err = s.Expire(a, recT0.Add(-24*time.Hour))
		require.NoError(t, err)
		assert.Zero(t, n, "marked once")
		_, err = s.Get(a, "stale")
		require.NoError(t, err, "a recording that hasn't ended is kept")
	})

	t.Run("reconcile", func(t *testing.T) {
		s := newRepo(t)
		require.NoError(t, s.Create(a, newDesktop("d1", recT0)))
		require.NoError(t, s.CountBlob(a, "d1", part(0, 1000), none))
		require.NoError(t, s.Create(a, newRecording("t1", "c1", "alice", recT0)))
		require.NoError(t, s.Append(a, "t1", chunk(0, 10), none))
		before, after, err := s.Reconcile(a)
		require.NoError(t, err)
		assert.EqualValues(t, 10+recordings.ChunkOverhead, before, "terminals only")
		assert.EqualValues(t, before, after)
		used, err := s.DesktopUsed(a)
		require.NoError(t, err)
		assert.EqualValues(t, 1000, used)
	})
}
