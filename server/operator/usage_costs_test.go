package operator

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/metering"
)

// The summary prices each organization at the configured rates, says which rates it used and lists the fixed costs
// apart. A part without a rate has no cost, rather than 0.
func TestUsageSummaryCosts(t *testing.T) {
	withNow(t, t0)
	rate := func(v float64) *float64 { return &v }
	const g = int64(1) << 30
	svc := &fakeService{orgs: []OrganizationDetail{{Organization: Organization{ID: "a", Name: "A"}}, {Organization: Organization{ID: "b", Name: "B"}}}}
	u := &fakeUsage{rows: []metering.TenantRow{
		{Tenant: "a", Metric: "tunnel_bytes_to_user", Value: 10 * g},
		{Tenant: "a", Metric: "stream_bytes_to_user", Value: 4 * g},
		{Tenant: "a", Metric: "api_bytes_out", Value: 4 * g},
		{Tenant: "a", Metric: "recording_terminal_bytes", Value: 2 * g},
		{Tenant: "b", Metric: "recording_desktop_bytes", Value: 5 * g},
	}}
	r := newConsoleRouter(Options{Service: svc, Usage: u, Costs: NewCosts(rate(0.1), rate(0.2), nil,
		map[string]float64{"servers": 26, "load_balancer": 18})})
	var out struct {
		Data UsageSummary `json:"data"`
	}
	require.Equal(t, http.StatusOK, getJSON(t, r, "/operator/usage?month=2026-11", &out))
	s := out.Data
	assert.Equal(t, rate(0.1), s.Rates.EgressPerGiB)
	assert.Equal(t, rate(0.2), s.Rates.DatabasePerGiBMonth)
	assert.Nil(t, s.Rates.ObjectPerGiBMonth)
	assert.Equal(t, []metering.FixedCost{{Name: "load_balancer", MonthlyUSD: 18}, {Name: "servers", MonthlyUSD: 26}}, s.FixedCosts)
	by := map[string]OrganizationUsage{}
	for _, o := range s.Organizations {
		by[o.ID] = o
	}
	a := by["a"]
	assert.EqualValues(t, 10*g, a.Totals.EgressBytes, "the stream's 4 GiB once")
	require.NotNil(t, a.Cost.Total)
	assert.InDelta(t, 1.0, *a.Cost.Egress, 1e-9)
	assert.InDelta(t, 0.4, *a.Cost.Database, 1e-9)
	assert.InDelta(t, 0, *a.Cost.Object, 1e-9, "no desktop recordings: nothing, whatever the rate")
	assert.InDelta(t, 1.4, *a.Cost.Total, 1e-9)
	b := by["b"]
	assert.Nil(t, b.Cost.Object, "desktop recordings, but no rate")
	assert.Nil(t, b.Cost.Total)

	// without rates or fixed costs: lists that are empty, not missing
	r = newConsoleRouter(Options{Service: svc, Usage: u})
	var raw map[string]map[string]any
	require.Equal(t, http.StatusOK, getJSON(t, r, "/operator/usage?month=2026-11", &raw))
	assert.Equal(t, []any{}, raw["data"]["fixed_costs"])
	assert.Equal(t, map[string]any{"egress_per_gib": nil, "database_per_gib_month": nil, "object_per_gib_month": nil}, raw["data"]["rates"])
}

// The costs exist only in the operator API: an administrator of an organization gets nothing of it.
func TestUsageCostsOnlyForOperators(t *testing.T) {
	for _, who := range []testUser{orgAdmin, systemViewer} {
		r := newRouter(&fakeService{}, who)
		for _, p := range []string{"/operator/usage", "/operator/usage?month=2026-11", "/operator/organizations/acme/usage"} {
			code, out := do(t, r, http.MethodGet, p, "")
			assert.Contains(t, []int{http.StatusNotFound, http.StatusForbidden}, code, "%s: %s", p, out["_raw"])
			assert.NotContains(t, out["_raw"], "rates")
			assert.NotContains(t, out["_raw"], "cost")
		}
	}
}
