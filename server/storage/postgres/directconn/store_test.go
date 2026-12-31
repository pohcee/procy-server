package directconn

import (
	"testing"

	"github.com/pohcee/procy-server/server/clients"
	dc "github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/repotest"
	pgclients "github.com/pohcee/procy-server/server/storage/postgres/clients"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// TestMain runs the Postgres tests of the package against RPORT_TEST_POSTGRES_URL (or "embedded"); without it they
// are skipped.
func TestMain(m *testing.M) { pgtest.Main(m) }

func TestStore(t *testing.T) {
	repotest.DirectConnections(t, func(t *testing.T) dc.Store {
		return NewPostgresStore(pgtest.New(t, repotest.TenantA, repotest.TenantB).App)
	})
}

func TestDevices(t *testing.T) {
	repotest.DirectDevices(t, func(t *testing.T) (clients.ClientStore, dc.Store) {
		db := pgtest.New(t, repotest.TenantA, repotest.TenantB).App
		return pgclients.New(db, nil), NewPostgresStore(db)
	})
}
