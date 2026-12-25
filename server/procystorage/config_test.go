package procystorage_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/procystorage"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

func load(t *testing.T, toml string) chconfig.CloudStorageConfig {
	t.Helper()
	v := viper.New()
	v.SetConfigType("toml")
	chconfig.SetDefaults(v)
	c := &chconfig.Config{}
	require.NoError(t, chshare.DecodeViperConfig(v, c, strings.NewReader(toml)))
	return c.CloudStorage
}

func validated(t *testing.T, toml string) chconfig.CloudStorageConfig {
	t.Helper()
	c := load(t, toml)
	require.NoError(t, c.Validate())
	return c
}

func TestProcyConfigDefaults(t *testing.T) {
	c, ok := procystorage.ConfigFrom(validated(t, "[cloud_storage]\nprocy_bucket = 'example-procy'\n"))
	require.True(t, ok)
	assert.Equal(t, procystorage.Config{Bucket: "example-procy", Prefix: "orgs/", DefaultLimit: 10 << 30}, c)

	c, ok = procystorage.ConfigFrom(validated(t, "[cloud_storage]\nprocy_bucket = 'example-procy'\nprocy_prefix = 'tenants'\n"+
		"procy_default_limit = '50GB'\nprocy_usage_logs_bucket = 'example-procy-logs'\nprocy_credentials = '/etc/procy/key.json'\n"))
	require.True(t, ok)
	assert.Equal(t, procystorage.Config{Bucket: "example-procy", Prefix: "tenants/", DefaultLimit: 50 << 30,
		LogsBucket: "example-procy-logs", Credentials: "/etc/procy/key.json"}, c)
}

func TestProcyConfigOffWithoutBucket(t *testing.T) {
	_, ok := procystorage.ConfigFrom(validated(t, ""))
	assert.False(t, ok, "no procy_bucket")
	_, ok = procystorage.ConfigFrom(validated(t, "[cloud_storage]\nenabled = false\nprocy_bucket = 'example-procy'\n"))
	assert.False(t, ok, "cloud storage off")
}

func TestOrgPrefix(t *testing.T) {
	c := procystorage.Config{Bucket: "example-procy", Prefix: "orgs/"}
	assert.Equal(t, "orgs/acme-1/", c.OrgPrefix("acme-1"))
	assert.Equal(t, "orgs/default/", c.OrgPrefix("default"))
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, "a\nb"} {
		assert.Empty(t, c.OrgPrefix(procyTenant(bad)), "%q", bad)
	}
}

func TestSourceADC(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	t.Setenv("CLOUDSDK_CONFIG", t.TempDir()) // no gcloud credentials
	src, err := procystorage.NewSource(procystorage.Config{Bucket: "example-procy", Prefix: "orgs/"})
	require.NoError(t, err)
	tok, err := src.Token(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "fake-metadata-token", tok, "the machine's service account")
	assert.Equal(t, "example-procy", src.Bucket())
	assert.Equal(t, "orgs/t1/", src.Prefix("t1"))
}

func TestSourceKeyFile(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	path := filepath.Join(t.TempDir(), "key.json")
	require.NoError(t, os.WriteFile(path, f.ServiceAccountKeyJSON(), 0o600))
	src, err := procystorage.NewSource(procystorage.Config{Bucket: "example-procy", Prefix: "orgs/", Credentials: path})
	require.NoError(t, err)
	tok, err := src.Token(context.Background())
	require.NoError(t, err)
	assert.NotEmpty(t, tok)
	assert.NotEqual(t, "fake-metadata-token", tok)

	_, err = procystorage.NewSource(procystorage.Config{Bucket: "example-procy", Credentials: filepath.Join(t.TempDir(), "none.json")})
	assert.Error(t, err)
}
