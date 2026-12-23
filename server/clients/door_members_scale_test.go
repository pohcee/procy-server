package clients_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/logger"
)

// The devices that tunnels between devices name are found by index on SQLite too (#41 M-2; one EXISTS with an OR scanned
// the doors for every device): no query of the store or statement of the purge's triggers scans doors or door_members,
// whose cost would grow with devices times doors. With 50,000 devices and 2,000 doors with two exits each the time is
// only logged, with a generous limit as a safety net: shared test machines are slow, the more so under -race.
func TestSQLiteDoorMembersAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("builds 50,000 devices")
	}
	db, err := sqlite.New(":memory:", migration.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	hour := time.Hour
	s := clients.NewSQLiteStore(db, &hour)
	t.Cleanup(func() { s.Close() })
	ctx := repotest.Ctx(repotest.TenantA)
	require.NoError(t, s.Save(ctx, repotest.StoreClient("seed", nil)))
	const devices, doors = 50000, 2000
	for _, q := range []string{
		// c1..c2000 entries, c2001..c4000 first exits, c4001..c6000 further exits; c6001..c8000 offline long and in no
		// door: purged; the others connected
		`WITH RECURSIVE g(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM g WHERE n < 50000)
		 INSERT INTO clients (tenant_id, id, client_auth_id, disconnected_at, details)
		 SELECT tenant_id, 'c' || n, client_auth_id, CASE WHEN n <= 8000 THEN ? END, details
		 FROM clients, g WHERE id = 'seed'`,
		`WITH RECURSIVE g(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM g WHERE n < 2000)
		 INSERT INTO doors (tenant_id, id, name, entry_client_id, listen, exit_client_id, target, created_at, created_by,
		   updated_at, updated_by)
		 SELECT 'a', 'd' || n, 'door ' || n, 'c' || n, '127.0.0.1:' || (10000 + n), 'c' || (2000 + n), '127.0.0.1:80',
		   datetime('now'), 'admin', datetime('now'), 'admin'
		 FROM g`,
		`WITH RECURSIVE g(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM g WHERE n < 2000)
		 INSERT INTO door_members (tenant_id, door_id, client_id, role, position)
		 SELECT 'a', 'd' || n, 'c' || (4000 + n), 'exit', 2 FROM g`,
	} {
		var args []any
		if strings.Contains(q, "?") {
			// other tests of the package set the clock
			args = append(args, clientdata.Now().Add(-2*time.Hour).UTC())
		}
		_, err := db.Exec(q, args...)
		require.NoError(t, err, q)
	}
	log := logger.NewLogger("test", logger.LogOutput{}, logger.LogLevelError)

	for what, q := range map[string]string{
		"kept devices":        "SELECT id FROM clients WHERE tenant_id = ? AND " + clients.DoorMemberSQL,
		"loading the devices": "SELECT * FROM clients WHERE tenant_id = ? AND (disconnected_at IS NULL OR DATETIME(disconnected_at) >= DATETIME(?) OR ? OR " + clients.DoorMemberSQL + ")",
		"the purge":           "DELETE FROM clients WHERE tenant_id = ? AND disconnected_at IS NOT NULL AND DATETIME(disconnected_at) < DATETIME(?) AND ? AND NOT " + clients.DoorMemberSQL,
		// the statements of the triggers on a deleted device (clients 014), for each device
		"promotion trigger, entry": "SELECT 1 FROM doors WHERE tenant_id = ? AND entry_client_id = ?",
		"promotion trigger, exit":  "SELECT 1 FROM doors WHERE tenant_id = ? AND exit_client_id = ?",
		"members trigger":          "DELETE FROM door_members WHERE tenant_id = ? AND client_id = ?",
	} {
		assertNoDoorScan(t, db, what, q)
	}

	timed := func(what string, f func()) {
		t.Helper()
		start := time.Now()
		f()
		took := time.Since(start)
		t.Logf("%s: %s", what, took)
		assert.Less(t, took, 60*time.Second, what)
	}
	timed("kept devices", func() {
		ids, err := s.KeptIDs(ctx)
		require.NoError(t, err)
		assert.Len(t, ids, 3*doors)
	})
	timed("loading the devices", func() {
		all, err := s.GetAll(ctx, log)
		require.NoError(t, err)
		assert.Len(t, all, devices+1-2000)
	})
	timed("the purge", func() {
		require.NoError(t, s.DeleteObsolete(ctx, log))
	})
	var n int
	require.NoError(t, db.Get(&n, "SELECT count(*) FROM clients"))
	assert.Equal(t, devices+1-2000, n, "the purge deleted the devices in no door, offline long")
}

// assertNoDoorScan fails unless SQLite's plan for q reads doors and door_members (by any alias) only by an index on the
// device's id.
func assertNoDoorScan(t *testing.T, db *sqlx.DB, what, q string) {
	t.Helper()
	args := make([]any, strings.Count(q, "?"))
	for i := range args {
		args[i] = "x"
	}
	rows, err := db.Query("EXPLAIN QUERY PLAN "+q, args...)
	require.NoError(t, err)
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &unused, &detail))
		plan = append(plan, detail)
	}
	require.NoError(t, rows.Err())
	t.Logf("%s: %s", what, strings.Join(plan, "; "))
	for _, d := range plan {
		f := strings.Fields(d)
		if len(f) < 2 || (f[0] != "SCAN" && f[0] != "SEARCH") {
			continue
		}
		switch f[1] {
		case "doors", "door_members", "kd", "kx", "km":
			// a search by the tenant alone reads all of its doors for each device too
			assert.True(t, f[0] == "SEARCH" && strings.Contains(d, "client_id=?"), "%s: %s reads more than the device's rows: %s",
				what, f[1], d)
		}
	}
}
