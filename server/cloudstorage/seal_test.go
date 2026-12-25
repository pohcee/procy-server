package cloudstorage

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/nacl/box"

	"github.com/pohcee/procy-server/share/storage"
)

func TestSealRoundTrip(t *testing.T) {
	pub, priv, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key := base64.StdEncoding.EncodeToString(pub[:])
	secrets := storage.Secrets{
		Tokens: map[string]storage.Token{storage.TokenKey("loc-1", true): {AccessToken: "ya29.token-value", Expires: time.Unix(1800000000, 0).UTC()}},
		Shares: map[string]string{"copy-1": "share password"},
	}
	sealed, err := Seal(secrets, key)
	require.NoError(t, err)
	assert.False(t, bytes.Contains(sealed, []byte("ya29.token-value")), "not in the clear")
	assert.False(t, bytes.Contains(sealed, []byte("share password")))

	got, err := Open(sealed, pub, priv)
	require.NoError(t, err)
	assert.Equal(t, secrets, got)

	// another key can't open it
	otherPub, otherPriv, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	_, err = Open(sealed, otherPub, otherPriv)
	assert.Error(t, err)

	for _, bad := range []string{"", "not base64!", base64.StdEncoding.EncodeToString([]byte("short"))} {
		_, err := Seal(secrets, bad)
		assert.Error(t, err, bad)
	}
}
