package postgres_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

func tunnelConn(kv ...any) map[string]any {
	now := time.Now().UTC().Truncate(time.Second)
	m := map[string]any{"tenant_id": "a", "key": "n:1/open", "conn_key": "n:1", "node_id": "n", "client_id": "c1",
		"tunnel_id": "1", "protocol": "tcp", "scheme": "ssh", "local_port": 20005, "remote": "127.0.0.1:22",
		"source_ip": "203.0.113.7", "source_port": 51234, "status": "allowed", "reason": "", "attempts": 1,
		"started_at": now.Add(-time.Minute), "ended_at": nil, "bytes_to_device": 0, "bytes_to_user": 0}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

type tunnelRow struct {
	Status        string     `db:"status"`
	EndedAt       *time.Time `db:"ended_at"`
	BytesToDevice int64      `db:"bytes_to_device"`
	BytesToUser   int64      `db:"bytes_to_user"`
	Attempts      int        `db:"attempts"`
	SourceIP      string     `db:"source_ip"`
	ClientID      string     `db:"client_id"`
}

func tunnelRowOf(t *testing.T, d *pgtest.DB, tid, key string) tunnelRow {
	t.Helper()
	var r tunnelRow
	require.NoError(t, d.Owner.Get(&r, `SELECT status, ended_at, bytes_to_device, bytes_to_user, attempts, host(source_ip) AS source_ip, client_id
		FROM tunnel_connections WHERE tenant_id = $1 AND conn_key = $2`, tid, key))
	return r
}

func TestIngestTunnelConnectionsUpserts(t *testing.T) {
	d := pgtest.New(t, "a", "b")
	end := time.Now().UTC().Truncate(time.Second)

	open := tunnelConn()
	assert.Equal(t, []string{"applied", "applied"}, statuses(ingest(t, d.Device, "ingest_tunnel_connections", open, open)),
		"an open shipped twice changes nothing")
	assert.Nil(t, tunnelRowOf(t, d, "a", "n:1").EndedAt)

	closed := tunnelConn("key", "n:1/end", "ended_at", end, "bytes_to_device", 100, "bytes_to_user", 2000)
	assert.Equal(t, []string{"applied"}, statuses(ingest(t, d.Device, "ingest_tunnel_connections", closed)))
	r := tunnelRowOf(t, d, "a", "n:1")
	require.NotNil(t, r.EndedAt)
	assert.True(t, r.EndedAt.Equal(end))
	assert.EqualValues(t, 100, r.BytesToDevice)
	assert.EqualValues(t, 2000, r.BytesToUser)

	// the open shipped again after the end doesn't undo it, nor does the end again
	assert.Equal(t, []string{"duplicate", "duplicate"}, statuses(ingest(t, d.Device, "ingest_tunnel_connections", open, closed)))
	assert.NotNil(t, tunnelRowOf(t, d, "a", "n:1").EndedAt)

	// an end whose open was lost is inserted; then the late open is a duplicate
	failed := tunnelConn("key", "n:2/end", "conn_key", "n:2", "status", "failed", "reason", "no remote connection", "ended_at", end)
	assert.Equal(t, []string{"applied", "duplicate"}, statuses(ingest(t, d.Device, "ingest_tunnel_connections", failed,
		tunnelConn("key", "n:2/open", "conn_key", "n:2"))))
	assert.Equal(t, "failed", tunnelRowOf(t, d, "a", "n:2").Status)

	// another node can't end (or change) a connection it didn't write
	open4 := tunnelConn("key", "n:4/open", "conn_key", "n:4")
	forged := tunnelConn("key", "n:4/end", "conn_key", "n:4", "node_id", "other", "ended_at", end, "bytes_to_user", 1)
	assert.Equal(t, []string{"applied", "duplicate"}, statuses(ingest(t, d.Device, "ingest_tunnel_connections", open4, forged)))
	assert.Nil(t, tunnelRowOf(t, d, "a", "n:4").EndedAt)

	// grouped denials; the same conn_key in another tenant is another row
	denied := tunnelConn("key", "n:3/end", "conn_key", "n:3", "status", "denied", "reason", "acl", "attempts", 42,
		"source_port", 0, "ended_at", end, "source_ip", "2001:db8::7")
	other := tunnelConn("tenant_id", "b", "key", "n:3/end", "conn_key", "n:3", "ended_at", end)
	assert.Equal(t, []string{"applied", "applied"}, statuses(ingest(t, d.Device, "ingest_tunnel_connections", denied, other)))
	r = tunnelRowOf(t, d, "a", "n:3")
	assert.Equal(t, 42, r.Attempts)
	assert.Equal(t, "2001:db8::7", r.SourceIP)
	assert.Equal(t, 1, count(t, d.Owner, "SELECT count(*) FROM tunnel_connections WHERE tenant_id = 'b'"))

	// optional fields may be missing
	minimal := map[string]any{"tenant_id": "a", "key": "m/open", "conn_key": "m", "client_id": "c1", "protocol": "udp",
		"source_ip": "198.51.100.1", "status": "allowed", "started_at": end}
	assert.Equal(t, []string{"applied"}, statuses(ingest(t, d.Device, "ingest_tunnel_connections", minimal)))

	// the application role (storage role "all") may call it too
	assert.Equal(t, []string{"applied"}, statuses(ingest(t, d.App, "ingest_tunnel_connections",
		tunnelConn("key", "app/open", "conn_key", "app"))))
}

func TestIngestTunnelConnectionsEndsChangeOnlyTheEnd(t *testing.T) {
	d := pgtest.New(t, "a")
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	in := func(items ...map[string]any) []string {
		t.Helper()
		return statuses(ingest(t, d.Device, "ingest_tunnel_connections", items...))
	}
	require.Equal(t, []string{"applied"}, in(tunnelConn("started_at", start, "bytes_to_device", 50)))
	// an end claiming an earlier start, a denial, fewer bytes: the end is kept at the stored start at the earliest,
	// the status stays allowed, the bytes don't shrink
	early := start.Add(-30 * time.Minute)
	assert.Equal(t, []string{"applied"}, in(tunnelConn("key", "n:1/end", "started_at", early, "ended_at", early.Add(time.Minute),
		"status", "denied", "bytes_to_device", 0, "bytes_to_user", 7)))
	r := tunnelRowOf(t, d, "a", "n:1")
	assert.Equal(t, "allowed", r.Status)
	require.NotNil(t, r.EndedAt)
	assert.True(t, r.EndedAt.Equal(start), "never before the stored start")
	assert.EqualValues(t, 50, r.BytesToDevice)
	assert.EqualValues(t, 7, r.BytesToUser)

	// an open connection may fail
	require.Equal(t, []string{"applied", "applied"}, in(tunnelConn("key", "n:2/open", "conn_key", "n:2"),
		tunnelConn("key", "n:2/end", "conn_key", "n:2", "status", "failed", "reason", "device unreachable", "ended_at", time.Now().UTC())))
	assert.Equal(t, "failed", tunnelRowOf(t, d, "a", "n:2").Status)

	// a connection open for 40 days can still be ended
	long := time.Now().UTC().Add(-40 * 24 * time.Hour)
	assert.Equal(t, []string{"applied", "applied"}, in(tunnelConn("key", "n:3/open", "conn_key", "n:3", "started_at", long),
		tunnelConn("key", "n:3/end", "conn_key", "n:3", "started_at", long, "ended_at", time.Now().UTC())))
	assert.NotNil(t, tunnelRowOf(t, d, "a", "n:3").EndedAt)
}

func TestIngestTunnelConnectionsRejectsInvalidItems(t *testing.T) {
	d := pgtest.New(t, "a")
	exec(t, d.Owner, "INSERT INTO tenants (id, status) VALUES ('s', 'suspended')")
	now := time.Now().UTC()
	cases := []map[string]any{
		tunnelConn("tenant_id", "s"),
		tunnelConn("tenant_id", "nope"),
		tunnelConn("key", ""),
		tunnelConn("conn_key", ""),
		tunnelConn("client_id", ""),
		tunnelConn("protocol", "icmp"),
		tunnelConn("status", "maybe"),
		tunnelConn("source_ip", "203.0.113.0/24"),
		tunnelConn("source_ip", "not an address"),
		tunnelConn("source_ip", 7),
		tunnelConn("local_port", 70000),
		tunnelConn("source_port", -1),
		tunnelConn("source_port", 1.5),
		tunnelConn("source_port", "80"),
		tunnelConn("attempts", 0),
		tunnelConn("bytes_to_user", -5),
		tunnelConn("bytes_to_device", 1e30),
		tunnelConn("started_at", "not a time"),
		tunnelConn("started_at", now.Add(-91*24*time.Hour)),
		tunnelConn("started_at", now.Add(2*time.Hour)),
		tunnelConn("started_at", "infinity"),
		tunnelConn("ended_at", now.Add(-time.Hour)), // before started_at
		tunnelConn("ended_at", now.Add(3*time.Hour)),
		tunnelConn("scheme", strings.Repeat("s", 51)),
		tunnelConn("remote", 5),
	}
	for i := range cases {
		if k := cases[i]["conn_key"].(string); k != "" {
			cases[i]["conn_key"] = k + string(rune('a'+i))
		}
	}
	res := ingest(t, d.Device, "ingest_tunnel_connections", cases...)
	for i, r := range res {
		assert.Equal(t, "rejected", statuses([]ingestResult{r})[0], "case %d: %s", i, r.Status)
	}
	assert.Equal(t, 0, count(t, d.Owner, "SELECT count(*) FROM tunnel_connections"))
	// the transaction's tenant is what it was
	var tid string
	require.NoError(t, d.Device.Get(&tid, "SELECT coalesce(current_setting('rport.tenant_id', true), '')"))
	assert.Equal(t, "", tid)
}

func TestTunnelActivityGrantIsOptional(t *testing.T) {
	d := pgtest.New(t)
	ctx := context.Background()
	ok, err := postgres.DeviceMayStoreTunnelActivity(ctx, d.Device)
	require.NoError(t, err)
	assert.True(t, ok, "granted by migrate.GrantDevice")
	assert.NoError(t, postgres.CheckDeviceRole(ctx, d.Device), "allowed")

	exec(t, d.Owner, "REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM "+pgtest.DeviceRole)
	ok, err = postgres.DeviceMayStoreTunnelActivity(ctx, d.Device)
	require.NoError(t, err)
	assert.False(t, ok)
	assert.NoError(t, postgres.CheckDeviceRole(ctx, d.Device), "not required")

	// not executable by PUBLIC: a device role of an earlier release, which doesn't know it (nor ingest_port_use, which
	// GrantDevice gives too), still passes its check
	exec(t, d.Owner, "REVOKE EXECUTE ON FUNCTION ingest_port_use(jsonb) FROM "+pgtest.DeviceRole)
	assert.NoError(t, postgres.CheckDeviceRole(ctx, d.Device), "port use isn't required either")
	for _, f := range slices.Concat(postgres.PublicPortsDeviceFunctions, postgres.DoorsDeviceFunctions, postgres.DoorMembersDeviceFunctions,
		postgres.AccessRequestsDeviceFunctions, postgres.StorageDeviceFunctions, postgres.DoorPathsDeviceFunctions) {
		exec(t, d.Owner, "REVOKE EXECUTE ON FUNCTION "+f+" FROM "+pgtest.DeviceRole)
	}
	assert.NoError(t, postgres.CheckDeviceRole(ctx, d.Device), "nor the public ports setting, doors and their members, cloud storage")
	var known []string
	known = append(append(append(known, postgres.DeviceFunctions...), postgres.MeteringDeviceFunctions...), postgres.BillingDeviceFunctions...)
	var extra []string
	require.NoError(t, d.Device.Select(&extra, `SELECT p.oid::regprocedure::text FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE p.prosecdef AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND p.prorettype <> 'trigger'::regtype
			AND has_function_privilege(current_user, p.oid, 'EXECUTE')
			AND p.oid <> ALL (SELECT unnest($1::text[])::regprocedure::oid)`, known))
	assert.Empty(t, extra)
}

func TestIngestTunnelConnectionsPersonAndEncryption(t *testing.T) {
	d := pgtest.New(t, "a")
	type row struct {
		Protocol   string `db:"protocol"`
		Username   string `db:"username"`
		Encryption string `db:"encryption"`
	}
	get := func(key string) row {
		t.Helper()
		var r row
		require.NoError(t, d.Owner.Get(&r, `SELECT protocol, username, encryption FROM tunnel_connections
			WHERE tenant_id = 'a' AND conn_key = $1`, key))
		return r
	}
	person := tunnelConn("key", "p/open", "conn_key", "p", "protocol", "connect", "tunnel_id", "", "local_port", 0,
		"username", "jason", "encryption", "device")
	terminal := tunnelConn("key", "t/open", "conn_key", "t", "protocol", "proxy", "tunnel_id", "", "local_port", 0,
		"username", "ann", "encryption", "server")
	// an old node's item has neither field
	old := tunnelConn("key", "o/open", "conn_key", "o")
	require.Equal(t, []string{"applied", "applied", "applied"},
		statuses(ingest(t, d.Device, "ingest_tunnel_connections", person, terminal, old)))
	assert.Equal(t, row{"connect", "jason", "device"}, get("p"))
	assert.Equal(t, row{"proxy", "ann", "server"}, get("t"))
	assert.Equal(t, row{"tcp", "", ""}, get("o"))

	// the end, written by a node that leaves them out, keeps them
	end := tunnelConn("key", "p/end", "conn_key", "p", "protocol", "connect", "tunnel_id", "", "local_port", 0,
		"ended_at", time.Now().UTC())
	require.Equal(t, []string{"applied"}, statuses(ingest(t, d.Device, "ingest_tunnel_connections", end)))
	assert.Equal(t, row{"connect", "jason", "device"}, get("p"))

	bad := []map[string]any{
		tunnelConn("key", "b1/open", "conn_key", "b1", "encryption", "maybe"),
		tunnelConn("key", "b2/open", "conn_key", "b2", "encryption", 1),
		tunnelConn("key", "b3/open", "conn_key", "b3", "username", strings.Repeat("u", 201)),
		tunnelConn("key", "b4/open", "conn_key", "b4", "username", 5),
	}
	for i, r := range ingest(t, d.Device, "ingest_tunnel_connections", bad...) {
		assert.Equal(t, "rejected", statuses([]ingestResult{r})[0], "case %d: %s", i, r.Status)
	}
}

// A connection becomes direct after it opened, and stays so; an old node's item says nothing about it.
func TestIngestTunnelConnectionsPath(t *testing.T) {
	d := pgtest.New(t, "a")
	path := func() string {
		t.Helper()
		var p string
		require.NoError(t, d.Owner.Get(&p, "SELECT path FROM tunnel_connections WHERE conn_key = 'p'"))
		return p
	}
	in := func(it map[string]any) string {
		t.Helper()
		return statuses(ingest(t, d.Device, "ingest_tunnel_connections", it))[0]
	}
	require.Equal(t, "applied", in(tunnelConn("key", "p/open", "conn_key", "p")))
	assert.Equal(t, "", path())
	require.Equal(t, "applied", in(tunnelConn("key", "p/direct", "conn_key", "p", "path", "direct")))
	assert.Equal(t, "direct", path())
	require.Equal(t, "applied", in(tunnelConn("key", "p/end", "conn_key", "p", "ended_at", time.Now().UTC())))
	assert.Equal(t, "direct", path())
	assert.Contains(t, in(tunnelConn("key", "q/open", "conn_key", "q", "path", "other")), "rejected")
}
