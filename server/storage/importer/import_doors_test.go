package importer

import (
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/repotest"
	pgdoors "github.com/pohcee/procy-server/server/storage/postgres/doors"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// Tunnels between devices come along with all their devices; a door of a device that isn't there is left out, and a second run
// changes nothing.
func TestImportDoors(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	door := doors.Door{Name: "Warehouse to ERP", EntryClientID: "c1", Listen: "192.0.2.20:11112", Sources: []string{"192.0.2.0/28", "2001:db8::/32"},
		ExitClientID: "c2", Target: "127.0.0.1:11112", CreatedAt: at, CreatedBy: "alice", UpdatedAt: at, UpdatedBy: "bob"}
	gone := door
	gone.ExitClientID, gone.Listen = "gone", "192.0.2.20:11113"
	door.ExitClientIDs = []string{"c2", "c3"} // failover: a second exit
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		for _, id := range []string{"c1", "c2", "c3"} {
			require.NoError(t, clients.NewSQLiteStore(db, nil).Save(ctxDefault, repotest.StoreClient(id, &at)))
		}
		store := doors.NewSQLiteStore(db, 50, testLog)
		require.NoError(t, store.Insert(ctxDefault, &door))
		require.NoError(t, store.Insert(ctxDefault, &gone))
	})

	want(t, run(t, pg, Options{From: d.dir}), entDoors, 2, 1, 0, 1)
	got, err := pgdoors.NewStore(pg.App, 50).List(ctxDefault)
	require.NoError(t, err)
	require.Len(t, got, 1)
	door.TenantID = got[0].TenantID
	assert.Equal(t, door, got[0])
	want(t, run(t, pg, Options{From: d.dir}), entDoors, 2, 0, 1, 1)
}
