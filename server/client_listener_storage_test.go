package chserver

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/nacl/box"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/storage"
)

type fakeStorageEvents struct {
	mu        sync.Mutex
	connected []string
	reports   []storage.Report
	secrets   []storage.NeedSecrets
}

func (f *fakeStorageEvents) Connected(_ context.Context, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.connected = append(f.connected, id)
}

func (f *fakeStorageEvents) Report(_ context.Context, _ string, r storage.Report) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports = append(f.reports, r)
}

func (f *fakeStorageEvents) NeedSecrets(_ context.Context, _ string, n storage.NeedSecrets) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.secrets = append(f.secrets, n)
}

func storageClient(t *testing.T, version int) *clientdata.Client {
	t.Helper()
	req := chshare.ConnectionRequest{ConnectVersion: 1}
	if version > 0 {
		pub, _, err := box.GenerateKey(rand.Reader)
		require.NoError(t, err)
		req.StorageVersion, req.SecretsKey = version, base64.StdEncoding.EncodeToString(pub[:])
	}
	return clientdata.NewClientFromConnRequest(context.Background(), nil, "a", "c1", &req, "", "", nil, testLog)
}

// put_capabilities names cloud storage only to a client that said it takes it, on a listener that has it: every
// other client gets the same bytes as before.
func TestCapabilitiesStorage(t *testing.T) {
	caps := &models.Capabilities{MonitoringVersion: 1}
	before, err := (&ClientListener{logger: testLog, server: &listenerServices{capabilities: caps}}).capabilitiesPayload()
	require.NoError(t, err)
	assert.Equal(t, `{"ServerVersion":"","MonitoringVersion":1,"IPAddressesVersion":0}`, string(before))

	on := &ClientListener{logger: testLog, server: &listenerServices{capabilities: caps, storage: &fakeStorageEvents{}}}
	off := &ClientListener{logger: testLog, server: &listenerServices{capabilities: caps}}
	for name, c := range map[string]struct {
		cl     *ClientListener
		client *clientdata.Client
		want   int
	}{
		"old client":            {on, storageClient(t, 0), 0},
		"no client":             {on, nil, 0},
		"new client, no server": {off, storageClient(t, 1), 0},
		"new client":            {on, storageClient(t, 1), storage.Version},
	} {
		b, err := c.cl.capabilitiesPayloadFor(c.client)
		require.NoError(t, err, name)
		if c.want == 0 {
			assert.Equal(t, string(before), string(b), name)
			continue
		}
		var got models.Capabilities
		require.NoError(t, json.Unmarshal(b, &got))
		assert.Equal(t, c.want, got.StorageVersion, name)
		assert.Equal(t, 1, got.MonitoringVersion, name)
	}
	assert.Equal(t, 0, caps.StorageVersion, "the shared capabilities are not changed")
}

// Storage events reach cloud storage only from clients that take it.
func TestStorageEventsOnlyFromClientsThatTakeIt(t *testing.T) {
	ev := &fakeStorageEvents{}
	cl := &ClientListener{logger: testLog, server: &listenerServices{storage: ev}}
	old, cur := storageClient(t, 0), storageClient(t, 1)

	cl.storageConnected(old)
	cl.storageConnected(cur)
	(&ClientListener{logger: testLog, server: &listenerServices{}}).storageConnected(cur)
	assert.Eventually(t, func() bool {
		ev.mu.Lock()
		defer ev.mu.Unlock()
		return len(ev.connected) == 1
	}, 2e9, 1e7)
	assert.False(t, cl.takesStorage(old))
	assert.True(t, cl.takesStorage(cur))

	rep, _ := json.Marshal(storage.Report{Copies: []storage.CopyStatus{{ID: "k1", State: storage.StateWaiting}}})
	require.NoError(t, cl.storageEvent(cur, storage.StatusRequest, rep))
	require.NoError(t, cl.storageEvent(cur, storage.SecretsRequest, []byte(`{"reason":"start"}`)))
	require.Error(t, cl.storageEvent(cur, storage.StatusRequest, []byte("not json")))

	ev.mu.Lock()
	defer ev.mu.Unlock()
	require.Len(t, ev.reports, 1)
	assert.Equal(t, "k1", ev.reports[0].Copies[0].ID)
	require.Len(t, ev.secrets, 1)
	assert.Equal(t, []string{"c1"}, ev.connected)
}
