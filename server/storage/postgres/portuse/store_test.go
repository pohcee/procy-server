package portuse

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pu "github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

// ingest calls ingest_port_use as db with items and returns the statuses.
func ingest(t *testing.T, d *pgtest.DB, items []pu.Item) []string {
	t.Helper()
	b, err := pu.Batch(items)
	require.NoError(t, err)
	var out []string
	require.NoError(t, d.App.Select(&out, "SELECT out_status FROM ingest_port_use($1::jsonb)", string(b)))
	return out
}

func TestPostgresIngestAndOperatorRead(t *testing.T) {
	d := pgtest.New(t, "acme", "beta", "_system")
	_, err := d.Owner.Exec("UPDATE tenants SET name = 'Acme' WHERE id = 'acme'")
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Microsecond)
	at := func(d time.Duration) *time.Time { t := now.Add(d); return &t }

	st := ingest(t, d, []pu.Item{
		{Key: "k1", Tenant: "acme", Port: 20005, Protocol: "tcp", TunnelsOpened: 1, FirstOpenedAt: at(-3 * time.Hour), LastOpenedAt: at(-3 * time.Hour), ClientID: "c1", Scheme: "ssh", OpenedBy: pu.OpenedByDevice},
		{Key: "k2", Tenant: "beta", Port: 20005, Protocol: "tcp", TunnelsOpened: 1, FirstOpenedAt: at(-time.Hour), LastOpenedAt: at(-time.Hour), ClientID: "b1", OpenedBy: pu.OpenedByStored},
		{Key: "k3", Tenant: "acme", Port: 20006, Protocol: "udp", Connections: 3, LastConnectionAt: at(-2 * time.Hour)},
	})
	assert.Equal(t, []string{"applied", "applied", "applied"}, st)
	st = ingest(t, d, []pu.Item{
		{Key: "k4", Tenant: "acme", Port: 20005, Protocol: "tcp", TunnelsOpened: 1, Connections: 1000, FirstOpenedAt: at(-time.Hour), LastOpenedAt: at(-time.Hour), LastConnectionAt: at(-time.Minute), ClientID: "c2", Scheme: "rdp", OpenedBy: pu.OpenedByAPI},
		{Key: "k1", Tenant: "acme", Port: 20005, Protocol: "tcp", TunnelsOpened: 1},
		{Key: "k5", Tenant: "acme", Port: 0, Protocol: "tcp", TunnelsOpened: 1},
		{Key: "k6", Tenant: "acme", Port: 1, Protocol: "sctp"},
	})
	assert.Equal(t, "applied", st[0])
	assert.Equal(t, "duplicate", st[1], "an item shipped again adds nothing")
	assert.Contains(t, st[2], "rejected")
	assert.Contains(t, st[3], "rejected")

	r := New(d.App)
	rows, total, err := r.List(context.Background(), pu.Query{})
	require.NoError(t, err)
	assert.EqualValues(t, 3, total)
	require.Len(t, rows, 3)
	a := rows[0]
	assert.Equal(t, "acme", a.Org)
	assert.Equal(t, "Acme", a.OrgName)
	assert.Equal(t, 20005, a.Port)
	assert.EqualValues(t, 2, a.TunnelsOpened, "opening the same port twice counts 2")
	assert.EqualValues(t, 1000, a.Connections)
	assert.Equal(t, now.Add(-3*time.Hour), a.FirstOpenedAt.UTC(), "keeps the first open")
	assert.Equal(t, now.Add(-time.Hour), a.LastOpenedAt.UTC())
	assert.Equal(t, now.Add(-time.Minute), a.LastConnectionAt.UTC())
	assert.Equal(t, "c2", a.LastClientID)
	assert.Equal(t, "rdp", a.LastScheme)
	assert.Equal(t, pu.OpenedByAPI, a.OpenedBy)
	assert.Equal(t, "udp", rows[1].Protocol, "sorted by last connection")
	assert.Equal(t, pu.OpenedByUnknown, rows[1].OpenedBy)
	assert.Equal(t, "beta", rows[2].Org, "another organization's rows are separate; no connection: last")
	assert.EqualValues(t, 1, rows[2].TunnelsOpened)

	rows, total, err = r.List(context.Background(), pu.Query{Org: "beta"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, pu.OpenedByStored, rows[0].OpenedBy)

	rows, _, err = r.List(context.Background(), pu.Query{Since: now.Add(-90 * time.Minute)})
	require.NoError(t, err)
	assert.Len(t, rows, 2)

	rows, total, err = r.List(context.Background(), pu.Query{Limit: 1, Offset: 5})
	require.NoError(t, err)
	assert.Empty(t, rows)
	assert.EqualValues(t, 3, total, "a page past the end still counts")
}

func TestPostgresPortUseIsNotVisibleToOrganizations(t *testing.T) {
	d := pgtest.New(t, "acme")
	now := time.Now().UTC()
	assert.Equal(t, []string{"applied"}, ingest(t, d, []pu.Item{{Key: "k1", Tenant: "acme", Port: 20005, Protocol: "tcp", TunnelsOpened: 1, LastOpenedAt: &now}}))

	var n int
	// an organization's own transaction: the operator read refuses it
	tx, err := d.App.Beginx()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec("SELECT set_config('rport.tenant_id', 'acme', true)")
	require.NoError(t, err)
	_, err = tx.Exec("SELECT * FROM rport_operator_port_use(NULL, NULL, 50, 0)")
	require.Error(t, err)

	// the device role may ingest but not read
	err = d.Device.Get(&n, "SELECT count(*) FROM public_port_use")
	require.Error(t, err)
	_, err = d.Device.Exec("SELECT * FROM rport_operator_port_use(NULL, NULL, 50, 0)")
	require.Error(t, err)

	r := New(d.App)
	_, _, err = r.List(tenant.WithID(context.Background(), "acme"), pu.Query{})
	require.NoError(t, err, "the reader always reads as the operators")
}
