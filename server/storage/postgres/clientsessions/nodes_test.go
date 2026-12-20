package clientsessions

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/peer"
	"github.com/pohcee/procy-server/share/tenant"
)

// Only nodes that answer peer calls are told about a change, also one that couldn't write its heartbeat for a while.
func TestDeviceNodes(t *testing.T) {
	s, d := newStore(t)
	ctx := context.Background()
	n1, n2 := peer.Location{NodeID: "n1", PeerAddress: "10.0.0.1:7443"}, peer.Location{NodeID: "n2", PeerAddress: "10.0.0.2:7443"}
	require.NoError(t, s.Heartbeat(ctx, peer.NodeInfo{NodeID: "n3"}), "no peer calls")
	nodes, err := s.DeviceNodes(ctx)
	require.NoError(t, err)
	assert.Equal(t, []peer.Location{n1, n2}, nodes)
	_, err = d.Owner.Exec("UPDATE nodes SET heartbeat_at = now() - interval '9 minutes' WHERE node_id = 'n1'")
	require.NoError(t, err)
	nodes, err = s.DeviceNodes(ctx)
	require.NoError(t, err)
	assert.Equal(t, []peer.Location{n1, n2}, nodes)
	_, err = d.Owner.Exec("UPDATE nodes SET heartbeat_at = now() - interval '1 day' WHERE node_id = 'n1'")
	require.NoError(t, err)
	nodes, err = s.DeviceNodes(ctx)
	require.NoError(t, err)
	assert.Equal(t, []peer.Location{n2}, nodes)
}

func TestLocateAll(t *testing.T) {
	s, d := newStore(t)
	ctx := context.Background()
	require.NoError(t, s.Register(ctx, "n1", sess("a", "c1", "session-0001"), time.Minute))
	require.NoError(t, s.Register(ctx, "n2", sess("a", "c2", "session-0002"), time.Minute))
	require.NoError(t, s.Register(ctx, "n2", sess("b", "c3", "session-0003"), time.Minute))
	got, err := s.LocateAll(ctxFor("a"), []string{"c1", "c2", "c3", "nope"})
	require.NoError(t, err)
	assert.Equal(t, map[string]peer.Location{
		"c1": {NodeID: "n1", PeerAddress: "10.0.0.1:7443"}, "c2": {NodeID: "n2", PeerAddress: "10.0.0.2:7443"},
	}, got, "c3 is another tenant's")
	_, err = d.Owner.Exec("UPDATE client_sessions SET lease_until = now() - interval '1 second' WHERE client_id = 'c1'")
	require.NoError(t, err)
	got, err = s.LocateAll(ctxFor("a"), []string{"c1", "c2"})
	require.NoError(t, err)
	assert.Len(t, got, 1)
	got, err = s.LocateAll(ctxFor("a"), nil)
	require.NoError(t, err)
	assert.Empty(t, got)
	_, err = s.LocateAll(ctx, []string{"c1"})
	assert.ErrorIs(t, err, tenant.ErrMissing)
}
