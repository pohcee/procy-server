package publicports_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/repotest"
)

func TestSQLiteStore(t *testing.T) {
	repotest.PublicPorts(t, func(t *testing.T) publicports.Store {
		db, err := sqlite.New(":memory:", clientsmigration.FS, sqlite.DataSourceOptions{})
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		return publicports.NewSQLiteStore(db)
	})
}
