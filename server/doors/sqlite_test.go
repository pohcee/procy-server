package doors_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/doors/storetest"
	"github.com/pohcee/procy-server/share/logger"
)

var quiet = logger.NewLogger("doors", logger.LogOutput{}, logger.LogLevelError)

func newRepos(t *testing.T) storetest.Repos {
	db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), migration.FS, sqlite.DataSourceOptions{WALEnabled: true, MaxOpenConnections: 10})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return storetest.Repos{Clients: clients.NewSQLiteStore(db, nil), Doors: doors.NewSQLiteStore(db, storetest.MaxPerClient, quiet)}
}

func TestSQLiteContract(t *testing.T) { storetest.Contract(t, newRepos) }
