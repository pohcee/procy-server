package chserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/api/session"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/preferences"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/tenant"
)

// deletableUsersService accepts Delete, which the single-user provider doesn't support.
type deletableUsersService struct {
	UserService
}

func (deletableUsersService) Delete(context.Context, string) error { return nil }

func TestDeletingAUserRevokesTheirSessionsAndAPITokens(t *testing.T) {
	ctx := tenant.WithID(context.Background(), tenant.Default)
	sessions := newEmptyAPISessionCache(t)
	_, err := sessions.Save(ctx, session.APISession{Username: "bob", ExpiresAt: time.Now().Add(time.Hour)})
	require.NoError(t, err)

	tokens := authorization.NewManager(
		CommonAPITokenTestDb(t, "bob", "bobprefx", "bob's token", authorization.APITokenReadWrite, "bobs-secret-token-value-0123456789"))

	db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), clientsmigration.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	prefs := preferences.NewSQLiteStore(db, testLog)
	_, err = prefs.Merge(ctx, "bob", json.RawMessage(`{"theme":"dark"}`))
	require.NoError(t, err)

	al := &APIListener{
		preferences:  prefs,
		Logger:       testLog,
		apiServices:  &apiServices{config: &chconfig.Config{}},
		userService:  deletableUsersService{UserService: users.NewAPIService(users.NewStaticProvider(nil), false, 0, -1)},
		apiSessions:  sessions,
		tokenManager: tokens,
	}

	req := httptest.NewRequest("DELETE", "/api/v1/users/bob", nil).WithContext(ctx)
	req = mux.SetURLVars(req, map[string]string{routes.ParamUserID: "bob"})
	w := httptest.NewRecorder()
	al.handleDeleteUser(w, req)
	require.Equal(t, http.StatusNoContent, w.Code)

	remaining, err := sessions.GetAllByUser(ctx, "bob")
	require.NoError(t, err)
	assert.Empty(t, remaining, "a deleted user's sessions must be revoked")

	left, err := tokens.GetAll(ctx, "bob")
	require.NoError(t, err)
	assert.Empty(t, left, "a deleted user's API tokens must be revoked")

	doc, err := prefs.Get(ctx, "bob")
	require.NoError(t, err)
	assert.JSONEq(t, "{}", string(doc), "another user of that name must not get a deleted user's preferences")
}

// listedUsersService lists fixed users and records deletions.
type listedUsersService struct {
	UserService
	all     []*users.User
	deleted []string
}

func (s *listedUsersService) GetAll(context.Context) ([]*users.User, error) { return s.all, nil }
func (s *listedUsersService) Delete(_ context.Context, name string) error {
	s.deleted = append(s.deleted, name)
	return nil
}

func TestDeletingTheLastOperatorIsRefused(t *testing.T) {
	svc := &listedUsersService{all: []*users.User{
		{Username: "op@example.com", Groups: []string{users.Administrators}},
		{Username: "viewer@example.com", Groups: []string{"Viewers"}},
	}}
	al := &APIListener{Logger: testLog, apiServices: &apiServices{config: &chconfig.Config{}}, userService: svc,
		apiSessions: newEmptyAPISessionCache(t), tokenManager: authorization.NewManager(CommonAPITokenTestDb(t, "x", "xprefixx", "x", authorization.APITokenReadWrite, "x-secret-token-value-0123456789"))}
	del := func(tid tenant.ID, name string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("DELETE", "/api/v1/users/"+name, nil).WithContext(tenant.WithID(context.Background(), tid))
		req = mux.SetURLVars(req, map[string]string{routes.ParamUserID: name})
		w := httptest.NewRecorder()
		al.handleDeleteUser(w, req)
		return w
	}
	w := del(operator.SystemTenant, "op@example.com")
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "op@example.com is the only platform operator")
	assert.Empty(t, svc.deleted)

	assert.Equal(t, http.StatusNoContent, del(operator.SystemTenant, "viewer@example.com").Code, "not an operator")
	assert.Equal(t, http.StatusNoContent, del(tenant.Default, "op@example.com").Code, "organizations are unchanged")
	svc.all = append(svc.all, &users.User{Username: "op2@example.com", Groups: []string{users.Administrators}})
	assert.Equal(t, http.StatusNoContent, del(operator.SystemTenant, "op@example.com").Code, "another operator stays")
	assert.Equal(t, []string{"viewer@example.com", "op@example.com", "op@example.com"}, svc.deleted)
}
