package deviceprofiles_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/deviceprofiles/storetest"
	"github.com/pohcee/procy-server/share/logger"
)

var quiet = logger.NewLogger("device-profiles", logger.LogOutput{}, logger.LogLevelError)

func sqliteRepos(t *testing.T) storetest.Repos {
	t.Helper()
	db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), migration.FS, sqlite.DataSourceOptions{WALEnabled: true, MaxOpenConnections: 10})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	s := deviceprofiles.NewSQLiteStore(db, quiet)
	return storetest.Repos{Clients: clients.NewSQLiteStore(db, nil), Profiles: s, DeleteGroup: s.ForgetGroup}
}

func TestSQLiteStore(t *testing.T) { storetest.Contract(t, sqliteRepos) }
