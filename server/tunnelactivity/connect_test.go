package tunnelactivity

import (
	"context"
	"encoding/json"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConnectionPersonAndEncryption(t *testing.T) {
	b, err := json.Marshal(Connection{Protocol: ProtocolConnect, Username: "u", Encryption: EncryptionDevice})
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	assert.Equal(t, "connect", m["protocol"])
	assert.Equal(t, "u", m["username"])
	assert.Equal(t, "device", m["encryption"])

	// a connection written before has neither
	var old Connection
	require.NoError(t, json.Unmarshal([]byte(`{"key":"k","protocol":"tcp","local_port":20001}`), &old))
	assert.Equal(t, "", old.Username)
	assert.Equal(t, "", old.Encryption)
}

func TestPersonConnectionRecorded(t *testing.T) {
	w := &fakeWriter{}
	r, _ := newTestRecorder(w, Options{})
	tun := r.Tunnel(Target{TenantID: "org-a", ClientID: "c1", Protocol: ProtocolConnect, Scheme: "ssh",
		Remote: "127.0.0.1:22", Username: "jason", Encryption: EncryptionDevice})
	c := tun.OpenKey(net.ParseIP("203.0.113.7"), 51000, "conn-1")
	assert.Equal(t, "conn-1", c.Key())
	c.Close(10, 20)
	r.Flush(context.Background(), true)
	all := w.all()
	require.NotEmpty(t, all)
	for _, got := range all {
		assert.Equal(t, "conn-1", got.Key)
		assert.Equal(t, "jason", got.Username)
		assert.Equal(t, EncryptionDevice, got.Encryption)
		assert.Equal(t, ProtocolConnect, got.Protocol)
		assert.Equal(t, 0, got.LocalPort)
	}

	// without a key, one is made
	assert.NotEmpty(t, tun.OpenKey(net.ParseIP("203.0.113.7"), 1, "").Key())
}
