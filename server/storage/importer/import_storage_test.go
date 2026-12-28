package importer

import (
	"context"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	profiletest "github.com/pohcee/procy-server/server/deviceprofiles/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	pgcloudstorage "github.com/pohcee/procy-server/server/storage/postgres/cloudstorage"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/storage"
)

// writeStorage writes a location of each access mode with a copy and a drive of c1, and a copy of a device that the
// target won't have; the copy is of a device profile, the drive of one that is gone; secret is the key of the key-mode location as stored. It returns the locations, copy and drive.
func writeStorage(t *testing.T, d *dataDir, secret string) ([]cloudstorage.Location, cloudstorage.Copy, cloudstorage.Drive) {
	t.Helper()
	at := time.Date(2026, 12, 1, 2, 3, 4, 0, time.UTC)
	byDevice := *storetest.NewLocation("By the device", "example-archive")
	byDevice.Access, byDevice.Secret, byDevice.KeyEmail = storage.AccessDevice, "", ""
	withKey := *storetest.NewLocation("With a key", "example-archive")
	withKey.Secret = secret
	var cp cloudstorage.Copy
	var dr cloudstorage.Drive
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		cs := clients.NewSQLiteStore(db, nil)
		require.NoError(t, cs.Save(ctxDefault, repotest.StoreClient("c1", &at)))
		require.NoError(t, cs.Save(ctxDefault, repotest.StoreClient("gone", &at)))
		s := cloudstorage.NewSQLiteStore(db, testLog)
		require.NoError(t, s.InsertLocation(ctxDefault, &byDevice))
		require.NoError(t, s.InsertLocation(ctxDefault, &withKey))
		p := profiletest.NewProfile("Sites", nil, []string{"c1"})
		require.NoError(t, deviceprofiles.NewSQLiteStore(db, testLog).Insert(ctxDefault, p))
		cp = *storetest.NewCopy("c1", withKey.ID)
		cp.ProfileMark = cloudstorage.ProfileMark{ProfileID: p.ID, ProfileItemID: "item", ProfileFolder: "web-01"}
		run := at.Add(time.Hour)
		cp.RunRequestedAt = &run
		require.NoError(t, s.InsertCopy(ctxDefault, &cp))
		dr = *storetest.NewDrive("c1", byDevice.ID, "Z:")
		dr.ProfileMark = cloudstorage.ProfileMark{ProfileID: "gone", ProfileItemID: "item", ProfileFolder: "web-01"}
		require.NoError(t, s.InsertDrive(ctxDefault, &dr))
		require.NoError(t, s.InsertCopy(ctxDefault, storetest.NewCopy("gone", byDevice.ID)))
		_, err := s.ClaimFolder(ctxDefault, &cloudstorage.Folder{LocationID: withKey.ID, Name: "web-02", ClientID: "gone", CreatedAt: at})
		require.NoError(t, err)
		_, err = s.SaveReport(ctxDefault, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindDevice, ID: "c1", Info: []byte(`{}`)}})
		require.NoError(t, err)
		// the device the target won't have
		_, err = db.Exec("DELETE FROM clients WHERE id = 'gone'")
		require.NoError(t, err)
		_, err = db.Exec(`INSERT INTO storage_copies (tenant_id, id, client_id, location_id, source_kind, source_path, direction,
			interval_s, max_delete_pct, created_at, created_by, updated_at, updated_by)
			VALUES ('default', 'orphan', 'gone', ?, 'folder', '/srv/x', 'upload', 300, 25, ?, 'root', ?, 'root')`, byDevice.ID, at, at)
		require.NoError(t, err)
	})
	return []cloudstorage.Location{byDevice, withKey}, cp, dr
}

// Storage locations come with their secrets, copies and drives with their devices; the statuses stay behind, and a
// second run changes nothing.
func TestImportStorage(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	writeVault(t, d)
	enc, err := vault.EncryptValue([]byte(`{"client_email":"copier@example-project.iam.gserviceaccount.com"}`), vault.PassphraseKey(vaultPass))
	require.NoError(t, err)
	locs, cp, dr := writeStorage(t, d, enc)

	rep := run(t, pg, Options{From: d.dir})
	want(t, rep, entStorageLocations, 2, 2, 0, 0)
	want(t, rep, entStorageCopies, 2, 1, 0, 1)
	want(t, rep, entStorageDrives, 1, 1, 0, 0)

	s := pgcloudstorage.NewStore(pg.App)
	got, err := s.GetLocation(ctxDefault, locs[1].ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, enc, got.Secret, "a passphrase target keeps the secret as it is")
	sameJSON(t, locs[1], *got)
	gotCopy, err := s.GetCopy(ctxDefault, "c1", cp.ID)
	require.NoError(t, err)
	require.NotNil(t, gotCopy)
	assert.Equal(t, cp.ProfileMark, gotCopy.ProfileMark)
	sameJSON(t, cp, *gotCopy)
	gotDrive, err := s.GetDrive(ctxDefault, "c1", dr.ID)
	require.NoError(t, err)
	require.NotNil(t, gotDrive)
	assert.Empty(t, gotDrive.ProfileMark, "its profile is gone: people keep it now")
	dr.ProfileMark = cloudstorage.ProfileMark{}
	sameJSON(t, dr, *gotDrive)
	st, err := s.ListStatus(ctxDefault, "")
	require.NoError(t, err)
	assert.Empty(t, st, "statuses are not imported")
	folders, err := s.ListFolders(ctxDefault)
	require.NoError(t, err)
	require.Len(t, folders, 1, "also of a device that is gone")
	assert.Equal(t, []string{locs[1].ID, "web-02", "gone"}, []string{folders[0].LocationID, folders[0].Name, folders[0].ClientID})

	rep = run(t, pg, Options{From: d.dir})
	want(t, rep, entStorageLocations, 2, 0, 2, 0)
	want(t, rep, entStorageCopies, 2, 0, 1, 1)
	want(t, rep, entStorageDrives, 1, 0, 1, 0)
}

// A managed target gets the key of a location re-encrypted with its vault key; without a passphrase there is no import.
func TestImportStorageReencrypted(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	writeVault(t, d)
	plain := `{"client_email":"copier@example-project.iam.gserviceaccount.com"}`
	enc, err := vault.EncryptValue([]byte(plain), vault.PassphraseKey(vaultPass))
	require.NoError(t, err)
	locs, _, _ := writeStorage(t, d, enc)

	_, err = Run(context.Background(), pg.App, Options{From: d.dir, VaultKeys: testKeys})
	assert.ErrorContains(t, err, "keys of storage locations")

	run(t, pg, Options{From: d.dir, VaultKeys: testKeys, VaultPassphrase: vaultPass})
	got, err := pgcloudstorage.NewStore(pg.App).GetLocation(ctxDefault, locs[1].ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	dec, err := vault.DecryptValue(got.Secret, testKeys.key)
	require.NoError(t, err)
	assert.Equal(t, plain, string(dec))
}

// A key of a location in a source whose vault has no passphrase can't be decrypted: the import refuses.
func TestImportStorageKeyWithoutVault(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	writeStorage(t, d, "not-decryptable")
	_, err := Run(context.Background(), pg.App, Options{From: d.dir})
	assert.ErrorContains(t, err, "storage locations with a key")
}

// writeBackups writes a backup of c1 (which must be there) to a location without a key, with a run and a recorded set
// of two objects; it returns the location and the backup.
func writeBackups(t *testing.T, d *dataDir) (cloudstorage.Location, cloudstorage.Backup) {
	t.Helper()
	at := time.Date(2026, 12, 1, 2, 3, 4, 0, time.UTC)
	l := *storetest.NewAddOnly("Backups", "example-backups")
	l.Access, l.Secret, l.KeyEmail = cloudstorage.AccessProcy, "", ""
	var b cloudstorage.Backup
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		s := cloudstorage.NewSQLiteStore(db, testLog)
		require.NoError(t, s.InsertLocation(ctxDefault, &l))
		b = *storetest.NewBackup("c1", l.ID, "web-01/Nightly/", 6)
		require.NoError(t, s.Backups().InsertBackup(ctxDefault, &b))
		require.NoError(t, s.Backups().RequestRun(ctxDefault, &cloudstorage.BackupRun{BackupID: b.ID, ClientID: "c1", RequestedAt: at}))
		_, err := db.Exec(`INSERT INTO storage_backup_sets (tenant_id, id, backup_id, run_id, name, location_id, bucket, prefix,
			made_at, completed_at, files, bytes, state) VALUES ('default', 's1', ?, 'r1', '2026-12-01', ?, ?, ?, ?, ?, 2, 300, 'complete')`,
			b.ID, l.ID, l.Bucket, b.Prefix, at, at)
		require.NoError(t, err)
		_, err = db.Exec(`INSERT INTO storage_backup_objects (tenant_id, set_id, name, generation, size) VALUES
			('default', 's1', 'web-01/Nightly/2026-12-01/a', 1, 100), ('default', 's1', 'web-01/Nightly/2026-12-01/b', 2, 200)`)
		require.NoError(t, err)
	})
	return l, b
}

// Backups come with their add-only location and the sets the server recorded (with their objects); runs stay behind.
func TestImportBackups(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	at := time.Date(2026, 12, 1, 2, 3, 4, 0, time.UTC)
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		require.NoError(t, clients.NewSQLiteStore(db, nil).Save(ctxDefault, repotest.StoreClient("c1", &at)))
	})
	l, b := writeBackups(t, d)
	rep := run(t, pg, Options{From: d.dir})
	want(t, rep, entStorageBackups, 1, 1, 0, 0)
	want(t, rep, entStorageBackupSets, 1, 1, 0, 0)
	s := pgcloudstorage.NewStore(pg.App)
	gotL, err := s.GetLocation(ctxDefault, l.ID)
	require.NoError(t, err)
	require.NotNil(t, gotL)
	assert.Equal(t, []any{true, cloudstorage.AccessProcy}, []any{gotL.AddOnly, gotL.Access})
	got, err := s.Backups().GetBackup(ctxDefault, b.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, []any{6, "web-01/Nightly/"}, []any{got.KeepLatest, got.Prefix})
	runs, err := s.Backups().ListRuns(ctxDefault, b.ID, 10)
	require.NoError(t, err)
	assert.Empty(t, runs, "runs are not imported")
	sets, err := s.Backups().ListSets(ctxDefault, b.ID)
	require.NoError(t, err)
	require.Len(t, sets, 1)
	assert.Equal(t, "", sets[0].RunID)
	objs, err := s.Backups().SetObjects(ctxDefault, "s1")
	require.NoError(t, err)
	assert.Len(t, objs, 2)

	rep = run(t, pg, Options{From: d.dir})
	want(t, rep, entStorageBackups, 1, 0, 1, 0)
	want(t, rep, entStorageBackupSets, 1, 0, 1, 0)
}
