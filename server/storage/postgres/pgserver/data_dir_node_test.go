package pgserver

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apisessions "github.com/pohcee/procy-server/db/migration/api_sessions"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// filesIn lists the files of dir (names only).
func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

// upTo is the migrations of m up to version n (the files whose number is at most n), as an earlier release has them.
type upTo struct {
	fs.FS
	n int
}

func (u upTo) ReadDir(name string) ([]fs.DirEntry, error) {
	all, err := fs.ReadDir(u.FS, name)
	if err != nil {
		return nil, err
	}
	var out []fs.DirEntry
	for _, e := range all {
		var v int
		if _, err := fmt.Sscanf(e.Name(), "%d_", &v); err == nil && v <= u.n {
			out = append(out, e)
		}
	}
	return out, nil
}

// What a Postgres node keeps in its data directory. The api process opens no SQLite file. The device process never
// opens api_sessions.db (it serves no API): one an earlier release left (version 6) stays as it is, so going back
// to that release finds it as it left it.
func TestNodeDataDirsOnPostgres(t *testing.T) {
	d := pgtest.New(t)
	seedTenants(t, d)
	apiDir, deviceDir := t.TempDir(), t.TempDir()

	// the device node's api_sessions.db as release 0.34 left it: migrations up to 006
	old := filepath.Join(deviceDir, "api_sessions.db")
	db, err := sqlite.New(old, upTo{apisessions.FS, 6}, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	require.NoError(t, db.Close())

	api := startNodeOn(t, d, nodeSettings{dataDir: apiDir})
	api.login(t, "alice")
	// the same [oidc] as the api processes, as a shared config has it: a device process has no use for it
	google := oidcfake.New(t, "google-client", "google-secret")
	microsoft := oidcfake.NewMicrosoft(t, "ms-client", "ms-secret")
	startNodeOn(t, d, nodeSettings{role: chconfig.StorageRoleDevice, nodeID: "dev-1", dataDir: deviceDir,
		extra: twoProviders(t, google, microsoft)})

	apiFiles, deviceFiles := filesIn(t, apiDir), filesIn(t, deviceDir)
	t.Logf("api process data dir: %v", apiFiles)
	t.Logf("device process data dir: %v", deviceFiles)
	for _, f := range apiFiles {
		assert.False(t, strings.Contains(f, ".db"), "the api process opens no SQLite file: %s", f)
	}

	db, err = sqlite.Open(old, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	defer db.Close()
	var version int
	require.NoError(t, db.Get(&version, "SELECT version FROM schema_migrations"))
	assert.Equal(t, 6, version, "the device process left api_sessions.db alone")
}
