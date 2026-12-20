package device

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/outbox"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

func countPortUse(t *testing.T, w portuse.Writer) {
	t.Helper()
	c := portuse.New(portuse.Options{NodeID: "n1", Writer: w})
	ctx := context.Background()
	c.Opened(ctx, portuse.Open{Tenant: repotest.TenantA, Port: 20005, Protocol: "tcp", ClientID: "c1", Scheme: "ssh", OpenedBy: portuse.OpenedByDevice, At: time.Now()})
	for i := 0; i < 1000; i++ {
		c.Used(repotest.TenantA, 20005, "tcp", time.Now())
	}
	c.Flush(ctx)
}

type portUseRow struct {
	Opened int64  `db:"tunnels_opened"`
	Conns  int64  `db:"connections"`
	By     string `db:"opened_by"`
}

func portUseRows(t *testing.T, d *pgtest.DB) []portUseRow {
	t.Helper()
	var rows []portUseRow
	require.NoError(t, d.Owner.Select(&rows, "SELECT tunnels_opened, connections, opened_by FROM public_port_use"))
	return rows
}

func TestPortUseShipsThroughTheOutboxOnce(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	ob := openOutbox(t, filepath.Join(t.TempDir(), "outbox.db"))
	countPortUse(t, PortUse{Outbox: ob})
	pending, err := ob.Pending(context.Background(), outbox.KindPortUse, 10)
	require.NoError(t, err)
	require.Len(t, pending, 1, "one item for 1000 connections")

	sink := Sink{DB: d.Device}
	_, err = sink.Ship(context.Background(), outbox.KindPortUse, pending)
	require.NoError(t, err)
	st, err := sink.Ship(context.Background(), outbox.KindPortUse, pending)
	require.NoError(t, err)
	assert.Equal(t, "duplicate", st[0].Outcome, "shipped again: added once")
	assert.Equal(t, []portUseRow{{Opened: 1, Conns: 1000, By: "device"}}, portUseRows(t, d))
}

func TestPortUseWaitsInTheOutboxWithoutTheGrant(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	_, err := d.Owner.Exec("REVOKE EXECUTE ON FUNCTION ingest_port_use(jsonb) FROM " + pgtest.DeviceRole)
	require.NoError(t, err)
	ob := openOutbox(t, filepath.Join(t.TempDir(), "outbox.db"))
	countPortUse(t, PortUse{Outbox: ob})
	s := &outbox.Shipper{Outbox: ob, Sink: Sink{DB: d.Device}, Log: testLog}
	_, err = s.ShipAll(context.Background())
	require.NoError(t, err)
	left, err := ob.Pending(context.Background(), outbox.KindPortUse, 10)
	require.NoError(t, err)
	assert.Len(t, left, 1)
}

func TestPortUseIngestDirect(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	countPortUse(t, &PortUseIngest{DB: d.App, Log: testLog})
	assert.Equal(t, []portUseRow{{Opened: 1, Conns: 1000, By: "device"}}, portUseRows(t, d))
}
