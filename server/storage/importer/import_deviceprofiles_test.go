package importer

import (
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientgroupsmigration "github.com/pohcee/procy-server/db/migration/client_groups"
	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/deviceprofiles/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	pgdeviceprofiles "github.com/pohcee/procy-server/server/storage/postgres/deviceprofiles"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

func TestImportDeviceProfiles(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	p := storetest.NewProfile("Servers", []string{"g1", "gone"}, []string{"c1"})
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		cs := clients.NewSQLiteStore(db, nil)
		require.NoError(t, cs.Save(ctxDefault, repotest.StoreClient("c1", nil)))
		s := deviceprofiles.NewSQLiteStore(db, testLog)
		require.NoError(t, s.Insert(ctxDefault, p))
		require.NoError(t, s.Insert(ctxDefault, storetest.NewProfile("Kiosks", nil, nil)))
		ok, err := s.SaveOwn(ctxDefault, deviceprofiles.Own{ClientID: "c1", Settings: storetest.Interval(90), UpdatedAt: time.Now()})
		require.NoError(t, err)
		require.True(t, ok)
		_, err = db.Exec("INSERT INTO device_settings (client_id, settings, updated_at, updated_by) VALUES ('gone', '{}', '2026-12-27 01:02:03', 'x')")
		require.NoError(t, err)
	})
	d.with("client_groups.db", clientgroupsmigration.FS, func(db *sqlx.DB) {
		s, err := cgroups.NewSqliteProvider(db)
		require.NoError(t, err)
		require.NoError(t, s.Create(ctxDefault, &cgroups.ClientGroup{ID: "g1", Params: &cgroups.ClientParams{}}))
	})

	rep := run(t, pg, Options{From: d.dir})
	want(t, rep, entDeviceProfiles, 2, 2, 0, 0)
	want(t, rep, entDeviceSettings, 2, 1, 0, 1)
	assert.True(t, hasWarning(rep, "device profiles: 1 client groups or devices"), rep.Warnings)

	s := pgdeviceprofiles.NewStore(pg.App)
	got, err := s.List(ctxDefault)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, []string{"Servers", "Kiosks"}, []string{got[0].Name, got[1].Name})
	assert.Equal(t, []string{"g1"}, got[0].ClientGroupIDs)
	assert.Equal(t, []string{"c1"}, got[0].ClientIDs)
	assert.Equal(t, p.Settings, got[0].Settings)
	own, err := s.GetOwn(ctxDefault, "c1")
	require.NoError(t, err)
	assert.Equal(t, storetest.Interval(90), own.Settings)

	rep = run(t, pg, Options{From: d.dir})
	want(t, rep, entDeviceProfiles, 2, 0, 2, 0)
	want(t, rep, entDeviceSettings, 2, 0, 1, 1)
}
