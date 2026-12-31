package tunnelactivity

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/db/migration/tunnel_activity"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/share/tenant"
)

func newSQLiteStore(t *testing.T, started time.Time) *SQLiteStore {
	t.Helper()
	db, err := sqlite.New(filepath.Join(t.TempDir(), "tunnel_activity.db"), tunnel_activity.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	s := NewSQLiteStore(db, started)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestSQLiteStore(t *testing.T) {
	now := time.Now().UTC()
	started := now.Add(-time.Hour)
	s := newSQLiteStore(t, started)
	ctxA := tenant.WithID(context.Background(), "default")
	ctxB := tenant.WithID(context.Background(), "b")
	end := now.Add(-time.Minute)
	conn := func(key string, kv func(*Connection)) Connection {
		c := Connection{Key: key, TenantID: "default", NodeID: "", ClientID: "c1", TunnelID: "1", Protocol: ProtocolTCP,
			Scheme: "ssh", LocalPort: 20005, Remote: "127.0.0.1:22", SourceIP: "203.0.113.7", SourcePort: 1, Status: StatusAllowed,
			Attempts: 1, StartedAt: now.Add(-10 * time.Minute)}
		if kv != nil {
			kv(&c)
		}
		return c
	}
	open := conn("open", nil)
	require.NoError(t, s.Write(ctxA, []Connection{
		open,
		conn("closed", func(c *Connection) { c.EndedAt = &end; c.BytesToUser = 9 }),
		conn("lost", func(c *Connection) { c.StartedAt = started.Add(-time.Minute) }),
		conn("denied", func(c *Connection) {
			c.Status, c.Attempts, c.SourceIP, c.EndedAt, c.SourcePort = StatusDenied, 7, "198.51.100.3", &end, 0
		}),
		conn("failed", func(c *Connection) { c.Status, c.Reason, c.EndedAt = StatusFailed, "no remote connection", &end }),
		conn("old", func(c *Connection) { c.StartedAt = now.Add(-40 * 24 * time.Hour); c.EndedAt = &c.StartedAt }),
		conn("other", func(c *Connection) { c.TenantID = "b" }),
	}))
	// the end of "open", then the open again: the end stays
	closedOpen := open
	closedOpen.EndedAt, closedOpen.BytesToDevice = &end, 5
	require.NoError(t, s.Write(ctxA, []Connection{closedOpen}))
	require.NoError(t, s.Write(ctxA, []Connection{open}))

	all, total, err := s.List(ctxA, Filter{})
	require.NoError(t, err)
	assert.EqualValues(t, 6, total)
	byKey := map[string]Entry{}
	for _, e := range all {
		byKey[e.Key] = e
		assert.Nil(t, e.SourceFamiliar)
	}
	assert.Equal(t, StateClosed, byKey["open"].State)
	assert.EqualValues(t, 5, byKey["open"].BytesToDevice)
	assert.Equal(t, StateLost, byKey["lost"].State)
	assert.Equal(t, 7, byKey["denied"].Attempts)
	assert.Equal(t, "old", all[len(all)-1].Key, "newest first")

	v, err := s.Values(ctxA)
	require.NoError(t, err)
	assert.Equal(t, []string{}, v.Usernames)
	assert.Equal(t, []string{}, v.NodeIDs)
	assert.ElementsMatch(t, []string{"203.0.113.7", "198.51.100.3"}, v.SourceIPs)
	_, err = s.Values(context.Background())
	assert.ErrorIs(t, err, tenant.ErrMissing)

	page, total, err := s.List(ctxA, Filter{Status: []Status{StatusDenied, StatusFailed}, Limit: 1})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	assert.Len(t, page, 1)
	_, total, err = s.List(ctxA, Filter{State: StateLost})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	_, total, err = s.List(ctxA, Filter{SourceIP: "198.51.100.3", ClientID: "c1", TunnelID: "1", Since: now.Add(-time.Hour), Until: now})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)

	other, _, err := s.List(ctxB, Filter{})
	require.NoError(t, err)
	require.Len(t, other, 1)
	assert.Equal(t, StateActive, other[0].State)
	_, _, err = s.List(context.Background(), Filter{})
	assert.ErrorIs(t, err, tenant.ErrMissing)

	sum, err := s.Summary(ctxA, now.Add(-24*time.Hour))
	require.NoError(t, err)
	assert.EqualValues(t, 3, sum.Allowed) // open, closed, lost
	assert.EqualValues(t, 1, sum.Denied)
	assert.EqualValues(t, 7, sum.DeniedAttempts)
	assert.EqualValues(t, 1, sum.Failed)
	assert.EqualValues(t, 0, sum.Active)
	assert.EqualValues(t, 2, sum.DistinctSources)
	assert.Nil(t, sum.UnfamiliarSources)
	require.Len(t, sum.ByNode, 1)
	assert.Equal(t, NodeCount{NodeID: "", Allowed: 3, Denied: 1, DeniedAttempts: 7, Failed: 1}, sum.ByNode[0])
	sumB, err := s.Summary(ctxB, now.Add(-24*time.Hour))
	require.NoError(t, err)
	assert.EqualValues(t, 1, sumB.Active)

	n, err := s.DeleteBefore(context.Background(), now.Add(-Retention))
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
}

func TestSQLiteRetentionKeepsLongOpenConnections(t *testing.T) {
	now := time.Now().UTC()
	s := newSQLiteStore(t, now.Add(-100*24*time.Hour))
	ctx := tenant.WithID(context.Background(), "default")
	at := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	c := func(key string, started time.Duration, ended *time.Time) Connection {
		return Connection{Key: key, TenantID: "default", ClientID: "c1", Protocol: ProtocolTCP, SourceIP: "203.0.113.7",
			Status: StatusAllowed, Attempts: 1, StartedAt: now.Add(-started), EndedAt: ended}
	}
	day := 24 * time.Hour
	require.NoError(t, s.Write(ctx, []Connection{
		c("open-40d", 40*day, nil),              // open for 40 days: kept
		c("ended-recently", 40*day, at(day)),    // started 40 days ago, ended yesterday: kept
		c("ended-long-ago", 40*day, at(35*day)), // gone
		c("open-95d", 95*day, nil),              // without an end for longer than 90 days: gone
	}))
	n, err := s.DeleteBefore(context.Background(), now.Add(-Retention))
	require.NoError(t, err)
	assert.EqualValues(t, 2, n)
	es, _, err := s.List(ctx, Filter{})
	require.NoError(t, err)
	var keys []string
	for _, e := range es {
		keys = append(keys, e.Key)
	}
	assert.ElementsMatch(t, []string{"open-40d", "ended-recently"}, keys)
}

func TestSQLitePath(t *testing.T) {
	now := time.Now().UTC()
	s := newSQLiteStore(t, now.Add(-time.Hour))
	ctx := tenant.WithID(context.Background(), "default")
	c := Connection{Key: "k", TenantID: "default", ClientID: "c1", Protocol: ProtocolConnect, SourceIP: "203.0.113.7", Status: StatusAllowed, StartedAt: now}
	path := func() string {
		t.Helper()
		all, _, err := s.List(ctx, Filter{})
		require.NoError(t, err)
		require.Len(t, all, 1)
		return all[0].Path
	}
	require.NoError(t, s.Write(ctx, []Connection{c}))
	assert.Equal(t, "", path())
	direct := c
	direct.Path = PathDirect
	require.NoError(t, s.Write(ctx, []Connection{direct}))
	assert.Equal(t, PathDirect, path())
	c.EndedAt = &now
	require.NoError(t, s.Write(ctx, []Connection{c}))
	assert.Equal(t, PathDirect, path())
}
