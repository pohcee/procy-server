package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apisessions "github.com/pohcee/procy-server/db/migration/api_sessions"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/share/logger"
)

func writeMigrateConfig(t *testing.T, dataDir string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rportd.conf")
	conf := "[server]\n" +
		"  auth = \"client:secret\"\n" +
		"  data_dir = \"" + dataDir + "\"\n"
	require.NoError(t, os.WriteFile(path, []byte(conf), 0600))
	prev := *cfgPath
	*cfgPath = path
	t.Cleanup(func() { *cfgPath = prev })
}

func asRoot(t *testing.T) {
	t.Helper()
	prev := isRunningAsRoot
	isRunningAsRoot = func() bool { return true }
	t.Cleanup(func() { isRunningAsRoot = prev })
}

func TestMigrateRefusesRoot(t *testing.T) {
	asRoot(t)
	dataDir := filepath.Join(t.TempDir(), "data")
	writeMigrateConfig(t, dataDir)

	err := runMigrate(logger.NewLogger("migrate", logger.LogOutput{File: os.Stdout}, logger.LogLevelInfo))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "root")
	assert.NoDirExists(t, dataDir, "nothing may be created as root")
}

// The allow_root cases are checked on rootRefused directly.
func TestRootRefused(t *testing.T) {
	asRoot(t)
	assert.True(t, rootRefused(&chconfig.Config{}))
	assert.False(t, rootRefused(&chconfig.Config{Server: chconfig.ServerConfig{AllowRoot: true}}))

	isRunningAsRoot = func() bool { return false }
	assert.False(t, rootRefused(&chconfig.Config{}))
}

func TestMigrateBackTo(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	writeMigrateConfig(t, dataDir)
	out, _ := commandOutput(t)
	require.NoError(t, runMigrate(out))

	setFlag(t, migrateBackTo, "0.34")
	out, written := commandOutput(t)
	require.NoError(t, runMigrate(out))
	assert.Contains(t, written(), "api_sessions.db: taken back from version 7 to 6")
	assert.Regexp(t, `clients\.db: taken back from version \d+ to 9`, written())

	setFlag(t, migrateBackTo, "0.2")
	out, _ = commandOutput(t)
	assert.ErrorContains(t, runMigrate(out), "the releases to go back to are 0.34")
}

// A Postgres node takes back only the SQLite files in its data directory, such as the api_sessions.db a device
// process of 0.35.0-rc.1 migrated; it doesn't connect to Postgres.
func TestMigrateBackToPostgresNode(t *testing.T) {
	dataDir := t.TempDir()
	writeConfig(t, "[server]\n"+
		"  data_dir = \""+dataDir+"\"\n"+
		"[storage]\n"+
		"  backend = \"postgres\"\n"+
		"  dsn = \"postgres://nobody@127.0.0.1:1/none\"\n"+
		"  role = \"device\"\n")
	db, err := sqlite.New(filepath.Join(dataDir, "api_sessions.db"), apisessions.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	require.NoError(t, db.Close())

	setFlag(t, migrateBackTo, "0.34")
	out, written := commandOutput(t)
	require.NoError(t, runMigrate(out))
	assert.Contains(t, written(), "api_sessions.db: taken back from version 7 to 6")
	assert.NoFileExists(t, filepath.Join(dataDir, "clients.db"))

	setFlag(t, migrateDevice, "procy_device")
	out, _ = commandOutput(t)
	assert.ErrorContains(t, runMigrate(out), "--back-to")
}
