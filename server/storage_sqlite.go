package chserver

// All opening and migrating of rportd's SQLite files happens here; the rest of the server reaches storage through
// Repositories only.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/patrickmn/go-cache"

	// sql drivers
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/mattn/go-sqlite3"

	"github.com/pohcee/procy-server/db/migration"
	apisessionsmigration "github.com/pohcee/procy-server/db/migration/api_sessions"
	apitokenmigration "github.com/pohcee/procy-server/db/migration/api_token"
	auditlogmigration "github.com/pohcee/procy-server/db/migration/auditlog"
	clientgroupsmigration "github.com/pohcee/procy-server/db/migration/client_groups"
	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	jobsmigration "github.com/pohcee/procy-server/db/migration/jobs"
	librarymigration "github.com/pohcee/procy-server/db/migration/library"
	monitoringmigration "github.com/pohcee/procy-server/db/migration/monitoring"
	recordingsmigration "github.com/pohcee/procy-server/db/migration/recordings"
	tunnelactivitymigration "github.com/pohcee/procy-server/db/migration/tunnel_activity"
	vaultsmigration "github.com/pohcee/procy-server/db/migration/vaults"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/api/jobs"
	"github.com/pohcee/procy-server/server/api/jobs/schedule"
	"github.com/pohcee/procy-server/server/api/session"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/storedtunnels"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/features"
	"github.com/pohcee/procy-server/server/knownhosts"
	"github.com/pohcee/procy-server/server/library"
	"github.com/pohcee/procy-server/server/monitoring"
	notificationsSQLite "github.com/pohcee/procy-server/server/notifications/repository/sqlite"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/preferences"
	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// auditLogDBName is the audit log file the rotation provider writes to (rotated files get a date in their name).
const auditLogDBName = "auditlog.db"

// sqliteFile is one SQLite database in the data directory.
type sqliteFile struct {
	// set names the migration set, as in migration.All
	set        string
	path       string
	migrations fs.FS
	opts       sqlite.DataSourceOptions
}

// sqliteFileSet is every SQLite database rportd may keep in its data directory.
type sqliteFileSet struct {
	clients, jobs, clientGroups, monitoring, notifications, library, apiToken, apiSessions, auditLog, vault sqliteFile
	tunnelActivity, recordings                                                                              sqliteFile
}

func newSQLiteFileSet(config *chconfig.Config) sqliteFileSet {
	dir := config.Server.DataDir
	opts := config.Server.GetSQLiteDataSourceOptions()
	file := func(set string, migrations fs.FS) sqliteFile {
		return sqliteFile{set: set, path: filepath.Join(dir, set+".db"), migrations: migrations, opts: opts}
	}

	// particularly the client.db needs performant db access, so allow multi-threaded access
	// and use the RetryWhenBusy fn to ensure writes succeed if we get a busy error due to
	// concurrent thread access.
	clientsOpts := opts
	clientsOpts.MaxOpenConnections = DefaultMaxClientDBConnections

	// recordings.NewSQLiteStore needs one connection
	recordingsOpts := opts
	recordingsOpts.MaxOpenConnections = 1

	return sqliteFileSet{
		clients:        sqliteFile{set: "clients", path: filepath.Join(dir, "clients.db"), migrations: clientsmigration.FS, opts: clientsOpts},
		jobs:           file("jobs", jobsmigration.FS),
		clientGroups:   file("client_groups", clientgroupsmigration.FS),
		monitoring:     file("monitoring", monitoringmigration.FS),
		notifications:  file("notifications", notificationsSQLite.Migrations),
		library:        file("library", librarymigration.FS),
		apiToken:       file("api_token", apitokenmigration.FS),
		apiSessions:    file("api_sessions", apisessionsmigration.FS),
		auditLog:       sqliteFile{set: "auditlog", path: filepath.Join(dir, auditLogDBName), migrations: auditlogmigration.FS, opts: opts},
		tunnelActivity: file("tunnel_activity", tunnelactivitymigration.FS),
		recordings:     sqliteFile{set: "recordings", path: filepath.Join(dir, "recordings.db"), migrations: recordingsmigration.FS, opts: recordingsOpts},
		vault:          sqliteFile{set: "vaults", path: config.GetVaultDBPath(), migrations: vaultsmigration.FS, opts: vault.DataSourceOptions},
	}
}

// sqliteDatabases returns the files the server opens at startup with this config, in opening order: every fixed
// database, the audit log when it is enabled, the tunnel activity when it is on and the vault when it has been
// initialized (its file exists).
func sqliteDatabases(config *chconfig.Config) ([]sqliteFile, error) {
	set := newSQLiteFileSet(config)
	files := []sqliteFile{
		set.clients, set.jobs, set.clientGroups, set.monitoring, set.notifications, set.library, set.apiToken,
		set.apiSessions,
	}
	if config.API.AuditLog.Enable {
		files = append(files, set.auditLog)
	}
	if config.Server.TunnelActivity {
		files = append(files, set.tunnelActivity)
	}
	// also when recording is disabled here: an organization that requires it gets no terminals then. Not on a device
	// process, which runs no terminals (see openRecordings)
	if !deviceProcess(config) {
		files = append(files, set.recordings)
	}
	vaultExists, err := fileExists(set.vault.path)
	if err != nil {
		return nil, err
	}
	if vaultExists {
		files = append(files, set.vault)
	}
	return files, nil
}

func fileExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("failed to check if %q exists: %w", path, err)
}

// MigrateSQLite migrates every SQLite database the server would open with config to the latest version and closes
// it again: the fixed databases, the audit log when it is enabled and the vault only if it has been initialized. It
// creates the data directory and missing databases. It logs one line per file with the version it is at.
func MigrateSQLite(config *chconfig.Config, l *logger.Logger) error {
	if config.Server.DataDir == "" {
		return errors.New("data directory cannot be empty")
	}
	if err := os.MkdirAll(config.Server.DataDir, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create data dir %q: %w", config.Server.DataDir, err)
	}
	files, err := sqliteDatabases(config)
	if err != nil {
		return err
	}
	recordingsFile := newSQLiteFileSet(config).recordings.path
	for _, f := range files {
		if err := migrateSQLiteFile(f, l); err != nil {
			if f.path == recordingsFile {
				// the server starts without it, see openRecordings
				l.Errorf("%v: the server will run without recordings", err)
				continue
			}
			return err
		}
	}
	return nil
}

func migrateSQLiteFile(f sqliteFile, l *logger.Logger) error {
	db, err := sqlite.Open(f.path, f.opts)
	if err != nil {
		return fmt.Errorf("%s: %w", f.path, err)
	}
	defer db.Close()

	before, err := schemaVersion(db)
	if err != nil {
		return fmt.Errorf("%s: %w", f.path, err)
	}
	if err := sqlite.Migrate(db, f.migrations); err != nil {
		return fmt.Errorf("%s: %w", f.path, err)
	}
	after, err := schemaVersion(db)
	if err != nil {
		return fmt.Errorf("%s: %w", f.path, err)
	}

	if before == after {
		l.Infof("%s: at version %d, nothing to migrate", f.path, after)
	} else {
		l.Infof("%s: migrated to version %d", f.path, after)
	}
	return db.Close()
}

// MigrateSQLiteBack takes every SQLite database the server would open with config back to the version the given
// earlier release migrates to (see migration.Release), so that release starts on them. What the later migrations
// added is gone then: their down migrations drop it. It creates no file and leaves alone those already at or
// before its version. A file the release doesn't open goes to the version of the first later release that does
// (migration.KeptFor), so that release starts on it again; with none, it is left as it is. Run it with the server stopped, before installing the
// earlier release. It logs one line per file.
func MigrateSQLiteBack(config *chconfig.Config, release string, l *logger.Logger) error {
	versions, err := migration.Release(release)
	if err != nil {
		return err
	}
	if config.Server.DataDir == "" {
		return errors.New("data directory cannot be empty")
	}
	files, err := sqliteDatabases(config)
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := migrateSQLiteFileBack(f, release, versions, l); err != nil {
			return err
		}
	}
	return nil
}

func migrateSQLiteFileBack(f sqliteFile, release string, versions map[string]uint, l *logger.Logger) error {
	exists, err := fileExists(f.path)
	if err != nil || !exists {
		return err
	}
	target, known := versions[f.set]
	if !known {
		// a later release may start on it again, and then needs a version it knows
		if target, known = migration.KeptFor(release, f.set); !known {
			l.Infof("%s: %s doesn't open it, left as it is", f.path, release)
			return nil
		}
	}
	db, err := sqlite.Open(f.path, f.opts)
	if err != nil {
		return fmt.Errorf("%s: %w", f.path, err)
	}
	defer db.Close()
	before, err := schemaVersion(db)
	if err != nil {
		return fmt.Errorf("%s: %w", f.path, err)
	}
	if before <= int(target) {
		l.Infof("%s: at version %d, nothing to take back", f.path, before)
		return db.Close()
	}
	if err := sqlite.MigrateTo(db, f.migrations, target); err != nil {
		return fmt.Errorf("%s: %w", f.path, err)
	}
	l.Infof("%s: taken back from version %d to %d", f.path, before, target)
	return db.Close()
}

// schemaVersion returns the migration version db is at, or -1 if it has none.
func schemaVersion(db *sqlx.DB) (int, error) {
	var tables int
	if err := db.Get(&tables, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'"); err != nil {
		return 0, fmt.Errorf("failed to read DB version: %w", err)
	}
	if tables == 0 {
		return -1, nil
	}
	var versions []int
	if err := db.Select(&versions, "SELECT version FROM schema_migrations LIMIT 1"); err != nil {
		return 0, fmt.Errorf("failed to read DB version: %w", err)
	}
	if len(versions) == 0 {
		return -1, nil
	}
	return versions[0], nil
}

// openSQLiteFile opens f and migrates it to the latest version. With skipMigrations it only opens an existing file
// and fails unless the file is at the latest version.
func openSQLiteFile(f sqliteFile, skipMigrations bool) (*sqlx.DB, error) {
	if !skipMigrations {
		db, err := sqlite.New(f.path, f.migrations, f.opts)
		if err != nil {
			return nil, fmt.Errorf("failed to open %s: %w", f.path, err)
		}
		return db, nil
	}

	exists, err := fileExists(f.path)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("%s: database does not exist; run \"rportd migrate\"", f.path)
	}
	db, err := sqlite.Open(f.path, f.opts)
	if err != nil {
		return nil, fmt.Errorf("failed to open %s: %w", f.path, err)
	}
	if err := sqlite.CheckVersion(db, f.migrations); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", f.path, err)
	}
	return db, nil
}

// sqliteStorage is what openSQLiteRepositories opened.
type sqliteStorage struct {
	// opened is every file and provider opened, closed by closeAll.
	opened []io.Closer
	// shutdown closes the files no repository Close closes; the server runs them on shutdown.
	shutdown []func() error
	// tunnelActivity is tunnel_activity.db when it was opened; the server closes it after the last flush of what
	// its tunnels recorded.
	tunnelActivity *tunnelactivity.SQLiteStore
}

// closeAll closes everything that was opened, newest first. It is for startup failures and tests; a running server
// closes its repositories and then runs shutdown.
func (s *sqliteStorage) closeAll() error {
	var errs []error
	for i := len(s.opened) - 1; i >= 0; i-- {
		errs = append(errs, s.opened[i].Close())
	}
	return errors.Join(errs...)
}

// openSQLiteRepositories returns given with every nil field set to its SQLite implementation in the data directory
// (given may be nil). The SQLite file of a domain whose repositories are all given is not opened. Files are migrated
// to the latest version unless skipMigrations, in which case they must already be at it. Users and ClientAuth, when
// nil, are chosen from the config; the [database] connection is made only for them.
func openSQLiteRepositories(ctx context.Context, config *chconfig.Config, given *Repositories, skipMigrations bool, l *logger.Logger) (_ *Repositories, _ *sqliteStorage, err error) {
	r := Repositories{}
	if given != nil {
		r = *given
	}
	st := &sqliteStorage{}
	defer func() {
		if err != nil {
			_ = st.closeAll()
		}
	}()

	set := newSQLiteFileSet(config)
	open := func(f sqliteFile) (*sqlx.DB, error) {
		db, err := openSQLiteFile(f, skipMigrations)
		if err != nil {
			return nil, err
		}
		st.opened = append(st.opened, db)
		return db, nil
	}

	if r.Clients == nil || r.StoredTunnels == nil {
		db, err := openSQLiteClients(ctx, config, set.clients, open, &r, l)
		if err != nil {
			return nil, nil, err
		}
		st.shutdown = append(st.shutdown, db.Close)
	}

	if r.Jobs == nil || r.Schedules == nil {
		db, err := open(set.jobs)
		if err != nil {
			return nil, nil, err
		}
		if r.Jobs == nil {
			// closing the jobs provider closes jobs.db
			r.Jobs = jobs.NewSqliteProvider(db, l)
		} else {
			st.shutdown = append(st.shutdown, db.Close)
		}
		if r.Schedules == nil {
			r.Schedules = schedule.NewSQLiteProvider(db)
		}
	}

	if r.ClientGroups == nil {
		db, err := open(set.clientGroups)
		if err != nil {
			return nil, nil, err
		}
		r.ClientGroups, err = cgroups.NewSqliteProvider(db)
		if err != nil {
			return nil, nil, err
		}
	}

	if r.Monitoring == nil {
		db, err := open(set.monitoring)
		if err != nil {
			return nil, nil, err
		}
		l.Infof("initialized database at %s", set.monitoring.path)
		r.Monitoring = monitoring.NewSqliteProvider(db, l)
	}

	if r.Notifications == nil {
		db, err := open(set.notifications)
		if err != nil {
			return nil, nil, err
		}
		r.Notifications = notificationsSQLite.NewRepository(db, l)
		// the repository's Close only stops its streams
		st.shutdown = append(st.shutdown, db.Close)
	}

	if r.Library == nil {
		db, err := open(set.library)
		if err != nil {
			return nil, nil, err
		}
		r.Library = library.NewSQLiteStore(db)
	}

	if r.APITokens == nil {
		db, err := open(set.apiToken)
		if err != nil {
			return nil, nil, err
		}
		r.APITokens = authorization.NewSqliteProvider(db)
	}

	if r.APISessions == nil {
		db, err := open(set.apiSessions)
		if err != nil {
			return nil, nil, err
		}
		r.APISessions = session.NewSqliteProvider(db)
		r.OIDC = sqliteOIDCStore(r.OIDC, db)
	}

	if r.Vault == nil {
		r.Vault, err = openSQLiteVault(config, set.vault, skipMigrations)
		if err != nil {
			return nil, nil, err
		}
		st.opened = append(st.opened, vaultCloser{r.Vault})
	}

	if r.AuditLog == nil && config.API.AuditLog.Enable {
		r.AuditLog, err = openSQLiteAuditLog(ctx, config, set.auditLog, skipMigrations)
		if err != nil {
			return nil, nil, err
		}
		st.opened = append(st.opened, r.AuditLog)
	}

	if r.Users == nil || r.ClientAuth == nil {
		var authDB *sqlx.DB
		if config.Database.Driver != "" {
			authDB, err = sqlx.Connect(config.Database.Driver, config.Database.Dsn)
			if err != nil {
				return nil, nil, err
			}
			st.opened = append(st.opened, authDB)
			st.shutdown = append(st.shutdown, authDB.Close)
			l.Infof("DB: successfully connected to %s", config.Database.DsnForLogs())
		}

		if r.ClientAuth == nil {
			r.ClientAuth, err = getClientProvider(config, authDB)
			if err != nil {
				return nil, nil, err
			}
		}
		if r.Users == nil {
			r.Users, err = users.NewProviderFromConfig(ctx, authDB, config)
			if err != nil {
				return nil, nil, fmt.Errorf("failed init api users service: %w", err)
			}
		}
	}

	if !deviceProcess(config) {
		st.openRecordings(set.recordings, &r, open, l)
	}

	// on an error the deferred closeAll closes what was opened; callers use nothing else
	err = st.openTunnelActivity(config, set.tunnelActivity, &r, open)
	return &r, st, err
}

// openClientData gives r what is stored next to the clients in clients.db (db). Only with the clients themselves
// stored there: a trigger deletes what belongs to a client with its row.
func openClientData(db *sqlx.DB, r *Repositories, config *chconfig.Config, l *logger.Logger) {
	if r.Credentials == nil {
		r.Credentials = credentials.NewSQLiteStore(db, l)
	}
	if r.KnownHosts == nil {
		r.KnownHosts = knownhosts.NewSQLiteStore(db, l)
	}
	if r.Preferences == nil {
		r.Preferences = preferences.NewSQLiteStore(db, l)
	}
	if r.SSHKeys == nil {
		r.SSHKeys = sshkeys.NewSQLiteStore(db, l)
	}
	if r.Doors == nil && config.Doors.Enabled {
		r.Doors = doors.NewSQLiteStore(db, config.Doors.MaxPerClient, l)
	}
	if r.CloudStorage == nil && config.CloudStorage.Enabled {
		r.CloudStorage = cloudstorage.NewSQLiteStore(db, l)
	}
	if r.SharedStorage == nil && config.CloudStorage.Enabled {
		r.SharedStorage = sharedstorage.NewSQLiteStore(db, l)
	}
	if r.ProcyStorage == nil && config.CloudStorage.Enabled && config.CloudStorage.ProcyBucket != "" {
		r.ProcyStorage = procystorage.NewSQLiteStore(db)
	}
	if r.AccessRequests == nil {
		r.AccessRequests = accessrequests.NewSQLiteStore(db)
	}
	if r.AgentAccess == nil {
		r.AgentAccess = agentaccess.NewSQLiteStore(db)
	}
	if r.Features == nil {
		r.Features = features.NewSQLiteStore(db)
	}
	if r.DeviceProfiles == nil {
		r.DeviceProfiles = deviceprofiles.NewSQLiteStore(db, l)
	}
}

// openSQLiteClients opens clients.db for r's clients, its client data, public ports and stored tunnels, those it
// hasn't.
func openSQLiteClients(ctx context.Context, config *chconfig.Config, d sqliteFile, open func(sqliteFile) (*sqlx.DB, error),
	r *Repositories, l *logger.Logger) (*sqlx.DB, error) {
	existed, err := fileExists(d.path)
	if err != nil {
		return nil, err
	}
	db, err := open(d)
	if err != nil {
		return nil, err
	}
	if r.Clients == nil {
		r.Clients = clients.NewSQLiteStore(db, keepDisconnectedClients(config))
		openClientData(db, r, config, l)
		if err := openSQLitePublicPorts(ctx, config, db, r, existed); err != nil {
			return nil, err
		}
	}
	if r.DirectConnections == nil {
		r.DirectConnections = directconn.NewSQLiteStore(db)
	}
	if r.StoredTunnels == nil {
		r.StoredTunnels = storedtunnels.NewSQLiteProvider(db)
	}
	return db, nil
}

// openSQLitePublicPorts gives r the public ports setting in clients.db (db), and the default organization its row
// unless it has one: [public_ports] new_organizations when this start created clients.db, else open (a server that
// existed keeps today's behavior).
func openSQLitePublicPorts(ctx context.Context, config *chconfig.Config, db *sqlx.DB, r *Repositories, existed bool) error {
	if r.PublicPorts != nil {
		return nil
	}
	store := publicports.NewSQLiteStore(db)
	r.PublicPorts = store
	mode := publicports.Open
	if !existed && config.PublicPorts.NewOrganizations != "" {
		m, err := publicports.ParseMode(config.PublicPorts.NewOrganizations)
		if err != nil {
			return fmt.Errorf("[public_ports] new_organizations: %w", err)
		}
		mode = m
	}
	return store.Init(ctx, tenant.Default, mode)
}

// deviceProcess reports whether config is that of a device process ([storage] role = "device"). It has no browser
// terminals, so it records nothing: it opens no recordings.db (nor its copy of the modes); the api processes of the
// cluster record the terminals, in Postgres.
func deviceProcess(config *chconfig.Config) bool {
	return config.Storage.Role == chconfig.StorageRoleDevice
}

// recordingModesFile is the copy of each organization's recording mode next to recordings.db.
const recordingModesFile = "recording-modes.json"

// openRecordings opens recordings.db (f) with open into r's recordings, unless r has a store. Also when recording is
// disabled: the settings say which organizations require recording, and so get no terminals here.
//
// A recordings.db that can't be opened doesn't stop the server, which also gives remote access: it runs without
// recordings then (recordings.UnavailableStore), and the copy of the modes next to the file says which organizations
// require recording; only their terminals are refused. Without that copy the modes are unknown, unless recordings.db
// was never used (see recordingsNeverUsed): then no organization ever chose one.
func (s *sqliteStorage) openRecordings(f sqliteFile, r *Repositories, open func(sqliteFile) (*sqlx.DB, error), l *logger.Logger) {
	if r.Recordings != nil {
		return
	}
	mirrorPath := filepath.Join(filepath.Dir(f.path), recordingModesFile)
	existed, err := fileExists(f.path)
	if err != nil {
		existed = true
	}
	copied, err := fileExists(mirrorPath)
	if err != nil {
		copied = true
	}
	if !existed && !copied {
		// Before the database: if creating it fails half-way (a full disk), the next start still knows that nobody
		// chose. If this fails too, recordingsNeverUsed tells.
		if err := recordings.NewFileMirror(mirrorPath, true).SetModes(nil); err != nil {
			l.Infof("writing an empty %s: %v", mirrorPath, err)
		}
	}
	db, err := open(f)
	if err != nil {
		neverUsed := !existed || recordingsNeverUsed(f.path)
		if r.RecordingModes == nil {
			r.RecordingModes = recordings.NewFileMirror(mirrorPath, neverUsed)
		}
		l.Errorf("RECORDINGS ARE UNAVAILABLE: %v. The server runs without them: nothing is recorded or replayed, and "+
			"terminals of organizations that require recording are refused. Restore or move away %s and restart.", err, f.path)
		r.Recordings = recordings.NewUnavailableStore(err)
		return
	}
	if r.RecordingModes == nil {
		r.RecordingModes = recordings.NewFileMirror(mirrorPath, !existed)
	}
	r.Recordings = recordings.NewSQLiteStore(db)
	s.shutdown = append(s.shutdown, db.Close)
}

// recordingsNeverUsed is true if the recordings.db at path is empty, or a database that never got its settings table:
// its creation failed before any organization could choose a mode. One that can't be read is not.
func recordingsNeverUsed(path string) bool {
	info, err := os.Stat(path) //nolint:gosec // G703: the recordings.db in the data directory of the config
	if err != nil {
		return false
	}
	if info.Size() == 0 {
		return true
	}
	db, err := sqlx.Open("sqlite3", "file:"+path+"?mode=ro")
	if err != nil {
		return false
	}
	defer db.Close()
	var tables int
	if err := db.Get(&tables, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'recording_settings'"); err != nil {
		return false
	}
	return tables == 0
}

// openTunnelActivity opens tunnel_activity.db (f) with open into r's tunnel activity, unless tunnel activity is off
// or r has a tunnel activity store already.
func (s *sqliteStorage) openTunnelActivity(config *chconfig.Config, f sqliteFile, r *Repositories, open func(sqliteFile) (*sqlx.DB, error)) error {
	if r.TunnelActivity != nil || r.TunnelActivityWriter != nil || !config.Server.TunnelActivity {
		return nil
	}
	db, err := open(f)
	if err != nil {
		return err
	}
	s.tunnelActivity = tunnelactivity.NewSQLiteStore(db, time.Now())
	r.TunnelActivity, r.TunnelActivityWriter = s.tunnelActivity, s.tunnelActivity
	if r.PortUseWriter == nil {
		pu := portuse.NewSQLiteStore(db)
		r.PortUseWriter = pu
		if r.PortOpeners == nil {
			r.PortOpeners = pu
		}
	}
	return nil
}

// openSQLiteVault returns the vault factory on f. The file is created and migrated when the vault is initialized; if
// it already exists it is opened now.
func openSQLiteVault(config *chconfig.Config, f sqliteFile, skipMigrations bool) (vault.DbProviderFactory, error) {
	vaultLogger := logger.NewLogger("vault", config.Logging.LogOutput, config.Logging.LogLevel)
	factory := vault.NewStatefulDbProviderFactory(
		func() (vault.DbProvider, error) {
			// a file created by vault init is always migrated; an existing one is only checked with skipMigrations
			exists, err := fileExists(f.path)
			if err != nil {
				return nil, err
			}
			db, err := openSQLiteFile(f, skipMigrations && exists)
			if err != nil {
				return nil, fmt.Errorf("failed init vault DB instance: %w", err)
			}
			vaultLogger.Infof("initialized database at %s", f.path)
			return vault.NewSqliteProvider(db, vaultLogger), nil
		},
		&vault.NotInitDbProvider{},
	)

	// init vault DB if it already exists
	exists, err := fileExists(f.path)
	if err != nil {
		return nil, err
	}
	if exists {
		if err := factory.Init(); err != nil {
			return nil, err
		}
	}
	return factory, nil
}

// vaultCloser closes the vault's current provider.
type vaultCloser struct {
	f vault.DbProviderFactory
}

func (c vaultCloser) Close() error {
	return c.f.GetDbProvider().Close()
}

// openSQLiteAuditLog opens the rotating audit log. With skipMigrations auditlog.db must exist and be at the latest
// version; otherwise it is created and migrated as needed. A file a later rotation creates is always migrated.
func openSQLiteAuditLog(ctx context.Context, config *chconfig.Config, f sqliteFile, skipMigrations bool) (auditlog.Provider, error) {
	if skipMigrations {
		// fails unless the file exists and is at the latest version
		db, err := openSQLiteFile(f, true)
		if err != nil {
			return nil, err
		}
		if err := db.Close(); err != nil {
			return nil, err
		}
	}
	auditLogLogger := logger.NewLogger("auditlog", config.Logging.LogOutput, config.Logging.LogLevel)
	p, err := auditlog.NewRotationProvider(ctx, auditLogLogger, config.API.AuditLog.RotationPeriod(), config.Server.DataDir, f.opts)
	if err != nil {
		// not p: a nil *RotationProvider in the interface would not be nil
		return nil, err
	}
	return p, nil
}

func getClientProvider(config *chconfig.Config, db *sqlx.DB) (clientsauth.Provider, error) {
	if config.Server.AuthTable != "" {
		return clientsauth.NewDatabaseProvider(db, config.Server.AuthTable), nil
	}

	if config.Server.AuthFile != "" {
		return clientsauth.NewFileProvider(config.Server.AuthFile, cache.New(60*time.Minute, 15*time.Minute)), nil
	}

	if config.Server.Auth != "" {
		return clientsauth.NewSingleProvider(config.Server.AuthID, config.Server.AuthPassword), nil
	}

	return nil, errors.New("client authentication must to be enabled: set either 'auth' or 'auth_file'")
}

// sqliteOIDCStore is the OIDC store of the api_sessions database db, unless one was given.
func sqliteOIDCStore(given oidc.Store, db *sqlx.DB) oidc.Store {
	if given != nil {
		return given
	}
	return oidc.NewSQLiteStore(db)
}
