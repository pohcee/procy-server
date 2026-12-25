package clientdata

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
)

func TestResumeVersionInClient(t *testing.T) {
	var old Client
	require.NoError(t, json.Unmarshal([]byte(`{"id":"c","name":"n","version":"0.38.0"}`), &old))
	assert.Equal(t, 0, old.ResumeVersion)

	b, err := json.Marshal(&Client{ID: "c"})
	require.NoError(t, err)
	assert.NotContains(t, string(b), "resume_version")

	b, err = json.Marshal(&Client{ID: "c", ResumeVersion: 1})
	require.NoError(t, err)
	assert.Contains(t, string(b), `"resume_version":1`)
}

// ResumeVersion is copied on every connect: a reconnect with an older client clears it. Only a client that said
// ResumeVersion, ConnectVersion and a DeviceKey on its connection takes anything of resuming.
func TestResumeConnection(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		req  chshare.ConnectionRequest
		want bool
	}{
		{"all three", chshare.ConnectionRequest{ConnectVersion: 1, DeviceKey: doorsTestKey, ResumeVersion: 1}, true},
		{"old client", chshare.ConnectionRequest{}, false},
		{"step 1 client", chshare.ConnectionRequest{ConnectVersion: 1, DeviceKey: doorsTestKey}, false},
		{"no key", chshare.ConnectionRequest{ConnectVersion: 1, ResumeVersion: 1}, false},
		{"no connect version", chshare.ConnectionRequest{DeviceKey: doorsTestKey, ResumeVersion: 1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.req
			c := NewClientFromConnRequest(ctx, nil, "a", "c", &req, "", "", nil, nil)
			_, ok := c.ResumeConnection()
			assert.Equal(t, tc.want, ok)
			_, _, _, rv := c.GetConnectionWithResume()
			assert.Equal(t, req.ResumeVersion, rv)
		})
	}
	c := NewClientFromConnRequest(ctx, nil, "a", "c", &chshare.ConnectionRequest{ConnectVersion: 1, DeviceKey: doorsTestKey, ResumeVersion: 1}, "", "", nil, nil)
	c = NewClientFromConnRequest(ctx, c, "a", "c", &chshare.ConnectionRequest{ConnectVersion: 1, DeviceKey: doorsTestKey}, "", "", nil, nil)
	assert.Equal(t, 0, c.ResumeVersion)
}
