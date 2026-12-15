package pgtest

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/storage/postgres"
)

// The test binaries of several packages share one server (RPORT_TEST_POSTGRES_URL) and set up its roles at once.
func TestRolesAreSetUpOnce(t *testing.T) {
	url := os.Getenv("RPORT_TEST_POSTGRES_EMPTY_URL")
	if url == "" {
		t.Skip("RPORT_TEST_POSTGRES_EMPTY_URL: a server whose roles this test may drop")
	}
	db, err := postgres.Open(context.Background(), url)
	require.NoError(t, err)
	defer db.Close()
	for range 20 {
		_, err = db.Exec("DROP ROLE IF EXISTS " + AppRole + ", " + DeviceRole)
		require.NoError(t, err)
		var wg sync.WaitGroup
		errs := make([]error, 8)
		for i := range errs {
			wg.Go(func() { errs[i] = ensureAppRoleAt(url) })
		}
		wg.Wait()
		for _, err := range errs {
			require.NoError(t, err)
		}
	}
}
