package clients_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/logger"
)

// The devices that tunnels between devices name are found by index on SQLite too: with 50,000 devices and 2,000 doors
// with two exits each, reading the kept devices, loading the devices and the purge each take a fraction of a second
// (#41 M-2).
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

	timed := func(what string, f func()) {
		t.Helper()
		start := time.Now()
		f()
		took := time.Since(start)
		t.Logf("%s: %s", what, took)
		assert.Less(t, took, 3*time.Second, what)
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
