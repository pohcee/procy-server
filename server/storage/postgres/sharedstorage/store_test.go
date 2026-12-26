package sharedstorage

import (
	"testing"

	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/server/sharedstorage/storetest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// TestMain runs the Postgres tests of the package against RPORT_TEST_POSTGRES_URL (or "embedded"); without it they
// are skipped.
func TestMain(m *testing.M) { pgtest.Main(m) }

func TestStore(t *testing.T) {
	storetest.Contract(t, func(t *testing.T) sharedstorage.Store {
		d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
		return NewStore(d.App)
	})
}
