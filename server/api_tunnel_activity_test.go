package chserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/tenant"
)

type fakeTunnelActivity struct {
	tenants []tenant.ID
	filter  tunnelactivity.Filter
	since   time.Time
}

func (f *fakeTunnelActivity) List(ctx context.Context, fl tunnelactivity.Filter) ([]tunnelactivity.Entry, int64, error) {
	tid, _ := tenant.FromContext(ctx)
	f.tenants = append(f.tenants, tid)
	f.filter = fl
	yes := true
	started := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	return []tunnelactivity.Entry{{
		Connection: tunnelactivity.Connection{Key: "k1", TenantID: tid, NodeID: "n1", ClientID: "c1", TunnelID: "1",
			Protocol: tunnelactivity.ProtocolTCP, Scheme: "ssh", LocalPort: 20005, Remote: "127.0.0.1:22",
			SourceIP: "203.0.113.7", SourcePort: 51234, Status: tunnelactivity.StatusAllowed, Attempts: 1, StartedAt: started,
			Username: "jason", Encryption: tunnelactivity.EncryptionDevice},
		State: tunnelactivity.StateActive, ClientName: "Web", SourceFamiliar: &yes,
	}}, 123, nil
}

func (f *fakeTunnelActivity) Summary(ctx context.Context, since time.Time) (tunnelactivity.Summary, error) {
	tid, _ := tenant.FromContext(ctx)
	f.tenants = append(f.tenants, tid)
	f.since = since
	return tunnelactivity.Summary{Since: since, Allowed: 2, ByNode: []tunnelactivity.NodeCount{{NodeID: "n1", Allowed: 2}}}, nil
}

func (f *fakeTunnelActivity) Values(ctx context.Context) (tunnelactivity.Values, error) {
	tid, _ := tenant.FromContext(ctx)
	f.tenants = append(f.tenants, tid)
	return tunnelactivity.Values{Usernames: []string{"jason"}}.Cut(), nil
}

func tunnelActivityRequest(t *testing.T, h http.HandlerFunc, url string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, url, nil).WithContext(tenant.WithID(context.Background(), "a")))
	return rec
}

func TestTunnelActivityList(t *testing.T) {
	f := &fakeTunnelActivity{}
	al := newStatusTestListener(&chconfig.Config{}, nil)
	al.tunnelActivity = f
	rec := tunnelActivityRequest(t, al.handleListTunnelActivity,
		"/api/v1/tunnel-activity?filter[client_id]=c1&filter[status]=allowed,denied&filter[state]=active&filter[source_ip]=::ffff:203.0.113.7"+
			"&filter[since]=2026-11-27T00:00:00Z&filter[username]=jason&page[limit]=10&page[offset]=20&filter[tenant_id]=b")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []tenant.ID{"a"}, f.tenants, "the request's tenant only")
	assert.Equal(t, "c1", f.filter.ClientID)
	assert.Equal(t, []tunnelactivity.Status{"allowed", "denied"}, f.filter.Status)
	assert.Equal(t, tunnelactivity.StateActive, f.filter.State)
	assert.Equal(t, "203.0.113.7", f.filter.SourceIP)
	assert.Equal(t, time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC), f.filter.Since.UTC())
	assert.Equal(t, 10, f.filter.Limit)
	assert.Equal(t, 20, f.filter.Offset)
	assert.Equal(t, "jason", f.filter.Username)
	assert.JSONEq(t, `{"data": [{"id": "k1", "client_id": "c1", "client_name": "Web", "tunnel_id": "1", "node_id": "n1",
		"protocol": "tcp", "scheme": "ssh", "local_port": 20005, "remote": "127.0.0.1:22", "source_ip": "203.0.113.7",
		"source_port": 51234, "status": "allowed", "reason": "", "attempts": 1, "started_at": "2026-11-28T10:00:00Z",
		"ended_at": null, "state": "active", "bytes_to_device": 0, "bytes_to_user": 0, "source_familiar": true, "username": "jason",
		"encryption": "device"}],
		"meta": {"count": 123}}`, rec.Body.String())

	rec = tunnelActivityRequest(t, al.handleListTunnelActivity, "/api/v1/tunnel-activity")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, tunnelactivity.DefaultLimit, f.filter.Limit)
}

func TestTunnelActivityListRejectsBadParameters(t *testing.T) {
	al := newStatusTestListener(&chconfig.Config{}, nil)
	al.tunnelActivity = &fakeTunnelActivity{}
	for _, q := range []string{"filter[status]=open", "filter[state]=gone", "filter[since]=yesterday", "filter[until]=2026-11-27",
		"page[limit]=0", "page[limit]=501", "page[limit]=x", "page[offset]=-1", "filter[source_ip]=203.0.113.0/24"} {
		rec := tunnelActivityRequest(t, al.handleListTunnelActivity, "/api/v1/tunnel-activity?"+q)
		assert.Equal(t, http.StatusBadRequest, rec.Code, q)
	}
}

func TestTunnelActivitySummary(t *testing.T) {
	f := &fakeTunnelActivity{}
	al := newStatusTestListener(&chconfig.Config{}, nil)
	al.tunnelActivity = f
	before := time.Now()
	rec := tunnelActivityRequest(t, al.handleTunnelActivitySummary, "/api/v1/tunnel-activity/summary?hours=48")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.WithinDuration(t, before.Add(-48*time.Hour), f.since, 5*time.Second)
	var body struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	for _, k := range []string{"since", "allowed", "denied", "denied_attempts", "failed", "active", "distinct_sources", "unfamiliar_sources", "by_node"} {
		assert.Contains(t, body.Data, k)
	}
	assert.JSONEq(t, `[{"node_id": "n1", "allowed": 2, "denied": 0, "denied_attempts": 0, "failed": 0}]`, string(body.Data["by_node"]))
	assert.Equal(t, "null", string(body.Data["unfamiliar_sources"]))

	tunnelActivityRequest(t, al.handleTunnelActivitySummary, "/api/v1/tunnel-activity/summary")
	assert.WithinDuration(t, time.Now().Add(-24*time.Hour), f.since, 5*time.Second)
	for _, q := range []string{"hours=0", "hours=721", "hours=x"} {
		rec := tunnelActivityRequest(t, al.handleTunnelActivitySummary, "/api/v1/tunnel-activity/summary?"+q)
		assert.Equal(t, http.StatusBadRequest, rec.Code, q)
	}
}

func TestTunnelActivityValues(t *testing.T) {
	f := &fakeTunnelActivity{}
	al := newStatusTestListener(&chconfig.Config{}, nil)
	al.tunnelActivity = f
	rec := tunnelActivityRequest(t, al.handleTunnelActivityValues, "/api/v1/tunnel-activity/values")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []tenant.ID{"a"}, f.tenants)
	assert.JSONEq(t, `{"data": {"usernames": ["jason"], "source_ips": [], "node_ids": [], "truncated": false}}`, rec.Body.String())
}

// Without a reader (standalone until it records tunnel activity) there are no routes and no capability.
func TestNoTunnelActivityWithoutReader(t *testing.T) {
	al := &APIListener{
		insecureForTests: true,
		apiServices:      &apiServices{config: &chconfig.Config{API: chconfig.APIConfig{MaxRequestBytes: 1024 * 1024}}},
		Logger:           testLog,
	}
	al.initRouter()
	for _, p := range []string{"/api/v1/tunnel-activity", "/api/v1/tunnel-activity/summary", "/api/v1/tunnel-activity/values"} {
		w := httptest.NewRecorder()
		al.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		assert.Equal(t, http.StatusNotFound, w.Code, p)
	}
	data := getStatusData(t, newStatusTestListener(&chconfig.Config{}, nil))
	assert.NotContains(t, string(data["capabilities"]), "tunnel_activity")

	al2 := newStatusTestListener(&chconfig.Config{}, nil)
	al2.tunnelActivity = &fakeTunnelActivity{}
	assert.Contains(t, string(getStatusData(t, al2)["capabilities"]), `"tunnel_activity":true`)
}
