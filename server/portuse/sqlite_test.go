package portuse

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/db/migration/tunnel_activity"
	"github.com/pohcee/procy-server/db/sqlite"
)

func newSQLiteStore(t *testing.T) *SQLiteStore {
	t.Helper()
	db, err := sqlite.New(filepath.Join(t.TempDir(), "tunnel_activity.db"), tunnel_activity.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewSQLiteStore(db)
}

func TestSQLiteStoreAddsUpPerOrganizationPortAndProtocol(t *testing.T) {
	s := newSQLiteStore(t)
	ctx := context.Background()
	r := New(Options{Writer: s})

	r.Opened(ctx, Open{Tenant: "acme", Port: 20005, Protocol: "tcp", ClientID: "c1", Scheme: "ssh", OpenedBy: OpenedByDevice, At: t0})
	r.Flush(ctx)
	r.Opened(ctx, Open{Tenant: "acme", Port: 20005, Protocol: "tcp", ClientID: "c2", Scheme: "rdp", OpenedBy: OpenedByAPI, At: t0.Add(time.Hour)})
	r.Used("acme", 20005, "tcp", t0.Add(2*time.Hour))
	r.Used("acme", 20005, "tcp", t0.Add(3*time.Hour))
	r.Used("acme", 20005, "udp", t0.Add(time.Minute))
	r.Opened(ctx, Open{Tenant: "beta", Port: 20005, Protocol: "tcp", ClientID: "b1", OpenedBy: OpenedByStored, At: t0.Add(time.Minute)})
	r.Flush(ctx)

	rows, total, err := s.List(ctx, Query{})
	require.NoError(t, err)
	assert.EqualValues(t, 3, total)
	require.Len(t, rows, 3)
	// by last connection, newest first; without one last
	a := rows[0]
	assert.Equal(t, "acme", a.Org)
	assert.Equal(t, 20005, a.Port)
	assert.Equal(t, "tcp", a.Protocol)
	assert.EqualValues(t, 2, a.TunnelsOpened, "opening the same port twice counts 2")
	assert.EqualValues(t, 2, a.Connections)
	assert.Equal(t, t0, *a.FirstOpenedAt, "keeps the first open")
	assert.Equal(t, t0.Add(time.Hour), *a.LastOpenedAt)
	assert.Equal(t, t0.Add(3*time.Hour), *a.LastConnectionAt)
	assert.Equal(t, "c2", a.LastClientID)
	assert.Equal(t, "rdp", a.LastScheme)
	assert.Equal(t, OpenedByAPI, a.OpenedBy)

	u := rows[1]
	assert.Equal(t, "udp", u.Protocol)
	assert.EqualValues(t, 1, u.Connections)
	assert.Nil(t, u.FirstOpenedAt)
	assert.Equal(t, OpenedByUnknown, u.OpenedBy)

	b := rows[2]
	assert.Equal(t, "beta", b.Org, "another organization's port is separate")
	assert.EqualValues(t, 1, b.TunnelsOpened)
	assert.Nil(t, b.LastConnectionAt)
	assert.Equal(t, OpenedByStored, b.OpenedBy)

	rows, total, err = s.List(ctx, Query{Org: "beta"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "beta", rows[0].Org)

	rows, _, err = s.List(ctx, Query{Since: t0.Add(90 * time.Minute)})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "tcp", rows[0].Protocol)

	rows, total, err = s.List(ctx, Query{Limit: 1, Offset: 1})
	require.NoError(t, err)
	assert.EqualValues(t, 3, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "udp", rows[0].Protocol)
}

func TestSQLiteStoreAnOlderOpenKeepsTheLastClient(t *testing.T) {
	s := newSQLiteStore(t)
	ctx := context.Background()
	at1, at0 := t0.Add(time.Hour), t0
	require.NoError(t, s.Write(ctx, []Item{{Key: "k1", Tenant: "acme", Port: 1, Protocol: "tcp", TunnelsOpened: 1, FirstOpenedAt: &at1, LastOpenedAt: &at1, ClientID: "new", OpenedBy: OpenedByAPI}}))
	require.NoError(t, s.Write(ctx, []Item{{Key: "k2", Tenant: "acme", Port: 1, Protocol: "tcp", TunnelsOpened: 1, FirstOpenedAt: &at0, LastOpenedAt: &at0, ClientID: "old", OpenedBy: OpenedByDevice}}))
	rows, _, err := s.List(ctx, Query{})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "new", rows[0].LastClientID)
	assert.Equal(t, OpenedByAPI, rows[0].OpenedBy)
	assert.Equal(t, at0, *rows[0].FirstOpenedAt)
	assert.Equal(t, at1, *rows[0].LastOpenedAt)
}
