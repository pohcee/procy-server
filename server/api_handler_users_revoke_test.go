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
