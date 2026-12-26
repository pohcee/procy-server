package sharedstorage_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/server/sharedstorage/storetest"
	"github.com/pohcee/procy-server/share/logger"
)

var quiet = logger.NewLogger("shared-storage", logger.LogOutput{}, logger.LogLevelError)

func newSQLite(t *testing.T) sharedstorage.Store {
	t.Helper()
	db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), migration.FS, sqlite.DataSourceOptions{WALEnabled: true, MaxOpenConnections: 10})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return sharedstorage.NewSQLiteStore(db, quiet)
}

func TestSQLiteContract(t *testing.T) {
	storetest.Contract(t, newSQLite)
}
