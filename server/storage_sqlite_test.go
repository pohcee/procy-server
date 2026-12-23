package chserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmoiron/sqlx"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/db/migration"
	recordingsmigration "github.com/pohcee/procy-server/db/migration/recordings"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

var fixedSQLiteFiles = map[string]string{
	"clients.db":       "clients",
	"jobs.db":          "jobs",
	"client_groups.db": "client_groups",
	"monitoring.db":    "monitoring",
	"notifications.db": "notifications",
	"library.db":       "library",
	"api_token.db":     "api_token",
	"api_sessions.db":  "api_sessions",
}

func storageTestConfig(t *testing.T) *chconfig.Config {
	t.Helper()
	return &chconfig.Config{
		Server: chconfig.ServerConfig{
			DataDir:      t.TempDir(),
			Auth:         "client:secret",
			AuthID:       "client",
			AuthPassword: "secret",
		},
		API: chconfig.APIConfig{
			Auth: "admin:foobaz",
		},
		Logging: chconfig.LogConfig{
			LogOutput: logger.LogOutput{File: os.Stdout},
			LogLevel:  logger.LogLevelDebug,
		},
	}
}

func storageTestCtx() context.Context {
	return tenant.WithID(context.Background(), tenant.Default)
}

func migrationSet(t *testing.T, name string) migration.Set {
	t.Helper()
	for _, s := range migration.All() {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no migration set %q", name)
	return migration.Set{}
}

func requireMigrated(t *testing.T, file, set string) {
	t.Helper()
	db, err := sqlite.Open(file, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.CheckVersion(db, migrationSet(t, set).FS), file)
}

func openTestRepositories(t *testing.T, config *chconfig.Config, given *Repositories, skip bool) (*Repositories, error) {
	t.Helper()
	repos, storage, err := openSQLiteRepositories(storageTestCtx(), config, given, skip, testLog)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { assert.NoError(t, storage.closeAll()) })
	return repos, nil
}

func TestMigrateSQLiteCreatesEveryFixedDatabase(t *testing.T) {
	for _, auditLog := range []bool{false, true} {
		config := storageTestConfig(t)
		config.API.AuditLog.Enable = auditLog
		dir := config.Server.DataDir

		require.NoError(t, MigrateSQLite(config, testLog))

		for file, set := range fixedSQLiteFiles {
			requireMigrated(t, filepath.Join(dir, file), set)
		}
		assert.NoFileExists(t, filepath.Join(dir, chconfig.DefaultVaultDBName), "migrate must not create the vault")
		if auditLog {
			requireMigrated(t, filepath.Join(dir, "auditlog.db"), "auditlog")
		} else {
			assert.NoFileExists(t, filepath.Join(dir, "auditlog.db"))
		}

		// a second run changes nothing
		require.NoError(t, MigrateSQLite(config, testLog))
	}
}

func TestMigrateSQLiteMigratesAnExistingVault(t *testing.T) {
	config := storageTestConfig(t)
	vaultPath := filepath.Join(config.Server.DataDir, chconfig.DefaultVaultDBName)
	db, err := sqlite.Open(vaultPath, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	require.NoError(t, db.Close())

	require.NoError(t, MigrateSQLite(config, testLog))

	requireMigrated(t, vaultPath, "vaults")
}

func TestSkipMigrationsRefusesUnmigratedDir(t *testing.T) {
	config := storageTestConfig(t)

	_, err := openTestRepositories(t, config, nil, true)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "clients.db")
	assert.Contains(t, err.Error(), `rportd migrate`)
	assert.NoFileExists(t, filepath.Join(config.Server.DataDir, "clients.db"), "skip must not create files")
}

func TestSkipMigrationsRefusesBehindAuditLog(t *testing.T) {
	config := storageTestConfig(t)
	require.NoError(t, MigrateSQLite(config, testLog))
	db, err := sqlite.Open(filepath.Join(config.Server.DataDir, "auditlog.db"), sqlite.DataSourceOptions{})
	require.NoError(t, err)
	require.NoError(t, db.Close())
	config.API.AuditLog.Enable = true

	_, err = openTestRepositories(t, config, nil, true)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "auditlog.db")
	assert.Contains(t, err.Error(), `rportd migrate`)
}

func TestSkipMigrationsRefusesMissingAuditLog(t *testing.T) {
	config := storageTestConfig(t)
	config.API.AuditLog.Enable = true
	require.NoError(t, MigrateSQLite(config, testLog))
	auditLogPath := filepath.Join(config.Server.DataDir, "auditlog.db")
	require.NoError(t, os.Remove(auditLogPath))

	_, err := openTestRepositories(t, config, nil, true)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "auditlog.db: database does not exist")
	assert.Contains(t, err.Error(), `rportd migrate`)
	assert.NoFileExists(t, auditLogPath, "skip must not create the audit log")
}

func TestSkipMigrationsAfterMigrate(t *testing.T) {
	config := storageTestConfig(t)
	config.API.AuditLog.Enable = true
	require.NoError(t, MigrateSQLite(config, testLog))

	repos, err := openTestRepositories(t, config, nil, true)

	require.NoError(t, err)
	assert.NotNil(t, repos.Clients)
	assert.NotNil(t, repos.AuditLog)
	assert.NotNil(t, repos.Users)
	assert.NotNil(t, repos.ClientAuth)
}

func TestVaultCreatedAndMigratedOnInit(t *testing.T) {
	for _, skip := range []bool{false, true} {
		config := storageTestConfig(t)
		require.NoError(t, MigrateSQLite(config, testLog))
		vaultPath := filepath.Join(config.Server.DataDir, chconfig.DefaultVaultDBName)

		repos, err := openTestRepositories(t, config, nil, skip)
		require.NoError(t, err)
		assert.NoFileExists(t, vaultPath)

		require.NoError(t, repos.Vault.Init())
		t.Cleanup(func() { _ = repos.Vault.GetDbProvider().Close() })
		requireMigrated(t, vaultPath, "vaults")
	}
}

type fakeClientGroups struct {
	cgroups.ClientGroupProvider
}

func TestInjectedRepositoryIsUsed(t *testing.T) {
	config := storageTestConfig(t)
	fake := &fakeClientGroups{}

	repos, err := openTestRepositories(t, config, &Repositories{ClientGroups: fake}, false)

	require.NoError(t, err)
	assert.Same(t, fake, repos.ClientGroups)
	assert.NotNil(t, repos.Clients, "the other domains get SQLite")
	assert.NoFileExists(t, filepath.Join(config.Server.DataDir, "client_groups.db"))
	assert.FileExists(t, filepath.Join(config.Server.DataDir, "clients.db"))
}

// Credentials, known hosts and preferences are stored with the clients: an injected client store without them has
// none, and doesn't get ones whose rows nothing would delete.
func TestClientDataFollowsTheClients(t *testing.T) {
	config := storageTestConfig(t)
	src := openRepos(t)
	require.NotNil(t, src.Credentials)
	require.NotNil(t, src.KnownHosts)
	require.NotNil(t, src.Preferences)

	// StoredTunnels nil: clients.db is opened all the same
	repos, err := openTestRepositories(t, config, &Repositories{Clients: src.Clients, KnownHosts: src.KnownHosts}, false)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(config.Server.DataDir, "clients.db"))
	assert.Nil(t, repos.Credentials)
	assert.Nil(t, repos.Preferences)
	assert.Same(t, src.KnownHosts, repos.KnownHosts)
}

func TestInjectedSharedFileIsNotOpened(t *testing.T) {
	config := storageTestConfig(t)
	dir := config.Server.DataDir
	src := openRepos(t)
	given := &Repositories{Clients: src.Clients, StoredTunnels: src.StoredTunnels, Jobs: src.Jobs}

	repos, err := openTestRepositories(t, config, given, false)

	require.NoError(t, err)
	assert.Same(t, given.Clients, repos.Clients)
	assert.NoFileExists(t, filepath.Join(dir, "clients.db"), "clients and stored tunnels are both injected")
	assert.FileExists(t, filepath.Join(dir, "jobs.db"), "schedules still need jobs.db")
	assert.NotNil(t, repos.Schedules)
}

// openRepos opens a SQLite repository set in a directory of its own, as a source of repositories to inject.
func openRepos(t *testing.T) *Repositories {
	t.Helper()
	repos, err := openTestRepositories(t, storageTestConfig(t), nil, false)
	require.NoError(t, err)
	return repos
}

func TestNewServerOnExistingDataDir(t *testing.T) {
	config := storageTestConfig(t)
	config.API.AuditLog.Enable = true

	repos, storage, err := openSQLiteRepositories(storageTestCtx(), config, nil, false, testLog)
	require.NoError(t, err)
	require.NoError(t, repos.ClientGroups.Create(storageTestCtx(), &cgroups.ClientGroup{ID: "g1", Params: &cgroups.ClientParams{}}))
	require.NoError(t, storage.closeAll())

	repos, err = openTestRepositories(t, config, nil, false)
	require.NoError(t, err)
	group, err := repos.ClientGroups.Get(storageTestCtx(), "g1")
	require.NoError(t, err)
	require.NotNil(t, group)

	// the dir is at the latest version: skipping migrations works on it too
	_, err = openTestRepositories(t, config, nil, true)
	require.NoError(t, err)
}

func TestTunnelActivityDatabase(t *testing.T) {
	config := storageTestConfig(t)
	config.Server.TunnelActivity = true
	dir := config.Server.DataDir
	require.NoError(t, MigrateSQLite(config, testLog))
	requireMigrated(t, filepath.Join(dir, "tunnel_activity.db"), "tunnel_activity")

	repos, err := openTestRepositories(t, config, nil, true)
	require.NoError(t, err)
	require.NotNil(t, repos.TunnelActivity)
	assert.Same(t, repos.TunnelActivity, repos.TunnelActivityWriter)
	assert.NotNil(t, repos.PortUseWriter, "public-port use goes into the same file")

	// injected (a Postgres node), or off: no file
	off := storageTestConfig(t)
	off.Server.TunnelActivity = true
	repos, err = openTestRepositories(t, off, &Repositories{TunnelActivityWriter: tunnelactivity.Discard{}}, false)
	require.NoError(t, err)
	assert.Nil(t, repos.TunnelActivity)
	assert.NoFileExists(t, filepath.Join(off.Server.DataDir, "tunnel_activity.db"))
	off.Server.TunnelActivity = false
	repos, err = openTestRepositories(t, off, nil, false)
	require.NoError(t, err)
	assert.Nil(t, repos.TunnelActivityWriter)
	assert.Nil(t, repos.PortUseWriter)
	assert.NoFileExists(t, filepath.Join(off.Server.DataDir, "tunnel_activity.db"))
}

// A damaged recordings.db stops neither "rportd migrate" nor the server; the other databases are migrated and opened.
func TestDamagedRecordingsDatabaseDoesntStopTheServer(t *testing.T) {
	config := storageTestConfig(t)
	path := filepath.Join(config.Server.DataDir, "recordings.db")
	require.NoError(t, os.WriteFile(path, []byte("not a database, not a database, not a database"), 0o600))

	require.NoError(t, MigrateSQLite(config, testLog))
	requireMigrated(t, filepath.Join(config.Server.DataDir, "clients.db"), "clients")

	repos, err := openTestRepositories(t, config, nil, false)
	require.NoError(t, err)
	_, ok := repos.Recordings.(recordings.UnavailableStore)
	assert.True(t, ok, "%T", repos.Recordings)
	assert.NotNil(t, repos.RecordingModes)
	assert.NotNil(t, repos.Clients)
}

// openRecordingsIn runs openRecordings for a recordings.db in dir with open, and returns the mode of the default
// organization as a server would see it then.
func openRecordingsIn(t *testing.T, dir string, open func(sqliteFile) (*sqlx.DB, error)) (recordings.Mode, error) {
	t.Helper()
	st := &sqliteStorage{}
	t.Cleanup(func() {
		for _, f := range st.shutdown {
			_ = f()
		}
	})
	var r Repositories
	f := sqliteFile{path: filepath.Join(dir, "recordings.db"), migrations: recordingsmigration.FS}
	st.openRecordings(f, &r, open, testLog)
	svc := recordings.NewService(r.Recordings, nil, recordings.Options{Mirror: r.RecordingModes})
	return svc.Check(storageTestCtx())
}

// failsLeaving is an open that fails as on a full disk, leaving content (nil: nothing) behind.
func failsLeaving(content []byte) func(sqliteFile) (*sqlx.DB, error) {
	return func(f sqliteFile) (*sqlx.DB, error) {
		if content != nil {
			if err := os.WriteFile(f.path, content, 0o600); err != nil {
				return nil, err
			}
		}
		return nil, errors.New("database or disk is full")
	}
}

// A recordings.db whose creation failed on the first start doesn't make the next start refuse every terminal.
func TestRecordingsCreationThatFailedIsNeverUsed(t *testing.T) {
	dir := t.TempDir()
	mode, err := openRecordingsIn(t, dir, failsLeaving([]byte{}))
	require.NoError(t, err)
	assert.Equal(t, recordings.Off, mode)
	assert.FileExists(t, filepath.Join(dir, "recording-modes.json"), "an empty copy is written before the database")

	mode, err = openRecordingsIn(t, dir, failsLeaving(nil))
	require.NoError(t, err, "the second start: the file is there, and so is the empty copy")
	assert.Equal(t, recordings.Off, mode)
}

// Without the copy either (the disk was full for it too), a recordings.db that is empty or never got its settings
// table was never used; one that was used, or can't be read, still refuses.
func TestRecordingsNeverUsedWithoutACopy(t *testing.T) {
	schemaOnly := func(t *testing.T, path string) {
		db, err := sqlite.Open(path, sqlite.DataSourceOptions{})
		require.NoError(t, err)
		db.MustExec("CREATE TABLE schema_migrations (version uint64, dirty bool)")
		require.NoError(t, db.Close())
	}
	used := func(t *testing.T, path string) {
		db, err := sqlite.New(path, recordingsmigration.FS, sqlite.DataSourceOptions{})
		require.NoError(t, err)
		require.NoError(t, db.Close())
	}
	for _, c := range []struct {
		name    string
		make    func(t *testing.T, path string)
		refused bool
	}{
		{name: "empty file", make: func(t *testing.T, path string) { require.NoError(t, os.WriteFile(path, nil, 0o600)) }},
		{name: "no settings table", make: schemaOnly},
		{name: "used, now failing", make: used, refused: true},
		{name: "damaged", make: func(t *testing.T, path string) {
			require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("not a database ", 500)), 0o600))
		}, refused: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			c.make(t, filepath.Join(dir, "recordings.db"))
			mode, err := openRecordingsIn(t, dir, failsLeaving(nil))
			if c.refused {
				assert.Equal(t, recordings.Required, mode)
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, recordings.Off, mode)
		})
	}
}

// A server that upgrades with a data directory it can't write to opens terminals as before.
func TestRecordingsInAReadOnlyDataDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anyway")
	}
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	mode, err := openRecordingsIn(t, dir, func(f sqliteFile) (*sqlx.DB, error) { return openSQLiteFile(f, false) })
	require.NoError(t, err)
	assert.Equal(t, recordings.Off, mode)
	assert.NoFileExists(t, filepath.Join(dir, "recordings.db"))
}

// A device process ([storage] role = "device") runs no browser terminals, so it records nothing: it neither creates
// recordings.db nor the copy of the modes, not at startup and not with rportd migrate.
func TestDeviceProcessHasNoRecordings(t *testing.T) {
	config := storageTestConfig(t)
	config.Storage.Role = chconfig.StorageRoleDevice
	dir := config.Server.DataDir

	require.NoError(t, MigrateSQLite(config, testLog))
	repos, err := openTestRepositories(t, config, nil, false)
	require.NoError(t, err)

	assert.Nil(t, repos.Recordings)
	assert.Nil(t, repos.RecordingModes)
	assert.NoFileExists(t, filepath.Join(dir, "recordings.db"))
	assert.NoFileExists(t, filepath.Join(dir, recordingModesFile))
	assert.FileExists(t, filepath.Join(dir, "clients.db"), "the rest is as before")
}

func TestMigrateSQLiteBackTo(t *testing.T) {
	config := storageTestConfig(t)
	config.API.AuditLog.Enable = true
	config.Server.TunnelActivity = true
	dir := config.Server.DataDir
	require.NoError(t, MigrateSQLite(config, testLog))
	require.NoError(t, os.Remove(filepath.Join(dir, "jobs.db")))

	require.NoError(t, MigrateSQLiteBack(config, "0.34", testLog))

	version := func(file string) int {
		db, err := sqlite.Open(filepath.Join(dir, file), sqlite.DataSourceOptions{})
		require.NoError(t, err)
		defer db.Close()
		v, err := schemaVersion(db)
		require.NoError(t, err)
		return v
	}
	assert.Equal(t, 6, version("api_sessions.db"))
	assert.Equal(t, 9, version("clients.db"))
	assert.Equal(t, 1, version("recordings.db"), "0.34 doesn't open recordings.db: kept for going forward again")
	assert.NoFileExists(t, filepath.Join(dir, "jobs.db"), "going back creates nothing")
	requireMigrated(t, filepath.Join(dir, "library.db"), "library")

	// twice does no harm; going forward migrates up again
	require.NoError(t, MigrateSQLiteBack(config, "0.34", testLog))
	require.NoError(t, MigrateSQLite(config, testLog))
	for file, set := range fixedSQLiteFiles {
		requireMigrated(t, filepath.Join(dir, file), set)
	}
}

func TestMigrateSQLiteBackToUnknownRelease(t *testing.T) {
	config := storageTestConfig(t)
	require.NoError(t, MigrateSQLite(config, testLog))
	err := MigrateSQLiteBack(config, "0.20", testLog)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "0.34")
}
