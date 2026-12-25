package clients

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// What a client said at connect about procy-connect is kept with the client, and a client that said nothing is kept
// exactly as before.
func TestStoredClientConnectFields(t *testing.T) {
	old := New(t).ID("c1").Logger(testLog).Build()
	s, err := EncodeStoredClient(old)
	require.NoError(t, err)
	assert.NotContains(t, s.Details, "connect_version")
	assert.NotContains(t, s.Details, "device_key")
	got, err := DecodeStoredClient(s, testLog)
	require.NoError(t, err)
	assert.Equal(t, 0, got.ConnectVersion)
	assert.Equal(t, "", got.DeviceKey)

	updated := New(t).ID("c2").Logger(testLog).Build()
	updated.ConnectVersion = 1
	updated.DeviceKey = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"
	s, err = EncodeStoredClient(updated)
	require.NoError(t, err)
	got, err = DecodeStoredClient(s, testLog)
	require.NoError(t, err)
	assert.Equal(t, 1, got.ConnectVersion)
	assert.Equal(t, updated.DeviceKey, got.DeviceKey)
}

// DoorsVersion is kept with the client and omitted when 0, so a client without doors is stored as before.
func TestStoredClientDoorsVersion(t *testing.T) {
	old := New(t).ID("c1").Logger(testLog).Build()
	s, err := EncodeStoredClient(old)
	require.NoError(t, err)
	assert.NotContains(t, s.Details, "doors_version")

	updated := New(t).ID("c2").Logger(testLog).Build()
	updated.DoorsVersion = 1
	s, err = EncodeStoredClient(updated)
	require.NoError(t, err)
	assert.Contains(t, s.Details, `"doors_version":1`)
	got, err := DecodeStoredClient(s, testLog)
	require.NoError(t, err)
	assert.Equal(t, 1, got.DoorsVersion)
}

// ResumeVersion is kept with the client and omitted when 0, so a client without resuming is stored as before.
func TestStoredClientResumeVersion(t *testing.T) {
	old := New(t).ID("c1").Logger(testLog).Build()
	s, err := EncodeStoredClient(old)
	require.NoError(t, err)
	assert.NotContains(t, s.Details, "resume_version")

	updated := New(t).ID("c2").Logger(testLog).Build()
	updated.ResumeVersion = 1
	s, err = EncodeStoredClient(updated)
	require.NoError(t, err)
	assert.Contains(t, s.Details, `"resume_version":1`)
	got, err := DecodeStoredClient(s, testLog)
	require.NoError(t, err)
	assert.Equal(t, 1, got.ResumeVersion)
}

// StorageVersion and SecretsKey are kept with the client and omitted when unset, so a client without cloud storage is
// stored as before.
func TestStoredClientStorage(t *testing.T) {
	old := New(t).ID("c1").Logger(testLog).Build()
	s, err := EncodeStoredClient(old)
	require.NoError(t, err)
	assert.NotContains(t, s.Details, "storage_version")
	assert.NotContains(t, s.Details, "secrets_key")

	updated := New(t).ID("c2").Logger(testLog).Build()
	updated.StorageVersion, updated.SecretsKey = 1, "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	s, err = EncodeStoredClient(updated)
	require.NoError(t, err)
	assert.Contains(t, s.Details, `"storage_version":1`)
	got, err := DecodeStoredClient(s, testLog)
	require.NoError(t, err)
	v, key := got.GetStorageCapability()
	assert.Equal(t, 1, v)
	assert.Equal(t, updated.SecretsKey, key)
}
