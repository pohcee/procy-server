package chserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/db/migration"
	recordingsmigration "github.com/pohcee/procy-server/db/migration/recordings"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/accessrequests"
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
	for _, c := range []struct {
		release                   string
		apiSessions, clients, rec int
		recNote                   string
	}{
		{release: "0.34", apiSessions: 6, clients: 9, rec: 1, recNote: "0.34 doesn't open recordings.db: kept at 0.35's version, which opens it next"},
		{release: "0.35", apiSessions: 7, clients: 12, rec: 1, recNote: "0.35 opens recordings.db at its first version"},
		{release: "0.36", apiSessions: 7, clients: 15, rec: 2, recNote: "0.36 records no desktops"},
		{release: "0.37", apiSessions: 7, clients: 15, rec: 2, recNote: "0.37 records no desktops"},
	} {
		t.Run(c.release, func(t *testing.T) {
			config := storageTestConfig(t)
			config.API.AuditLog.Enable = true
			config.Server.TunnelActivity = true
			dir := config.Server.DataDir
			require.NoError(t, MigrateSQLite(config, testLog))
			require.NoError(t, os.Remove(filepath.Join(dir, "jobs.db")))

			require.NoError(t, MigrateSQLiteBack(config, c.release, testLog))

			version := func(file string) int {
				db, err := sqlite.Open(filepath.Join(dir, file), sqlite.DataSourceOptions{})
				require.NoError(t, err)
				defer db.Close()
				v, err := schemaVersion(db)
				require.NoError(t, err)
				return v
			}
			assert.Equal(t, c.apiSessions, version("api_sessions.db"))
			assert.Equal(t, c.clients, version("clients.db"))
			assert.Equal(t, c.rec, version("recordings.db"), c.recNote)
			assert.NoFileExists(t, filepath.Join(dir, "jobs.db"), "going back creates nothing")
			requireMigrated(t, filepath.Join(dir, "library.db"), "library")

			// twice does no harm; going forward migrates up again
			require.NoError(t, MigrateSQLiteBack(config, c.release, testLog))
			require.NoError(t, MigrateSQLite(config, testLog))
			for file, set := range fixedSQLiteFiles {
				requireMigrated(t, filepath.Join(dir, file), set)
			}
		})
	}
}

// Going back to 0.36, which records no desktops, deletes their rows and keeps the terminals'. Their files stay
// (the docs say how to delete them).
func TestMigrateSQLiteBackDeletesDesktopRecordings(t *testing.T) {
	config := storageTestConfig(t)
	dir := config.Server.DataDir
	require.NoError(t, MigrateSQLite(config, testLog))
	db, err := sqlite.Open(filepath.Join(dir, "recordings.db"), sqlite.DataSourceOptions{})
	require.NoError(t, err)
	for _, q := range []string{
		`INSERT INTO recording_settings (tenant_id, mode, retention_days, updated_at, updated_by, desktop_mode)
			VALUES ('default', 'on', 30, 0, 'admin', 'required')`,
		`INSERT INTO session_recordings (tenant_id, id, session_id, client_id, client_name, username, login, kind, host, port,
			cols, rows, started_at, seen_at, state, required, data_key) VALUES
			('default', 't1', 's', 'c', 'c', 'u', 'l', 'ssh', 'h', 22, 80, 24, 0, 0, 'complete', 0, 'k'),
			('default', 'd1', 's', 'c', 'c', 'u', 'l', 'desktop', 'h', 3389, 1280, 800, 0, 0, 'complete', 0, 'k')`,
		`INSERT INTO desktop_recording_parts VALUES ('default', 'd1', 0, 0, 1000, 1, 0, 0, 10, 266, x'00')`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	require.NoError(t, db.Close())

	require.NoError(t, MigrateSQLiteBack(config, "0.36", testLog))
	db, err = sqlite.Open(filepath.Join(dir, "recordings.db"), sqlite.DataSourceOptions{})
	require.NoError(t, err)
	defer db.Close()
	var ids []string
	require.NoError(t, db.Select(&ids, "SELECT id FROM session_recordings ORDER BY id"))
	assert.Equal(t, []string{"t1"}, ids)
	var mode string
	require.NoError(t, db.Get(&mode, "SELECT mode FROM recording_settings"))
	assert.Equal(t, "on", mode, "the terminals' setting stays")
	_, err = db.Exec("SELECT 1 FROM desktop_recording_parts")
	assert.Error(t, err, "gone")
}

func TestMigrateSQLiteBackToUnknownRelease(t *testing.T) {
	config := storageTestConfig(t)
	require.NoError(t, MigrateSQLite(config, testLog))
	err := MigrateSQLiteBack(config, "0.20", testLog)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "0.34")
}

// Going back never widens an approval. Release 1 has neither groups that allow recorded terminals only nor AI agents:
// a running device approval in an organization that required recorded terminals somewhere would let the whole device
// through there, and an agent's approval could be used by a login of the same name. They end; an agent's pending
// requests are canceled. The rest stays.
func TestMigrateSQLiteBackEndsWhatWouldWiden(t *testing.T) {
	for _, release := range []string{"0.35"} { // 0.34 has no access requests at all
		t.Run(release, func(t *testing.T) {
			config := storageTestConfig(t)
			dir := config.Server.DataDir
			require.NoError(t, MigrateSQLite(config, testLog))
			path := filepath.Join(dir, "clients.db")
			db, err := sqlite.Open(path, sqlite.DataSourceOptions{})
			require.NoError(t, err)
			later := time.Now().UTC().Add(time.Hour)
			for _, q := range []struct {
				sql  string
				args []any
			}{
				{`INSERT INTO access_request_policies (tenant_id, group_id, max_minutes, updated_at, updated_by, recorded_terminal_only)
					VALUES ('default', 'site', 60, ?, 'admin', 1), ('other', 'site', 60, ?, 'admin', 0)`, []any{later, later}},
				{`INSERT INTO agents (tenant_id, id, name, rate_per_minute, max_concurrent, created_at, created_by, updated_at, updated_by)
					VALUES ('other', 'a1', 'ops', 30, 2, ?, 'admin', ?, 'admin')`, []any{later, later}},
				{`INSERT INTO agent_requests (tenant_id, request_id, agent_id, purpose, client_id, created_at)
					VALUES ('other', 'agent-running', 'a1', 'window', 'c1', ?), ('other', 'agent-pending', 'a1', 'call', 'c1', ?)`, []any{later, later}},
			} {
				_, err := db.Exec(q.sql, q.args...)
				require.NoError(t, err, q.sql)
			}
			add := func(tenant, id, by, state string) {
				var starts, ends any
				if state == "approved" {
					starts, ends = time.Now().UTC(), later
				}
				_, err := db.Exec(`INSERT INTO access_requests (tenant_id, id, client_id, requested_by, reason, minutes, state, created_at,
					decided_by, starts_at, ends_at) VALUES (?, ?, 'c1', ?, 'x', 60, ?, ?, 'admin', ?, ?)`,
					tenant, id, by, state, time.Now().UTC(), starts, ends)
				require.NoError(t, err, id)
			}
			add("default", "strict-running", "sam", "approved")
			add("default", "strict-pending", "sam", "pending")
			add("other", "other-running", "sam", "approved")
			add("other", "agent-running", "agent:ops/a1", "approved")
			add("other", "agent-pending", "agent:ops/a1", "pending")
			require.NoError(t, db.Close())

			require.NoError(t, MigrateSQLiteBack(config, release, testLog))

			db, err = sqlite.Open(path, sqlite.DataSourceOptions{})
			require.NoError(t, err)
			defer db.Close()
			type row struct {
				ID      string     `db:"id"`
				State   string     `db:"state"`
				EndedAt *time.Time `db:"ended_at"`
			}
			var rows []row
			require.NoError(t, db.Select(&rows, "SELECT id, state, ended_at FROM access_requests ORDER BY id"))
			got := map[string]string{}
			for _, r := range rows {
				got[r.ID] = r.State
				if r.EndedAt != nil {
					got[r.ID] = "ended"
				}
			}
			assert.Equal(t, map[string]string{
				"strict-running": "ended",    // the device needed recorded terminals only
				"strict-pending": "pending",  // an approver decides it again
				"other-running":  "approved", // no such group in its organization
				"agent-running":  "ended",    // agents are gone
				"agent-pending":  accessrequests.StateCancelled,
			}, got)
		})
	}
}

// Going back to 0.37 ends the approvals of the new kinds, cancels their requests, and ends the approvals (and cancels
// the requests) that 0.37 would read as of a terminal where this release allowed a desktop only.
func TestMigrateSQLiteBackTo037EndsRecordedDesktops(t *testing.T) {
	config := storageTestConfig(t)
	require.NoError(t, MigrateSQLite(config, testLog))
	path := filepath.Join(config.Server.DataDir, "clients.db")
	db, err := sqlite.Open(path, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	later := time.Now().UTC().Add(time.Hour)
	_, err = db.Exec(`INSERT INTO access_request_policies (tenant_id, group_id, max_minutes, updated_at, updated_by,
		recorded_terminal_only, recorded_kind) VALUES ('default', 'desk', 60, ?, 'admin', 1, 'recorded_desktop'),
		('both', 'site', 60, ?, 'admin', 1, 'recorded_session'), ('plain', 'site', 60, ?, 'admin', 0, '')`, later, later, later)
	require.NoError(t, err)
	add := func(tenant, id, kind, state string) {
		var starts, ends any
		if state == "approved" {
			starts, ends = time.Now().UTC(), later
		}
		port := 0
		if kind != "device" {
			port = -1
		}
		_, err := db.Exec(`INSERT INTO access_requests (tenant_id, id, client_id, requested_by, kind, service_port, reason, minutes,
			state, created_at, decided_by, starts_at, ends_at) VALUES (?, ?, 'c1', 'sam', ?, ?, 'x', 60, ?, ?, 'admin', ?, ?)`,
			tenant, id, kind, port, state, time.Now().UTC(), starts, ends)
		require.NoError(t, err, id)
	}
	for _, tenant := range []string{"default", "both", "plain"} {
		for _, kind := range []string{"device", "recorded_terminal", "recorded_desktop", "recorded_session"} {
			for _, state := range []string{"approved", "pending"} {
				add(tenant, tenant+"/"+kind+"/"+state, kind, state)
			}
		}
	}
	require.NoError(t, db.Close())

	require.NoError(t, MigrateSQLiteBack(config, "0.37", testLog))

	db, err = sqlite.Open(path, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	defer db.Close()
	type row struct {
		ID      string     `db:"id"`
		State   string     `db:"state"`
		EndedAt *time.Time `db:"ended_at"`
	}
	var rows []row
	require.NoError(t, db.Select(&rows, "SELECT id, state, ended_at FROM access_requests"))
	got := map[string]string{}
	for _, r := range rows {
		got[r.ID] = r.State
		if r.EndedAt != nil && r.State == accessrequests.StateApproved {
			got[r.ID] = "ended"
		}
	}
	want := map[string]string{}
	for _, tenant := range []string{"default", "both", "plain"} {
		for _, kind := range []string{"device", "recorded_terminal", "recorded_desktop", "recorded_session"} {
			running, pending := accessrequests.StateApproved, accessrequests.StatePending
			switch {
			case kind == "recorded_desktop" || kind == "recorded_session":
				running, pending = "ended", accessrequests.StateCancelled
			case tenant == "default": // an organization with a group of recorded desktops only
				running, pending = "ended", accessrequests.StateCancelled
			}
			want[tenant+"/"+kind+"/approved"], want[tenant+"/"+kind+"/pending"] = running, pending
		}
	}
	assert.Equal(t, want, got)
	var on int
	require.NoError(t, db.Get(&on, `SELECT count(*) FROM access_request_policies WHERE recorded_terminal_only`))
	assert.Equal(t, 2, on, "groups of recorded desktops or both require recorded terminals in 0.37")
	_, err = db.Exec(`SELECT recorded_kind FROM access_request_policies`)
	assert.Error(t, err, "the column is gone")
}
