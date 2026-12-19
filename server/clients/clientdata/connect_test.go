package clientdata

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
)

func TestConnectFieldsFromConnRequest(t *testing.T) {
	ctx := context.Background()
	key := "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"

	c := NewClientFromConnRequest(ctx, nil, "a", "c", &chshare.ConnectionRequest{ConnectVersion: 1, DeviceKey: key}, "", "", nil, nil)
	assert.Equal(t, 1, c.ConnectVersion)
	assert.Equal(t, key, c.DeviceKey)

	// the same device reconnecting with a client that can't (an older one again, or an unreadable key) loses both
	c = NewClientFromConnRequest(ctx, c, "a", "c", &chshare.ConnectionRequest{}, "", "", nil, nil)
	assert.Equal(t, 0, c.ConnectVersion)
	assert.Equal(t, "", c.DeviceKey)
}

func TestConnectFieldsInDetails(t *testing.T) {
	// details stored before this version have neither field
	var old Client
	require.NoError(t, json.Unmarshal([]byte(`{"id":"c","name":"n","version":"0.30.3"}`), &old))
	assert.Equal(t, 0, old.ConnectVersion)
	assert.Equal(t, "", old.DeviceKey)

	b, err := json.Marshal(&Client{ID: "c", ConnectVersion: 1, DeviceKey: "SHA256:x"})
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	assert.EqualValues(t, 1, m["connect_version"])
	assert.Equal(t, "SHA256:x", m["device_key"])
}
