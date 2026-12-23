package accessrequests_test

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/accessrequests/storetest"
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
	}}
}

func TestSQLiteStore(t *testing.T) {
	storetest.Contract(t, newSQLite)
}
