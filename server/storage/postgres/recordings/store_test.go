package recordings

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	rec "github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// TestMain runs the Postgres tests of the package against RPORT_TEST_POSTGRES_URL (or "embedded"); without it they
// are skipped.
func TestMain(m *testing.M) { pgtest.Main(m) }

func TestStore(t *testing.T) {
	repotest.Recordings(t, func(t *testing.T) rec.Store { return New(pgtest.New(t, repotest.TenantA, repotest.TenantB).App) })
}

func TestDesktopStore(t *testing.T) {
	repotest.DesktopRecordings(t, func(t *testing.T) rec.Store { return New(pgtest.New(t, repotest.TenantA, repotest.TenantB).App) })
}

// Row-level security keeps one organization out of another's rows, whatever the query says.
func TestRowLevelSecurity(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	s := New(d.App)
	a := repotest.Ctx(repotest.TenantA)
	now := time.Now().UTC()
	require.NoError(t, s.Create(a, rec.Recording{ID: "r1", ClientID: "c", Username: "u", Kind: "ssh", StartedAt: now,
		SeenAt: now, DataKey: "k"}))
	require.NoError(t, s.Append(a, "r1", rec.Chunk{Seq: 0, Data: []byte("x")}, rec.Limits{}))
	require.NoError(t, s.PutSetting(a, rec.Setting{Mode: rec.On, RetentionDays: 3, UpdatedAt: now}))

	for _, table := range []string{"session_recordings", "session_recording_chunks", "recording_settings", "recording_usage"} {
		tx := d.App.MustBegin()
		tx.MustExec("SELECT set_config('rport.tenant_id', 'b', true)")
		var n int
		require.NoError(t, tx.Get(&n, "SELECT count(*) FROM "+table))
		assert.Zero(t, n, table)
		res, err := tx.Exec("DELETE FROM " + table)
		require.NoError(t, err)
		gone, _ := res.RowsAffected()
		assert.Zero(t, gone, table)
		_, err = tx.Exec("INSERT INTO recording_settings (tenant_id, mode, retention_days) VALUES ('a', 'off', 1) ON CONFLICT DO NOTHING")
		assert.Error(t, err, "writing another organization's row")
		require.NoError(t, tx.Rollback())

		tx = d.App.MustBegin()
		require.NoError(t, tx.Get(&n, "SELECT count(*) FROM "+table))
		assert.Zero(t, n, "%s: nothing without a tenant", table)
		require.NoError(t, tx.Rollback())
	}

	// deleting the organization deletes its recordings
	before := d.Owner.MustBegin()
	before.MustExec("SELECT set_config('rport.tenant_id', 'a', true)")
	var had int
	require.NoError(t, before.Get(&had, "SELECT count(*) FROM session_recording_chunks"))
	require.NoError(t, before.Rollback())
	require.Equal(t, 1, had)
	_, err := d.Owner.ExecContext(context.Background(), "DELETE FROM tenants WHERE id = 'a'")
	require.NoError(t, err)
	tx := d.Owner.MustBegin()
	defer func() { _ = tx.Rollback() }()
	tx.MustExec("SELECT set_config('rport.tenant_id', 'a', true)")
	var n int
	require.NoError(t, tx.Get(&n, "SELECT (SELECT count(*) FROM session_recording_chunks) + (SELECT count(*) FROM session_recordings)"))
	assert.Zero(t, n)
}

func TestReconcileCorrectsTheCounter(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	s := New(d.App)
	a := repotest.Ctx(repotest.TenantA)
	now := time.Now().UTC()
	require.NoError(t, s.Create(a, rec.Recording{ID: "r1", ClientID: "c", Username: "u", Kind: "ssh", StartedAt: now,
		SeenAt: now, DataKey: "k"}))
	require.NoError(t, s.Append(a, "r1", rec.Chunk{Seq: 0, Data: []byte("12345")}, rec.Limits{}))
	want := int64(5 + rec.ChunkOverhead)

	d.Owner.MustExec("UPDATE recording_usage SET stored_bytes = 99999 WHERE tenant_id = 'a'")
	before, after, err := s.Reconcile(a)
	require.NoError(t, err)
	assert.EqualValues(t, 99999, before)
	assert.Equal(t, want, after)
	used, err := s.Used(a)
	require.NoError(t, err)
	assert.Equal(t, want, used)

	d.Owner.MustExec("DELETE FROM recording_usage")
	_, after, err = s.Reconcile(a)
	require.NoError(t, err)
	assert.Equal(t, want, after, "a missing row is made again")
	used, err = s.Used(a)
	require.NoError(t, err)
	assert.Equal(t, want, used)

	b := repotest.Ctx(repotest.TenantB)
	before, after, err = s.Reconcile(b)
	require.NoError(t, err)
	assert.Zero(t, before)
	assert.Zero(t, after, "another organization")
}

// The time before which desktops that aren't recorded end is kept for the other servers, apart from terminals'.
func TestEndUnrecordedDesktopsBeforeIsKept(t *testing.T) {
	s := New(pgtest.New(t, repotest.TenantA, repotest.TenantB).App)
	a := repotest.Ctx(repotest.TenantA)
	at := time.Date(2026, 12, 10, 1, 2, 3, 0, time.UTC)
	require.NoError(t, s.PutSetting(a, rec.Setting{Mode: rec.On, RetentionDays: 3, UpdatedAt: at, DesktopMode: rec.Required,
		EndUnrecordedDesktopsBefore: at}))
	st, _, err := s.Setting(a)
	require.NoError(t, err)
	assert.True(t, st.EndUnrecordedDesktopsBefore.Equal(at))
	assert.True(t, st.EndUnrecordedBefore.IsZero())
	st, _, err = s.Setting(repotest.Ctx(repotest.TenantB))
	require.NoError(t, err)
	assert.True(t, st.EndUnrecordedDesktopsBefore.IsZero(), "another organization")
}
