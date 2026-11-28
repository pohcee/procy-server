package device

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/outbox"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/models"
)

func recordOne(t *testing.T, w tunnelactivity.Writer, ip string) {
	t.Helper()
	rec := tunnelactivity.New(tunnelactivity.Options{NodeID: "n1", Writer: w})
	tun := rec.Tunnel(tunnelactivity.Target{TenantID: repotest.TenantA, ClientID: "c1", TunnelID: "1", Scheme: "ssh", LocalPort: 20005, Remote: "127.0.0.1:22"})
	c := tun.Open(net.ParseIP(ip), 4000)
	rec.Flush(context.Background(), false) // the open ...
	c.Close(10, 20)
	tun.Deny(net.ParseIP("198.51.100.9"), "acl")
	rec.Flush(context.Background(), true) // ... then the end and the denial
}

func TestTunnelActivityShipsThroughTheOutbox(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	ob := openOutbox(t, filepath.Join(t.TempDir(), "outbox.db"))
	recordOne(t, TunnelActivity{Outbox: ob}, "203.0.113.7")
	pending, err := ob.Pending(context.Background(), outbox.KindTunnelConnection, 10)
	require.NoError(t, err)
	assert.Len(t, pending, 3, "the open, the end and the denial")

	s := &outbox.Shipper{Outbox: ob, Sink: Sink{DB: d.Device}, Log: testLog}
	_, err = s.ShipAll(context.Background())
	require.NoError(t, err)
	var rows []struct {
		Status  string     `db:"status"`
		Ended   *time.Time `db:"ended_at"`
		ToUser  int64      `db:"bytes_to_user"`
		Node    string     `db:"node_id"`
		Attempt int        `db:"attempts"`
	}
	require.NoError(t, d.Owner.Select(&rows, "SELECT status, ended_at, bytes_to_user, node_id, attempts FROM tunnel_connections ORDER BY status"))
	require.Len(t, rows, 2)
	assert.Equal(t, "allowed", rows[0].Status)
	assert.NotNil(t, rows[0].Ended)
	assert.EqualValues(t, 20, rows[0].ToUser)
	assert.Equal(t, "n1", rows[0].Node)
	assert.Equal(t, "denied", rows[1].Status)
}

func TestTunnelActivityWaitsInTheOutboxWithoutTheGrant(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	_, err := d.Owner.Exec("REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM " + pgtest.DeviceRole)
	require.NoError(t, err)
	ob := openOutbox(t, filepath.Join(t.TempDir(), "outbox.db"))
	recordOne(t, TunnelActivity{Outbox: ob}, "203.0.113.7")
	require.NoError(t, Monitoring{Outbox: ob}.CreateMeasurement(repotest.Ctx(repotest.TenantA), &models.Measurement{ClientID: "c1", Timestamp: time.Now().UTC().Truncate(time.Second), CPUUsagePercent: 5}))

	s := &outbox.Shipper{Outbox: ob, Sink: Sink{DB: d.Device}, Log: testLog}
	_, err = s.ShipAll(context.Background())
	require.NoError(t, err, "not a failure of the other kinds")
	left, err := ob.Pending(context.Background(), outbox.KindTunnelConnection, 10)
	require.NoError(t, err)
	assert.Len(t, left, 3)
	m, err := ob.Pending(context.Background(), outbox.KindMeasurement, 10)
	require.NoError(t, err)
	assert.Empty(t, m, "the measurement was shipped")
}

func TestTunnelActivityIngestDirect(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	w := &TunnelActivityIngest{DB: d.App, Log: testLog}
	recordOne(t, w, "2001:db8::5")
	var n int
	require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM tunnel_connections WHERE ended_at IS NOT NULL"))
	assert.Equal(t, 2, n)

	// without the grant writes are dropped, not retried forever
	_, err := d.Owner.Exec("REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM " + pgtest.AppRole)
	require.NoError(t, err)
	c := tunnelactivity.Connection{Key: "k", TenantID: repotest.TenantA, ClientID: "c1", Protocol: tunnelactivity.ProtocolTCP,
		SourceIP: "203.0.113.1", Status: tunnelactivity.StatusAllowed, StartedAt: time.Now()}
	assert.NoError(t, w.Write(context.Background(), []tunnelactivity.Connection{c}))
	assert.True(t, w.warned.Load())
}
