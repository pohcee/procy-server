package tunnelactivity

import (
	"encoding/json"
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
