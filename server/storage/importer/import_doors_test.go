package importer

import (
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/deviceprofiles/storetest"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/repotest"
	pgdoors "github.com/pohcee/procy-server/server/storage/postgres/doors"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/session"
)

// Tunnels between devices come along with all their devices; a door of a device that isn't there is left out, and a second run
// changes nothing.
func TestImportDoors(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	door := doors.Door{Name: "Warehouse to ERP", EntryClientID: "c1", Listen: "192.0.2.20:11112", Sources: []string{"192.0.2.0/28", "2001:db8::/32"},
		ExitClientID: "c2", Target: "127.0.0.1:11112", Path: session.PathDirect, CreatedAt: at, CreatedBy: "alice", UpdatedAt: at, UpdatedBy: "bob"}
	gone := door
	gone.ExitClientID, gone.Listen = "gone", "192.0.2.20:11113"
	var made, left doors.Door                 // of a device profile, and of one that is gone
	door.ExitClientIDs = []string{"c2", "c3"} // failover: a second exit
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		for _, id := range []string{"c1", "c2", "c3"} {
			require.NoError(t, clients.NewSQLiteStore(db, nil).Save(ctxDefault, repotest.StoreClient(id, &at)))
		}
		store := doors.NewSQLiteStore(db, 50, testLog)
		require.NoError(t, store.Insert(ctxDefault, &door))
		require.NoError(t, store.Insert(ctxDefault, &gone))
		p := storetest.NewProfile("Sites", nil, []string{"c1"})
		require.NoError(t, deviceprofiles.NewSQLiteStore(db, testLog).Insert(ctxDefault, p))
		made = door
		made.ID, made.Name, made.Listen, made.ProfileID, made.ProfileTunnelID, made.ProfileClientID = "", "a", "192.0.2.20:1", p.ID, "t", "c1"
		require.NoError(t, store.Insert(ctxDefault, &made))
		left = made
		left.ID, left.Name, left.Listen, left.ProfileID = "", "b", "192.0.2.20:2", "gone"
		require.NoError(t, store.Insert(ctxDefault, &left))
	})

	want(t, run(t, pg, Options{From: d.dir}), entDoors, 4, 3, 0, 1)
	got, err := pgdoors.NewStore(pg.App, 50).List(ctxDefault)
	require.NoError(t, err)
	require.Len(t, got, 3)
	left.ProfileID, left.ProfileTunnelID, left.ProfileClientID = "", "", ""
	for i := range got {
		got[i].TenantID = door.TenantID
	}
	assert.ElementsMatch(t, []doors.Door{door, made, left}, got)
	want(t, run(t, pg, Options{From: d.dir}), entDoors, 4, 0, 3, 1)
}
