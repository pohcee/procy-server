package accessrequests

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// The check of one device reads that device's memberships and those of its credential, never every membership of
// the organization: in the API's statement (Store.Gating), also as a generic plan, and in device_access_gating.
func TestGatingOfOneDeviceUsesIndexes(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	tid := string(repotest.TenantA)
	_, err := d.Owner.Exec(`INSERT INTO clients (tenant_id, id, client_auth_id, details)
		SELECT $1, 'c' || g, CASE WHEN g % 10 = 0 THEN 'fleet' || (g % 100) ELSE 'auth' || g END, '{}'
		FROM generate_series(1, 50000) g`, tid)
	require.NoError(t, err)
	for _, g := range []string{"site", "lab"} {
		_, err = d.Owner.Exec(`INSERT INTO access_request_policies (tenant_id, group_id, approver_group, max_minutes, updated_at,
			updated_by) VALUES ($1, $2, '', 60, now(), 'admin')`, tid, g)
		require.NoError(t, err)
	}
	_, err = d.Owner.Exec(`INSERT INTO access_request_members (tenant_id, group_id, client_id, since, client_auth_id)
		SELECT $1, p.g, c.id, now(), c.client_auth_id FROM clients c, (VALUES ('site'), ('lab')) p (g)
		WHERE c.tenant_id = $1 AND substr(c.id, 2)::int <= 5000`, tid)
	require.NoError(t, err)
	_, err = d.Owner.Exec(`ANALYZE`)
	require.NoError(t, err)

	readsAll := func(t *testing.T, plan string) {
		t.Helper()
		assert.NotContains(t, plan, "Function Scan", "inlined:\n%s", plan)
		assert.NotContains(t, plan, "Seq Scan on access_request_members", "every membership read:\n%s", plan)
		assert.NotContains(t, plan, "Seq Scan on clients", "every device read:\n%s", plan)
	}
	explain := func(t *testing.T, generic bool, q string, args ...any) string {
		t.Helper()
		tx, err := d.App.Beginx()
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, err = tx.Exec(`SELECT set_config('rport.tenant_id', $1, true)`, tid)
		require.NoError(t, err)
		if generic {
			_, err = tx.Exec(`SET LOCAL plan_cache_mode = force_generic_plan`)
			require.NoError(t, err)
		}
		var lines []string
		require.NoError(t, tx.Select(&lines, `EXPLAIN `+q, args...))
		return strings.Join(lines, "\n")
	}
	for _, id := range []string{"c40000", "c10", "c4"} { // in no group; a member with a fleet credential; a member
		for _, generic := range []bool{false, true} {
			readsAll(t, explain(t, generic, gatingSQL(false), []string{id}))
		}
	}

	// device_access_gating's statement, as its plpgsql runs it (a generic plan, as the schema owner)
	tx, err := d.Owner.Beginx()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`SET LOCAL plan_cache_mode = force_generic_plan`)
	require.NoError(t, err)
	_, err = tx.Exec(`PREPARE device_held(text, text) AS SELECT p.group_id, h.client_id IS NOT NULL
		FROM public.access_request_policies p
		LEFT JOIN public.rport_access_held($1, false, ARRAY[$2]) h ON h.group_id = p.group_id WHERE p.tenant_id = $1`)
	require.NoError(t, err)
	var plan []string
	require.NoError(t, tx.Select(&plan, `EXPLAIN EXECUTE device_held('`+tid+`', 'c10')`))
	readsAll(t, strings.Join(plan, "\n"))
}
