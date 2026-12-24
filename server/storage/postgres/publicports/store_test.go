package publicports

import (
	"context"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pp "github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/migrate"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestStore(t *testing.T) {
	repotest.PublicPorts(t, func(t *testing.T) pp.Store {
		d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
		// the tenants got their row like any new one; the suite starts without
		_, err := d.Owner.Exec("DELETE FROM public_ports")
		require.NoError(t, err)
		return NewPostgresStore(d.App)
	})
}

func modeOf(t *testing.T, db *sqlx.DB, tid tenant.ID) string {
	t.Helper()
	var m []string
	require.NoError(t, db.Select(&m, "SELECT mode FROM public_ports WHERE tenant_id = $1", string(tid)))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

// Every organization that existed before migration 2050 reads open; the reserved tenants get no row.
func TestMigrationKeepsOpen(t *testing.T) {
	d := pgtest.NewEmpty(t)
	all, err := migrate.All()
	require.NoError(t, err)
	_, err = d.Owner.Exec(`CREATE TABLE schema_migrations (version bigint PRIMARY KEY, name text NOT NULL,
		applied_at timestamptz NOT NULL DEFAULT now())`)
	require.NoError(t, err)
	for _, m := range all {
		if m.Version >= 2050 {
			break
		}
		_, err := d.Owner.Exec(m.SQL)
		require.NoError(t, err, m.Name)
		_, err = d.Owner.Exec("INSERT INTO schema_migrations (version, name) VALUES ($1, $2)", m.Version, m.Name)
		require.NoError(t, err)
	}
	_, err = d.Owner.Exec("INSERT INTO tenants (id, name) VALUES ('acme', 'Acme'), ('beta', 'Beta')")
	require.NoError(t, err)
	_, err = d.Owner.Exec("UPDATE tenants SET status = 'suspended' WHERE id = 'beta'")
	require.NoError(t, err)

	_, err = migrate.Up(context.Background(), d.Owner)
	require.NoError(t, err)
	for _, id := range []tenant.ID{"default", "acme", "beta"} {
		assert.Equal(t, "open", modeOf(t, d.Owner, id), id)
	}
	for _, id := range []tenant.ID{"_system", "_unresolved"} {
		assert.Equal(t, "", modeOf(t, d.Owner, id), id)
	}
}

// A tenant made after the migration gets its row in the same transaction: the mode its creator set in
// rport.public_ports_new, else open.
func TestNewTenantGetsRow(t *testing.T) {
	d := pgtest.New(t)
	_, err := d.Owner.Exec("INSERT INTO tenants (id, name) VALUES ('plain', 'Plain')")
	require.NoError(t, err)
	assert.Equal(t, "open", modeOf(t, d.Owner, "plain"))

	tx, err := d.Owner.Beginx()
	require.NoError(t, err)
	_, err = tx.Exec("SELECT set_config('rport.public_ports_new', 'off', true), set_config('rport.tenant_id', '_system', true)")
	require.NoError(t, err)
	_, err = tx.Exec("INSERT INTO tenants (id, name) VALUES ('fresh', 'Fresh')")
	require.NoError(t, err)
	var current string
	require.NoError(t, tx.Get(&current, "SELECT current_setting('rport.tenant_id')"))
	assert.Equal(t, "_system", current, "the creator's tenant is restored")
	require.NoError(t, tx.Commit())
	assert.Equal(t, "off", modeOf(t, d.Owner, "fresh"))

	tx, err = d.Owner.Beginx()
	require.NoError(t, err)
	_, err = tx.Exec("SELECT set_config('rport.public_ports_new', 'wide', true)")
	require.NoError(t, err)
	_, err = tx.Exec("INSERT INTO tenants (id, name) VALUES ('bad', 'Bad')")
	assert.Error(t, err, "an unknown mode is refused with the tenant")
	_ = tx.Rollback()

	_, err = d.Owner.Exec("INSERT INTO tenants (id, name) VALUES ('_internal', 'Internal')")
	require.NoError(t, err)
	assert.Equal(t, "", modeOf(t, d.Owner, "_internal"), "reserved ids have no devices")

	_, err = d.Owner.Exec("DELETE FROM tenants WHERE id = 'plain'")
	require.NoError(t, err)
	assert.Equal(t, "", modeOf(t, d.Owner, "plain"), "deleted with its tenant")
}

// A change is in the change feed, for the device processes; row-level security shows a tenant only its row.
func TestChangeFeedAndIsolation(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	s := NewPostgresStore(d.App)
	_, err := s.Set(repotest.Ctx(repotest.TenantA), pp.Off, "jason")
	require.NoError(t, err)

	var n int
	require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM changes WHERE entity = $1 AND tenant_id = $2 AND key = $2 AND op = 'update'",
		pp.EntityChanges, string(repotest.TenantA)))
	assert.Equal(t, 1, n)

	got, _, err := s.Get(repotest.Ctx(repotest.TenantB))
	require.NoError(t, err)
	assert.Equal(t, pp.Open, got.Mode, "B's own row")
	var rows int
	require.NoError(t, postgres.InTenantID(context.Background(), d.App, repotest.TenantB, func(tx *sqlx.Tx) error {
		return tx.Get(&rows, "SELECT count(*) FROM public_ports")
	}))
	assert.Equal(t, 1, rows)
}

func TestDeviceStore(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	a := repotest.Ctx(repotest.TenantA)
	_, err := NewPostgresStore(d.App).Set(a, pp.List, "jason")
	require.NoError(t, err)

	s := &DeviceStore{DB: d.Device}
	got, found, err := s.Get(a)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, pp.List, got.Mode)
	_, found, err = s.Get(repotest.Ctx(repotest.TenantB))
	require.NoError(t, err)
	assert.False(t, found)
	_, err = s.Set(a, pp.Open, "x")
	assert.ErrorIs(t, err, pp.ErrNotOnDeviceProcess)
	assert.ErrorIs(t, s.Init(context.Background(), repotest.TenantA, pp.Open), pp.ErrNotOnDeviceProcess)

	// a device role not granted yet (a deployment that didn't run --grant-device-to): open, as the previous release
	_, err = d.Owner.Exec("REVOKE EXECUTE ON FUNCTION device_public_ports(text) FROM " + pgtest.DeviceRole)
	require.NoError(t, err)
	_, found, err = s.Get(a)
	require.NoError(t, err)
	assert.False(t, found)
	updating, err := NewPostgresStore(d.App).NodesUpdating(context.Background(), "0.31.0")
	require.NoError(t, err)
	assert.True(t, updating, "lowering waits for the grant")
}

func TestNodesUpdating(t *testing.T) {
	d := pgtest.New(t)
	s := NewPostgresStore(d.App)
	ctx := context.Background()
	updating, err := s.NodesUpdating(ctx, "0.31.0")
	require.NoError(t, err)
	assert.False(t, updating, "no nodes")

	_, err = d.Owner.Exec(`INSERT INTO nodes (node_id, heartbeat_at, version) VALUES ('n1', now(), '0.31.0'),
		('gone', now() - interval '1 day', NULL)`)
	require.NoError(t, err)
	updating, err = s.NodesUpdating(ctx, "0.31.0")
	require.NoError(t, err)
	assert.False(t, updating, "a node gone long ago doesn't count")

	_, err = d.Owner.Exec("INSERT INTO nodes (node_id, heartbeat_at, version) VALUES ('n2', now(), '0.30.3')")
	require.NoError(t, err)
	updating, err = s.NodesUpdating(ctx, "0.31.0")
	require.NoError(t, err)
	assert.True(t, updating, "a live node of the previous release")

	_, err = d.Owner.Exec("UPDATE nodes SET version = NULL WHERE node_id = 'n2'")
	require.NoError(t, err)
	updating, err = s.NodesUpdating(ctx, "0.31.0")
	require.NoError(t, err)
	assert.True(t, updating, "a live node without a version")

	_, err = d.Owner.Exec("UPDATE nodes SET version = '0.31.1' WHERE node_id = 'n2'")
	require.NoError(t, err)
	updating, err = s.NodesUpdating(ctx, "0.31.0")
	require.NoError(t, err)
	assert.False(t, updating, "a newer node")
}

func TestOlderVersion(t *testing.T) {
	for _, c := range []struct {
		v, mine string
		older   bool
	}{
		{"", "0.31.0", true},
		{"", "0.0.0-src", true},
		{"0.30.3", "0.31.0", true},
		{"0.31.0", "0.31.0", false},
		{"v0.31.0-rc1", "0.31.0", false},
		{"0.31.2", "0.31.0", false},
		{"1.0.0", "0.31.0", false},
		{"garbage", "0.31.0", true},
		{"0.30.3", "0.0.0-src", false},
		{"0.30.3", "dev", false},
	} {
		assert.Equal(t, c.older, olderVersion(c.v, c.mine), "%q vs %q", c.v, c.mine)
	}
}

// The api role publishes the store each node sees; only live nodes that published lately are listed.
func TestDesktopStores(t *testing.T) {
	d := pgtest.New(t)
	s := NewPostgresStore(d.App)
	ctx := context.Background()
	const a, b = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"
	_, err := d.Owner.Exec(`INSERT INTO nodes (node_id, heartbeat_at) VALUES ('n1', now()), ('n2', now()),
		('old', now()), ('gone', now() - interval '1 day')`)
	require.NoError(t, err)
	require.NoError(t, s.PublishDesktopStore(ctx, "n1", a))
	require.NoError(t, s.PublishDesktopStore(ctx, "n2", a))
	require.NoError(t, s.PublishDesktopStore(ctx, "n2", b)) // replaced by one that mounted something else
	require.NoError(t, s.PublishDesktopStore(ctx, "gone", a))
	require.NoError(t, s.PublishDesktopStore(ctx, "old", a))
	_, err = d.Owner.Exec("UPDATE desktop_stores SET seen_at = now() - interval '10 minutes' WHERE node_id = 'old'")
	require.NoError(t, err)

	got, err := s.DesktopStores(ctx, 3*time.Minute)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"n1": a, "n2": b}, got, "not the node that isn't live, nor one that stopped publishing")
	assert.Error(t, s.PublishDesktopStore(ctx, "n1", "junk"))
}
