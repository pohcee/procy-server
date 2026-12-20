package signup

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScrubRemovesSecretsAtEveryDepth(t *testing.T) {
	var v any
	require.NoError(t, json.Unmarshal([]byte(`{"id": "t1", "auth_password": "x", "further_options": {"auth_user": "u", "AuthPassword": "y",
		"nested": [{"api_token": "z", "keep": 1}]}, "client_secret": "s", "two_fa_send_to": "a@b.c"}`), &v))
	out, err := json.Marshal(scrub(v))
	require.NoError(t, err)
	assert.JSONEq(t, `{"id": "t1", "further_options": {"auth_user": "u", "nested": [{"keep": 1}]}, "two_fa_send_to": "a@b.c"}`, string(out))
}

// A device's stored configuration keeps its credential in records saved before the server redacted it: the export
// never holds it.
func TestScrubClientRedactsTheConfiguration(t *testing.T) {
	var v any
	require.NoError(t, json.Unmarshal([]byte(`{"id": "c1", "details": {"name": "one", "client_configuration": {"client":
		{"server": "https://connect.example.com", "auth": "dev-1:SECRETMARK", "auth_user": "dev-1", "auth_pass": "SECRETMARK",
		"proxy": "http://u:SECRETMARK@proxy.example.com"}, "connection": {"headers": ["Authorization: Bearer SECRETMARK"]}}}}`), &v))
	out, err := json.Marshal(scrubClient(scrub(v)))
	require.NoError(t, err)
	assert.NotContains(t, string(out), "SECRETMARK")
	assert.Contains(t, string(out), `"auth_user":"dev-1"`)
	assert.Contains(t, string(out), `"name":"one"`)
}
