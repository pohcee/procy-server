package postgres_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/storage/postgres/migrate"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// Migration 2610 turns desktop recordings on for the organizations that record remote desktops (a desktop mode
// other than off), and for no other.
func TestDesktopRecordingsBackfill(t *testing.T) {
	ctx := context.Background()
	d := pgtest.NewEmpty(t)
	migrateBefore(t, d, 2610)
	for _, org := range []struct{ id, desktop string }{{"on", "on"}, {"req", "required"}, {"off", "off"}, {"none", ""}} {
		exec(t, d.Owner, "INSERT INTO tenants (id, name) VALUES ($1, $1)", org.id)
		if org.desktop == "" {
			continue
		}
		tx := d.Owner.MustBegin()
		tx.MustExec("SELECT set_config('rport.tenant_id', $1, true)", org.id)
		tx.MustExec(`INSERT INTO recording_settings (tenant_id, mode, retention_days, desktop_mode) VALUES ($1, 'on', 30, $2)`,
			org.id, org.desktop)
		require.NoError(t, tx.Commit())
	}
	_, err := migrate.Up(ctx, d.Owner)
	require.NoError(t, err)

	type row struct {
		Tenant    string `db:"tenant_id"`
		Key       string `db:"key"`
		Enabled   bool   `db:"enabled"`
		ChangedBy string `db:"changed_by"`
	}
	var rows []row
	// row-level security is forced: one tenant at a time
	for _, id := range []string{"on", "req", "off", "none"} {
		var got []row
		tx := d.Owner.MustBegin()
		tx.MustExec("SELECT set_config('rport.tenant_id', $1, true)", id)
		require.NoError(t, tx.Select(&got, "SELECT tenant_id, key, enabled, changed_by FROM organization_features WHERE tenant_id = $1", id))
		require.NoError(t, tx.Commit())
		rows = append(rows, got...)
	}
	require.Len(t, rows, 2)
	assert.Equal(t, "on", rows[0].Tenant)
	assert.Equal(t, "req", rows[1].Tenant)
	for _, r := range rows {
		assert.Equal(t, "desktop_recordings", r.Key)
		assert.True(t, r.Enabled)
		assert.Equal(t, "migration", r.ChangedBy)
	}
}
