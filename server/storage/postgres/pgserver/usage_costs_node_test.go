package pgserver

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The rates and costs of [metering] are for the platform operators only: organizations' administrators and their
// API tokens get none of it, not in their own usage report either.
func TestUsageCostsOnlyForOperators(t *testing.T) {
	h := startNodeWith(t, nodeSettings{extra: meteringOn + `  egress_cost_per_gib = 0.12
  database_cost_per_gib_month = 0.17
  [metering.fixed_monthly_costs]
    servers = 26
`})
	alice, op := h.login(t, "alice"), h.login(t, "op")

	code, out := h.do(t, http.MethodGet, "/operator/usage", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	d := data(t, out)
	assert.Equal(t, map[string]any{"egress_per_gib": 0.12, "database_per_gib_month": 0.17, "object_per_gib_month": nil}, d["rates"])
	assert.Equal(t, []any{map[string]any{"name": "servers", "monthly_usd": 26.0}}, d["fixed_costs"])
	orgs := d["organizations"].([]any)
	require.NotEmpty(t, orgs)
	for _, o := range orgs {
		assert.Contains(t, o.(map[string]any), "cost")
	}

	code, out = h.do(t, http.MethodPost, "/me/tokens", alice, map[string]string{"scope": "read+write", "name": "ci"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	apiToken := out["data"].(map[string]any)["token"].(string)
	for _, path := range []string{"/operator/usage", "/operator/usage?month=2026-11", "/operator/organizations/a/usage"} {
		code, out = h.do(t, http.MethodGet, path, alice, nil)
		assert.Equal(t, http.StatusNotFound, code, "%s: %s", path, out["_raw"])
		code, out = h.basic(t, http.MethodGet, path, "alice", apiToken)
		assert.Contains(t, []int{http.StatusNotFound, http.StatusForbidden, http.StatusUnauthorized}, code, "%s: %s", path, out["_raw"])
		assert.NotContains(t, out["_raw"], "rates")
	}
	for _, path := range []string{"/usage", "/usage?granularity=hour"} {
		code, out = h.do(t, http.MethodGet, path, alice, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		raw := out["_raw"].(string)
		code, out = h.basic(t, http.MethodGet, path, "alice", apiToken)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		raw += out["_raw"].(string)
		for _, s := range []string{"cost", "rates", "per_gib"} {
			assert.False(t, strings.Contains(raw, s), "%s: %q in an organization's usage report", path, s)
		}
	}
}
