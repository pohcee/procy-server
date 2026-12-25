package chserver

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/features"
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

type withOperators struct{ features.Store }

func (withOperators) HasOperators(context.Context) (bool, error) { return true, nil }

// On a server with operators, an organization's members see its features, and only administrators its requests.
func TestFeatureRequestsAdminsOnly(t *testing.T) {
	a := newCredentialsAPI(t)
	a.al.features = features.New(features.Options{Store: withOperators{a.repos.Features}, MultiTenant: true})
	code, body := a.do("root", http.MethodPost, "/features/procy_storage/requests", map[string]any{"message": "please"})
	require.Equal(t, http.StatusCreated, code, body)
	get := func(user string) featureView {
		code, body := a.do(user, http.MethodGet, "/features", nil)
		require.Equal(t, http.StatusOK, code, body)
		var out struct {
			Data []featureView `json:"data"`
		}
		require.NoError(t, json.Unmarshal([]byte(body), &out))
		require.Equal(t, "procy_storage", out.Data[0].Key)
		return out.Data[0]
	}
	f := get("root")
	assert.True(t, f.OperatorControlled)
	assert.False(t, f.Enabled)
	require.NotNil(t, f.Request)
	assert.Equal(t, "please", f.Request.Message)
	f = get("tunnels")
	assert.True(t, f.OperatorControlled)
	assert.Nil(t, f.Request, "not an administrator")
}

// While desktop recordings are off on a server with operators, desktops' recording can't be turned on and recorded
// desktops can't be chosen for approvals (desktopUnavailable); turned on, the feature no longer stands in the way.
func TestDesktopRecordingsFeatureGatesApprovals(t *testing.T) {
	a := newCredentialsAPI(t)
	ctx := storageTestCtx()
	code, why := a.al.desktopFeatureOff(ctx)
	assert.Empty(t, code, "standalone: %s", why)

	a.al.features = features.New(features.Options{Store: withOperators{a.repos.Features}, MultiTenant: true})
	code, why = a.al.desktopFeatureOff(ctx)
	assert.Equal(t, ErrCodeFeatureOff, code)
	assert.Contains(t, why, "Procy's operators")
	require.NoError(t, a.al.features.Set(ctx, "default", features.DesktopRecordings, true, nil, "op"))
	code, _ = a.al.desktopFeatureOff(ctx)
	assert.Empty(t, code)
}
