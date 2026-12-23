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
