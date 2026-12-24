package recordings_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/recordings"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/repotest"
)

func openDB(t *testing.T) *sqlx.DB {
	t.Helper()
	return openDBAt(t, filepath.Join(t.TempDir(), "recordings.db"))
}

func openDBAt(t *testing.T, path string) *sqlx.DB {
	t.Helper()
	db, err := sqlite.New(path, migration.FS, sqlite.DataSourceOptions{WALEnabled: true, MaxOpenConnections: 1})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSQLiteRecordingsContract(t *testing.T) {
	repotest.Recordings(t, func(t *testing.T) recordings.Store { return recordings.NewSQLiteStore(openDB(t)) })
}

func TestSQLiteDesktopRecordingsContract(t *testing.T) {
	repotest.DesktopRecordings(t, func(t *testing.T) recordings.Store { return recordings.NewSQLiteStore(openDB(t)) })
}

func TestSQLiteReconcileCorrectsTheCounter(t *testing.T) {
	db := openDB(t)
	s := recordings.NewSQLiteStore(db)
	a := repotest.Ctx(repotest.TenantA)
	now := time.Now().UTC()
	require.NoError(t, s.Create(a, recordings.Recording{ID: "r1", ClientID: "c", Username: "u", Kind: "ssh", StartedAt: now,
		SeenAt: now, DataKey: "k"}))
	require.NoError(t, s.Append(a, "r1", recordings.Chunk{Seq: 0, Data: []byte("12345")}, recordings.Limits{}))
	want := int64(5 + recordings.ChunkOverhead)

	db.MustExec("UPDATE recording_usage SET stored_bytes = 99999")
	before, after, err := s.Reconcile(a)
	require.NoError(t, err)
	assert.EqualValues(t, 99999, before)
	assert.Equal(t, want, after)
	used, err := s.Used(a)
	require.NoError(t, err)
	assert.Equal(t, want, used)

	db.MustExec("DELETE FROM recording_usage")
	_, after, err = s.Reconcile(a)
	require.NoError(t, err)
	assert.Equal(t, want, after, "a missing row is made again")
	used, err = s.Used(a)
	require.NoError(t, err)
	assert.Equal(t, want, used)
}

// A desktop recording deleted by a release that doesn't know desktops (0.37 on this database) takes its parts with it,
// and parts left without a recording are deleted by Reconcile.
func TestSQLiteDesktopPartsGoWithTheirRecording(t *testing.T) {
	db := openDB(t)
	s := recordings.NewSQLiteStore(db)
	a := repotest.Ctx(repotest.TenantA)
	now := time.Now().UTC()
	for _, id := range []string{"d1", "d2"} {
		require.NoError(t, s.Create(a, recordings.Recording{ID: id, ClientID: "c", Username: "u", Kind: recordings.KindDesktop,
			StartedAt: now, SeenAt: now, DataKey: "k"}))
		require.NoError(t, s.CountBlob(a, id, recordings.Part{Seq: 0, Screen: true, Width: 10, Height: 10, PlainBytes: 10,
			StoredBytes: 100, Tag: []byte("tag")}, recordings.Limits{}))
	}
	parts := func() (n int) {
		require.NoError(t, db.Get(&n, "SELECT count(*) FROM desktop_recording_parts"))
		return n
	}
	require.Equal(t, 2, parts())

	db.MustExec("DELETE FROM session_recordings WHERE id = 'd1'") // as 0.37 deletes a recording
	assert.Equal(t, 1, parts())

	db.MustExec("DROP TRIGGER desktop_recording_parts_go") // as if they had been left some other way
	db.MustExec("DELETE FROM session_recordings WHERE id = 'd2'")
	require.Equal(t, 1, parts())
	_, _, err := s.Reconcile(a)
	require.NoError(t, err)
	assert.Equal(t, 0, parts())
}
