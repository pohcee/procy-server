package credentials_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/logger"
)

var testLog = logger.NewLogger("credentials", logger.LogOutput{}, logger.LogLevelError)

// openClientsDB opens a clients database as the server does: a file with several connections.
func openClientsDB(t *testing.T) *sqlx.DB {
	t.Helper()
	db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), migration.FS, sqlite.DataSourceOptions{WALEnabled: true, MaxOpenConnections: 10})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSQLiteCredentialsContract(t *testing.T) {
	repotest.Credentials(t, func(t *testing.T, keep *time.Duration) repotest.CredentialRepos {
		db := openClientsDB(t)
		return repotest.CredentialRepos{Clients: clients.NewSQLiteStore(db, keep), Credentials: credentials.NewSQLiteStore(db, testLog)}
	})
}
