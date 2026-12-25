package chserver

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A standalone server has every feature on, never operator-controlled, and nothing to ask for.
func TestFeaturesStandaloneAPI(t *testing.T) {
	a := newCredentialsAPI(t)
	require.NotNil(t, a.al.features)
	code, body := a.do("tunnels", http.MethodGet, "/features", nil)
	require.Equal(t, http.StatusOK, code, body)
	var out struct {
		Data []featureView `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &out))
	require.Len(t, out.Data, 2)
	for _, f := range out.Data {
		assert.True(t, f.Enabled, f.Key)
		assert.False(t, f.OperatorControlled, f.Key)
		assert.Nil(t, f.Request)
	}
	assert.Equal(t, "procy_storage", out.Data[0].Key)

	code, body = a.do("tunnels", http.MethodPost, "/features/procy_storage/requests", map[string]any{})
	assert.Equal(t, http.StatusForbidden, code, "administrators only: %s", body)
	code, body = a.do("root", http.MethodPost, "/features/procy_storage/requests", map[string]any{"message": "x"})
	assert.Equal(t, http.StatusConflict, code, body)
	assert.Contains(t, body, "not_operator_controlled")

	// desktop recordings are not gated here
	assert.NoError(t, a.al.desktopModeAllowed(storageTestCtx(), "required", ""))
}
