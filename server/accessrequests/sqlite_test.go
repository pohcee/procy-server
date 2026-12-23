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
	s.SetClock(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return time.Now().Add(shift)
	})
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
	}}
}

func TestSQLiteStore(t *testing.T) {
	storetest.Contract(t, newSQLite)
}
