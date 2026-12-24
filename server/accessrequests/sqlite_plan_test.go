package accessrequests

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
)

// On SQLite too, the check of one device reads that device's rows through indexes, not every membership or device of
// a large fleet.
func TestSQLiteGatingOfOneDeviceUsesIndexes(t *testing.T) {
	db, err := sqlite.New(":memory:", clientsmigration.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, q := range []string{
		`WITH RECURSIVE g(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM g WHERE n < 50000)
			INSERT INTO clients (tenant_id, id, client_auth_id, details)
			SELECT 'default', 'c' || n, CASE WHEN n % 10 = 0 THEN 'fleet' || (n % 100) ELSE 'auth' || n END, '{}' FROM g`,
		`INSERT INTO access_request_policies (tenant_id, group_id, approver_group, max_minutes, updated_at, updated_by)
			VALUES ('default', 'site', '', 60, CURRENT_TIMESTAMP, 'admin'), ('default', 'lab', '', 60, CURRENT_TIMESTAMP, 'admin')`,
		`INSERT INTO access_request_members (tenant_id, group_id, client_id, since, client_auth_id)
			SELECT 'default', p.g, c.id, CURRENT_TIMESTAMP, c.client_auth_id FROM clients c, (SELECT 'site' AS g UNION SELECT 'lab') p
			WHERE CAST(substr(c.id, 2) AS INTEGER) <= 5000`,
		`ANALYZE`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	q, args := gatingSQLite("default", []string{"c10"})
	var plan []struct {
		ID     int    `db:"id"`
		Parent int    `db:"parent"`
		NotUse int    `db:"notused"`
		Detail string `db:"detail"`
	}
	require.NoError(t, db.Select(&plan, "EXPLAIN QUERY PLAN "+q, args...))
	var lines []string
	for _, p := range plan {
		lines = append(lines, p.Detail)
	}
	text := strings.Join(lines, "\n")
	for _, l := range lines {
		if strings.HasPrefix(l, "SCAN ") {
			// h: the few rows of the device, materialized; p: the policies
			assert.True(t, strings.HasPrefix(l, "SCAN h") || strings.HasPrefix(l, "SCAN p"), "a table read whole: %q in\n%s", l, text)
		}
	}
	assert.Contains(t, text, "SEARCH m USING INDEX access_request_members_client", "its memberships by index:\n%s", text)
	assert.Contains(t, text, "SEARCH c USING PRIMARY KEY", "the device by its key:\n%s", text)
	assert.Contains(t, text, "SEARCH s USING INDEX access_request_members_auth", "the credential's members by index:\n%s", text)

	// a membership that begins reads the devices of its credential by index
	var notePlan []struct {
		ID     int    `db:"id"`
		Parent int    `db:"parent"`
		NotUse int    `db:"notused"`
		Detail string `db:"detail"`
	}
	require.NoError(t, db.Select(&notePlan, "EXPLAIN QUERY PLAN "+noteSQLite, "c20", "2026-01-01", "c20", "c20", "default", "site"))
	lines = lines[:0]
	for _, p := range notePlan {
		lines = append(lines, p.Detail)
	}
	text = strings.Join(lines, "\n")
	for _, l := range lines {
		assert.False(t, strings.HasPrefix(l, "SCAN ") && !strings.HasPrefix(l, "SCAN p"), "a table read whole: %q in\n%s", l, text)
	}
	assert.Regexp(t, `SEARCH o USING (COVERING )?INDEX clients_by_auth_id \(tenant_id=\? AND client_auth_id=\?\)`, text)

	// and the statement answers
	var rows []struct {
		GroupID  string  `db:"group_id"`
		Approver string  `db:"approver_group"`
		Max      int     `db:"max_minutes"`
		Recorded bool    `db:"recorded_terminal_only"`
		Kind     string  `db:"recorded_kind"`
		At       string  `db:"updated_at"`
		By       string  `db:"updated_by"`
		ClientID *string `db:"client_id"`
	}
	require.NoError(t, db.Select(&rows, q, args...))
	assert.Len(t, rows, 2)
}
