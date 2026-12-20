package operator

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/tunnelactivity"
)

// The plain fake has no tunnel activity (and doesn't record the overview's reads of it).
func (f *fakeService) TunnelConnections(context.Context, TunnelQuery) ([]TunnelConnection, int64, error) {
	return nil, 0, f.err
}

func (f *fakeService) TunnelSummary(context.Context, time.Time, time.Time) (*TunnelSummary, error) {
	return &TunnelSummary{}, f.err
}

func (f *fakeService) TunnelCrossOrg(context.Context, time.Time) ([]CrossOrgSource, error) {
	return nil, f.err
}

func (f *fakeService) OpenTunnels(context.Context) ([]OpenTunnel, error) { return nil, f.err }

// tunnelsFake is a Service with fixed tunnel activity (the rest as fakeService).
type tunnelsFake struct {
	fakeService
	conns     []TunnelConnection
	total     int64
	q         TunnelQuery
	from, to  time.Time
	summary   *TunnelSummary
	crossOrg  []CrossOrgSource
	open      []OpenTunnel
	tunnelErr error
}

func (f *tunnelsFake) TunnelConnections(_ context.Context, q TunnelQuery) ([]TunnelConnection, int64, error) {
	f.calls = append(f.calls, "tunnel connections")
	f.q = q
	return f.conns, f.total, f.tunnelErr
}

func (f *tunnelsFake) TunnelSummary(_ context.Context, from, to time.Time) (*TunnelSummary, error) {
	f.calls = append(f.calls, "tunnel summary")
	f.from, f.to = from, to
	if f.summary == nil {
		return &TunnelSummary{}, f.tunnelErr
	}
	return f.summary, f.tunnelErr
}

func (f *tunnelsFake) TunnelCrossOrg(_ context.Context, from time.Time) ([]CrossOrgSource, error) {
	f.calls = append(f.calls, "cross org")
	f.from = from
	return f.crossOrg, f.tunnelErr
}

func (f *tunnelsFake) OpenTunnels(context.Context) ([]OpenTunnel, error) {
	f.calls = append(f.calls, "open tunnels")
	return f.open, f.tunnelErr
}

var tunnelPaths = []string{"/operator/tunnel-activity", "/operator/tunnel-activity/summary",
	"/operator/tunnel-activity/cross-org", "/operator/tunnel-activity/open-tunnels"}

func TestTunnelRoutesOnlyForOperators(t *testing.T) {
	for _, who := range []testUser{orgAdmin, systemViewer} {
		f := &tunnelsFake{}
		r := newRouter(f, who)
		for _, p := range tunnelPaths {
			code, out := do(t, r, http.MethodGet, p, "")
			assert.Contains(t, []int{http.StatusNotFound, http.StatusForbidden}, code, "%s as %s: %s", p, who.user.Username, out["_raw"])
		}
		assert.Empty(t, f.calls)
	}
}

func TestTunnelConnectionsRoute(t *testing.T) {
	yes := true
	f := &tunnelsFake{total: 42, conns: []TunnelConnection{{Org: "a", OrgName: "A", Row: tunnelactivity.Row{
		ID: "k1", ClientID: "c1", ClientName: "Web", TunnelID: "1", NodeID: "n1", Protocol: "tcp", Scheme: "ssh",
		LocalPort: 20005, Remote: "127.0.0.1:22", SourceIP: "203.0.113.7", SourcePort: 51234, Status: "allowed",
		Attempts: 1, StartedAt: t0, State: "active", SourceFamiliar: &yes, Username: "jason", Encryption: "device"}}}}
	r := newRouter(f, operatorUser)
	code, out := do(t, r, http.MethodGet, "/operator/tunnel-activity?org=a&node=n1&client_id=c1&status=allowed,failed&state=lost&source_ip=2001:DB8::7&username=jason&limit=10&offset=5", "")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, TunnelQuery{Org: "a", Node: "n1", ClientID: "c1", Status: []string{"allowed", "failed"}, State: "lost",
		SourceIP: "2001:db8::7", Username: "jason", Limit: 10, Offset: 5}, f.q)
	assert.JSONEq(t, `{"data": [{"org": "a", "org_name": "A", "id": "k1", "client_id": "c1", "client_name": "Web",
		"tunnel_id": "1", "node_id": "n1", "protocol": "tcp", "scheme": "ssh", "local_port": 20005, "remote": "127.0.0.1:22",
		"source_ip": "203.0.113.7", "source_port": 51234, "status": "allowed", "reason": "", "attempts": 1,
		"started_at": "2026-11-25T15:30:00Z", "ended_at": null, "state": "active", "bytes_to_device": 0, "bytes_to_user": 0,
		"source_familiar": true, "username": "jason", "encryption": "device"}], "meta": {"count": 42}}`, out["_raw"].(string))

	code, _ = do(t, r, http.MethodGet, "/operator/tunnel-activity", "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, TunnelQuery{Limit: 50}, f.q)

	for _, bad := range []string{"status=open", "state=gone", "source_ip=x", "limit=0", "limit=501", "offset=-1", "limit=x"} {
		code, out = do(t, r, http.MethodGet, "/operator/tunnel-activity?"+bad, "")
		assert.Equal(t, http.StatusBadRequest, code, "%s: %s", bad, out["_raw"])
	}

	f.conns = nil
	code, out = do(t, r, http.MethodGet, "/operator/tunnel-activity", "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []any{}, out["data"])
}

func TestTunnelSummaryRoute(t *testing.T) {
	withNow(t, t0)
	f := &tunnelsFake{}
	r := newRouter(f, operatorUser)
	code, out := do(t, r, http.MethodGet, "/operator/tunnel-activity/summary", "")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, t0.Add(-7*24*time.Hour), f.from)
	assert.Equal(t, t0, f.to)
	assert.JSONEq(t, `{"data": {"days": 7, "totals": {"allowed": 0, "denied": 0, "denied_attempts": 0, "failed": 0, "active": 0,
		"distinct_sources": 0}, "organizations": [], "nodes": [], "cross_org_signals": 0, "open_tunnels": 0}}`, out["_raw"].(string))

	code, _ = do(t, r, http.MethodGet, "/operator/tunnel-activity/summary?days=30", "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, t0.Add(-30*24*time.Hour), f.from)
	for _, bad := range []string{"days=0", "days=31", "days=x"} {
		code, _ = do(t, r, http.MethodGet, "/operator/tunnel-activity/summary?"+bad, "")
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
}

func TestTunnelCrossOrgAndOpenRoutes(t *testing.T) {
	withNow(t, t0)
	f := &tunnelsFake{
		crossOrg: []CrossOrgSource{{Org: "a", OrgName: "A", SourceIP: "203.0.113.7", Connections: 3, FirstAt: t0, LastAt: t0,
			TunnelIDs: []string{"1"}, ClientIDs: []string{"c1"}, OtherOrgs: []TunnelOrgRef{{Org: "_system", OrgName: "Operators"}}}},
		open: []OpenTunnel{{Org: "a", OrgName: "A", ClientID: "c1", ClientName: "Web", TunnelID: "1", NodeID: "n1",
			LocalPort: 20005, Remote: "127.0.0.1:22", Scheme: "ssh", Protocol: "tcp"}},
	}
	r := newRouter(f, operatorUser)
	code, out := do(t, r, http.MethodGet, "/operator/tunnel-activity/cross-org", "")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, t0.Add(-30*24*time.Hour), f.from)
	assert.JSONEq(t, `{"data": [{"org": "a", "org_name": "A", "source_ip": "203.0.113.7", "connections": 3,
		"first_at": "2026-11-25T15:30:00Z", "last_at": "2026-11-25T15:30:00Z", "tunnel_ids": ["1"], "client_ids": ["c1"],
		"other_orgs": [{"org": "_system", "org_name": "Operators"}]}]}`, out["_raw"].(string))
	code, _ = do(t, r, http.MethodGet, "/operator/tunnel-activity/cross-org?days=31", "")
	assert.Equal(t, http.StatusBadRequest, code)

	code, out = do(t, r, http.MethodGet, "/operator/tunnel-activity/open-tunnels", "")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.JSONEq(t, `{"data": [{"org": "a", "org_name": "A", "client_id": "c1", "client_name": "Web", "tunnel_id": "1",
		"node_id": "n1", "local_port": 20005, "remote": "127.0.0.1:22", "scheme": "ssh", "protocol": "tcp"}]}`, out["_raw"].(string))

	f.crossOrg, f.open = nil, nil
	for _, p := range tunnelPaths[2:] {
		code, out = do(t, r, http.MethodGet, p, "")
		require.Equal(t, http.StatusOK, code)
		assert.Equal(t, []any{}, out["data"], p)
	}
}

func TestOverviewTunnelAttention(t *testing.T) {
	withNow(t, t0)
	f := &tunnelsFake{
		crossOrg: []CrossOrgSource{{Org: "a"}, {Org: "b"}},
		open:     []OpenTunnel{{Org: "a"}},
	}
	f.orgs = []OrganizationDetail{{Organization: Organization{ID: "a", Name: "A", Status: StatusActive, DeviceCount: 10, DeviceLimit: ip(10)}}}
	r := newConsoleRouter(Options{Service: f})
	var out map[string]map[string]any
	require.Equal(t, http.StatusOK, getJSON(t, r, "/operator/overview", &out))
	assert.Equal(t, []any{
		map[string]any{"kind": "device_limit", "severity": "critical", "organization": map[string]any{"id": "a", "name": "A"},
			"message": "10 of 10 devices", "value": 10.0, "limit": 10.0},
		map[string]any{"kind": "cross_org_sources", "severity": "warning",
			"message": "2 addresses used an organization's tunnels after signing in only to other organizations (30 days)", "value": 2.0},
		map[string]any{"kind": "open_tunnels", "severity": "warning", "message": "1 tunnel is open to any address (no ACL)", "value": 1.0},
	}, out["data"]["attention"])
	assert.Equal(t, t0.Add(-30*24*time.Hour), f.from)

	// a failing check leaves the overview as it is
	f.tunnelErr = errors.New("boom")
	require.Equal(t, http.StatusOK, getJSON(t, r, "/operator/overview", &out))
	assert.Len(t, out["data"]["attention"], 1)
}
