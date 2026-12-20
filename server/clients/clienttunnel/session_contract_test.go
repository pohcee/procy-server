package clienttunnel

import (
	"encoding/json"
	"io"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The JSON of a session request and of a session passes between nodes (the peer path and its Procy-Session header).
func TestSessionJSON(t *testing.T) {
	b, err := json.Marshal(SessionRequest{
		StreamRequest: StreamRequest{Host: "127.0.0.1", Port: 22, Scheme: "ssh", SourceIP: "192.0.2.1", SourcePort: 5000},
		Username:      "u", PersonKey: "SHA256:k", EndToEnd: true, ConnectionID: "c",
	})
	require.NoError(t, err)
	assert.JSONEq(t, `{"host":"127.0.0.1","port":22,"scheme":"ssh","source_ip":"192.0.2.1","source_port":5000,
		"username":"u","person_key":"SHA256:k","end_to_end":true,"connection_id":"c"}`, string(b))

	// a request of a node that knows only streams is a session request without a person key: plain only
	var req SessionRequest
	require.NoError(t, json.Unmarshal([]byte(`{"host":"127.0.0.1","port":22,"scheme":"ssh"}`), &req))
	assert.Equal(t, "", req.PersonKey)
	assert.False(t, req.EndToEnd)

	a, c := net.Pipe()
	defer a.Close()
	defer c.Close()
	var rwc io.ReadWriteCloser = a
	b, err = json.Marshal(Session{ReadWriteCloser: rwc, Encrypted: true, DeviceKey: "SHA256:d"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"encrypted":true,"device_key":"SHA256:d","reason":""}`, string(b))
}
