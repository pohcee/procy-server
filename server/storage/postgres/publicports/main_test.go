package publicports

import (
	"testing"

	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// TestMain runs the Postgres tests of the package against RPORT_TEST_POSTGRES_URL (or "embedded"); without it they
// are skipped and the others run.
func TestMain(m *testing.M) { pgtest.Main(m) }
