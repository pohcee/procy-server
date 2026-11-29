package pgserver

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/logger"
)

func TestUpkeepPrunesOldTunnelConnections(t *testing.T) {
	d := pgtest.New(t, "a")
	_, err := d.Owner.Exec(`INSERT INTO tunnel_connections (tenant_id, conn_key, client_id, protocol, source_ip, status, started_at)
		VALUES ('a', 'old', 'c1', 'tcp', '203.0.113.7', 'allowed', now() - interval '91 days'),
		       ('a', 'new', 'c1', 'tcp', '203.0.113.7', 'allowed', now() - interval '29 days'),
		       ('a', 'open-long', 'c1', 'tcp', '203.0.113.7', 'allowed', now() - interval '40 days')`)
	require.NoError(t, err)
	// 30 days from the end; without one, 90 days from the start
	_, err = d.Owner.Exec(`INSERT INTO tunnel_connections (tenant_id, conn_key, client_id, protocol, source_ip, status, started_at, ended_at)
		VALUES ('a', 'ended-old', 'c1', 'tcp', '203.0.113.7', 'allowed', now() - interval '40 days', now() - interval '31 days'),
		       ('a', 'ended-new', 'c1', 'tcp', '203.0.113.7', 'allowed', now() - interval '40 days', now() - interval '1 day')`)
	require.NoError(t, err)
	c, err := NewCoordinator(context.Background(), d.App, "node-1", logger.NewLogger("test", logger.LogOutput{}, logger.LogLevelError))
	require.NoError(t, err)
	t.Cleanup(c.Release)
	c.prune(context.Background())
	var keys []string
	require.NoError(t, d.Owner.Select(&keys, "SELECT conn_key FROM tunnel_connections ORDER BY conn_key"))
	assert.Equal(t, []string{"ended-new", "new", "open-long"}, keys)
}
