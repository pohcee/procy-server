package clients

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

type activityWriter struct{ cs []tunnelactivity.Connection }

func (w *activityWriter) Write(_ context.Context, cs []tunnelactivity.Connection) error {
	w.cs = append(w.cs, cs...)
	return nil
}

func TestTunnelActivityTarget(t *testing.T) {
	s := &ClientServiceProvider{}
	c := &clientdata.Client{ID: "c1", Context: tenant.WithID(context.Background(), "org-a")}
	scheme := "rdp"
	remote := &models.Remote{RemoteHost: "10.0.0.5", RemotePort: "3389", Scheme: &scheme}
	assert.Nil(t, s.tunnelActivity(c, "2", remote, "20010"), "off without a recorder")

	w := &activityWriter{}
	rec := tunnelactivity.New(tunnelactivity.Options{NodeID: "node-1", Writer: w})
	s.SetTunnelActivity(rec)
	s.tunnelActivity(c, "2", remote, "20010").Open(net.ParseIP("203.0.113.7"), 5)
	rec.Flush(context.Background(), true)
	require.Len(t, w.cs, 1)
	g := w.cs[0]
	assert.Equal(t, tenant.ID("org-a"), g.TenantID)
	assert.Equal(t, "c1", g.ClientID)
	assert.Equal(t, "2", g.TunnelID)
	assert.Equal(t, "rdp", g.Scheme)
	assert.Equal(t, 20010, g.LocalPort)
	assert.Equal(t, "10.0.0.5:3389", g.Remote)
	assert.Equal(t, "node-1", g.NodeID)
}

// A browser terminal's or drive's stream is recorded with its user, readable on the server; one without a person
// (an older node's request) as before.
func TestTunnelActivityStreamPerson(t *testing.T) {
	s := &ClientServiceProvider{}
	c := &clientdata.Client{ID: "c1", Context: tenant.WithID(context.Background(), "org-a")}
	w := &activityWriter{}
	rec := tunnelactivity.New(tunnelactivity.Options{NodeID: "node-1", Writer: w})
	s.SetTunnelActivity(rec)
	s.streamActivity(c, clienttunnel.StreamRequest{Host: "127.0.0.1", Port: 22, Scheme: "ssh", Person: "ann"}).
		Open(net.ParseIP("203.0.113.7"), 5)
	s.streamActivity(c, clienttunnel.StreamRequest{Host: "127.0.0.1", Port: 22, Scheme: "ssh"}).
		Open(net.ParseIP("203.0.113.7"), 6)
	rec.Flush(context.Background(), true)
	require.Len(t, w.cs, 2)
	for _, g := range w.cs {
		assert.Equal(t, tunnelactivity.ProtocolProxy, g.Protocol)
		assert.Equal(t, "127.0.0.1:22", g.Remote)
		if g.SourcePort == 5 {
			assert.Equal(t, "ann", g.Username)
			assert.Equal(t, tunnelactivity.EncryptionServer, g.Encryption)
		} else {
			assert.Equal(t, "", g.Username)
			assert.Equal(t, "", g.Encryption)
		}
	}
}
