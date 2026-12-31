package migration

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// every version a release names exists, and every later migration can be undone
func TestReleaseVersions(t *testing.T) {
	require.NotEmpty(t, Releases())
	for _, release := range Releases() {
		versions, err := Release(release)
		require.NoError(t, err)
		for _, s := range All() {
			want, known := versions[s.Name]
			entries, err := fs.ReadDir(s.FS, ".")
			require.NoError(t, err)
			files := map[string]bool{}
			found := false
			for _, e := range entries {
				files[e.Name()] = true
				var v uint
				if _, err := fmt.Sscanf(e.Name(), "%d_", &v); err == nil && v == want {
					found = true
				}
			}
			if !known {
				continue
			}
			assert.True(t, found, "%s: %s names version %d, which %s doesn't have", release, s.Name, want, s.Name)
			for name := range files {
				var v uint
				if _, err := fmt.Sscanf(name, "%d_", &v); err != nil || v <= want || !strings.HasSuffix(name, ".up.sql") {
					continue
				}
				assert.True(t, files[strings.TrimSuffix(name, ".up.sql")+".down.sql"], "%s: %s has no down file", release, name)
			}
		}
	}
}

func TestReleaseUnknown(t *testing.T) {
	_, err := Release("0.1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), Releases()[0])
}

// 0.34 knew every set but recordings, at these versions
func TestRelease034(t *testing.T) {
	versions, err := Release("0.34")
	require.NoError(t, err)
	assert.Equal(t, uint(6), versions["api_sessions"])
	assert.Equal(t, uint(9), versions["clients"])
	_, known := versions["recordings"]
	assert.False(t, known)
}

// 0.35 (release 1 of the bridge) knew every set, recordings too, at these versions: what release/bridge-1 leaves
func TestRelease035(t *testing.T) {
	versions, err := Release("0.35")
	require.NoError(t, err)
	assert.Equal(t, map[string]uint{"clients": 12, "jobs": 4, "client_groups": 3, "monitoring": 5, "notifications": 2,
		"library": 6, "api_token": 4, "api_sessions": 7, "vaults": 2, "auditlog": 2, "tunnel_activity": 5, "recordings": 1}, versions)
	assert.Equal(t, []string{"0.34", "0.35", "0.36", "0.37", "0.38", "0.43", "0.44", "0.46", "0.47", "0.48", "0.49", "0.51"}, Releases())
}

// 0.36 (release 2 of the bridge) knew recordings 2, before desktop recordings (3)
func TestRelease036(t *testing.T) {
	versions, err := Release("0.36")
	require.NoError(t, err)
	assert.Equal(t, map[string]uint{"clients": 15, "jobs": 4, "client_groups": 3, "monitoring": 5, "notifications": 2,
		"library": 6, "api_token": 4, "api_sessions": 7, "vaults": 2, "auditlog": 2, "tunnel_activity": 5, "recordings": 2}, versions)
}

// a set an earlier release doesn't open is kept at the version of the first later release that opens it: going back
// to 0.34 and then forward to 0.35 must leave recordings at a version 0.35 knows
func TestKeptFor(t *testing.T) {
	v, ok := KeptFor("0.34", "recordings")
	assert.True(t, ok)
	assert.Equal(t, uint(1), v)
	_, ok = KeptFor("0.35", "recordings")
	assert.False(t, ok, "0.35 opens it")
	_, ok = KeptFor("0.34", "no such set")
	assert.False(t, ok)
}
