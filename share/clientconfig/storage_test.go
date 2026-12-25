package clientconfig

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func abs(p string) string {
	if runtime.GOOS == "windows" {
		return `C:` + filepath.FromSlash(p)
	}
	return p
}

func TestStorageConfigValidate(t *testing.T) {
	ok := []StorageConfig{
		{},
		{Enabled: true, MaxParallel: 8},
		{Enabled: true, AllowedPaths: []string{abs("/srv/exports"), `\\nas01\exports`, `//nas01/exports/daily`, "Z:"},
			AllowedBuckets:    []string{"example-archive", "example.archive.bucket"},
			GoogleCredentials: abs("/etc/rport/google.json"), ProcyPath: abs("/opt/procy/procy"), MaxParallel: 64},
	}
	for _, c := range ok {
		assert.NoError(t, c.Validate(), "%+v", c)
	}
	bad := map[string]StorageConfig{
		"storage.allowed_paths[0]: \"exports\": the path must be absolute": {AllowedPaths: []string{"exports"}},
		"storage.allowed_paths[1]: empty":                                  {AllowedPaths: []string{abs("/a"), " "}},
		`storage.allowed_paths[0]: "\\\\nas01": a shared drive is`:         {AllowedPaths: []string{`\\nas01`}},
		"storage.allowed_paths[0]: \"\\\\\\\\nas01\\\\share\\\\..\" : no":  {AllowedPaths: []string{`\\nas01\share\..`}},
		"storage.allowed_buckets[0]: \"Example\" isn't a bucket name":      {AllowedBuckets: []string{"Example"}},
		"storage.allowed_buckets[0]: \"ab\" isn't":                         {AllowedBuckets: []string{"ab"}},
		"storage.allowed_buckets[0]: \"goog-x\" isn't":                     {AllowedBuckets: []string{"goog-x"}},
		"storage.google_credentials:":                                      {GoogleCredentials: "key.json"},
		"storage.procy_path:":                                              {ProcyPath: "procy"},
		"storage.max_parallel: from 1 to 64":                               {MaxParallel: 65},
		"storage.max_parallel: from 1":                                     {MaxParallel: -1},
	}
	for want, c := range bad {
		err := c.Validate()
		require.Error(t, err, want)
		prefix, _, _ := strings.Cut(want, " : ")
		assert.Contains(t, err.Error(), strings.TrimSuffix(prefix, " "), want)
	}
	assert.Equal(t, 8, StorageConfig{}.Parallel())
	assert.Equal(t, 3, StorageConfig{MaxParallel: 3}.Parallel())
}

// A configuration without [storage] (made in code, or from a client before it) encodes as before: no storage key.
func TestStorageConfigOmittedWhenZero(t *testing.T) {
	b, err := json.Marshal(Config{})
	require.NoError(t, err)
	assert.NotContains(t, string(b), `"storage"`)

	b, err = json.Marshal(Config{Storage: StorageConfig{Enabled: true, AllowedPaths: []string{"/srv/exports"}}})
	require.NoError(t, err)
	assert.Contains(t, string(b), `"storage":{"enabled":true,"allowed_paths":["/srv/exports"]}`)

	b, err = json.Marshal(Config{Storage: StorageConfig{Error: "storage.max_parallel: from 1 to 64"}})
	require.NoError(t, err)
	assert.Contains(t, string(b), `"storage":{"enabled":false,"error":"storage.max_parallel: from 1 to 64"}`)
}

func TestValidBucketName(t *testing.T) {
	for _, n := range []string{"abc", "example-archive", "a_b", "1bucket", "a.b.c", strings.Repeat("a", 63)} {
		assert.True(t, ValidBucketName(n), n)
	}
	for _, n := range []string{"", "ab", "-abc", "abc-", "ABC", "a..b", "a/b", strings.Repeat("a", 64), "googbucket", "a b"} {
		assert.False(t, ValidBucketName(n), n)
	}
}
