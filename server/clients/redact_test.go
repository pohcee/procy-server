package clients

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/query"
)

func configWithCredential() *clientconfig.Config {
	cfg := &clientconfig.Config{}
	cfg.Client.Server = "https://connect.example.com"
	cfg.Client.Auth = "dev-1:SECRETMARK"
	cfg.Client.AuthUser = "dev-1"
	cfg.Client.AuthPass = "SECRETMARK"
	return cfg
}

// A record stored before the server redacted configurations still holds the credential: it never goes out.
func TestStoredConfigurationIsRedactedOnRead(t *testing.T) {
	details, err := json.Marshal(map[string]any{"name": "one", "client_configuration": configWithCredential()})
	require.NoError(t, err)
	require.Contains(t, string(details), "SECRETMARK")

	c, err := DecodeStoredClient(StoredClient{ID: "c1", ClientAuthID: "dev-1", Details: string(details)}, testLog)
	require.NoError(t, err)
	require.NotNil(t, c.ClientConfiguration)
	assert.Empty(t, c.ClientConfiguration.Client.Auth)
	assert.Empty(t, c.ClientConfiguration.Client.AuthPass)
	assert.Equal(t, "https://connect.example.com", c.ClientConfiguration.Client.Server)
}

func TestConfigurationIsRedactedOnWrite(t *testing.T) {
	c := &clientdata.Client{ID: "c1", ClientConfiguration: configWithCredential()}
	s, err := EncodeStoredClient(c)
	require.NoError(t, err)
	assert.NotContains(t, s.Details, "SECRETMARK")
	assert.Contains(t, s.Details, "connect.example.com")
}

func TestClientPayloadHasNoCredential(t *testing.T) {
	c := &clientdata.Client{ID: "c1", ClientConfiguration: configWithCredential()}
	for _, fields := range [][]query.FieldsOption{nil, {{Resource: "clients", Fields: []string{"id", "client_configuration"}}}} {
		p := ConvertToClientPayload(clientdata.NewCalculatedClient(c, nil, clientdata.Connected), fields)
		b, err := json.Marshal(p)
		require.NoError(t, err)
		assert.NotContains(t, string(b), "SECRETMARK")
		assert.Contains(t, string(b), "connect.example.com")
	}
}
