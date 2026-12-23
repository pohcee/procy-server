package clients

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// The devices that tunnels between devices name are found by hash joins, not a scan of the doors per device: with
// 50,000 devices and 2,000 doors with two exits each, reading the kept devices, loading the devices and the purge each
// take a fraction of a second (#41 M-2; one EXISTS with an OR took seconds each).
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

	timed := func(what string, f func()) {
		t.Helper()
		start := time.Now()
		f()
		took := time.Since(start)
		t.Logf("%s: %s", what, took)
		assert.Less(t, took, 2*time.Second, what)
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
