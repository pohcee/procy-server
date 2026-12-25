package chclient

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientstorage "github.com/pohcee/procy-server/client/storage"
	"github.com/pohcee/procy-server/client/system"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/test"
)

// storageClient is a client with dataDir and s, logging to a file that the test reads.
func storageClient(t *testing.T, dataDir string, s clientconfig.StorageConfig) (*Client, func() string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "client.log")
	f, err := os.Create(logPath)
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	config := &ClientConfigHolder{Config: &clientconfig.Config{
		Client:  clientconfig.ClientConfig{ID: "id", Name: "name", DataDir: dataDir},
		Logging: clientconfig.LogConfig{LogOutput: logger.LogOutput{File: f}, LogLevel: logger.LogLevelInfo},
		Storage: s,
	}}
	c, err := NewClient(config, test.NewFileAPIMock())
	require.NoError(t, err)
	t.Cleanup(c.closeStorage)
	e := errors.New("test error")
	c.systemInfo = &system.MockSystemInfo{ReturnGoArch: "test-arch", ReturnHostnameError: e, ReturnUnameError: e,
		ReturnHostInfoError: e, ReturnInterfaceAddrsError: e, ReturnCPUInfoError: e, ReturnMemoryError: e}
	return c, func() string {
		b, err := os.ReadFile(logPath)
		require.NoError(t, err)
		return string(b)
	}
}

func encodedRequest(t *testing.T, c *Client) (*chshare.ConnectionRequest, string) {
	t.Helper()
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	b, err := chshare.EncodeConnectionRequest(req)
	require.NoError(t, err)
	return req, string(b)
}

func TestStorageReported(t *testing.T) {
	dir := t.TempDir()
	c, _ := storageClient(t, dir, clientconfig.StorageConfig{Enabled: true, AllowedPaths: []string{"/srv/exports"}})
	require.NotNil(t, c.storage)
	req, b := encodedRequest(t, c)
	assert.Equal(t, clientstorage.ProtocolVersion, req.StorageVersion)
	raw, err := base64.StdEncoding.DecodeString(req.SecretsKey)
	require.NoError(t, err)
	assert.Len(t, raw, 32)
	assert.Contains(t, b, `"storage":{"enabled":true,"allowed_paths":["/srv/exports"]}`)
	assert.NotContains(t, b, "PRIVATE KEY")
	assert.FileExists(t, clientstorage.KeyPath(dir))

	// the same key after a restart
	c2, _ := storageClient(t, dir, clientconfig.StorageConfig{Enabled: true})
	req2, _ := encodedRequest(t, c2)
	assert.Equal(t, req.SecretsKey, req2.SecretsKey)
}

// A client with storage off sends the request of before: no StorageVersion, no SecretsKey, no storage key in its
// configuration, and no secrets key file is made.
func TestStorageOffNotReported(t *testing.T) {
	dir := t.TempDir()
	c, _ := storageClient(t, dir, clientconfig.StorageConfig{})
	assert.Nil(t, c.storage)
	req, b := encodedRequest(t, c)
	assert.Zero(t, req.StorageVersion)
	assert.NotContains(t, b, "StorageVersion")
	assert.NotContains(t, b, "SecretsKey")
	assert.NotContains(t, b, `"storage"`)
	assert.NoFileExists(t, clientstorage.KeyPath(dir))

	// put_storage is answered, every item refused as disabled
	put, _ := json.Marshal(storage.Put{Copies: []storage.Copy{{ID: "c1"}}, Drives: []storage.Drive{{ID: "d1"}}})
	reply, err := c.putStorage(put, nil, 1)
	require.NoError(t, err)
	require.Len(t, reply.Items, 2)
	for _, a := range reply.Items {
		assert.False(t, a.OK)
		assert.Equal(t, clientstorage.RefusedDisabled, a.Refused)
	}
	_, err = c.putStorage([]byte("{"), nil, 1)
	assert.Error(t, err)
}

// A mistake in [storage] turns storage off; the client runs, logs and reports why.
func TestStorageConfigInvalidAtStart(t *testing.T) {
	holder := &ClientConfigHolder{Config: &clientconfig.Config{Storage: clientconfig.StorageConfig{Enabled: true, MaxParallel: 99}}}
	_ = holder.ParseAndValidate(true) // other settings of this bare config may be wrong; storage is checked first
	assert.Equal(t, clientconfig.StorageConfig{Error: "storage.max_parallel: from 1 to 64"}, holder.Storage)

	c, log := storageClient(t, t.TempDir(), holder.Storage)
	assert.Nil(t, c.storage)
	assert.Contains(t, log(), "Cloud storage is off: the [storage] settings can't be used: storage.max_parallel")
	req, b := encodedRequest(t, c)
	assert.Zero(t, req.StorageVersion)
	assert.Contains(t, b, `"storage":{"enabled":false,"error":"storage.max_parallel: from 1 to 64"}`)
	put, _ := json.Marshal(storage.Put{Copies: []storage.Copy{{ID: "c1"}}})
	reply, err := c.putStorage(put, nil, 1)
	require.NoError(t, err)
	assert.Contains(t, reply.Items[0].Message, "storage.max_parallel")
}

// A secrets key that can't be read turns storage off and is never replaced.
func TestStorageKeyDamaged(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(clientstorage.KeyPath(dir), []byte("damaged"), 0o600))
	c, log := storageClient(t, dir, clientconfig.StorageConfig{Enabled: true})
	assert.Nil(t, c.storage)
	assert.Contains(t, log(), "Cloud storage is off: the secrets key can't be used")
	req, _ := encodedRequest(t, c)
	assert.Zero(t, req.StorageVersion)
	b, _ := os.ReadFile(clientstorage.KeyPath(dir))
	assert.Equal(t, "damaged", string(b))
}

func TestPutStorageWired(t *testing.T) {
	src := t.TempDir()
	c, _ := storageClient(t, t.TempDir(), clientconfig.StorageConfig{Enabled: true, AllowedBuckets: []string{"example-archive"}})
	c.storage.Start()
	d := newDoorsSSH(t, c)
	ok, _ := d.request(t, comm.RequestTypePutCapabilities, models.Capabilities{StorageVersion: storage.Version})
	require.True(t, ok)
	put := storage.Put{
		Locations: []storage.Location{{ID: "loc1", Kind: "gcs", Bucket: "example-archive", Access: storage.AccessDevice},
			{ID: "loc2", Kind: "gcs", Bucket: "example-other", Access: storage.AccessDevice}},
		Copies: []storage.Copy{
			{ID: "c1", LocationID: "loc1", SourceKind: storage.SourceFolder, SourcePath: src, Direction: storage.Upload, IntervalS: 300},
			{ID: "c2", LocationID: "loc2", SourceKind: storage.SourceFolder, SourcePath: src, Direction: storage.Upload, IntervalS: 300},
		},
	}
	ok, reply := d.request(t, storage.PutStorageRequest, put)
	require.True(t, ok, string(reply))
	var r storage.PutReply
	require.NoError(t, json.Unmarshal(reply, &r))
	require.Len(t, r.Items, 2)
	assert.Equal(t, storage.ItemAccept{ID: "c1", OK: true}, r.Items[0])
	assert.Equal(t, clientstorage.RefusedConfig, r.Items[1].Refused)
}
