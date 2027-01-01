package importer

import (
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/repotest"
	pgdirectconn "github.com/pohcee/procy-server/server/storage/postgres/directconn"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/session"
)

// The settings of direct connections come along: without them, an organization that chose "only directly" would get
// connections through the server.
func TestImportDirectConnections(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	setting := directconn.Setting{Keys: []directconn.Key{{ID: "a", Key: "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"}},
		Origins: []string{"https://app.example.com"}, ProcyPath: session.PathDirect}
	var device directconn.Device
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		require.NoError(t, clients.NewSQLiteStore(db, nil).Save(ctxDefault, repotest.StoreClient("c1", nil)))
		s := directconn.NewSQLiteStore(db)
		var err error
		setting, err = s.Set(ctxDefault, setting, "alice")
		require.NoError(t, err)
		device = directconn.Device{ClientID: "c1", Web: &directconn.Web{Name: "Files", Target: "127.0.0.1:8090", Enabled: true, Path: session.PathDirect}}
		device.Forwarded.UDPPort = 7651
		device, err = s.SetDevice(ctxDefault, device, "alice")
		require.NoError(t, err)
		_, err = db.Exec("INSERT INTO direct_devices (tenant_id, client_id, setting, updated_at, updated_by) VALUES ('default', 'gone', '{}', '2026-12-27 01:02:03', 'x')")
		require.NoError(t, err)
	})
	want(t, run(t, pg, Options{From: d.dir}), entDirect, 3, 2, 0, 1)
	s := pgdirectconn.NewPostgresStore(pg.App)
	got, err := s.Get(ctxDefault)
	require.NoError(t, err)
	assert.Equal(t, setting.Keys, got.Keys)
	assert.Equal(t, setting.Origins, got.Origins)
	assert.Equal(t, session.PathDirect, got.ProcyPath)
	dev, err := s.Device(ctxDefault, "c1")
	require.NoError(t, err)
	assert.Equal(t, device.Web, dev.Web)
	assert.Equal(t, device.Forwarded, dev.Forwarded)
	want(t, run(t, pg, Options{From: d.dir}), entDirect, 3, 0, 2, 1)
}
