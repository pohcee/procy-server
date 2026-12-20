package tunnelactivity

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/tenant"
)

func TestProtocolDoor(t *testing.T) {
	assert.Equal(t, Protocol("door"), ProtocolDoor)
}

type memWriter struct{ got []Connection }

func (w *memWriter) Write(_ context.Context, cs []Connection) error {
	w.got = append(w.got, cs...)
	return nil
}

// Denials an entry client already grouped (door_denials) are recorded as one row each, with their minute and count.
func TestDeniedGroup(t *testing.T) {
	w := &memWriter{}
	r := New(Options{NodeID: "n1", Writer: w})
	door := r.Tunnel(Target{TenantID: "t1", ClientID: "entry", TunnelID: "d1", Protocol: ProtocolDoor,
		Remote: "127.0.0.1:104 via pacs", Encryption: EncryptionDevice})
	minute := time.Date(2026, 12, 20, 10, 4, 0, 0, time.UTC)
	door.Denied(net.ParseIP("192.0.2.9"), minute, 50, "source not allowed")
	door.Denied(net.ParseIP("192.0.2.9"), minute, 0, "ignored: no attempts")
	door.Denied(nil, minute, 3, "ignored: no source")
	r.Flush(context.Background(), true)

	require.Len(t, w.got, 1)
	c := w.got[0]
	assert.Equal(t, StatusDenied, c.Status)
	assert.Equal(t, 50, c.Attempts)
	assert.Equal(t, "192.0.2.9", c.SourceIP)
	assert.Equal(t, 0, c.SourcePort)
	assert.Equal(t, minute, c.StartedAt)
	require.NotNil(t, c.EndedAt)
	assert.Equal(t, ProtocolDoor, c.Protocol)
	assert.Equal(t, "d1", c.TunnelID)
	assert.Equal(t, EncryptionDevice, c.Encryption)
	assert.Equal(t, "source not allowed", c.Reason)
}

// TunnelCounts counts one tunnel's (a door's) connections since a time, in the context's tenant.
func TestTunnelCounts(t *testing.T) {
	now := time.Now().UTC()
	s := newSQLiteStore(t, now.Add(-time.Hour))
	ctx := tenant.WithID(context.Background(), "default")
	end := now.Add(-time.Minute)
	c := func(key, tunnel string, st Status, attempts int, bytes int64, started time.Time, tid tenant.ID) Connection {
		return Connection{Key: key, TenantID: tid, ClientID: "entry", TunnelID: tunnel, Protocol: ProtocolDoor,
			SourceIP: "192.0.2.9", Status: st, Attempts: attempts, StartedAt: started, EndedAt: &end,
			BytesToDevice: bytes, BytesToUser: 2 * bytes}
	}
	require.NoError(t, s.Write(ctx, []Connection{
		c("a", "d1", StatusAllowed, 1, 10, now.Add(-10*time.Minute), "default"),
		c("b", "d1", StatusAllowed, 1, 5, now.Add(-9*time.Minute), "default"),
		c("c", "d1", StatusDenied, 7, 0, now.Add(-8*time.Minute), "default"),
		c("d", "d1", StatusFailed, 1, 0, now.Add(-7*time.Minute), "default"),
		c("e", "d1", StatusAllowed, 1, 100, now.Add(-48*time.Hour), "default"),
		c("f", "d2", StatusAllowed, 1, 100, now.Add(-time.Minute), "default"),
		c("g", "d1", StatusAllowed, 1, 100, now.Add(-time.Minute), "other"),
	}))
	got, err := s.TunnelCounts(ctx, "d1", now.Add(-time.Hour))
	require.NoError(t, err)
	assert.Equal(t, Counts{Connections: 2, Denied: 7, Failed: 1, Bytes: 45}, got)

	_, err = s.TunnelCounts(context.Background(), "d1", now)
	assert.Error(t, err, "no tenant")
}
