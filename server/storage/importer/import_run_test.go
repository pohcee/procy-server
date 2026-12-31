package importer

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apisessionsmigration "github.com/pohcee/procy-server/db/migration/api_sessions"
	apitokenmigration "github.com/pohcee/procy-server/db/migration/api_token"
	clientgroupsmigration "github.com/pohcee/procy-server/db/migration/client_groups"
	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	jobsmigration "github.com/pohcee/procy-server/db/migration/jobs"
	librarymigration "github.com/pohcee/procy-server/db/migration/library"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/api/jobs/schedule"
	"github.com/pohcee/procy-server/server/api/session"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/storedtunnels"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/deviceprofiles/storetest"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/library"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/tenant"
)

// fullDataDir writes every entity a standalone server keeps, and a config naming a users file and a client auth
// file. It returns the data dir and the config path.
func fullDataDir(t *testing.T) (*dataDir, string) {
	t.Helper()
	d := newDataDir(t)
	now := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		require.NoError(t, clients.NewSQLiteStore(db, nil).Save(ctxDefault, repotest.StoreClient("c1", &now)))
		require.NoError(t, clients.NewSQLiteStore(db, nil).Save(ctxDefault, repotest.StoreClient("c2", &now)))
		_, err := directconn.NewSQLiteStore(db).Set(ctxDefault, directconn.Setting{ProcyPath: "direct"}, "alice")
		require.NoError(t, err)
		require.NoError(t, doors.NewSQLiteStore(db, 50, testLog).Insert(ctxDefault, &doors.Door{Name: "d", EntryClientID: "c1",
			Listen: "192.0.2.20:104", Sources: []string{"192.0.2.0/28"}, ExitClientID: "c2", Target: "127.0.0.1:104", CreatedAt: now, UpdatedAt: now}))
		require.NoError(t, storedtunnels.NewSQLiteProvider(db).Insert(ctxDefault, &storedtunnels.StoredTunnel{ID: "t1", ClientID: "c1", CreatedAt: now, Name: "web"}))
		profiles := deviceprofiles.NewSQLiteStore(db, testLog)
		require.NoError(t, profiles.Insert(ctxDefault, storetest.NewProfile("Servers", nil, []string{"c1"})))
		_, err = profiles.SaveOwn(ctxDefault, deviceprofiles.Own{ClientID: "c1", Settings: storetest.Interval(90), UpdatedAt: now})
		require.NoError(t, err)
	})
	d.with("client_groups.db", clientgroupsmigration.FS, func(db *sqlx.DB) {
		s, err := cgroups.NewSqliteProvider(db)
		require.NoError(t, err)
		require.NoError(t, s.Create(ctxDefault, &cgroups.ClientGroup{ID: "g1", Description: "one", Params: &cgroups.ClientParams{}}))
	})
	d.with("api_token.db", apitokenmigration.FS, func(db *sqlx.DB) {
		require.NoError(t, authorization.NewSqliteProvider(db).Save(ctxDefault, &authorization.APIToken{Username: "admin", Prefix: "pref1234", Name: "ci", Scope: authorization.APITokenRead, Token: "$2y$x", CreatedAt: &now}))
	})
	d.with("api_sessions.db", apisessionsmigration.FS, func(db *sqlx.DB) {
		_, err := session.NewSqliteProvider(db).Save(ctxDefault, session.APISession{Username: "admin", ExpiresAt: now.Add(time.Hour), LastAccessAt: now})
		require.NoError(t, err)
	})
	d.with("library.db", librarymigration.FS, func(db *sqlx.DB) {
		builtins, err := library.Builtins()
		require.NoError(t, err)
		_, _, _, err = library.SyncBuiltins(ctxDefault, library.NewSQLiteStore(db), builtins, "1.0.0", now)
		require.NoError(t, err)
	})
	d.with("jobs.db", jobsmigration.FS, func(db *sqlx.DB) {
		require.NoError(t, schedule.NewSQLiteProvider(db).Insert(ctxDefault, &schedule.Schedule{
			Base: schedule.Base{ID: "s1", CreatedAt: now, CreatedBy: "admin", Name: "n", Schedule: "* * * * *", Type: "command"},
		}))
	})
	writeHistory(t, d)
	writeVault(t, d)
	writeRemoteAccess(t, d, "admin")
	locationKey, err := vault.EncryptValue([]byte(`{"client_email":"copier@example-project.iam.gserviceaccount.com"}`), vault.PassphraseKey(vaultPass))
	require.NoError(t, err)
	writeStorage(t, d, locationKey)
	writeBackups(t, d)
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		addSSHKey(t, db, &users.User{Username: "admin"}, "laptop", "")
		require.NoError(t, sshkeys.NewSQLiteStore(db, testLog).SetLastLogin(ctxDefault, "admin", sshkeys.Target{ClientID: "c1", Host: "127.0.0.1", Port: 22}, "root"))
	})
	d.write("api-auth.json", fmt.Sprintf(`[{"username": "admin", "password": %q, "groups": ["Administrators"]}]`, hash(t, "pass")))
	d.write("client-auth.json", `{"dev-1": "plain-1"}`)
	conf := filepath.Join(t.TempDir(), "rportd.conf")
	writeFile(t, conf, fmt.Sprintf("[server]\ndata_dir = %q\nauth_file = \"client-auth.json\"\n[api]\nauth_file = \"api-auth.json\"\n", d.dir))
	// relative paths are relative to the config file
	require.NoError(t, os.Rename(d.path("api-auth.json"), filepath.Join(filepath.Dir(conf), "api-auth.json")))
	require.NoError(t, os.Rename(d.path("client-auth.json"), filepath.Join(filepath.Dir(conf), "client-auth.json")))
	return d, conf
}

func TestImportIdempotent(t *testing.T) {
	pg := pgtest.New(t)
	d, conf := fullDataDir(t)
	// From is optional with a config: its data_dir is used
	first := run(t, pg, Options{FromConfig: conf, WithHistory: true})
	for _, e := range first.Entities {
		assert.Equal(t, e.Read, e.Added+e.Skipped, "%+v", e)
		if e.Name != entGroupPermissions && e.Name != entLibraryMeta { // a users file has no permissions; no legacy import
			assert.Positive(t, e.Read, "%+v: the fixture should hold some", e)
		}
	}
	second := run(t, pg, Options{From: d.dir, FromConfig: conf, WithHistory: true})
	require.Equal(t, len(first.Entities), len(second.Entities))
	for i, e := range second.Entities {
		assert.Zero(t, e.Added, "%+v", e)
		switch e.Name {
		case entAuditLog, entNotifications:
			// no natural key: copied only into an empty table
			assert.Equal(t, EntityCount{Name: e.Name, Read: e.Read, Skipped: e.Read}, e)
		case entJobs, entStorageCopies:
			assert.Equal(t, first.Entities[i].Skipped, e.Skipped, "the orphan job or copy")
			assert.Equal(t, e.Read-e.Skipped, e.Present)
		default:
			assert.Equal(t, EntityCount{Name: e.Name, Read: e.Read, Present: e.Read}, e)
		}
	}
	assert.True(t, hasWarning(second, "audit log: the target tenant already has auditlog rows"), second.Warnings)
}

func TestImportDryRunWritesNothing(t *testing.T) {
	pg := pgtest.New(t)
	d, conf := fullDataDir(t)
	dry := run(t, pg, Options{From: d.dir, FromConfig: conf, WithHistory: true, DryRun: true})
	assert.True(t, dry.DryRun)
	var rows int
	require.NoError(t, pg.Owner.Get(&rows, `SELECT (SELECT count(*) FROM clients) + (SELECT count(*) FROM users) + (SELECT count(*) FROM clients_auth)
		+ (SELECT count(*) FROM library_entries) + (SELECT count(*) FROM vault_values) + (SELECT count(*) FROM vault_status)
		+ (SELECT count(*) FROM jobs) + (SELECT count(*) FROM auditlog) + (SELECT count(*) FROM api_sessions)`))
	assert.Zero(t, rows)
	var last int64
	require.NoError(t, pg.Owner.Get(&last, "SELECT last_value FROM api_sessions_session_id_seq"))
	assert.Equal(t, int64(1), last, "a dry run doesn't move sequences")

	// the dry run reports what the realRun run then does
	realRun := run(t, pg, Options{From: d.dir, FromConfig: conf, WithHistory: true})
	assert.Equal(t, dry.Entities, realRun.Entities)
}

func TestImportUnknownTenant(t *testing.T) {
	pg := pgtest.New(t)
	_, err := Run(context.Background(), pg.App, Options{From: newDataDir(t).dir, Tenant: "nope"})
	require.EqualError(t, err, "tenant nope does not exist; create it with rportd tenant add")
}

func TestImportRefusesTheOperatorsTenant(t *testing.T) {
	pg := pgtest.New(t)
	_, err := Run(context.Background(), pg.App, Options{From: newDataDir(t).dir, Tenant: "_system"})
	require.EqualError(t, err, "tenant _system is the platform operators' and can't receive an import: "+
		"add operators with rportd org add-admin _system")
}

func TestImportOtherTenantInSource(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		s := clients.NewSQLiteStore(db, nil)
		require.NoError(t, s.Save(ctxDefault, repotest.StoreClient("c1", nil)))
		require.NoError(t, s.Save(tenant.WithID(ctxDefault, "acme"), repotest.StoreClient("c2", nil)))
	})
	_, err := Run(context.Background(), pg.App, Options{From: d.dir})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `clients.db clients has rows of tenant(s) ["acme"]`)
	var n int
	require.NoError(t, pg.Owner.Get(&n, "SELECT count(*) FROM clients"))
	assert.Zero(t, n)
}

// TestHelperHoldDatabase is not a test: TestImportRefusesHeldDataDir runs it in a child process that keeps a
// SQLite file open, as a running server does.
func TestHelperHoldDatabase(t *testing.T) {
	path := os.Getenv("IMPORT_TEST_HOLD_DB")
	if path == "" {
		t.Skip("helper process only")
	}
	db, err := sqlite.Open(path, sqlite.DataSourceOptions{WALEnabled: true})
	require.NoError(t, err)
	_, err = db.Exec("CREATE TABLE IF NOT EXISTS held (a)")
	require.NoError(t, err)
	fmt.Println("ready")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n') // until the parent closes stdin
	_ = db.Close()
}

func TestImportRefusesHeldDataDir(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperHoldDatabase$") //nolint:gosec // G702: re-runs the test binary
	cmd.Env = append(os.Environ(), "IMPORT_TEST_HOLD_DB="+d.path("clients.db"), pgtest.EnvDatabaseURL+"=")
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = stdin.Close(); _ = cmd.Wait() })
	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "ready\n", line)

	_, err = Run(context.Background(), pg.App, Options{From: d.dir})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "stop rportd first")

	// the lock alone is found too (when /proc doesn't show the process, e.g. another user's)
	if !lockCheckSupported {
		return
	}
	err = checkLocks(d.dir, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is locked by pid")
}
