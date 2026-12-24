package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/cmd/rportd/usercli"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/migrate"
	"github.com/pohcee/procy-server/server/storage/postgres/pgserver"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	pgusers "github.com/pohcee/procy-server/server/storage/postgres/users"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestMain(m *testing.M) {
	code := pgtest.Run(m)
	if e2eBinDir != "" {
		_ = os.RemoveAll(e2eBinDir)
	}
	os.Exit(code)
}

// writeConfig makes conf the config file of the commands for the test.
func writeConfig(t *testing.T, conf string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rportd.conf")
	require.NoError(t, os.WriteFile(path, []byte(conf), 0600))
	prev := *cfgPath
	*cfgPath = path
	t.Cleanup(func() { *cfgPath = prev })
}

// writePostgresConfig writes the config of a Postgres node connecting with dsn, its vault managed by a local key file.
func writePostgresConfig(t *testing.T, dsn string) {
	t.Helper()
	keyFile := filepath.Join(t.TempDir(), "vault.key")
	require.NoError(t, os.WriteFile(keyFile, []byte(strings.Repeat("ab", 32)+"\n"), 0600))
	writeConfig(t, "[server]\n"+
		"  data_dir = \""+t.TempDir()+"\"\n"+
		"[storage]\n"+
		"  backend = \"postgres\"\n"+
		"  dsn = \""+dsn+"\"\n"+
		"[vault]\n"+
		"  key_provider = \"local\"\n"+
		"  local_key_file = \""+strings.ReplaceAll(keyFile, `\`, `\\`)+"\"\n")
}

func setFlag(t *testing.T, flag *string, value string) {
	t.Helper()
	prev := *flag
	*flag = value
	t.Cleanup(func() { *flag = prev })
}

// commandOutput returns a logger for a command and a func returning what it wrote.
func commandOutput(t *testing.T) (*logger.Logger, func() string) {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "out.log"))
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	return logger.NewLogger("test", logger.LogOutput{File: f}, logger.LogLevelInfo), func() string {
		b, err := os.ReadFile(f.Name())
		require.NoError(t, err)
		return string(b)
	}
}

func TestMigratePostgres(t *testing.T) {
	d := pgtest.NewEmpty(t)
	writePostgresConfig(t, d.AppURL)
	setFlag(t, migrateDSN, d.OwnerURL)
	setFlag(t, migrateGrantTo, pgtest.AppRole)
	setFlag(t, migrateDevice, pgtest.DeviceRole)

	out, written := commandOutput(t)
	require.NoError(t, runMigrate(out))
	assert.Regexp(t, `applied [1-9][0-9]* migration\(s\)`, written())
	assert.Contains(t, written(), "granted the application privileges to "+pgtest.AppRole)
	assert.Contains(t, written(), "granted the device privileges to "+pgtest.DeviceRole)
	require.NoError(t, postgres.CheckDeviceRole(context.Background(), d.Device))

	// the application role can now run a node
	ctx := context.Background()
	require.NoError(t, migrate.Check(ctx, d.App))
	require.NoError(t, postgres.CheckAppRole(ctx, d.App))

	out, written = commandOutput(t)
	require.NoError(t, runMigrate(out))
	assert.Contains(t, written(), "nothing to migrate")
}

func TestMigratePostgresDefaultsToStorageDSN(t *testing.T) {
	d := pgtest.NewEmpty(t)
	writePostgresConfig(t, d.OwnerURL)
	out, written := commandOutput(t)
	require.NoError(t, runMigrate(out))
	assert.Contains(t, written(), "migration(s)")
	assert.NotContains(t, written(), "granted")
}

func TestMigrateDSNNeedsPostgres(t *testing.T) {
	writeMigrateConfig(t, filepath.Join(t.TempDir(), "data"))
	setFlag(t, migrateDSN, "postgres://localhost/rport")
	out, _ := commandOutput(t)
	assert.ErrorContains(t, runMigrate(out), `only with [storage] backend = "postgres"`)
}

func TestTenantAdd(t *testing.T) {
	d := pgtest.New(t)
	writePostgresConfig(t, d.AppURL)
	setFlag(t, tenantDSN, d.OwnerURL)

	out, written := commandOutput(t)
	require.NoError(t, runTenantAdd(out, []string{"acme", "Acme Corp"}))
	assert.Contains(t, written(), `added tenant "acme"`)
	var name string
	require.NoError(t, d.Owner.Get(&name, "SELECT name FROM tenants WHERE id = 'acme'"))
	assert.Equal(t, "Acme Corp", name)

	out, _ = commandOutput(t)
	assert.ErrorContains(t, runTenantAdd(out, []string{"default"}), "reserved")
	assert.Error(t, runTenantAdd(out, []string{"acme"}), "already exists")
}

func TestTenantAddRefusesSQLite(t *testing.T) {
	writeMigrateConfig(t, filepath.Join(t.TempDir(), "data"))
	out, _ := commandOutput(t)
	assert.ErrorContains(t, runTenantAdd(out, []string{"acme"}), `tenants exist only with [storage] backend = "postgres"`)
}

type fixedPassword string

func (p fixedPassword) ReadPassword() (string, error) { return string(p), nil }

func TestUserAddPostgres(t *testing.T) {
	d := pgtest.New(t)
	ctx := context.Background()
	require.NoError(t, pgserver.AddTenant(ctx, d.Owner, "acme", ""))
	writePostgresConfig(t, d.AppURL)
	require.NoError(t, loadCommandConfig(memLog()))

	pw := fixedPassword("correct horse battery staple")
	svc, err := usercli.NewUserService(cfg, "acme")
	require.NoError(t, err)
	require.NoError(t, usercli.CreateUser(svc, pw, "carol", []string{"Administrators"}, ""))

	store := pgusers.New(d.App)
	u, err := store.GetByUsername(tenant.WithID(ctx, "acme"), "carol")
	require.NoError(t, err)
	require.NotNil(t, u)
	assert.Equal(t, []string{"Administrators"}, u.Groups)
	u, err = store.GetByUsername(tenant.WithID(ctx, tenant.Default), "carol")
	require.NoError(t, err)
	assert.Nil(t, u, "only in the tenant given")

	// the default tenant by default
	svc, err = usercli.NewUserService(cfg, "")
	require.NoError(t, err)
	require.NoError(t, usercli.CreateUser(svc, pw, "dave", nil, ""))
	u, err = store.GetByUsername(tenant.WithID(ctx, tenant.Default), "dave")
	require.NoError(t, err)
	assert.NotNil(t, u)

	require.NoError(t, usercli.DeleteUser(svc, "dave"))

	_, err = usercli.NewUserService(cfg, "nope")
	assert.ErrorContains(t, err, `tenant "nope"`)
}

// rportd user in the operators' tenant counts as the command line: every operator is emailed (migration 2440).
func TestUserCommandsTellTheOperators(t *testing.T) {
	d := pgtest.New(t)
	writePostgresConfig(t, d.AppURL)
	require.NoError(t, loadCommandConfig(memLog()))
	pw := fixedPassword("correct horse battery staple")
	svc, err := usercli.NewUserService(cfg, "_system")
	require.NoError(t, err)
	require.NoError(t, usercli.CreateUser(svc, pw, "ops1@example.com", []string{"Administrators"}, ""))
	require.NoError(t, usercli.CreateUser(svc, pw, "ops2@example.com", []string{"Administrators"}, ""))
	require.NoError(t, usercli.DeleteUser(svc, "ops1@example.com"))

	var got []struct {
		Username   string `db:"username"`
		Kind       string `db:"kind"`
		Actor      string `db:"actor"`
		Recipients string `db:"recipients"`
	}
	require.NoError(t, d.Owner.Select(&got, `SELECT username, kind, actor, array_to_string(recipients, ',') AS recipients
		FROM operator_access_notices WHERE tenant_id = '_system' ORDER BY id`))
	require.Len(t, got, 2)
	assert.Equal(t, "ops2@example.com", got[0].Username)
	assert.Regexp(t, `^cli:`, got[0].Actor)
	assert.Equal(t, "ops1@example.com", got[0].Recipients)
	assert.Equal(t, "removed", got[1].Kind)
	assert.Equal(t, "ops2@example.com,ops1@example.com", got[1].Recipients)
}

// A CLI that fetches its session while the command ends the sign-ins of a user doesn't keep it.
func TestUserDeletePostgresEndsSignIns(t *testing.T) {
	d := pgtest.New(t)
	writePostgresConfig(t, d.AppURL)
	require.NoError(t, loadCommandConfig(memLog()))
	svc, err := usercli.NewUserService(cfg, "")
	require.NoError(t, err)
	require.NoError(t, usercli.CreateUser(svc, fixedPassword("correct horse battery staple"), "dave", nil, ""))
	d.Owner.MustExec("INSERT INTO cli_logins (device_code_hash, user_code_hash, created_at, expires_at, poll_interval, approved_by, tenant_id) " +
		"VALUES ('d', 'u', now(), now() + interval '10 minutes', 5, 'dave', 'default')")
	// the CLI comes just before
	d.Owner.MustExec(`CREATE FUNCTION fetch_session() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$ BEGIN
		INSERT INTO api_sessions (tenant_id, session_id, username, expires_at, last_access_at) VALUES ('default', 281474976710657, 'dave', now() + interval '1 hour', now());
		RETURN NEW; END $$`)
	d.Owner.MustExec("CREATE TRIGGER fetch_session BEFORE UPDATE ON cli_logins FOR EACH ROW EXECUTE FUNCTION fetch_session()")

	require.NoError(t, usercli.DeleteUser(svc, "dave"))
	var used bool
	require.NoError(t, d.Owner.Get(&used, "SELECT used FROM cli_logins"))
	assert.True(t, used)
	var left int
	require.NoError(t, d.Owner.Get(&left, "SELECT count(*) FROM api_sessions WHERE username = 'dave'"))
	assert.Zero(t, left)
}

func TestUserTenantNeedsPostgres(t *testing.T) {
	writeConfig(t, "[server]\n  auth = \"client:secret\"\n  data_dir = \""+t.TempDir()+"\"\n[api]\n  auth_file = \""+
		strings.ReplaceAll(filepath.Join(t.TempDir(), "users.json"), `\`, `\\`)+"\"\n")
	require.NoError(t, loadCommandConfig(memLog()))
	_, err := usercli.NewUserService(cfg, "acme")
	assert.ErrorContains(t, err, `--tenant is used only with [storage] backend = "postgres"`)
}

// A server that started with [doors] limits it never used, because doors were off by default, still starts.
func TestLoadConfigDoorsByDefault(t *testing.T) {
	for conf, want := range map[string]bool{
		"": true, "[doors]\n  max_connections = 5\n": true, "[doors]\n  max_connections = 0\n": false, "[doors]\n  enabled = false\n": false,
	} {
		writeConfig(t, "[server]\n  auth = \"client:secret\"\n  data_dir = \""+t.TempDir()+"\"\n"+conf)
		require.NoError(t, loadCommandConfig(memLog()), conf)
		assert.Equal(t, want, cfg.Doors.Enabled, conf)
	}
	writeConfig(t, "[server]\n  auth = \"client:secret\"\n  data_dir = \""+t.TempDir()+"\"\n[doors]\n  enabled = true\n  max_connections = 0\n")
	assert.ErrorContains(t, loadCommandConfig(memLog()), "[doors]")
}

func memLog() *logger.MemLogger {
	l := logger.NewMemLogger()
	return &l
}

func TestImportAndTenantAddRefuseRoot(t *testing.T) {
	asRoot(t)
	writePostgresConfig(t, "postgres://rport_app@127.0.0.1:1/none")
	setFlag(t, importFrom, t.TempDir())
	err := runImport(context.Background(), strings.NewReader(""), io.Discard, io.Discard)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "root")
	err = runTenantAdd(logger.NewLogger("tenant", logger.LogOutput{File: os.Stdout}, logger.LogLevelInfo), []string{"acme"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "root")
}
