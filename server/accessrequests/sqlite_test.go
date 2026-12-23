package accessrequests_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/accessrequests/storetest"
	"github.com/pohcee/procy-server/share/tenant"
)

// newSQLite returns a store on a new clients.db, and a clock that the test moves.
func newSQLite(t *testing.T) storetest.Repos {
	t.Helper()
	db, err := sqlite.New(":memory:", clients.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s := ar.NewSQLiteStore(db)
	var mu sync.Mutex
	shift := time.Duration(0)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return time.Now().Add(shift)
	}
	s.SetClock(clock)
	return storetest.Repos{Store: s, Advance: func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		shift += d
	}, AddClient: func(ctx context.Context, id, authID string) {
		tid, _ := tenant.FromContext(ctx)
		_, err := db.Exec(`INSERT INTO clients (tenant_id, id, client_auth_id, details) VALUES (?, ?, ?, '{}')`, tid, id, authID)
		require.NoError(t, err)
	}, DeleteClient: func(ctx context.Context, id string) {
		tid, _ := tenant.FromContext(ctx)
		_, err := db.Exec(`DELETE FROM clients WHERE tenant_id = ? AND id = ?`, tid, id)
		require.NoError(t, err)
	}, Exec: func(q string, args ...any) {
		_, err := db.Exec(q, args...)
		require.NoError(t, err)
	}, ReleaseOne: &storetest.ReleaseOne{
		// the statements of release 1's SQLite store (0.35.0)
		Running: func(ctx context.Context, username string) ([]storetest.ReleaseOneScope, error) {
			tid, _ := tenant.FromContext(ctx)
			var rows []struct {
				storetest.ReleaseOneScope
				EndsAt *time.Time `db:"ends_at"`
			}
			err := db.SelectContext(ctx, &rows, `SELECT service_host, service_port, ends_at FROM access_requests
				WHERE tenant_id = ? AND requested_by = ? AND (? = '' OR client_id = ?) AND state = 'approved'
				AND ended_at IS NULL`, string(tid), username, "", "")
			out := []storetest.ReleaseOneScope{}
			for _, r := range rows {
				if r.EndsAt != nil && clock().Before(*r.EndsAt) {
					out = append(out, r.ReleaseOneScope)
				}
			}
			return out, err
		},
		Approve: func(ctx context.Context, id, by string) error {
			tid, _ := tenant.FromContext(ctx)
			now := clock().UTC().Truncate(time.Millisecond)
			_, err := db.ExecContext(ctx, `UPDATE access_requests SET state = 'approved', decided_by = ?, decided_at = ?,
				comment = ?, starts_at = ?, ends_at = ?, minutes = ? WHERE tenant_id = ? AND id = ?`,
				by, now, "", now, now.Add(time.Hour), 60, string(tid), id)
			return err
		},
	}}
}

func TestSQLiteStore(t *testing.T) {
	storetest.Contract(t, newSQLite)
}

// The database refuses a request of another kind than device whose service columns a server of release 1 would read as
// a scope (anything but the marker), and a device request with the marker.
func TestSQLiteKindKeepsTheMarker(t *testing.T) {
	db, err := sqlite.New(":memory:", clients.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	defer db.Close()
	for i, c := range []struct {
		kind       string
		host       string
		port       int
		kindPort   int
		acceptable bool
	}{
		{ar.KindRecordedTerminal, "", -1, 22, true},
		{"screen_only", "", -1, 0, true},
		{ar.KindRecordedTerminal, "", 0, 0, false},
		{ar.KindRecordedTerminal, "127.0.0.1", 22, 0, false},
		{ar.KindDevice, "", -1, 0, false},
		{ar.KindDevice, "127.0.0.1", 22, 22, false},
		{"", "", -1, 0, false},
	} {
		_, err := db.Exec(`INSERT INTO access_requests (id, client_id, requested_by, service_host, service_port, kind,
			kind_service_port, reason, minutes, state, created_at) VALUES (?, 'c1', 'sam', ?, ?, ?, ?, 'x', 30, 'pending',
			'2026-12-23T00:00:00Z')`, i, c.host, c.port, c.kind, c.kindPort)
		if c.acceptable {
			require.NoError(t, err, "%+v", c)
		} else {
			require.Error(t, err, "%+v", c)
		}
	}
}
