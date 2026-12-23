package accessrequests

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// The check of one device reads that device's memberships and those of its credential, never every membership or
// device of the organization, nor the devices' documents: in the API's statement (Store.Gating), also as a generic
// plan, and in device_access_gating. Most devices are stored only as reported by device processes (client_state),
// some only as clients rows, some both.
func TestGatingOfOneDeviceUsesIndexes(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	tid := string(repotest.TenantA)
	auth := `CASE WHEN g % 10 = 0 THEN 'fleet' || (g % 100) ELSE 'auth' || g END`
	_, err := d.Owner.Exec(`INSERT INTO client_state (tenant_id, client_id, client_auth_id, details, reported_at)
		SELECT $1, 'c' || g, `+auth+`, '{"name": "a device"}', now() FROM generate_series(1, 50000) g WHERE g % 5 <> 0`, tid)
	require.NoError(t, err)
	_, err = d.Owner.Exec(`INSERT INTO clients (tenant_id, id, client_auth_id, details)
		SELECT $1, 'c' || g, `+auth+`, '{}' FROM generate_series(1, 50000) g WHERE g % 5 = 0 OR g % 7 = 0`, tid)
	require.NoError(t, err)
	for _, g := range []string{"site", "lab"} {
		_, err = d.Owner.Exec(`INSERT INTO access_request_policies (tenant_id, group_id, approver_group, max_minutes, updated_at,
			updated_by) VALUES ($1, $2, '', 60, now(), 'admin')`, tid, g)
		require.NoError(t, err)
	}
	_, err = d.Owner.Exec(`INSERT INTO access_request_members (tenant_id, group_id, client_id, since, client_auth_id)
		SELECT $1, p.g, c.id, now(), c.client_auth_id FROM client_records c, (VALUES ('site'), ('lab')) p (g)
		WHERE c.tenant_id = $1 AND substr(c.id, 2)::int <= 5000`, tid)
	require.NoError(t, err)
	_, err = d.Owner.Exec(`ANALYZE`)
	require.NoError(t, err)

	readsAll := func(t *testing.T, plan string) {
		t.Helper()
		assert.NotContains(t, plan, "Function Scan", "inlined:\n%s", plan)
		assert.NotContains(t, plan, "Seq Scan on access_request_members", "every membership read:\n%s", plan)
		assert.NotContains(t, plan, "Seq Scan on clients", "every device read:\n%s", plan)
		assert.NotContains(t, plan, "Seq Scan on public.clients", "every device read:\n%s", plan)
		assert.NotContains(t, plan, "Seq Scan on client_state", "every reported device read:\n%s", plan)
		assert.NotContains(t, plan, "Seq Scan on public.client_state", "every reported device read:\n%s", plan)
		assert.NotContains(t, plan, "Seq Scan on public.access_request_members", "every membership read:\n%s", plan)
		// the documents aren't worked on (a scan may list the row's columns, as it hands on the row it read anyway,
		// without unpacking them); client_records would build them
		for _, doc := range []string{"rport_admin_groups", "jsonb_build_object", "(details", "details ->", "details -"} {
			assert.NotContains(t, plan, doc, "the documents read:\n%s", plan)
		}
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
		require.NoError(t, tx.Select(&lines, `EXPLAIN (VERBOSE) `+q, args...))
		return strings.Join(lines, "\n")
	}
	// in no group (both stored, clients only, state only); a member with a fleet credential; a member (state only;
	// clients only)
	for _, id := range []string{"c40000", "c40005", "c40001", "c10", "c4", "c5"} {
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
	require.NoError(t, tx.Select(&plan, `EXPLAIN (VERBOSE) EXECUTE device_held('`+tid+`', 'c10')`))
	readsAll(t, strings.Join(plan, "\n"))

	// a membership that begins: the devices of its credential, wherever stored, by index (rport_access_note)
	readsAll(t, explain(t, true, `SELECT EXISTS (SELECT 1 FROM `+devicesSQL+` o WHERE o.tenant_id = current_setting('rport.tenant_id')
		AND o.client_auth_id = $1 AND o.id <> $2)`, "fleet10", "c10"))
	// the sweep's HoldByAuth: the devices of a held credential, wherever stored
	readsAll(t, explain(t, true, `SELECT c.id FROM `+devicesSQL+` c WHERE c.tenant_id = current_setting('rport.tenant_id')
		AND c.client_auth_id = $1`, "fleet10"))
	readsAll(t, explain(t, true, `SELECT o.client_auth_id FROM `+devicesSQL+` o WHERE o.tenant_id = current_setting('rport.tenant_id')
		AND o.id = $1`, "c10"))
}
