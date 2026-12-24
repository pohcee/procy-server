package chconfig

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDesktopStoreDefaults(t *testing.T) {
	c := &Config{Server: defaultValidMinServerConfig}
	c.Server.DataDir = "/var/lib/rport"
	require.NoError(t, validate(c))
	assert.Equal(t, DesktopStoreDirectory, c.Recordings.DesktopStore, "standalone: under the data directory")
	assert.Equal(t, filepath.Join("/var/lib/rport", DefaultDesktopDirectory), c.Recordings.DesktopDirectory)
	assert.True(t, c.Recordings.DesktopStoreDefault)

	c = postgresConfig()
	require.NoError(t, validate(c))
	assert.Equal(t, DesktopStoreNone, c.Recordings.DesktopStore, "a cluster has none unless one is set")
	assert.Empty(t, c.Recordings.DesktopDirectory)
}

func TestDesktopStoreSettings(t *testing.T) {
	for _, tc := range []struct {
		name     string
		postgres bool
		r        RecordingsConfig
		err      string
		want     RecordingsConfig
	}{
		{name: "directory", r: RecordingsConfig{DesktopStore: "directory", DesktopDirectory: "/srv/rec/"},
			want: RecordingsConfig{DesktopStore: "directory", DesktopDirectory: "/srv/rec"}},
		{name: "directory on a cluster", postgres: true,
			r:    RecordingsConfig{DesktopStore: "directory", DesktopDirectory: "/mnt/shared/rec"},
			want: RecordingsConfig{DesktopStore: "directory", DesktopDirectory: "/mnt/shared/rec"}},
		{name: "directory on a cluster needs a path", postgres: true, r: RecordingsConfig{DesktopStore: "directory"},
			err: "every node shares"},
		{name: "relative", r: RecordingsConfig{DesktopStore: "directory", DesktopDirectory: "rec"},
			err: "absolute path"},
		{name: "gcs", postgres: true, r: RecordingsConfig{DesktopStore: "gcs", DesktopBucket: "my-recordings"},
			want: RecordingsConfig{DesktopStore: "gcs", DesktopBucket: "my-recordings"}},
		{name: "gcs needs a bucket", r: RecordingsConfig{DesktopStore: "gcs"}, err: "needs desktop_bucket"},
		{name: "bad bucket", r: RecordingsConfig{DesktopStore: "gcs", DesktopBucket: "My Bucket"},
			err: "invalid bucket name"},
		{name: "gcs with a directory", r: RecordingsConfig{DesktopStore: "gcs", DesktopBucket: "abc",
			DesktopDirectory: "/x"}, err: "desktop_directory is set"},
		{name: "directory with a bucket", r: RecordingsConfig{DesktopStore: "directory", DesktopBucket: "abc"},
			err: "desktop_bucket is set"},
		{name: "none", r: RecordingsConfig{DesktopStore: "none"}, want: RecordingsConfig{DesktopStore: "none"}},
		{name: "none with a bucket", r: RecordingsConfig{DesktopStore: "none", DesktopBucket: "abc"},
			err: "remove desktop_directory"},
		{name: "no store but a directory", r: RecordingsConfig{DesktopDirectory: "/x"},
			err: "without desktop_store"},
		{name: "unknown", r: RecordingsConfig{DesktopStore: "s3"}, err: `unknown desktop_store "s3"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Config{Server: defaultValidMinServerConfig}
			if tc.postgres {
				c = postgresConfig()
			}
			c.Recordings = tc.r
			err := validate(c)
			if tc.err != "" {
				assert.ErrorContains(t, err, "[recordings]")
				assert.ErrorContains(t, err, tc.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, c.Recordings)
		})
	}
}

func TestDesktopRateAndLimits(t *testing.T) {
	for _, tc := range []struct {
		r   RecordingsConfig
		err string
	}{
		{r: RecordingsConfig{}},
		{r: RecordingsConfig{DesktopRate: 2}},
		{r: RecordingsConfig{DesktopRate: 0.1}},
		{r: RecordingsConfig{DesktopRate: 3}, err: "desktop_rate"},
		{r: RecordingsConfig{DesktopRate: 0.05}, err: "desktop_rate"},
		{r: RecordingsConfig{DesktopRate: -1}, err: "desktop_rate"},
		{r: RecordingsConfig{MaxDesktopSessionMB: -1}, err: "max_desktop_session_mb"},
		{r: RecordingsConfig{MaxDesktopOrganizationMB: -1}, err: "max_desktop_organization_mb"},
	} {
		err := tc.r.validate()
		if tc.err == "" {
			assert.NoError(t, err)
		} else {
			assert.ErrorContains(t, err, tc.err)
		}
	}
}
