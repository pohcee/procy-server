package clientdata

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	chshare "github.com/pohcee/procy-server/share"
)

const storageTestKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

// StorageVersion and SecretsKey are copied on every connect: a reconnect with an older client clears them. Only a
// client that said StorageVersion >= 1 and a valid SecretsKey on its connection takes anything of cloud storage.
func TestStorageConnection(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		req  chshare.ConnectionRequest
		want bool
	}{
		{"version and key", chshare.ConnectionRequest{StorageVersion: 1, SecretsKey: storageTestKey}, true},
		{"later version", chshare.ConnectionRequest{StorageVersion: 2, SecretsKey: storageTestKey}, true},
		{"old client", chshare.ConnectionRequest{}, false},
		{"no key", chshare.ConnectionRequest{StorageVersion: 1}, false},
		{"key not base64", chshare.ConnectionRequest{StorageVersion: 1, SecretsKey: "not a key"}, false},
		{"short key", chshare.ConnectionRequest{StorageVersion: 1, SecretsKey: "AAECAw=="}, false},
		{"key without version", chshare.ConnectionRequest{SecretsKey: storageTestKey}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.req
			c := NewClientFromConnRequest(ctx, nil, "a", "c", &req, "", "", nil, nil)
			_, ok := c.StorageConnection()
			assert.Equal(t, tc.want, ok)
			v, key := c.GetStorageCapability()
			assert.Equal(t, req.StorageVersion, v)
			assert.Equal(t, req.SecretsKey, key)
		})
	}
	c := NewClientFromConnRequest(ctx, nil, "a", "c", &chshare.ConnectionRequest{StorageVersion: 1, SecretsKey: storageTestKey}, "", "", nil, nil)
	c = NewClientFromConnRequest(ctx, c, "a", "c", &chshare.ConnectionRequest{}, "", "", nil, nil)
	_, ok := c.StorageConnection()
	assert.False(t, ok, "a reconnect with an older client")
}
