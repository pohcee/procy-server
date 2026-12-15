package pgserver

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/peer"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/tenant"
)

// TestStreamThroughPeerToARealClient opens device streams from an api process A to a real client connected to a device
// process B: bytes both ways, the errors a real client's refusals give, and the record in the tunnel activity.
func TestStreamThroughPeerToARealClient(t *testing.T) {
	d := pgtest.New(t)
	ctx := tenant.WithID(context.Background(), tenant.Default)
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, peerAdmin, testPassword, []string{"Administrators"}))
	_, err := pgclientauth.New(d.App).Add(ctx, &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)

	certs := newPeerCerts(t)
	listenB := freeAddr(t)
	a := startNodeOn(t, d, nodeSettings{nodeID: "node-a", cluster: certs.cluster(t, "node-a", "", peer.RoleAPI)})
	b := startNodeOn(t, d, nodeSettings{
		nodeID: "node-b", role: "all", apiOff: true, listen: listenB,
		cluster: certs.cluster(t, "node-b", freeAddr(t), peer.RoleAPI, peer.RoleDevice),
	})
	connectClient(t, listenB, "127.0.0.1")
	token := a.login(t, peerAdmin)
	require.Eventually(t, func() bool { return clientState(t, a, token) == "connected" }, 20*time.Second, 100*time.Millisecond)

	request := func(addr string) dispatch.StreamRequest {
		host, p, err := net.SplitHostPort(addr)
		require.NoError(t, err)
		port, err := strconv.Atoi(p)
		require.NoError(t, err)
		return dispatch.StreamRequest{Host: host, Port: port, Scheme: "ssh", SourceIP: "203.0.113.9", SourcePort: 4711}
	}

	s, err := a.dispatcher.OpenStream(ctx, peerClientID, request(echoServer(t)))
	require.NoError(t, err)
	defer s.Close()
	sent, got := make([]byte, 3<<20), make([]byte, 3<<20)
	_, _ = rand.Read(sent)
	go func() { _, _ = s.Write(sent) }()
	_, err = io.ReadFull(s, got)
	require.NoError(t, err)
	assert.True(t, bytes.Equal(sent, got))
	require.NoError(t, s.Close())

	_, err = a.dispatcher.OpenStream(ctx, peerClientID, request(freeAddr(t)))
	assert.ErrorIs(t, err, dispatch.ErrTargetUnreachable)
	_, err = a.dispatcher.OpenStream(ctx, peerClientID, request("192.0.2.1:22"))
	assert.ErrorIs(t, err, dispatch.ErrTargetNotAllowed)
	_, err = a.dispatcher.OpenStream(ctx, "other", request("127.0.0.1:22"))
	assert.ErrorIs(t, err, dispatch.ErrClientNotConnected)

	type row struct {
		NodeID   string `db:"node_id"`
		Remote   string `db:"remote"`
		SourceIP string `db:"source_ip"`
		Port     int    `db:"source_port"`
		Status   string `db:"status"`
		Protocol string `db:"protocol"`
		Scheme   string `db:"scheme"`
		Up       int64  `db:"bytes_to_device"`
		Down     int64  `db:"bytes_to_user"`
	}
	var rows []row
	require.Eventually(t, func() bool {
		rows = nil
		err := d.Owner.Select(&rows, `SELECT node_id, remote, host(source_ip) AS source_ip, source_port, status, protocol, scheme, bytes_to_device,
			bytes_to_user FROM tunnel_connections WHERE ended_at IS NOT NULL ORDER BY started_at`)
		return err == nil && len(rows) == 3
	}, 20*time.Second, 100*time.Millisecond, "three ended records")
	for i, want := range []string{"allowed", "failed", "failed"} {
		assert.Equal(t, want, rows[i].Status)
		assert.Equal(t, "node-b", rows[i].NodeID)
		assert.Equal(t, "proxy", rows[i].Protocol)
		assert.Equal(t, "ssh", rows[i].Scheme)
		assert.Equal(t, "203.0.113.9", rows[i].SourceIP)
		assert.Equal(t, 4711, rows[i].Port)
	}
	assert.EqualValues(t, len(sent), rows[0].Up)
	assert.EqualValues(t, len(sent), rows[0].Down)
	assert.Equal(t, "192.0.2.1:22", rows[2].Remote)

	// the node goes away: the stream ends, and the client is offline for a new one
	s, err = a.dispatcher.OpenStream(ctx, peerClientID, request(echoServer(t)))
	require.NoError(t, err)
	defer s.Close()
	b.stop()
	_, err = io.Copy(io.Discard, s)
	assert.Error(t, err)
	_, err = a.dispatcher.OpenStream(ctx, peerClientID, request("127.0.0.1:22"))
	assert.ErrorIs(t, err, dispatch.ErrClientNotConnected)
}
