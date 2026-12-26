package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/membership"
	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

type fakeService struct {
	calls  []string
	force  bool
	reason string
	limit  *int
	by     Actor
	err    error
	// the console's data (console_test.go)
	orgs      []OrganizationDetail
	days      []DayUsage
	waiting   []time.Time
	devs      []Device
	invs      []Invitation
	entries   []ActivityEntry
	activityQ ActivityQuery
	// admin, when set, is what AddAdmin returns
	admin *Admin
}

func (f *fakeService) List(context.Context) ([]Organization, error) {
	f.calls = append(f.calls, "list")
	var out []Organization
	for _, o := range f.orgs {
		out = append(out, o.Organization)
	}
	return out, f.err
}

func (f *fakeService) Get(_ context.Context, id string) (*Organization, error) {
	f.calls = append(f.calls, "get "+id)
	return &Organization{ID: id}, f.err
}

func (f *fakeService) Create(_ context.Context, by Actor, o NewOrganization) (*Organization, error) {
	f.calls = append(f.calls, "create "+o.ID)
	f.by, f.limit = by, o.DeviceLimit
	return &Organization{ID: o.ID, DeviceLimit: o.DeviceLimit}, f.err
}

func (f *fakeService) SetStatus(_ context.Context, by Actor, id, status string) (*Organization, error) {
	f.calls = append(f.calls, status+" "+id)
	f.by = by
	return &Organization{ID: id, Status: status}, f.err
}

func (f *fakeService) SetDeviceLimit(_ context.Context, by Actor, id string, limit *int) (*Organization, error) {
	f.calls = append(f.calls, "limit "+id)
	f.by, f.limit = by, limit
	return &Organization{ID: id, DeviceLimit: limit}, f.err
}

func (f *fakeService) AddAdmin(_ context.Context, by Actor, id string, a NewAdmin) (*Admin, error) {
	f.calls = append(f.calls, "admin "+id+" "+a.Username)
	f.reason = a.Reason
	f.by = by
	if f.admin != nil {
		return f.admin, f.err
	}
	return &Admin{Organization: id, Username: a.Username, NewAccount: true, Password: "pw", PasswordExpired: true}, f.err
}

func (f *fakeService) SetRequireOIDC(_ context.Context, by Actor, id string, require bool) (*Organization, error) {
	f.calls = append(f.calls, fmt.Sprintf("signin %s %v", id, require))
	f.by = by
	return &Organization{ID: id, RequireOIDC: require}, f.err
}

func (f *fakeService) RemoveAdmin(_ context.Context, by Actor, id, username string, force bool) error {
	f.calls = append(f.calls, "remove "+id+" "+username)
	f.by, f.force = by, force
	return f.err
}

func (f *fakeService) Members(_ context.Context, id string) ([]Member, error) {
	f.calls = append(f.calls, "members "+id)
	return nil, f.err
}

type testUser struct {
	tid  tenant.ID
	user *users.User
}

// newRouter is the operator API behind a fake authentication that puts the tenant and user in the context.
func newRouter(svc Service, who testUser) *mux.Router {
	log := logger.NewLogger("test", logger.LogOutput{File: nil}, logger.LogLevelError)
	h := NewHandler(Options{
		Service: svc,
		CurrentUser: func(context.Context) (*users.User, error) {
			return who.user, nil
		},
		Respond: &api.Responder{Log: log},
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
	secure.HandleFunc("/clients", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	secure.HandleFunc("/me", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	secure.HandleFunc("/me/tokens", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	secure.HandleFunc("/users/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	secure.HandleFunc("/usersx", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	secure.HandleFunc("/cli-login/{code}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	secure.HandleFunc("/cli-login/{code}/approve", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	secure.HandleFunc("/cli-loginx", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	return r
}

var (
	operatorUser = testUser{tid: SystemTenant, user: &users.User{Username: "op", Groups: []string{users.Administrators}}}
	systemViewer = testUser{tid: SystemTenant, user: &users.User{Username: "viewer", Groups: []string{"Viewers"}}}
	orgAdmin     = testUser{tid: "acme", user: &users.User{Username: "alice", Groups: []string{users.Administrators}}}
)

func do(t *testing.T, r http.Handler, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, routes.AllRoutesPrefix+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	out["_raw"] = w.Body.String()
	return w.Code, out
}

func TestOperatorRoutesOnlyForSystemAdmins(t *testing.T) {
	routesToTry := []struct{ method, path, body string }{
		{http.MethodGet, "/operator/organizations", ""},
		{http.MethodPost, "/operator/organizations", `{"id":"x"}`},
		{http.MethodGet, "/operator/organizations/x", ""},
		{http.MethodPost, "/operator/organizations/x/suspend", ""},
		{http.MethodPost, "/operator/organizations/x/activate", ""},
		{http.MethodPut, "/operator/organizations/x/device-limit", `{"device_limit":1}`},
		{http.MethodPost, "/operator/organizations/x/admins", `{"username":"u"}`},
		{http.MethodDelete, "/operator/organizations/_system/admins/u", ""},
		{http.MethodGet, "/operator/organizations/x/members", ""},
		{http.MethodPut, "/operator/organizations/x/sign-in", `{"require_oidc":false}`},
	}
	for _, tc := range []struct {
		who  testUser
		want int
	}{{orgAdmin, http.StatusNotFound}, {testUser{tid: tenant.Default, user: orgAdmin.user}, http.StatusNotFound}, {systemViewer, http.StatusForbidden}} {
		svc := &fakeService{}
		r := newRouter(svc, tc.who)
		for _, rt := range routesToTry {
			code, out := do(t, r, rt.method, rt.path, rt.body)
			assert.Equal(t, tc.want, code, "%s %s as %s/%s: %s", rt.method, rt.path, tc.who.tid, tc.who.user.Username, out["_raw"])
		}
		assert.Empty(t, svc.calls)
	}
}

func TestOperatorRoutes(t *testing.T) {
	svc := &fakeService{}
	r := newRouter(svc, operatorUser)

	code, out := do(t, r, http.MethodGet, "/operator/organizations", "")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, []any{}, out["data"], "an empty list, not null")

	code, out = do(t, r, http.MethodPost, "/operator/organizations", `{"id":"acme","name":"Acme","device_limit":5}`)
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.Equal(t, 5, *svc.limit)
	assert.Equal(t, "op", svc.by.Username)

	code, out = do(t, r, http.MethodPost, "/operator/organizations", `{"id":"acme","bogus":1}`)
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])

	code, out = do(t, r, http.MethodPost, "/operator/organizations/acme/suspend", "")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, StatusSuspended, out["data"].(map[string]any)["status"])
	code, _ = do(t, r, http.MethodPost, "/operator/organizations/acme/activate", "")
	require.Equal(t, http.StatusOK, code)

	code, out = do(t, r, http.MethodPut, "/operator/organizations/acme/device-limit", `{"device_limit":null}`)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Nil(t, svc.limit, "null is unlimited")
	code, out = do(t, r, http.MethodPut, "/operator/organizations/acme/device-limit", `{"device_limit":7}`)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, 7, *svc.limit)
	for _, bad := range []string{`{}`, `{"device_limit":"7"}`, `{"device_limit":1.5}`, ``} {
		code, out = do(t, r, http.MethodPut, "/operator/organizations/acme/device-limit", bad)
		assert.Equal(t, http.StatusBadRequest, code, "%s: %s", bad, out["_raw"])
	}

	code, out = do(t, r, http.MethodPost, "/operator/organizations/acme/admins", `{"username":"carol"}`)
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.Equal(t, map[string]any{"organization": "acme", "username": "carol", "new_account": true, "password": "pw", "password_expired": true, "pending": false, "notified": false}, out["data"])

	code, out = do(t, r, http.MethodGet, "/operator/organizations/acme/members", "")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, []any{}, out["data"], "an empty list, not null")

	assert.Equal(t, []string{"list", "create acme", "suspended acme", "active acme", "limit acme", "limit acme", "admin acme carol", "members acme"}, svc.calls)
}

func TestOperatorRemoveAdmin(t *testing.T) {
	svc := &fakeService{}
	r := newRouter(svc, operatorUser)
	code, out := do(t, r, http.MethodDelete, "/operator/organizations/_system/admins/bob@example.com", "")
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	assert.Equal(t, []string{"remove _system bob@example.com"}, svc.calls)
	assert.False(t, svc.force, "never the last administrator through the API")
	assert.Equal(t, "op", svc.by.Username, "audited as the operator")

	svc.calls = nil
	code, _ = do(t, r, http.MethodDelete, "/operator/organizations/acme/admins/bob@example.com", "")
	assert.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, code, "only operators, not an organization's administrators")
	assert.Empty(t, svc.calls)

	for err, want := range map[error]int{
		fmt.Errorf("%q is the only administrator: %w", "bob", ErrLastAdmin): http.StatusConflict,
		fmt.Errorf("%q: %w", "bob", ErrNotMember):                           http.StatusNotFound,
		fmt.Errorf("%w: not an administrator", ErrInvalid):                  http.StatusBadRequest,
	} {
		rr := newRouter(&fakeService{err: err}, operatorUser)
		got, body := do(t, rr, http.MethodDelete, "/operator/organizations/_system/admins/bob", "")
		assert.Equal(t, want, got, "%v: %s", err, body["_raw"])
	}
	r = newRouter(&fakeService{err: fmt.Errorf("x: %w (use --force)", ErrLastAdmin)}, operatorUser)
	_, out = do(t, r, http.MethodDelete, "/operator/organizations/_system/admins/bob", "")
	assert.Contains(t, out["_raw"], "bob is the only platform operator: add another one first")
	assert.NotContains(t, out["_raw"], "--force")
}

func TestOperatorSignIn(t *testing.T) {
	svc := &fakeService{}
	r := newRouter(svc, operatorUser)
	code, out := do(t, r, http.MethodPut, "/operator/organizations/acme/sign-in", `{"require_oidc":true}`)
	assert.Equal(t, http.StatusConflict, code, "[oidc] is not enabled: %s", out["_raw"])
	code, out = do(t, r, http.MethodPut, "/operator/organizations/acme/sign-in", `{"require_oidc":false}`)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, false, out["data"].(map[string]any)["require_oidc"])
	code, _ = do(t, r, http.MethodPut, "/operator/organizations/acme/sign-in", `{}`)
	assert.Equal(t, http.StatusBadRequest, code)

	log := logger.NewLogger("test", logger.LogOutput{File: nil}, logger.LogLevelError)
	h := NewHandler(Options{Service: svc, OIDCEnabled: true, Respond: &api.Responder{Log: log},
		CurrentUser: func(context.Context) (*users.User, error) { return operatorUser.user, nil }})
	m := mux.NewRouter()
	m.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(tenant.WithID(req.Context(), SystemTenant)))
		})
	})
	h.Mount(m.PathPrefix(routes.AllRoutesPrefix + RoutePrefix).Subrouter())
	code, out = do(t, m, http.MethodPut, "/operator/organizations/acme/sign-in", `{"require_oidc":true}`)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, true, out["data"].(map[string]any)["require_oidc"])
	assert.Equal(t, []string{"signin acme false", "signin acme true"}, svc.calls)
}

func TestOperatorErrors(t *testing.T) {
	for err, want := range map[error]int{
		ErrNotFound:                       http.StatusNotFound,
		fmt.Errorf("x %w", ErrExists):     http.StatusConflict,
		ErrNotActive:                      http.StatusConflict,
		fmt.Errorf("%w: bad", ErrInvalid): http.StatusBadRequest,
		fmt.Errorf("boom"):                http.StatusInternalServerError,
	} {
		r := newRouter(&fakeService{err: err}, operatorUser)
		code, out := do(t, r, http.MethodGet, "/operator/organizations/acme", "")
		assert.Equal(t, want, code, "%v: %s", err, out["_raw"])
	}
}

func TestSystemTenantGuard(t *testing.T) {
	r := newRouter(&fakeService{}, operatorUser)
	for path, want := range map[string]int{
		"/clients":   http.StatusForbidden,
		"/usersx":    http.StatusForbidden,
		"/me":        http.StatusTeapot,
		"/me/tokens": http.StatusTeapot,
		"/users/bob": http.StatusTeapot,
		// operators approve their own CLI sign-in (procy login) with their web session
		"/cli-login/ABCD-EFGH":         http.StatusTeapot,
		"/cli-login/ABCD-EFGH/approve": http.StatusTeapot,
		"/cli-loginx":                  http.StatusForbidden,
	} {
		code, out := do(t, r, http.MethodGet, path, "")
		assert.Equal(t, want, code, "%s: %s", path, out["_raw"])
	}
	r = newRouter(&fakeService{}, orgAdmin)
	code, _ := do(t, r, http.MethodGet, "/clients", "")
	assert.Equal(t, http.StatusTeapot, code, "other tenants are not restricted")
}

func TestIsOperator(t *testing.T) {
	for who, want := range map[*testUser]bool{&operatorUser: true, &systemViewer: false, &orgAdmin: false} {
		h := NewHandler(Options{Service: &fakeService{}, CurrentUser: func(context.Context) (*users.User, error) { return who.user, nil }})
		assert.Equal(t, want, h.IsOperator(tenant.WithID(context.Background(), who.tid)), who.user.Username)
	}
	h := NewHandler(Options{Service: &fakeService{}, CurrentUser: func(context.Context) (*users.User, error) { return nil, nil }})
	assert.False(t, h.IsOperator(tenant.WithID(context.Background(), SystemTenant)), "no user")
	assert.False(t, h.IsOperator(context.Background()), "no tenant")
}

type fakeNotifier struct {
	sent []membership.Notice
	err  error
}

func (f *fakeNotifier) NotifyAdded(_ context.Context, n membership.Notice) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	f.sent = append(f.sent, n)
	return true, nil
}

// Operators' additions and resends email the login; the operator adding itself gets no email, and a failed
// email doesn't fail the addition.
func TestOperatorNotifiesAddedLogins(t *testing.T) {
	log := logger.NewLogger("test", logger.LogOutput{File: nil}, logger.LogLevelError)
	svc := &fakeService{}
	n := &fakeNotifier{}
	h := NewHandler(Options{Service: svc, Notifier: n, Respond: &api.Responder{Log: log},
		CurrentUser: func(context.Context) (*users.User, error) { return operatorUser.user, nil }})
	r := mux.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(tenant.WithID(req.Context(), SystemTenant)))
		})
	})
	h.Mount(r.PathPrefix(routes.AllRoutesPrefix + RoutePrefix).Subrouter())

	svc.admin = &Admin{Organization: "acme", Username: "g@example.com", NewAccount: true, NoPassword: true}
	code, out := do(t, r, http.MethodPost, "/operator/organizations/acme/admins", `{"username":"g@example.com"}`)
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.Equal(t, true, out["data"].(map[string]any)["notified"])

	svc.admin = &Admin{Organization: "acme", Username: "e@example.com", Pending: true}
	code, out = do(t, r, http.MethodPost, "/operator/organizations/acme/admins", `{"username":"e@example.com"}`)
	require.Equal(t, http.StatusCreated, code, out["_raw"])

	svc.admin = &Admin{Organization: "acme", Username: "op@example.com", Joined: true}
	code, out = do(t, r, http.MethodPost, "/operator/organizations/acme/admins", `{"username":"op@example.com"}`)
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.Equal(t, false, out["data"].(map[string]any)["notified"], "the operator adding itself")

	code, out = do(t, r, http.MethodPost, "/operator/organizations/acme/invitations/e@example.com/resend", "")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, true, out["data"].(map[string]any)["notified"])

	assert.Equal(t, []membership.Notice{
		{Organization: "acme", Login: "g@example.com", Kind: membership.NoticeMember, Administrator: true},
		{Organization: "acme", Login: "e@example.com", Kind: membership.NoticeInvitation, Administrator: true},
		{Organization: "acme", Login: "e@example.com", Kind: membership.NoticeInvitation},
	}, n.sent)

	n.err = errors.New("smtp down")
	svc.admin = &Admin{Organization: "acme", Username: "h@example.com", NewAccount: true, NoPassword: true}
	code, out = do(t, r, http.MethodPost, "/operator/organizations/acme/admins", `{"username":"h@example.com"}`)
	require.Equal(t, http.StatusCreated, code, "a failed email doesn't fail the addition: %s", out["_raw"])
	assert.Equal(t, false, out["data"].(map[string]any)["notified"])
}

// An operator joining gives its reason to the service, is told about the notice, and has it sent at once.
func TestOperatorJoinWakesTheNotices(t *testing.T) {
	log := logger.NewLogger("test", logger.LogOutput{File: nil}, logger.LogLevelError)
	svc := &fakeService{}
	woken := 0
	h := NewHandler(Options{Service: svc, Respond: &api.Responder{Log: log}, WakeNotices: func() { woken++ },
		CurrentUser: func(context.Context) (*users.User, error) { return operatorUser.user, nil }})
	r := mux.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(tenant.WithID(req.Context(), SystemTenant)))
		})
	})
	h.Mount(r.PathPrefix(routes.AllRoutesPrefix + RoutePrefix).Subrouter())

	svc.admin = &Admin{Organization: "acme", Username: "op@example.com", Joined: true,
		AccessNotice: &operatoraccess.Answer{Email: operatoraccess.EmailQueued, Recipients: 2, Message: "emailed"}}
	code, out := do(t, r, http.MethodPost, "/operator/organizations/acme/admins", `{"username":"op@example.com","reason":"ticket 4711"}`)
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.Equal(t, "ticket 4711", svc.reason)
	assert.Equal(t, map[string]any{"email": "queued", "recipients": float64(2), "message": "emailed"}, out["data"].(map[string]any)["access_notice"])
	assert.Equal(t, 1, woken)

	svc.admin = &Admin{Organization: "acme", Username: "new@example.com", NewAccount: true}
	code, out = do(t, r, http.MethodPost, "/operator/organizations/acme/admins", `{"username":"new@example.com"}`)
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.NotContains(t, out["_raw"], "access_notice")
	assert.Equal(t, 1, woken, "no notice, nothing to send")
}
