package pgserver

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A node serves credentials of devices and preferences of users, each organization its own.
func TestNodeCredentialsAndPreferences(t *testing.T) {
	d, h := moveFixture(t)
	addMovableClient(t, d, "a", "cr01", nil)
	tokA, tokB := h.loginTo(t, "alice", "a"), h.loginTo(t, "alice", "b")

	code, out := h.do(t, http.MethodGet, "/status", tokA, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, true, out["data"].(map[string]any)["capabilities"].(map[string]any)["credentials"])

	code, out = h.do(t, http.MethodPost, "/clients/cr01/credentials", tokA, map[string]string{"type": "ssh", "username": "deploy"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/clients/cr01/credentials", tokA, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Len(t, out["data"], 1)
	code, out = h.do(t, http.MethodGet, "/clients/cr01/ssh-username", tokA, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, map[string]any{"username": "deploy", "source": "credential"}, out["data"])
	code, _ = h.do(t, http.MethodGet, "/clients/cr01/credentials", tokB, nil)
	assert.Equal(t, http.StatusNotFound, code)

	code, out = h.do(t, http.MethodPut, "/me/preferences", tokA, map[string]string{"theme": "dark"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	for tok, want := range map[string]map[string]any{tokA: {"theme": "dark"}, tokB: {}} {
		code, out = h.do(t, http.MethodGet, "/me/preferences", tok, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		assert.Equal(t, want, out["data"])
	}
}
