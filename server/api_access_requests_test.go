package chserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	vaultsmigration "github.com/pohcee/procy-server/db/migration/vaults"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/api/jobs/schedule"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	auditconfig "github.com/pohcee/procy-server/server/auditlog/config"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/storedtunnels"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/security"
	"github.com/pohcee/procy-server/share/tenant"
)

func (m *memAuditLog) applications() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []string{}
	for _, e := range m.entries {
		out = append(out, e.Application)
	}
	return out
}

// accessFixture serves the real API router (with authentication: password = username) over SQLite client groups
// and access requests. c1 is in the client group "site", open to the user group vendors; c2 is open to vendors
// through its own ACL and in no group. root is an administrator, vendor and approver are in vendors, approver also in
// site-approvers.
type accessFixture struct {
	al     *APIListener
	users  *users.UserDatabase
	udb    *sqlx.DB
	audit  *memAuditLog
	closed *closeRecorder
	ctx    context.Context
	db     *sqlx.DB
	shift  time.Duration // of the access requests' clock
}

// clock moves the access requests' clock by d.
func (f *accessFixture) clock(d time.Duration) { f.shift += d }

// closeRecorder records the tunnels closed through the dispatcher (the test devices have no connection to close).
type closeRecorder struct {
	dispatch.Dispatcher
	mu     sync.Mutex
	closed []string
	// notFound: another node closed each tunnel already
	notFound bool
}

func (r *closeRecorder) CloseTunnel(_ context.Context, clientID, tunnelID string, _ bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.notFound {
		return dispatch.ErrTunnelNotFound
	}
	r.closed = append(r.closed, clientID+"/"+tunnelID)
	return nil
}

func (r *closeRecorder) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.closed...)
}

func newAccessFixture(t *testing.T) *accessFixture {
	t.Helper()
	return newAccessFixtureWith(t)
}

// newAccessFixtureWith is newAccessFixture with more devices.
func newAccessFixtureWith(t *testing.T, more ...*clientdata.Client) *accessFixture {
	t.Helper()
	ctx := tenant.WithID(context.Background(), tenant.Default)
	db, err := sqlite.New(":memory:", clientsmigration.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	groups := makeGroupsProvider(t, sqlite.DataSourceOptions{})
	site := cgroups.ParamValues{"c1"}
	require.NoError(t, groups.Create(ctx, &cgroups.ClientGroup{ID: "site", Params: &cgroups.ClientParams{ClientID: &site},
		AllowedUserGroups: []string{"vendors"}}))

	keep := time.Hour
	devices := []*clientdata.Client{
		clients.New(t).ID("c1").Logger(testLog).Build(),
		clients.New(t).ID("c2").AllowedUserGroups([]string{"vendors"}).Logger(testLog).Build(),
	}
	devices = append(devices, more...)
	udb, err := sqlx.Connect("sqlite3", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { udb.Close() })
	for _, q := range []string{
		`CREATE TABLE "users" ("username" TEXT PRIMARY KEY, "password" TEXT, "password_expired" BOOLEAN NOT NULL CHECK (password_expired IN (0, 1)) DEFAULT 0)`,
		`CREATE TABLE "groups" ("username" TEXT, "group" TEXT)`,
		`CREATE TABLE "group_details" ("name" TEXT, "permissions" TEXT)`,
		`INSERT INTO "users" VALUES ('root','root',false), ('vendor','vendor',false), ('approver','approver',false)`,
		`INSERT INTO "groups" VALUES ('root','` + users.Administrators + `'), ('vendor','vendors'), ('approver','vendors'), ('approver','site-approvers')`,
		`INSERT INTO "group_details" VALUES ('vendors','{"commands":true,"scheduler":true,"tunnels":true,"vault":true}'), ('site-approvers','{}'),
			('` + users.Administrators + `','{"commands":true,"scheduler":true,"tunnels":true,"vault":true}')`,
	} {
		_, err := udb.Exec(q)
		require.NoError(t, err, q)
	}
	provider, err := users.NewUserDatabase(udb, "users", "groups", "group_details", false, false, false, testLog)
	require.NoError(t, err)
	f := &accessFixture{users: provider, udb: udb, audit: &memAuditLog{}, ctx: ctx, db: db}
	audit, err := auditlog.New(ctx, testLog, noClients{}, auditconfig.Config{Enable: true}, f.audit)
	require.NoError(t, err)
	f.al = &APIListener{
		Logger: testLog,
		apiServices: &apiServices{
			config:              &chconfig.Config{API: chconfig.APIConfig{MaxRequestBytes: 1 << 20}},
			clientService:       clients.NewClientService(nil, nil, clients.NewClientRepository(devices, &keep, testLog), testLog, nil),
			clientGroupProvider: groups,
			scheduleManager:     schedule.NewManager(ctx, nil, schedule.NewSQLiteProvider(jobsDBOf(t, makeJobsProvider(t, sqlite.DataSourceOptions{}, testLog))), testLog, 30),
			auditLog:            audit,
		},
		bannedUsers:   security.NewBanList(0),
		userService:   &MockUsersService{UserService: users.NewAPIService(provider, false, 0, -1)},
		storedTunnels: storedtunnels.New(&memStoredTunnels{}),
	}
	useLocalDispatcher(f.al)
	f.closed = &closeRecorder{Dispatcher: f.al.dispatcher}
	f.al.dispatcher = f.closed
	f.al.accessRequestsNow = func() time.Time { return time.Now().Add(f.shift) }
	f.al.initAccessRequests(&Repositories{AccessRequests: accessrequests.NewSQLiteStore(db)})
	for _, c := range devices { // stored as the server stores them: what tells that a device exists
		_, err := db.Exec(`INSERT INTO clients (tenant_id, id, client_auth_id, details) VALUES ('default', ?, ?, '{}')`, c.GetID(), c.GetClientAuthID())
		require.NoError(t, err)
	}
	f.al.initRouter()
	return f
}

func (f *accessFixture) do(t *testing.T, user, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.SetBasicAuth(user, user)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	f.al.router.ServeHTTP(w, req)
	return w
}

func accessErrCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if len(out.Errors) == 0 {
		return ""
	}
	return out.Errors[0].Code
}

func (f *accessFixture) turnOn(t *testing.T) {
	t.Helper()
	w := f.do(t, "root", http.MethodPut, "/access-requests/policies/site", `{"approver_group":"site-approvers","max_minutes":120}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

// ask files a request of vendor for c1 and returns its id.
func (f *accessFixture) ask(t *testing.T, body string) string {
	t.Helper()
	w := f.do(t, "vendor", http.MethodPost, "/access-requests", body)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var out struct {
		Data accessrequests.View `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out.Data.ID
}

func (f *accessFixture) approve(t *testing.T, id string) {
	t.Helper()
	root, err := f.users.GetByUsername(f.ctx, "root")
	require.NoError(t, err)
	_, err = f.al.accessRequests.Decide(f.ctx, accessrequests.Actor{User: root, SignedIn: true}, id, accessrequests.Decision{Approve: true})
	require.NoError(t, err)
}

func TestAccessRequestsOffChangesNothing(t *testing.T) {
	f := newAccessFixture(t)
	for _, path := range []string{"/clients/c1", "/clients/c1/stored-tunnels", "/clients/c2/stored-tunnels"} {
		w := f.do(t, "vendor", http.MethodGet, path, "")
		assert.Equal(t, http.StatusOK, w.Code, path)
	}
	w := f.do(t, "vendor", http.MethodGet, "/access-requests/devices", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[]}`, w.Body.String())
}

func TestAccessRequestsPolicyIsForAdministrators(t *testing.T) {
	f := newAccessFixture(t)
	w := f.do(t, "vendor", http.MethodPut, "/access-requests/policies/site", `{}`)
	assert.Equal(t, http.StatusForbidden, w.Code)
	w = f.do(t, "root", http.MethodPut, "/access-requests/policies/missing", `{}`)
	assert.Equal(t, http.StatusNotFound, w.Code)
	f.turnOn(t)
	w = f.do(t, "vendor", http.MethodGet, "/access-requests/policies", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"group_id":"site"`)
	assert.Contains(t, f.audit.applications(), ApplicationClientAccessRequest)

	// deleting the group deletes its setting
	w = f.do(t, "root", http.MethodDelete, "/client-groups/site", "")
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	list, err := f.al.accessRequests.Policies(f.ctx)
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestAccessRequestsGateTheDeviceRoutes(t *testing.T) {
	f := newAccessFixture(t)
	f.turnOn(t)
	closed := f.closed.all()
	assert.NotEmpty(t, closed, "the public ports open to c1 are closed when the setting is turned on")
	for _, c := range closed {
		assert.True(t, strings.HasPrefix(c, "c1/"), "only those of the group's devices: %s", c)
	}
	assert.Contains(t, f.audit.applications(), auditlog.ApplicationClientTunnel)

	w := f.do(t, "vendor", http.MethodGet, "/clients/c1", "")
	assert.Equal(t, http.StatusOK, w.Code, "the details stay readable, to ask for access")
	w = f.do(t, "vendor", http.MethodGet, "/clients/c1/stored-tunnels", "")
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, accessrequests.ErrCodeRequired, accessErrCode(t, w))
	w = f.do(t, "vendor", http.MethodGet, "/clients/c2/stored-tunnels", "")
	assert.Equal(t, http.StatusOK, w.Code, "a device in no group with the setting")
	w = f.do(t, "root", http.MethodGet, "/clients/c1/stored-tunnels", "")
	assert.Equal(t, http.StatusOK, w.Code, "administrators keep their access")
	w = f.do(t, "root", http.MethodPut, "/clients/c1/tunnels?local=8080&remote=22", "")
	assert.Equal(t, http.StatusForbidden, w.Code, "but no public port, for nobody")
	assert.Equal(t, accessrequests.ErrCodeRequired, accessErrCode(t, w))
	w = f.do(t, "root", http.MethodPost, "/clients/c1/stored-tunnels", `{"name":"x","local":"0.0.0.0:8080","remote":"127.0.0.1:22"}`)
	assert.Equal(t, http.StatusForbidden, w.Code)
	w = f.do(t, "root", http.MethodPut, "/clients/c2/tunnels?local=8080&remote=22", "")
	assert.NotEqual(t, accessrequests.ErrCodeRequired, accessErrCode(t, w), "a device in no group with the setting")

	id := f.ask(t, `{"client_id":"c1","reason":"update the firmware","minutes":60}`)
	w = f.do(t, "root", http.MethodPost, "/access-requests/"+id+"/approve", `{}`)
	assert.Equal(t, http.StatusForbidden, w.Code, "not with a password sent with the request: %s", w.Body.String())
	w = f.do(t, "vendor", http.MethodPost, "/access-requests/"+id+"/approve", `{}`)
	assert.Equal(t, http.StatusForbidden, w.Code)

	f.approve(t, id)
	w = f.do(t, "vendor", http.MethodGet, "/clients/c1/stored-tunnels", "")
	assert.Equal(t, http.StatusOK, w.Code, "approved")
	w = f.do(t, "vendor", http.MethodPut, "/clients/c1/tunnels?local=8080&remote=22", "")
	assert.Equal(t, http.StatusForbidden, w.Code, "never a public port")
	assert.Equal(t, accessrequests.ErrCodeRequired, accessErrCode(t, w))
	w = f.do(t, "vendor", http.MethodPost, "/clients/c1/stored-tunnels", `{"name":"x","local":"0.0.0.0:8080","remote":"127.0.0.1:22"}`)
	assert.Equal(t, http.StatusForbidden, w.Code)
	w = f.do(t, "vendor", http.MethodPost, "/schedules", `{"name":"n","schedule":"0 1 * * *","type":"command","client_ids":["c1"],"command":"ls"}`)
	assert.Equal(t, http.StatusForbidden, w.Code, "never a schedule: %s", w.Body.String())

	w = f.do(t, "vendor", http.MethodGet, "/access-requests/devices", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"scope":"device"`)

	w = f.do(t, "vendor", http.MethodPost, "/access-requests/"+id+"/end", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = f.do(t, "vendor", http.MethodGet, "/clients/c1/stored-tunnels", "")
	assert.Equal(t, http.StatusForbidden, w.Code, "ended")
}

// The groups are checked before the gate: someone who lost the group that gave access has none, approved or not.
func TestGroupsBeforeGate(t *testing.T) {
	f := newAccessFixture(t)
	f.turnOn(t)
	f.approve(t, f.ask(t, `{"client_id":"c1","reason":"x","minutes":30}`))
	require.Equal(t, http.StatusOK, f.do(t, "vendor", http.MethodGet, "/clients/c1/stored-tunnels", "").Code)

	_, err := f.udb.Exec(`UPDATE "groups" SET "group" = 'others' WHERE username = 'vendor'`)
	require.NoError(t, err)
	w := f.do(t, "vendor", http.MethodGet, "/clients/c1/stored-tunnels", "")
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Empty(t, accessErrCode(t, w), "the plain refusal: no access")
}

func TestAccessRequestsAskOnlyWithAccess(t *testing.T) {
	f := newAccessFixture(t)
	f.turnOn(t)
	w := f.do(t, "root", http.MethodPost, "/access-requests", `{"client_id":"c1","reason":"x","minutes":30}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, "administrators don't ask")
	w = f.do(t, "vendor", http.MethodPost, "/access-requests", `{"client_id":"c3","reason":"x","minutes":30}`)
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = f.do(t, "vendor", http.MethodPost, "/access-requests", `{"client_id":"c2","reason":"x","minutes":30}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, "c2 doesn't need a request")
}

func TestScheduleRunGuard(t *testing.T) {
	f := newAccessFixture(t)
	run := func(by string, ids ...string) error {
		return f.al.scheduleRunGuard(f.ctx, &schedule.Schedule{Base: schedule.Base{CreatedBy: by},
			Details: schedule.Details{ClientIDs: ids}})
	}
	assert.NoError(t, run("vendor", "c1"), "off: as before")
	f.turnOn(t)
	err := run("vendor", "c1")
	require.Error(t, err)
	assert.True(t, accessrequests.IsRefusal(err))
	assert.NoError(t, run("vendor", "c2"))
	assert.NoError(t, run("root", "c1"), "administrators' schedules")
	assert.Error(t, run("gone", "c1"), "a user who is gone")

	// approved or not
	f.approve(t, f.ask(t, `{"client_id":"c1","reason":"x","minutes":30}`))
	assert.Error(t, run("vendor", "c1"))
}

// The uploads handler checks through the client service, with its gate (it used a bare one before).
func TestUploadsUseTheGate(t *testing.T) {
	f := newAccessFixture(t)
	f.turnOn(t)
	vendor, err := f.users.GetByUsername(f.ctx, "vendor")
	require.NoError(t, err)
	c1, err := f.al.clientService.GetByID(f.ctx, "c1")
	require.NoError(t, err)
	groups, err := f.al.clientGroupProvider.GetAll(f.ctx)
	require.NoError(t, err)
	err = f.al.uploads.Access().CheckClientsAccess(f.ctx, []*clientdata.Client{c1}, vendor, groups)
	assert.True(t, accessrequests.IsRefusal(err), "%v", err)
}

func TestAccessPolicyApproverGroupMustExist(t *testing.T) {
	f := newAccessFixture(t)
	w := f.do(t, "root", http.MethodPut, "/access-requests/policies/site", `{"approver_group":"no-such-group","max_minutes":60}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	w = f.do(t, "root", http.MethodPut, "/access-requests/policies/site", `{"approver_group":"a\u0007b","max_minutes":60}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	w = f.do(t, "root", http.MethodPut, "/access-requests/policies/site", `{"approver_group":"","max_minutes":60}`)
	assert.Equal(t, http.StatusOK, w.Code, "none: administrators only: %s", w.Body.String())
	f.turnOn(t)
}

// Only administrators see who decides and who set the setting.
func TestAccessPolicyViewForMembers(t *testing.T) {
	f := newAccessFixture(t)
	f.turnOn(t)
	w := f.do(t, "vendor", http.MethodGet, "/access-requests/policies", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[{"group_id":"site","max_minutes":120,"recorded_terminal_only":false,"recorded_kind":""}]}`, w.Body.String())
	w = f.do(t, "root", http.MethodGet, "/access-requests/policies", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"approver_group":"site-approvers"`)
	assert.Contains(t, w.Body.String(), `"updated_by":"root"`)
}

// An approved person can't change the tags of a device to take it out of a group that needs approval.
func TestAttributesCantLeaveApprovalGroup(t *testing.T) {
	f := newAccessFixture(t)
	tag := json.RawMessage(`{"or":["plant"]}`)
	require.NoError(t, f.al.clientGroupProvider.Create(f.ctx, &cgroups.ClientGroup{ID: "tagged",
		Params: &cgroups.ClientParams{Tag: &tag}, AllowedUserGroups: []string{"vendors"}}))
	c2, err := f.al.clientService.GetByID(f.ctx, "c2")
	require.NoError(t, err)
	c2.SetAttributes(models.Attributes{Tags: []string{"plant", "line-1"}})
	w := f.do(t, "root", http.MethodPut, "/access-requests/policies/tagged", `{"max_minutes":60}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	f.approve(t, f.ask(t, `{"client_id":"c2","reason":"x","minutes":30}`))

	w = f.do(t, "vendor", http.MethodPut, "/clients/c2/attributes", `{"tags":["line-1"]}`)
	assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	assert.Equal(t, []string{"plant", "line-1"}, c2.GetTags(), "unchanged")

	w = f.do(t, "vendor", http.MethodPut, "/clients/c2/attributes", `{"tags":["plant","line-2"],"labels":{"a":"b"}}`)
	assert.NotEqual(t, http.StatusForbidden, w.Code, "a change that keeps it in the group: %s", w.Body.String())

	w = f.do(t, "root", http.MethodPut, "/clients/c2/attributes", `{"tags":["line-1"]}`)
	assert.NotEqual(t, http.StatusForbidden, w.Code, "administrators may: %s", w.Body.String())
}

// Values kept in the vault for a device that needs approval are the device's: someone who isn't an administrator
// needs an approval of the whole device to see or change them.
func TestVaultValuesOfGatedDevices(t *testing.T) {
	f := newAccessFixture(t)
	factory := vault.NewStatefulDbProviderFactory(func() (vault.DbProvider, error) {
		vdb, err := sqlite.New(filepath.Join(t.TempDir(), "vault.db"), vaultsmigration.FS, sqlite.DataSourceOptions{})
		if err != nil {
			return nil, err
		}
		return vault.NewSqliteProvider(vdb, testLog), nil
	}, &vault.NotInitDbProvider{})
	f.al.vaultManager = vault.NewManagerWithKeyProvider(factory, &vault.Aes256PassManager{}, staticVaultKeys{}, testLog)
	t.Cleanup(func() { _ = f.al.vaultManager.Close() })
	root, err := f.users.GetByUsername(f.ctx, "root")
	require.NoError(t, err)
	store := func(clientID string) string {
		id, err := f.al.vaultManager.Store(f.ctx, 0, &vault.InputValue{ClientID: clientID, Key: "k-" + clientID, Value: "v", Type: vault.SecretType}, root)
		require.NoError(t, err)
		return strconv.FormatInt(id.ID, 10)
	}
	c1, c2, shared := store("c1"), store("c2"), store("")

	list := func(user string) string {
		w := f.do(t, user, http.MethodGet, "/vault", "")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		return w.Body.String()
	}
	assert.Contains(t, list("vendor"), `"client_id":"c1"`, "off: as before")
	f.turnOn(t)

	body := list("vendor")
	assert.NotContains(t, body, `"client_id":"c1"`)
	assert.Contains(t, body, `"client_id":"c2"`)
	assert.Contains(t, list("root"), `"client_id":"c1"`)
	for _, id := range []string{c2, shared} {
		assert.Equal(t, http.StatusOK, f.do(t, "vendor", http.MethodGet, "/vault/"+id, "").Code, id)
	}
	w := f.do(t, "vendor", http.MethodGet, "/vault/"+c1, "")
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, accessrequests.ErrCodeRequired, accessErrCode(t, w))
	w = f.do(t, "vendor", http.MethodPut, "/vault/"+c1, `{"client_id":"c2","key":"k","value":"x","type":"secret"}`)
	assert.Equal(t, http.StatusForbidden, w.Code, "not by moving it to another device: %s", w.Body.String())
	w = f.do(t, "vendor", http.MethodPut, "/vault/"+c2, `{"client_id":"c1","key":"k","value":"x","type":"secret"}`)
	assert.Equal(t, http.StatusForbidden, w.Code, "nor onto the device: %s", w.Body.String())
	w = f.do(t, "vendor", http.MethodPost, "/vault", `{"client_id":"c1","key":"k2","value":"x","type":"secret"}`)
	assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	w = f.do(t, "vendor", http.MethodDelete, "/vault/"+c1, "")
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, http.StatusOK, f.do(t, "root", http.MethodGet, "/vault/"+c1, "").Code)

	// a service only isn't enough
	svc := f.ask(t, `{"client_id":"c1","reason":"x","minutes":30,"service":{"host":"127.0.0.1","port":3389}}`)
	f.approve(t, svc)
	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodGet, "/vault/"+c1, "").Code)
	f.approve(t, f.ask(t, `{"client_id":"c1","reason":"y","minutes":30}`))
	assert.Equal(t, http.StatusOK, f.do(t, "vendor", http.MethodGet, "/vault/"+c1, "").Code)
	assert.Contains(t, list("vendor"), `"client_id":"c1"`)
}

// Doors into a device that needs approval keep working: administrators made them. They're listed when the setting
// is turned on, and by /access-requests/doors, for the warning.
func TestDoorsIntoGatedDevices(t *testing.T) {
	f := newAccessFixture(t)
	store := doors.NewSQLiteStore(f.db, 10, testLog)
	f.al.doors = &doorsAPI{store: store}
	for _, d := range []*doors.Door{
		{ID: "d1", Name: "into c1", EntryClientID: "c2", Listen: "127.0.0.1:3389", Sources: []string{"127.0.0.1/32"}, ExitClientID: "c1", Target: "127.0.0.1:3389", Enabled: true},
		{ID: "d2", Name: "into c2", EntryClientID: "c1", Listen: "127.0.0.1:22", Sources: []string{"127.0.0.1/32"}, ExitClientID: "c2", Target: "127.0.0.1:22", Enabled: true},
		// failover: c1 is a further exit, which leads into it as much as a first one
		{ID: "d3", Name: "into c1 after c2", EntryClientID: "c3", Listen: "127.0.0.1:5432", Sources: []string{"127.0.0.1/32"}, ExitClientID: "c2",
			ExitClientIDs: []string{"c2", "c1"}, Target: "127.0.0.1:5432", Enabled: true},
		// a further entry on c1 leads out of it, not into it
		{ID: "d4", Name: "from c2 or c1", EntryClientID: "c2", EntryClientIDs: []string{"c2", "c1"}, Listen: "127.0.0.1:8080",
			Sources: []string{"127.0.0.1/32"}, ExitClientID: "c3", Target: "127.0.0.1:8080", Enabled: true},
	} {
		require.NoError(t, store.Insert(f.ctx, d))
	}
	w := f.do(t, "root", http.MethodGet, "/access-requests/doors", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":[]}`, w.Body.String())

	w = f.do(t, "root", http.MethodPut, "/access-requests/policies/site", `{"max_minutes":60}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"doors_into_devices":[{"id":"d1","name":"into c1","exit_client_id":"c1","exit_client_ids":["c1"]},`+
		`{"id":"d3","name":"into c1 after c2","exit_client_id":"c1","exit_client_ids":["c1"]}]`)

	w = f.do(t, "root", http.MethodGet, "/access-requests/doors", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":[{"id":"d1","name":"into c1","exit_client_id":"c1","exit_client_ids":["c1"]},`+
		`{"id":"d3","name":"into c1 after c2","exit_client_id":"c1","exit_client_ids":["c1"]}]}`, w.Body.String())
	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodGet, "/access-requests/doors", "").Code)
}

// Only a session signed in on the website decides: not a procy login token, which lives for weeks on a computer.
func TestDecideOnlySignedInOnTheWebsite(t *testing.T) {
	f := newAccessFixture(t)
	f.al.config.API.JWTSecret = "secret"
	sign := func(c bearer.AppTokenClaims) string {
		s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte("secret"))
		require.NoError(t, err)
		return s
	}
	for name, tc := range map[string]struct {
		claims bearer.AppTokenClaims
		want   bool
	}{
		"website":        {bearer.AppTokenClaims{Username: "root", Web: true}, true},
		"procy login":    {bearer.AppTokenClaims{Username: "root"}, false},
		"someone else's": {bearer.AppTokenClaims{Username: "vendor", Web: true}, false},
		"website, oidc":  {bearer.AppTokenClaims{Username: "root", Web: true, AMR: []string{bearer.AuthMethodOIDC}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			req.Header.Set("Authorization", "Bearer "+sign(tc.claims))
			req = req.WithContext(api.WithUser(f.ctx, "root"))
			a, err := f.al.actor(req)
			require.NoError(t, err)
			assert.Equal(t, tc.want, a.SignedIn)
		})
	}
}

// Deleting a user ends their requests and approvals; deleting a device ends those for it.
func TestEndedWithUserOrDevice(t *testing.T) {
	f := newAccessFixture(t)
	f.al.apiSessions = newEmptyAPISessionCache(t)
	f.al.tokenManager = authorization.NewManager(CommonAPITokenTestDb(t, "x", "prefixtkn", "n", authorization.APITokenReadWrite,
		"mynicefi-xedl-enth-long-livedpasswor"))
	f.turnOn(t)
	id := f.ask(t, `{"client_id":"c1","reason":"x","minutes":30}`)
	f.approve(t, id)
	state := func(id string) (string, bool) {
		r, err := f.al.accessRequests.Get(f.ctx, mustUser(t, f, "root"), id)
		require.NoError(t, err)
		return r.State, r.Running
	}

	w := f.do(t, "root", http.MethodDelete, "/users/vendor", "")
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	_, running := state(id)
	assert.False(t, running, "ended with the user")

	_, err := f.udb.Exec(`INSERT INTO "users" VALUES ('vendor','vendor',false)`)
	require.NoError(t, err)
	_, err = f.udb.Exec(`INSERT INTO "groups" VALUES ('vendor','vendors')`)
	require.NoError(t, err)
	id = f.ask(t, `{"client_id":"c1","reason":"x","minutes":30}`)
	c1, err := f.al.clientService.GetByID(f.ctx, "c1")
	require.NoError(t, err)
	gone := time.Now().Add(-10 * time.Minute)
	c1.SetDisconnectedAt(&gone)
	w = f.do(t, "root", http.MethodDelete, "/clients/c1", "")
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	st, _ := state(id)
	assert.Equal(t, accessrequests.StateCancelled, st, "ended with the device")
}

func mustUser(t *testing.T, f *accessFixture, name string) *users.User {
	t.Helper()
	u, err := f.users.GetByUsername(f.ctx, name)
	require.NoError(t, err)
	return u
}

type fakeNodes struct{ updating bool }

func (n fakeNodes) NodesUpdating(context.Context, string) (bool, error) { return n.updating, nil }

type fakeGrants struct{ ungranted bool }

func (g fakeGrants) DevicesUngranted(context.Context) (bool, error) { return g.ungranted, nil }

// What was checked when the setting was turned on is checked again each sweep: a node of an earlier release that
// joined later, or a device role that lost the grant, is reported loudly.
func TestAccessRequestsUnsafeIsRechecked(t *testing.T) {
	f := newAccessFixture(t)
	f.al.accessRequestsVersionCheck = fakeNodes{}
	f.al.accessRequestsGrantCheck = fakeGrants{}
	f.turnOn(t)
	msg, err := f.al.accessRequestsUnsafe(f.ctx)
	require.NoError(t, err)
	assert.Empty(t, msg)

	f.al.accessRequestsVersionCheck = fakeNodes{updating: true}
	msg, err = f.al.accessRequestsUnsafe(f.ctx)
	require.NoError(t, err)
	assert.Contains(t, msg, "earlier release")

	f.al.accessRequestsVersionCheck = fakeNodes{}
	f.al.accessRequestsGrantCheck = fakeGrants{ungranted: true}
	msg, err = f.al.accessRequestsUnsafe(f.ctx)
	require.NoError(t, err)
	assert.Contains(t, msg, "grant")

	require.Equal(t, http.StatusNoContent, f.do(t, "root", http.MethodDelete, "/access-requests/policies/site", "").Code)
	msg, err = f.al.accessRequestsUnsafe(f.ctx)
	require.NoError(t, err)
	assert.Empty(t, msg, "no setting on: nothing to warn about")
}

// An approval of one service lets its holder sign in to it, not keep a password or a host key for the device.
func TestServiceApprovalSavesNothing(t *testing.T) {
	f := newAccessFixture(t)
	vendor := mustUser(t, f, "vendor")
	ok, err := f.al.mayKeepForDevice(f.ctx, vendor, "c1")
	require.NoError(t, err)
	assert.True(t, ok, "off: as before")
	f.turnOn(t)
	f.approve(t, f.ask(t, `{"client_id":"c1","reason":"x","minutes":30,"service":{"host":"127.0.0.1","port":3389}}`))
	ok, err = f.al.mayKeepForDevice(f.ctx, vendor, "c1")
	require.NoError(t, err)
	assert.False(t, ok)
	ok, err = f.al.mayKeepForDevice(f.ctx, mustUser(t, f, "root"), "c1")
	require.NoError(t, err)
	assert.True(t, ok)
	f.approve(t, f.ask(t, `{"client_id":"c1","reason":"y","minutes":30}`))
	ok, err = f.al.mayKeepForDevice(f.ctx, vendor, "c1")
	require.NoError(t, err)
	assert.True(t, ok, "the whole device")
}

// A device that stops matching a group that needs approval by what it reports stays held: the sweep records it in
// the audit log, administrators see it and release it. Their own change of the group's rules releases at once.
func TestHeldDevices(t *testing.T) {
	f := newAccessFixture(t)
	tag := json.RawMessage(`{"or":["plant"]}`)
	require.NoError(t, f.al.clientGroupProvider.Create(f.ctx, &cgroups.ClientGroup{ID: "tagged",
		Params: &cgroups.ClientParams{Tag: &tag}, AllowedUserGroups: []string{"vendors"}}))
	c2, err := f.al.clientService.GetByID(f.ctx, "c2")
	require.NoError(t, err)
	c2.SetAttributes(models.Attributes{Tags: []string{"plant"}})
	c1, err := f.al.clientService.GetByID(f.ctx, "c1")
	require.NoError(t, err)
	c1.SetAttributes(models.Attributes{Tags: []string{"plant"}})
	w := f.do(t, "root", http.MethodPut, "/access-requests/policies/tagged", `{"max_minutes":60}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	c2.SetAttributes(models.Attributes{Tags: []string{"office"}}) // what the device reports at its next connect
	c1.SetAttributes(models.Attributes{Tags: []string{"office"}})
	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodGet, "/clients/c2/stored-tunnels", "").Code, "held")
	held := func() string {
		got := f.do(t, "root", http.MethodGet, "/access-requests/held", "")
		require.Equal(t, http.StatusOK, got.Code, got.Body.String())
		return got.Body.String()
	}
	assert.JSONEq(t, `{"data":[]}`, held(), "not marked before the sweep")
	require.NoError(t, f.al.sweepAccessRequests(f.ctx))
	require.NoError(t, f.al.sweepAccessRequests(f.ctx))
	assert.Contains(t, held(), `"group_id":"tagged","client_id":"c2","client_name":"`+c2.GetName()+`"`)
	holds := 0
	for _, e := range f.audit.entries {
		if e.Application == ApplicationClientAccessRequest && e.Action == ActionAccessHeld {
			holds++
			assert.Contains(t, []string{"member:tagged/c1", "member:tagged/c2"}, e.ID)
			assert.Equal(t, accessrequests.SystemName, e.Username)
		}
	}
	assert.Equal(t, 2, holds, "recorded once each")

	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodGet, "/access-requests/held", "").Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodPost, "/access-requests/held/tagged/c2/release", "").Code)
	w = f.do(t, "root", http.MethodPost, "/access-requests/held/tagged/c2/release", "")
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, http.StatusNotFound, f.do(t, "root", http.MethodPost, "/access-requests/held/tagged/c2/release", "").Code)
	assert.Contains(t, f.audit.applications(), ApplicationClientAccessRequest)
	last := f.audit.entries[len(f.audit.entries)-1]
	assert.Equal(t, ActionAccessRelease, last.Action)
	assert.Equal(t, "root", last.Username)
	assert.Equal(t, http.StatusOK, f.do(t, "vendor", http.MethodGet, "/clients/c2/stored-tunnels", "").Code, "released")

	// a device that matches can't be released
	c2.SetAttributes(models.Attributes{Tags: []string{"plant"}})
	require.NoError(t, f.al.sweepAccessRequests(f.ctx))
	assert.Equal(t, http.StatusConflict, f.do(t, "root", http.MethodPost, "/access-requests/held/tagged/c2/release", "").Code)

	// an administrator's change of the rules takes it out at once
	other := json.RawMessage(`{"or":["line-1"]}`)
	body, err := json.Marshal(cgroups.ClientGroup{ID: "tagged", Params: &cgroups.ClientParams{Tag: &other}, AllowedUserGroups: []string{"vendors"}})
	require.NoError(t, err)
	w = f.do(t, "root", http.MethodPut, "/client-groups/tagged", string(body))
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, http.StatusOK, f.do(t, "vendor", http.MethodGet, "/clients/c2/stored-tunnels", "").Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodGet, "/clients/c1/stored-tunnels", "").Code,
		"c1 had stopped matching by itself: still held")
	last = f.audit.entries[len(f.audit.entries)-1]
	assert.Equal(t, ActionAccessRelease, last.Action)
	assert.Equal(t, "member:tagged", last.ID)
	assert.JSONEq(t, `{"reason":"group_changed","group_id":"tagged","client_ids":["c2"]}`, fmt.Sprint(last.Request),
		"the devices the edit released")
}

// A device held in a group signs in under a new client ID with its credential: held from its first check, recorded by
// the sweep (the audit log, the administrators' mail) and released like the others.
func TestHeldByCredential(t *testing.T) {
	f := newAccessFixture(t)
	saved := func(id, authID string) {
		c := clients.New(t).ID(id).ClientAuthID(authID).AllowedUserGroups([]string{"vendors"}).Logger(testLog).Build()
		require.NoError(t, f.al.clientService.GetRepo().Save(f.ctx, c))
		_, err := f.db.Exec(`INSERT OR REPLACE INTO clients (tenant_id, id, client_auth_id, details) VALUES ('default', ?, ?, '{}')`, id, authID)
		require.NoError(t, err)
	}
	saved("c1", "box")
	f.turnOn(t)
	require.NoError(t, f.al.sweepAccessRequests(f.ctx))

	saved("c1-new", "box") // root on c1 starts the client with a new ID, in no group that needs approval
	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodGet, "/clients/c1-new/stored-tunnels", "").Code,
		"held from its first check")
	require.NoError(t, f.al.sweepAccessRequests(f.ctx))
	require.NoError(t, f.al.sweepAccessRequests(f.ctx))
	holds := 0
	for _, e := range f.audit.entries {
		if e.Application == ApplicationClientAccessRequest && e.Action == ActionAccessHeld && e.ID == "member:site/c1-new" {
			holds++
			assert.Contains(t, fmt.Sprint(e.Request), "client_auth_id")
		}
	}
	assert.Equal(t, 1, holds, "recorded once")
	got := f.do(t, "root", http.MethodGet, "/access-requests/held", "")
	assert.Contains(t, got.Body.String(), `"client_id":"c1-new"`)
	assert.Contains(t, got.Body.String(), `"via_auth":true,"client_auth_id":"box"`, "to release those of one credential together")
	w := f.do(t, "root", http.MethodPost, "/access-requests/held/site/c1-new/release", "")
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, http.StatusOK, f.do(t, "vendor", http.MethodGet, "/clients/c1-new/stored-tunnels", "").Code, "released")
	require.NoError(t, f.al.sweepAccessRequests(f.ctx))
	assert.Equal(t, http.StatusOK, f.do(t, "vendor", http.MethodGet, "/clients/c1-new/stored-tunnels", "").Code,
		"not held again by the credential")
}

// The sweep ends the requests of devices that no longer exist; their vault values are for administrators while the
// organization has the setting on.
func TestGoneDevices(t *testing.T) {
	f := newAccessFixture(t)
	factory := vault.NewStatefulDbProviderFactory(func() (vault.DbProvider, error) {
		vdb, err := sqlite.New(filepath.Join(t.TempDir(), "vault.db"), vaultsmigration.FS, sqlite.DataSourceOptions{})
		if err != nil {
			return nil, err
		}
		return vault.NewSqliteProvider(vdb, testLog), nil
	}, &vault.NotInitDbProvider{})
	f.al.vaultManager = vault.NewManagerWithKeyProvider(factory, &vault.Aes256PassManager{}, staticVaultKeys{}, testLog)
	t.Cleanup(func() { _ = f.al.vaultManager.Close() })
	root := mustUser(t, f, "root")
	id, err := f.al.vaultManager.Store(f.ctx, 0, &vault.InputValue{ClientID: "gone", Key: "k", Value: "v", Type: vault.SecretType}, root)
	require.NoError(t, err)
	value := "/vault/" + strconv.FormatInt(id.ID, 10)
	assert.Equal(t, http.StatusOK, f.do(t, "vendor", http.MethodGet, value, "").Code, "off: as before")

	f.turnOn(t)
	req := f.ask(t, `{"client_id":"c1","reason":"x","minutes":30}`)
	assert.Equal(t, http.StatusOK, f.do(t, "vendor", http.MethodGet, value, "").Code,
		"a device access requests never knew: as before")
	ofC1, err := f.al.vaultManager.Store(f.ctx, 0, &vault.InputValue{ClientID: "c1", Key: "k1", Value: "v", Type: vault.SecretType}, root)
	require.NoError(t, err)
	c1Value := "/vault/" + strconv.FormatInt(ofC1.ID, 10)

	c1, err := f.al.clientService.GetByID(f.ctx, "c1")
	require.NoError(t, err)
	require.NoError(t, f.al.clientService.GetRepo().Delete(f.ctx, c1)) // not through the API, which would end it
	_, err = f.db.Exec(`DELETE FROM clients WHERE id = 'c1'`)
	require.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodGet, c1Value, "").Code, "gone, with a request")
	w := f.do(t, "vendor", http.MethodGet, "/vault", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), `"client_id":"c1"`)
	assert.Contains(t, w.Body.String(), `"client_id":"gone"`)
	assert.Equal(t, http.StatusOK, f.do(t, "root", http.MethodGet, c1Value, "").Code)
	require.NoError(t, f.al.sweepAccessRequests(f.ctx))
	require.NoError(t, f.al.sweepAccessRequests(f.ctx))
	f.clock(2 * time.Minute)
	require.NoError(t, f.al.sweepAccessRequests(f.ctx))
	r, err := f.al.accessRequests.Get(f.ctx, root, req)
	require.NoError(t, err)
	assert.Equal(t, accessrequests.StateCancelled, r.State)
	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodGet, c1Value, "").Code, "also after")
}

// On an approval of one service, the remote session may not trust a host key (or certificate) it hasn't seen before.
func TestServiceApprovalTrustsNoNewHostKey(t *testing.T) {
	f := newAccessFixture(t)
	f.al.credentials = credentials.NewService(credentials.NewSQLiteStore(f.db, testLog), nil)
	f.turnOn(t)
	f.approve(t, f.ask(t, `{"client_id":"c1","reason":"x","minutes":30,"service":{"host":"127.0.0.1","port":3389}}`))
	prepare := func(user string) *remotesession.Plan {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/ws/remote-sessions", nil)
		req.SetBasicAuth(user, user)
		b := &remoteSessionBackend{al: f.al, owner: remotesession.Owner{Tenant: "default", Username: user}, recheck: f.al.loginRecheck(req)}
		p, err := b.Prepare(f.ctx, remotesession.Open{ClientID: "c1", Kind: remotesession.KindRDP})
		require.NoError(t, err)
		return p
	}
	p := prepare("vendor")
	assert.Contains(t, p.NoNewHostKey, "administrator")
	assert.False(t, p.CanAcceptHostKey)
	assert.Empty(t, prepare("root").NoNewHostKey)
}

// A refusal of the request itself (too many waiting) reaches the person with its status and reason, not as an internal
// error.
func TestTooManyRequestsReachThePerson(t *testing.T) {
	f := newAccessFixture(t)
	f.turnOn(t)
	for port := range 10 {
		f.ask(t, `{"client_id":"c1","reason":"x","minutes":30,"service":{"host":"127.0.0.1","port":`+strconv.Itoa(1000+port)+`}}`)
	}
	w := f.do(t, "vendor", http.MethodPost, "/access-requests", `{"client_id":"c1","reason":"x","minutes":30}`)
	assert.Equal(t, http.StatusTooManyRequests, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "waiting")
}

// In a cluster the API node's copy of a device another node holds follows that node's reports, so for a moment it
// may miss a tunnel the device has (or show the device disconnected), and a tunnel may be closed by the time the API
// node closes it. The answer to turning the setting on still lists every tunnel open before that the change closed,
// each closed by ID through the dispatcher.
func TestAccessRequestsListTunnelsClosedByTheDevicesNode(t *testing.T) {
	for _, how := range []string{"gone from the list", "not found", "looks disconnected"} {
		t.Run(how, func(t *testing.T) {
			f := newAccessFixture(t)
			c1, err := f.al.clientService.GetByID(f.ctx, "c1")
			require.NoError(t, err)
			var want []string
			for _, tun := range c1.GetTunnels() {
				want = append(want, tun.ID)
			}
			require.NotEmpty(t, want)
			if how == "not found" {
				f.closed.notFound = true
			}
			f.al.accessRequests.OnPolicyChange(func(tenant.ID) { // the device's node, on the change
				switch how {
				case "gone from the list":
					c1.SetTunnels(nil)
				case "looks disconnected": // this process's copy, for a moment
					c1.SetTunnels(nil)
					c1.SetDisconnectedNow()
				}
			})

			w := f.do(t, "root", http.MethodPut, "/access-requests/policies/site", `{"approver_group":"site-approvers","max_minutes":120}`)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var out struct {
				Data struct {
					Closed []closedPublicTunnel `json:"closed_public_tunnels"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
			var got []string
			for _, c := range out.Data.Closed {
				assert.Equal(t, "c1", c.ClientID)
				got = append(got, c.TunnelID)
			}
			assert.ElementsMatch(t, want, got)
		})
	}
}

// Turning the setting on while a node of an earlier release runs, or before the device processes may read it, is
// refused with the access requests' own code (not the public ports' one), and the reason.
func TestAccessRequestsNodesUpdatingCode(t *testing.T) {
	for name, set := range map[string]func(f *accessFixture){
		"earlier release": func(f *accessFixture) { f.al.accessRequestsVersionCheck = fakeNodes{updating: true} },
		"not granted":     func(f *accessFixture) { f.al.accessRequestsGrantCheck = fakeGrants{ungranted: true} },
	} {
		t.Run(name, func(t *testing.T) {
			f := newAccessFixture(t)
			set(f)
			w := f.do(t, "root", http.MethodPut, "/access-requests/policies/site", `{"max_minutes":120}`)
			assert.Equal(t, http.StatusConflict, w.Code)
			assert.Equal(t, "ERR_CODE_NODES_UPDATING", accessErrCode(t, w))
			assert.Equal(t, accessrequests.ErrCodeNodesUpdating, accessErrCode(t, w))
		})
	}
}

// The status says that access requests are here, so that the UI doesn't probe for them (a 404 in the console).
func TestAccessRequestsCapability(t *testing.T) {
	f := newAccessFixture(t)
	assert.True(t, f.al.statusCapabilities().AccessRequests)
	f.al.accessRequests = nil
	assert.False(t, f.al.statusCapabilities().AccessRequests)
}

// A UI or API client of 0.35 sends a policy without recorded_terminal_only: the stored value stays, and the answer
// and the audit log show the value in effect (M1).
func TestAPolicyOfAnOlderClientKeepsRecordedTerminalsOnly(t *testing.T) {
	f := newAccessFixture(t)
	w := f.do(t, "root", http.MethodPut, "/access-requests/policies/site",
		`{"approver_group":"site-approvers","max_minutes":120,"recorded_terminal_only":true}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	w = f.do(t, "root", http.MethodPut, "/access-requests/policies/site", `{"approver_group":"site-approvers","max_minutes":60}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var out struct {
		Data struct {
			Policy accessrequests.Policy `json:"policy"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	assert.True(t, out.Data.Policy.RecordedTerminalOnly, "the answer: the value in effect")
	assert.Equal(t, 60, out.Data.Policy.MaxMinutes)
	w = f.do(t, "root", http.MethodGet, "/access-requests/policies", "")
	assert.Contains(t, w.Body.String(), `"recorded_terminal_only":true`, "kept")
	var audited bool
	for _, e := range f.audit.entries {
		if e.ID == "policy:site" {
			audited = strings.Contains(e.Request, `"recorded_terminal_only":true`)
		}
	}
	assert.True(t, audited, "the audit log: the value in effect")

	w = f.do(t, "root", http.MethodPut, "/access-requests/policies/site", `{"max_minutes":60,"recorded_terminal_only":false}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = f.do(t, "root", http.MethodGet, "/access-requests/policies", "")
	assert.Contains(t, w.Body.String(), `"recorded_terminal_only":false`, "turned off when given")
}
