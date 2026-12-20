package clientdata

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
)

func TestDoorsVersionInClient(t *testing.T) {
	var old Client
	require.NoError(t, json.Unmarshal([]byte(`{"id":"c","name":"n","version":"0.30.3"}`), &old))
	assert.Equal(t, 0, old.DoorsVersion)

	b, err := json.Marshal(&Client{ID: "c"})
	require.NoError(t, err)
	assert.NotContains(t, string(b), "doors_version")

	b, err = json.Marshal(&Client{ID: "c", DoorsVersion: 1})
	require.NoError(t, err)
	assert.Contains(t, string(b), `"doors_version":1`)
}

const doorsTestKey = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"

// DoorsVersion is copied on every connect: a reconnect with an older client clears it.
func TestDoorsVersionFromConnRequest(t *testing.T) {
	ctx := context.Background()
	c := NewClientFromConnRequest(ctx, nil, "a", "c", &chshare.ConnectionRequest{ConnectVersion: 1, DeviceKey: doorsTestKey, DoorsVersion: 1}, "", "", nil, nil)
	assert.Equal(t, 1, c.DoorsVersion)

	c = NewClientFromConnRequest(ctx, c, "a", "c", &chshare.ConnectionRequest{}, "", "", nil, nil)
	assert.Equal(t, 0, c.DoorsVersion)
}

// TakesDoors is true only for a client that said DoorsVersion >= 1, ConnectVersion >= 1 and gave a DeviceKey, and
// returns the connection it said so on.
func TestTakesDoors(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		req  chshare.ConnectionRequest
		want bool
	}{
		{"all three", chshare.ConnectionRequest{ConnectVersion: 1, DeviceKey: doorsTestKey, DoorsVersion: 1}, true},
		{"old client", chshare.ConnectionRequest{}, false},
		{"step 1 client", chshare.ConnectionRequest{ConnectVersion: 1, DeviceKey: doorsTestKey}, false},
		{"no key", chshare.ConnectionRequest{ConnectVersion: 1, DoorsVersion: 1}, false},
		{"no connect version", chshare.ConnectionRequest{DeviceKey: doorsTestKey, DoorsVersion: 1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.req
			c := NewClientFromConnRequest(ctx, nil, "a", "c", &req, "", "", nil, nil)
			_, ok := c.DoorsConnection()
			assert.Equal(t, tc.want, ok)
		})
	}
}
