package recordings_test

import (
	"path/filepath"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/recordings"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/repotest"
)

func openDB(t *testing.T) *sqlx.DB {
	t.Helper()
	return openDBAt(t, filepath.Join(t.TempDir(), "recordings.db"))
}

func openDBAt(t *testing.T, path string) *sqlx.DB {
	t.Helper()
	db, err := sqlite.New(path, migration.FS, sqlite.DataSourceOptions{WALEnabled: true, MaxOpenConnections: 1})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSQLiteRecordingsContract(t *testing.T) {
	repotest.Recordings(t, func(t *testing.T) recordings.Store { return recordings.NewSQLiteStore(openDB(t)) })
}
