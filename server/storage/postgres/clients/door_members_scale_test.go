package clients

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// The devices that tunnels between devices name are found by hash joins or index lookups, not a scan of the doors per
// device (#41 M-2; one EXISTS with an OR took seconds each), and the purge's trigger reads the door members only of the
// doors whose first device it deletes. With 50,000 devices and 2,000 doors with two exits each, what the queries and
// the trigger read of doors and door_members is counted: it grows with the devices plus the doors, not with their
// product (that would be 100 million rows). The time is only logged, with a generous limit as a safety net: shared
// test machines are slow.
func TestDoorMembersAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("builds 50,000 devices")
	}
	d := pgtest.New(t, repotest.TenantA)
	ctx := repotest.Ctx(repotest.TenantA)
	hour := time.Hour
	s := New(d.App, &hour)
	require.NoError(t, s.Save(ctx, repotest.StoreClient("seed", nil)))
	const devices, doors = 50000, 2000
	for _, q := range []string{
		// the counts below are those of devices and doors
		// c1..c2000 entries, c2001..c4000 first exits, c4001..c6000 further exits; c6001..c8000 offline long and in no
		// door: purged; the others connected
		`INSERT INTO clients (tenant_id, id, client_auth_id, disconnected_at, details)
		 SELECT tenant_id, 'c' || g, client_auth_id, CASE WHEN g <= 8000 THEN $1::timestamptz END, details
		 FROM clients, generate_series(1, 50000) g WHERE id = 'seed'`,
		`INSERT INTO doors (tenant_id, id, name, entry_client_id, listen, exit_client_id, target, created_at, created_by,
		   updated_at, updated_by)
		 SELECT 'a', 'd' || g, 'door ' || g, 'c' || g, '127.0.0.1:' || (10000 + g), 'c' || (2000 + g), '127.0.0.1:80', now(),
		   'admin', now(), 'admin'
		 FROM generate_series(1, 2000) g`,
		`INSERT INTO door_members (tenant_id, door_id, client_id, role, position)
		 SELECT 'a', 'd' || g, 'c' || g, 'entry', 1 FROM generate_series(1, 2000) g
		 UNION ALL SELECT 'a', 'd' || g, 'c' || (2000 + g), 'exit', 1 FROM generate_series(1, 2000) g
		 UNION ALL SELECT 'a', 'd' || g, 'c' || (4000 + g), 'exit', 2 FROM generate_series(1, 2000) g`,
	} {
		var args []any
		if strings.Contains(q, "$1") {
			args = append(args, clientdata.Now().Add(-2*time.Hour)) // the clock the store's cutoff reads
		}
		_, err := d.Owner.Exec(q, args...)
		require.NoError(t, err, q)
	}

	// at most every device once plus a few times every door and member
	const bound = devices + 4*(doors+3*doors)
	cutoff := s.cutoff()
	for what, q := range map[string]string{
		"kept devices": "SELECT id FROM clients WHERE tenant_id = $1 AND " + clients.DoorMemberSQL,
		"loading the devices": "SELECT id FROM client_records AS clients WHERE tenant_id = $1 AND (disconnected_at IS NULL OR disconnected_at >= $2 OR " +
			liveSession + " OR " + clients.DoorMemberSQL + ")",
		"the purge's devices": "SELECT id FROM client_records AS clients WHERE tenant_id = $1 AND disconnected_at IS NOT NULL AND disconnected_at < $2 AND NOT " +
			liveSession + " AND NOT " + clients.DoorMemberSQL,
	} {
		args := []any{string(repotest.TenantA)}
		if strings.Contains(q, "$2") {
			args = append(args, cutoff)
		}
		read := doorRowsRead(t, d.App, q, args...)
		t.Logf("%s: %d rows of doors and door_members read", what, read)
		assert.LessOrEqual(t, read, bound, what)
	}
	// the purge's trigger, for the 2,000 devices in no door (rolled back)
	errRollback := errors.New("rollback")
	err := postgres.InTenantID(ctx, d.App, repotest.TenantA, func(tx *sqlx.Tx) error {
		_, err := tx.Exec(`DELETE FROM clients WHERE tenant_id = $1 AND id IN (SELECT 'c' || g FROM generate_series(6001, 8000) g)`,
			string(repotest.TenantA))
		require.NoError(t, err)
		var read int
		require.NoError(t, tx.Get(&read, `SELECT COALESCE(sum(seq_tup_read + COALESCE(idx_tup_fetch, 0)), 0)
			FROM pg_stat_xact_user_tables WHERE relname IN ('doors', 'door_members')`))
		t.Logf("the purge's trigger: %d rows of doors and door_members read", read)
		assert.LessOrEqual(t, read, bound, "the purge's trigger")
		return errRollback
	})
	require.ErrorIs(t, err, errRollback)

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
		all, err := s.GetAll(ctx, testLog)
		require.NoError(t, err)
		assert.Len(t, all, devices+1-2000)
	})
	timed("the purge", func() {
		require.NoError(t, s.DeleteObsolete(ctx, testLog))
	})
	var n int
	require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM clients"))
	assert.Equal(t, devices+1-2000, n, "the purge deleted the devices in no door, offline long")
}

// doorRowsRead runs q in the tenant with EXPLAIN ANALYZE and returns how many rows its scans of doors and door_members
// read in all: per scan node, (rows returned + rows removed by its filter) times its loops.
func doorRowsRead(t *testing.T, db *sqlx.DB, q string, args ...any) int {
	t.Helper()
	var out string
	require.NoError(t, postgres.InTenantID(repotest.Ctx(repotest.TenantA), db, repotest.TenantA, func(tx *sqlx.Tx) error {
		return tx.Get(&out, "EXPLAIN (ANALYZE, FORMAT JSON) "+q, args...)
	}))
	var plans []struct {
		Plan map[string]any `json:"Plan"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &plans))
	require.Len(t, plans, 1)
	read := 0
	var walk func(n map[string]any)
	walk = func(n map[string]any) {
		if rel, _ := n["Relation Name"].(string); rel == "doors" || rel == "door_members" {
			num := func(k string) int { v, _ := n[k].(float64); return int(v) }
			read += (num("Actual Rows") + num("Rows Removed by Filter") + num("Rows Removed by Index Recheck")) * num("Actual Loops")
		}
		children, _ := n["Plans"].([]any)
		for _, c := range children {
			if m, ok := c.(map[string]any); ok {
				walk(m)
			}
		}
	}
	walk(plans[0].Plan)
	return read
}
