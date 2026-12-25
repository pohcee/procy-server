package storage

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

// The manager with the real copy engine, against a fake GCS: a sealed token is used, a refused one is reported, and
// the file arrives in the bucket.
func TestCopyEngineWithFakeGCS(t *testing.T) {
	fake := gcstest.New(t)
	fake.RequireToken("tok-good")
	t.Setenv("STORAGE_EMULATOR_HOST", fake.URL)

	src := t.TempDir()
	file := filepath.Join(src, "a.txt")
	require.NoError(t, os.WriteFile(file, []byte("hello"), 0o600))
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	require.NoError(t, os.Chtimes(file, old, old))

	dataDir := t.TempDir()
	k, err := LoadOrCreateKey(dataDir)
	require.NoError(t, err)
	l, log := testLog(t)
	clock := newFakeClock()
	m := NewManager(Options{Config: clientconfig.StorageConfig{Enabled: true}, DataDir: dataDir, Key: k, Logger: l,
		Clock: clock, HelperCandidates: []string{}})
	m.Start()
	t.Cleanup(m.Close)
	conn := &fakeConn{}
	m.Connected(conn, storage.Version)

	loc := storage.Location{ID: "loc1", Kind: "gcs", Bucket: fake.Bucket, Prefix: "procy/", Access: storage.AccessKey}
	c := testCopy("c1", src)
	key := storage.TokenKey("loc1", true)
	put := func(tok string, c storage.Copy) storage.PutReply {
		sealed, err := Seal(k.Public(), storage.Secrets{Tokens: map[string]storage.Token{
			key: {AccessToken: tok, Expires: clock.Now().Add(time.Hour)}}})
		require.NoError(t, err)
		return m.Put(storage.Put{Locations: []storage.Location{loc}, Copies: []storage.Copy{c}, Sealed: sealed})
	}
	require.True(t, put("tok-bad", c).Items[0].OK)
	eventually(t, func() bool { return slices.Contains(conn.reasons(), ReasonRejected) }, "a 401 asks for a new token")
	eventually(t, func() bool {
		s := m.Report().Copies
		return len(s) == 1 && s[0].State == storage.StateError
	})

	c.RunRequested = clock.Now()
	put("tok-good", c)
	eventually(t, func() bool { _, _, ok := fake.Object("procy/web-01/exports/a.txt"); return ok }, "uploaded")
	data, obj, _ := fake.Object("procy/web-01/exports/a.txt")
	assert.Equal(t, "hello", string(data))
	assert.True(t, obj.MTime.Equal(old))
	eventually(t, func() bool {
		s := m.Report().Copies
		return len(s) == 1 && s[0].State == storage.StateUpToDate && s[0].Files == 1
	}, "up to date")
	assert.DirExists(t, filepath.Join(dataDir, "storage", "copies", "c1"))
	assert.NotContains(t, log(), "tok-good")
}
