package procystorage_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/server/procystorage/storetest"
)

func newSQLiteStore(t *testing.T) procystorage.Store {
	t.Helper()
	db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), migration.FS, sqlite.DataSourceOptions{WALEnabled: true, MaxOpenConnections: 10})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return procystorage.NewSQLiteStore(db)
}

func TestSQLiteStore(t *testing.T) {
	storetest.Contract(t, func(t *testing.T) procystorage.Store { return newSQLiteStore(t) })
}
