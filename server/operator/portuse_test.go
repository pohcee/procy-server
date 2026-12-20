package operator

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

type fakePortUse struct {
	calls int
	q     portuse.Query
	rows  []portuse.Row
	total int64
}

func (f *fakePortUse) List(_ context.Context, q portuse.Query) ([]portuse.Row, int64, error) {
	f.calls++
	f.q = q
	return f.rows, f.total, nil
}

func newPortUseRouter(pu portuse.Reader, who testUser) *mux.Router {
	log := logger.NewLogger("test", logger.LogOutput{File: nil}, logger.LogLevelError)
	h := NewHandler(Options{
		Service:     &fakeService{},
		PortUse:     pu,
		CurrentUser: func(context.Context) (*users.User, error) { return who.user, nil },
		Respond:     &api.Responder{Log: log},
	})
	r := mux.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(tenant.WithID(req.Context(), who.tid)))
		})
	})
	secure := r.PathPrefix(routes.AllRoutesPrefix).Subrouter()
	secure.Use(SystemTenantGuard(&api.Responder{Log: log}))
	h.Mount(secure.PathPrefix(RoutePrefix).Subrouter())
	return r
}

func TestPortUseRouteOnlyForOperators(t *testing.T) {
	for _, who := range []testUser{orgAdmin, systemViewer} {
		f := &fakePortUse{}
		code, out := do(t, newPortUseRouter(f, who), http.MethodGet, "/operator/port-use", "")
		assert.Contains(t, []int{http.StatusNotFound, http.StatusForbidden}, code, "as %s: %s", who.user.Username, out["_raw"])
		assert.Zero(t, f.calls, "nothing of it is visible to organization users")
	}
}

func TestPortUseRoute(t *testing.T) {
	last := t0.Add(time.Hour)
	f := &fakePortUse{total: 1, rows: []portuse.Row{{Org: "a", OrgName: "A", Port: 20123, Protocol: "tcp", TunnelsOpened: 12,
		Connections: 340, FirstOpenedAt: &t0, LastOpenedAt: &t0, LastConnectionAt: &last, LastClientID: "c1", LastScheme: "ssh",
		OpenedBy: "api"}}}
	r := newPortUseRouter(f, operatorUser)
	code, out := do(t, r, http.MethodGet, "/operator/port-use?org=a&since=2026-11-01T00:00:00Z&limit=10&offset=5", "")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, portuse.Query{Org: "a", Since: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), Limit: 10, Offset: 5}, f.q)
	assert.JSONEq(t, `{"data": [{"org": "a", "org_name": "A", "port": 20123, "protocol": "tcp", "tunnels_opened": 12,
		"connections": 340, "first_opened_at": "2026-11-25T15:30:00Z", "last_opened_at": "2026-11-25T15:30:00Z",
		"last_connection_at": "2026-11-25T16:30:00Z", "last_client_id": "c1", "last_scheme": "ssh", "opened_by": "api"}],
		"meta": {"count": 1}}`, out["_raw"].(string))

	code, _ = do(t, r, http.MethodGet, "/operator/port-use", "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, portuse.Query{Limit: portuse.DefaultLimit}, f.q)

	for _, bad := range []string{"since=yesterday", "limit=0", "limit=501", "offset=-1"} {
		code, out = do(t, r, http.MethodGet, "/operator/port-use?"+bad, "")
		assert.Equal(t, http.StatusBadRequest, code, "%s: %s", bad, out["_raw"])
	}

	f.rows = nil
	code, out = do(t, r, http.MethodGet, "/operator/port-use", "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []any{}, out["data"])
}

func TestPortUseRouteNeedsItsStore(t *testing.T) {
	code, _ := do(t, newPortUseRouter(nil, operatorUser), http.MethodGet, "/operator/port-use", "")
	assert.Equal(t, http.StatusNotFound, code)
}
