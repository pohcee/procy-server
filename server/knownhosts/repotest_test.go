package knownhosts_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/knownhosts"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/logger"
)

func TestSQLiteKnownHostsContract(t *testing.T) {
	repotest.KnownHosts(t, func(t *testing.T, keep *time.Duration) repotest.KnownHostRepos {
		db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), migration.FS, sqlite.DataSourceOptions{MaxOpenConnections: 10})
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		l := logger.NewLogger("known hosts", logger.LogOutput{}, logger.LogLevelError)
		return repotest.KnownHostRepos{Clients: clients.NewSQLiteStore(db, keep), KnownHosts: knownhosts.NewSQLiteStore(db, l)}
	})
}
