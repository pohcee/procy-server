package postgres_test

import (
	"context"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/migrate"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// migrateBefore applies the migrations before version to the empty database d, as an earlier release did.
func migrateBefore(t *testing.T, d *pgtest.DB, version int64) {
	t.Helper()
	all, err := migrate.All()
	require.NoError(t, err)
	var applied, exists int64
	if count(t, d.Owner, "SELECT count(*) FROM pg_class WHERE relname = 'schema_migrations'") == 0 {
		exec(t, d.Owner, `CREATE TABLE schema_migrations (version bigint PRIMARY KEY, name text NOT NULL,
			applied_at timestamptz NOT NULL DEFAULT now())`)
	}
	require.NoError(t, d.Owner.Get(&applied, "SELECT coalesce(max(version), 0) FROM schema_migrations"))
	for _, m := range all {
		if m.Version <= applied {
			continue
		}
		if m.Version >= version {
			break
		}
		exec(t, d.Owner, m.SQL)
		exec(t, d.Owner, "INSERT INTO schema_migrations (version, name) VALUES ($1, $2)", m.Version, m.Name)
		exists = m.Version
	}
	require.Less(t, exists, version)
}

// functionsOf032 is what migrate.GrantDevice of 0.32 granted, and all that a device process of 0.32 allows.
func functionsOf032() []string {
	var out []string
	for _, fns := range [][]string{postgres.DeviceFunctions, postgres.MeteringDeviceFunctions, postgres.BillingDeviceFunctions,
		postgres.TunnelActivityDeviceFunctions, postgres.PortUseDeviceFunctions, postgres.PublicPortsDeviceFunctions} {
		out = append(out, fns...)
	}
	return out
}

// unknownTo032 is what the role check of a 0.32 device process refuses to start with: the SECURITY DEFINER functions
// its role may execute and it doesn't know.
func unknownTo032(t *testing.T, device *sqlx.DB) []string {
	t.Helper()
	extra := []string{}
	require.NoError(t, device.Select(&extra, `SELECT p.oid::regprocedure::text FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE p.prosecdef AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND p.prorettype <> 'trigger'::regtype
			AND has_function_privilege(current_user, p.oid, 'EXECUTE')
			AND p.oid <> ALL (SELECT unnest($1::text[])::regprocedure::oid) ORDER BY p.oid::regprocedure::text COLLATE "C"`, functionsOf032()))
	return extra
}

// A cluster of 0.32 (migrations up to 2060, its grants, rows in its tables) is migrated: its rows stay, device
// processes of 0.32 and of this release start before the new grants, what nodes of 0.32 record is stored, and a door's
// connection, refused before, is stored with the grants 0.32 gave.
func TestDoorsMigrationsOnADatabaseOf032(t *testing.T) {
	ctx := context.Background()
	d := pgtest.NewEmpty(t)
	migrateBefore(t, d, 2100)
	exec(t, d.Owner, "GRANT USAGE ON SCHEMA public TO "+pgtest.DeviceRole)
	for _, f := range functionsOf032() {
		exec(t, d.Owner, "GRANT EXECUTE ON FUNCTION "+f+" TO "+pgtest.DeviceRole)
	}
	exec(t, d.Owner, "INSERT INTO tenants (id, name) VALUES ('a', 'A')")
	exec(t, d.Owner, "INSERT INTO clients_auth (tenant_id, id, password) VALUES ('a', 'auth-a', $1)", fakeHash)
	exec(t, d.Owner, `INSERT INTO clients (tenant_id, id, client_auth_id, details) VALUES ('a', 'c1', 'auth-a', '{"name":"one"}')`)
	in := func(items ...map[string]any) []ingestResult {
		t.Helper()
		return ingest(t, d.Device, "ingest_tunnel_connections", items...)
	}
	door := tunnelConn("key", "d/open", "conn_key", "d", "protocol", "door", "scheme", "", "local_port", 0, "encryption", "device")
	for _, p := range []string{"tcp", "udp", "proxy", "connect"} {
		require.Equal(t, []string{"applied"}, statuses(in(tunnelConn("key", p+"/open", "conn_key", p, "protocol", p))))
	}
	res := in(door)
	assert.Equal(t, []string{"rejected"}, statuses(res))
	assert.Contains(t, res[0].Status, "protocol")

	// the doors' table and functions alone (2100, 2110) don't change what is stored
	migrateBefore(t, d, 2120)
	assert.Equal(t, []string{"rejected"}, statuses(in(door)))

	applied, err := migrate.Up(ctx, d.Owner)
	require.NoError(t, err)
	assert.Contains(t, applied, int64(2120))
	require.NoError(t, migrate.Check(ctx, d.Owner))
	assert.Equal(t, 4, count(t, d.Owner, "SELECT count(*) FROM tunnel_connections"))
	assert.Equal(t, 1, count(t, d.Owner, "SELECT count(*) FROM clients WHERE tenant_id = 'a'"))

	// before the new grants
	assert.Empty(t, unknownTo032(t, d.Device), "a device process of 0.32 starts")
	assert.NoError(t, postgres.CheckDeviceRole(ctx, d.Device), "and one of this release")
	may, err := postgres.DeviceMayServeDoors(ctx, d.Device)
	require.NoError(t, err)
	assert.False(t, may)
	old := tunnelConn("key", "new/open", "conn_key", "new")
	delete(old, "encryption")
	assert.Equal(t, []string{"applied", "applied"}, statuses(in(old, door)), "grants given before stay")
	var protocol, encryption string
	require.NoError(t, d.Owner.QueryRow("SELECT protocol, encryption FROM tunnel_connections WHERE conn_key = 'd'").Scan(&protocol, &encryption))
	assert.Equal(t, "door", protocol)
	assert.Equal(t, "device", encryption)

	// after them
	require.NoError(t, migrate.GrantDevice(ctx, d.Owner, pgtest.DeviceRole))
	assert.NoError(t, postgres.CheckDeviceRole(ctx, d.Device))
	may, err = postgres.DeviceMayServeDoors(ctx, d.Device)
	require.NoError(t, err)
	assert.True(t, may)
	assert.Equal(t, []string{"device_access_gating(text,text,text[])", "device_access_policies(text)", "device_client_node(text,text)",
		"device_door(text,text)", "device_door_members(text,text[])", "device_door_path(text,text)", "device_entry_doors(text,text)",
		"device_entry_doors_path(text,text)",
		"device_member_entry_doors(text,text)", "device_storage_report(text,text,jsonb)", "device_storage_request_push(text,text,text)"},
		unknownTo032(t, d.Device), "going back to 0.32 needs the documented REVOKEs")
	// docs/content/self-hosting/postgres.md, "Going back from 0.52 to 0.51"
	exec(t, d.Owner, `REVOKE EXECUTE ON FUNCTION device_entry_doors_path(text, text), device_door_path(text, text)
		FROM `+pgtest.DeviceRole)
	// docs/content/self-hosting/postgres.md, "Going back from 0.44 to 0.43"
	exec(t, d.Owner, `REVOKE EXECUTE ON FUNCTION device_storage_report(text, text, jsonb),
		device_storage_request_push(text, text, text) FROM `+pgtest.DeviceRole)
	// docs/content/self-hosting/postgres.md, "Going back from 0.36 to 0.35", after going back from failover
	exec(t, d.Owner, `REVOKE EXECUTE ON FUNCTION device_door_members(text, text[]), device_member_entry_doors(text, text)
		FROM `+pgtest.DeviceRole)
	// docs/content/self-hosting/postgres.md, "Going back to a release before access requests"
	exec(t, d.Owner, `REVOKE EXECUTE ON FUNCTION device_access_policies(text) FROM `+pgtest.DeviceRole)
	exec(t, d.Owner, `REVOKE EXECUTE ON FUNCTION device_access_gating(text, text, text[]) FROM `+pgtest.DeviceRole)
	// docs/content/self-hosting/postgres.md, "Going back from 0.33 to 0.32"
	exec(t, d.Owner, `REVOKE EXECUTE ON FUNCTION device_entry_doors(text, text), device_door(text, text),
		device_client_node(text, text) FROM `+pgtest.DeviceRole)
	assert.Empty(t, unknownTo032(t, d.Device))
}

// Each of the functions alone is too little to serve doors, and none is required.
func TestDoorsGrantIsOptional(t *testing.T) {
	d := pgtest.New(t)
	ctx := context.Background()
	for _, f := range postgres.DoorsDeviceFunctions {
		may, err := postgres.DeviceMayServeDoors(ctx, d.Device)
		require.NoError(t, err)
		assert.True(t, may, "granted by migrate.GrantDevice")
		exec(t, d.Owner, "REVOKE EXECUTE ON FUNCTION "+f+" FROM "+pgtest.DeviceRole)
		may, err = postgres.DeviceMayServeDoors(ctx, d.Device)
		require.NoError(t, err)
		assert.False(t, may, "without %s", f)
		assert.NoError(t, postgres.CheckDeviceRole(ctx, d.Device), "not required")
		exec(t, d.Owner, "GRANT EXECUTE ON FUNCTION "+f+" TO "+pgtest.DeviceRole)
	}
}
