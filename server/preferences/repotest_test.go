package preferences_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/preferences"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/logger"
)

func TestSQLitePreferencesContract(t *testing.T) {
	repotest.Preferences(t, func(t *testing.T) preferences.Store {
		db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), migration.FS, sqlite.DataSourceOptions{MaxOpenConnections: 10})
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		return preferences.NewSQLiteStore(db, logger.NewLogger("preferences", logger.LogOutput{}, logger.LogLevelError))
	})
}
