package storage

import (
	"encoding/base64"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/storage"
)

func TestSecretsKeyCreatedOnceAndKept(t *testing.T) {
	dir := t.TempDir()
	k, err := LoadOrCreateKey(dir)
	require.NoError(t, err)
	raw, err := base64.StdEncoding.DecodeString(k.Public())
	require.NoError(t, err)
	assert.Len(t, raw, 32)

	fi, err := os.Stat(KeyPath(dir))
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())
	}
	b, err := os.ReadFile(KeyPath(dir))
	require.NoError(t, err)
	assert.Contains(t, string(b), "PRIVATE KEY")

	again, err := LoadOrCreateKey(dir)
	require.NoError(t, err)
	assert.Equal(t, k.Public(), again.Public())
}

func TestSecretsKeyDamagedIsNotReplaced(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(KeyPath(dir), []byte("garbage"), 0o600))
	_, err := LoadOrCreateKey(dir)
	assert.ErrorContains(t, err, "damaged")
	b, err := os.ReadFile(KeyPath(dir))
	require.NoError(t, err)
	assert.Equal(t, "garbage", string(b))

	_, err = LoadOrCreateKey("")
	assert.Error(t, err)
	_, err = LoadOrCreateKey(dir + "/missing")
	assert.Error(t, err)
}

func TestSecretsKeyReadableByOthersRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the ACL decides on Windows")
	}
	dir := t.TempDir()
	_, err := LoadOrCreateKey(dir)
	require.NoError(t, err)
	require.NoError(t, os.Chmod(KeyPath(dir), 0o644))
	_, err = LoadOrCreateKey(dir)
	assert.ErrorContains(t, err, "chmod 600")
}

func TestSealedSecretsRoundTrip(t *testing.T) {
	k, err := LoadOrCreateKey(t.TempDir())
	require.NoError(t, err)
	in := storage.Secrets{
		Tokens: map[string]storage.Token{"loc1/rw": {AccessToken: "ya29.x", Expires: time.Date(2026, 12, 25, 13, 0, 0, 0, time.UTC)}},
		Shares: map[string]string{"copy1": "s3cret"},
	}
	sealed, err := Seal(k.Public(), in)
	require.NoError(t, err)
	assert.NotContains(t, string(sealed), "s3cret")
	out, err := k.Open(sealed)
	require.NoError(t, err)
	assert.Equal(t, in, out)

	other, err := LoadOrCreateKey(t.TempDir())
	require.NoError(t, err)
	_, err = other.Open(sealed)
	assert.Error(t, err, "another device can't open it")
	_, err = k.Open(sealed[:len(sealed)-1])
	assert.Error(t, err)
	_, err = Seal("bad", in)
	assert.Error(t, err)
}
