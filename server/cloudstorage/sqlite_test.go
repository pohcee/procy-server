package cloudstorage_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

var quiet = logger.NewLogger("cloud-storage", logger.LogOutput{}, logger.LogLevelError)

func newSQLite(t *testing.T) (*sqlx.DB, *cloudstorage.SQLiteStore) {
	t.Helper()
	db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), migration.FS, sqlite.DataSourceOptions{WALEnabled: true, MaxOpenConnections: 10})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db, cloudstorage.NewSQLiteStore(db, quiet)
}

func newRepos(t *testing.T) storetest.Repos {
	db, s := newSQLite(t)
	return storetest.Repos{Clients: clients.NewSQLiteStore(db, nil), Storage: s, Backups: s.Backups(),
		DeleteClients: func(ctx context.Context, ids []string) error {
			tid, err := tenant.FromContext(ctx)
			if err != nil {
				return err
			}
			q, args, err := sqlx.In("DELETE FROM clients WHERE tenant_id = ? AND id IN (?)", string(tid), ids)
			if err != nil {
				return err
			}
			_, err = db.Exec(q, args...)
			return err
		},
		// standalone has no organizations to delete; all devices of one at once are the same statement
		DeleteTenant: func(tid tenant.ID) error {
			_, err := db.Exec("DELETE FROM clients WHERE tenant_id = ?", string(tid))
			return err
		},
	}
}

func TestSQLiteContract(t *testing.T) {
	storetest.Contract(t, newRepos)
	storetest.Overlaps(t, newRepos)
	storetest.LocationOverlaps(t, newRepos)
	storetest.Shared(t, newRepos)
	storetest.Backups(t, newRepos)
}
