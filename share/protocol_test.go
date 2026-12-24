package chshare

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/session"
)

// A connection request of a released client (0.30) has neither ConnectVersion nor DeviceKey: it decodes as before,
// with both zero, so that the server never sends that client a procy-connect channel.
func TestConnectionRequestOldJSON(t *testing.T) {
	b, err := os.ReadFile("testdata/connection_request_0.30.json")
	require.NoError(t, err)
	assert.NotContains(t, string(b), "ConnectVersion")
	assert.NotContains(t, string(b), "DeviceKey")

	c, err := DecodeConnectionRequest(b)
	require.NoError(t, err)
	assert.Equal(t, 0, c.ConnectVersion)
	assert.Equal(t, "", c.DeviceKey)
	// the rest of the request is read as before
	assert.Equal(t, "6b1c0a4e-3f7d-4c55-9a1e-2f8d7c3b9e10", c.ID)
	assert.Equal(t, "example-device", c.Name)
	assert.Equal(t, "0.30.3", c.Version)
	require.Len(t, c.Remotes, 1)
	assert.Equal(t, "3389", c.Remotes[0].RemotePort)
	assert.NotNil(t, c.ClientConfiguration)

	// a new client's request keeps both fields
	c.ConnectVersion = session.Version
	c.DeviceKey = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"
	b, err = EncodeConnectionRequest(c)
	require.NoError(t, err)
	got, err := DecodeConnectionRequest(b)
	require.NoError(t, err)
	assert.Equal(t, session.Version, got.ConnectVersion)
	assert.Equal(t, c.DeviceKey, got.DeviceKey)
	assert.Equal(t, c, got)
}

// Released clients (0.30, and openrport 0.9.14, the oldest still installed) say nothing about what they refuse: their
// requests decode with Refuses nil, which means they accept everything, as before. A client that refuses nothing
// encodes its request without the field, as before.
func TestConnectionRequestWithoutRefuses(t *testing.T) {
	for _, f := range []string{"testdata/connection_request_0.30.json", "testdata/connection_request_openrport_0.9.14.json"} {
		t.Run(f, func(t *testing.T) {
			b, err := os.ReadFile(f)
			require.NoError(t, err)
			assert.NotContains(t, string(b), "Refuses")

			c, err := DecodeConnectionRequest(b)
			require.NoError(t, err)
			assert.Nil(t, c.Refuses)
			assert.NotEmpty(t, c.ID)
			assert.NotNil(t, c.ClientConfiguration)

			out, err := EncodeConnectionRequest(c)
			require.NoError(t, err)
			assert.NotContains(t, string(out), "Refuses")
		})
	}

	c := &ConnectionRequest{ID: "c", Refuses: []string{RefuseServer, RefusePeople}}
	b, err := EncodeConnectionRequest(c)
	require.NoError(t, err)
	got, err := DecodeConnectionRequest(b)
	require.NoError(t, err)
	assert.Equal(t, []string{"server", "people"}, got.Refuses)
	assert.Equal(t, "procy-refused:", RefusedPrefix)
}

// Released clients and step 1's say nothing about doors: their requests decode with DoorsVersion 0, so the server
// never sends them anything of doors. A new client without [doors] encodes exactly step 1's bytes: no DoorsVersion,
// and no doors key in its configuration.
func TestConnectionRequestNoDoors(t *testing.T) {
	for _, f := range []string{
		"testdata/connection_request_0.30.json",
		"testdata/connection_request_openrport_0.9.14.json",
		"testdata/connection_request_step1.json",
	} {
		t.Run(f, func(t *testing.T) {
			b, err := os.ReadFile(f)
			require.NoError(t, err)
			c, err := DecodeConnectionRequest(b)
			require.NoError(t, err)
			assert.Equal(t, 0, c.DoorsVersion)
			require.NotNil(t, c.ClientConfiguration)
			assert.Empty(t, c.ClientConfiguration.Doors.Entry)
			assert.Empty(t, c.ClientConfiguration.Doors.Exit)
		})
	}

	step1, err := os.ReadFile("testdata/connection_request_step1.json")
	require.NoError(t, err)
	c, err := DecodeConnectionRequest(step1)
	require.NoError(t, err)
	out, err := EncodeConnectionRequest(c)
	require.NoError(t, err)
	assert.Equal(t, string(step1), string(out))
	assert.NotContains(t, string(out), "DoorsVersion")
	assert.NotContains(t, string(out), `"doors"`)
	assert.NotContains(t, string(out), "ResumeVersion")

	// a client with doors says so
	c.DoorsVersion = 1
	c.ClientConfiguration.Doors.Enabled = true
	out, err = EncodeConnectionRequest(c)
	require.NoError(t, err)
	got, err := DecodeConnectionRequest(out)
	require.NoError(t, err)
	assert.Equal(t, 1, got.DoorsVersion)
	assert.True(t, got.ClientConfiguration.Doors.Enabled)
}

// Released clients say nothing about resuming: ResumeVersion 0. A client that holds streams says so, and the field
// is omitted when 0, so a client without it sends the request of before.
func TestConnectionRequestResume(t *testing.T) {
	for _, f := range []string{
		"testdata/connection_request_0.30.json",
		"testdata/connection_request_openrport_0.9.14.json",
		"testdata/connection_request_step1.json",
	} {
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		c, err := DecodeConnectionRequest(b)
		require.NoError(t, err)
		assert.Equal(t, 0, c.ResumeVersion, f)
	}
	c := &ConnectionRequest{ID: "c", ConnectVersion: 1, ResumeVersion: 1}
	out, err := EncodeConnectionRequest(c)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"ResumeVersion":1`)
	got, err := DecodeConnectionRequest(out)
	require.NoError(t, err)
	assert.Equal(t, 1, got.ResumeVersion)
}

// A client without resuming sends the request of before, byte for byte, and old requests decode without it
// (share/session/PROTOCOL.md, section 10).
func TestConnectionRequestNoResume(t *testing.T) {
	for _, f := range []string{
		"testdata/connection_request_0.30.json",
		"testdata/connection_request_openrport_0.9.14.json",
		"testdata/connection_request_step1.json",
	} {
		t.Run(f, func(t *testing.T) {
			b, err := os.ReadFile(f)
			require.NoError(t, err)
			c, err := DecodeConnectionRequest(b)
			require.NoError(t, err)
			assert.Equal(t, 0, c.ResumeVersion)
		})
	}

	step1, err := os.ReadFile("testdata/connection_request_step1.json")
	require.NoError(t, err)
	c, err := DecodeConnectionRequest(step1)
	require.NoError(t, err)
	out, err := EncodeConnectionRequest(c)
	require.NoError(t, err)
	assert.Equal(t, string(step1), string(out))
	assert.NotContains(t, string(out), "ResumeVersion")

	// a client that holds streams says so
	c.ResumeVersion = 1
	out, err = EncodeConnectionRequest(c)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"ResumeVersion":1`)
	got, err := DecodeConnectionRequest(out)
	require.NoError(t, err)
	assert.Equal(t, 1, got.ResumeVersion)
}
