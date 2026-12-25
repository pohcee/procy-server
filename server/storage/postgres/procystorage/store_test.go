package procystorage

import (
	"testing"

	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/server/procystorage/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// TestMain runs the Postgres tests of the package against RPORT_TEST_POSTGRES_URL (or "embedded"); without it they
// are skipped.
func TestMain(m *testing.M) { pgtest.Main(m) }

func TestStore(t *testing.T) {
	storetest.Contract(t, func(t *testing.T) procystorage.Store {
		d := pgtest.New(t, repotest.TenantA)
		return NewStore(d.App)
	})
}
