package chserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/tenant"
)

func (p *hashingAuthProvider) SetPassword(_ context.Context, id, password string) (bool, error) {
	if _, ok := p.hashes[id]; !ok {
		return false, nil
	}
	h, err := clientsauth.HashPassword(password)
	if err != nil {
		return false, err
	}
	p.hashes[id] = h
	return true, nil
}

// noSetterProvider is writeable but can't change passwords.
type noSetterProvider struct{ clientsauth.Provider }

func postClientAuthPassword(t *testing.T, p clientsauth.Provider, authWrite bool, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	al := APIListener{
		apiServices: &apiServices{
			config: &chconfig.Config{
				Server: chconfig.ServerConfig{AuthWrite: authWrite},
				API:    chconfig.APIConfig{MaxRequestBytes: 1024 * 1024},
			},
			clientAuthProvider: p,
		},
		Logger: testLog,
	}
	useLocalDispatcher(&al)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/clients-auth/"+id+"/password", strings.NewReader(body))
	req = req.WithContext(tenant.WithID(req.Context(), tenant.Default))
	req = mux.SetURLVars(req, map[string]string{routes.ParamClientAuthID: id})
	w := httptest.NewRecorder()
	http.HandlerFunc(al.handlePostClientAuthPassword).ServeHTTP(w, req)
	return w
}

func passwordOf(t *testing.T, w *httptest.ResponseRecorder) clientsauth.ClientAuth {
	t.Helper()
	var resp struct {
		Data clientsauth.ClientAuth `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp), w.Body.String())
	return resp.Data
}

func TestHandlePostClientAuthPassword(t *testing.T) {
	for _, tc := range []struct {
		name, body, wantPassword string
	}{
		{"empty body generates", "", ""},
		{"empty object generates", "{}", ""},
		{"empty password generates", `{"password":""}`, ""},
		{"given password", `{"password":"new-pswd"}`, "new-pswd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := clientsauth.NewMockFileProvider([]*clientsauth.ClientAuth{cl1, cl2}, t)
			w := postClientAuthPassword(t, p, true, cl1.ID, tc.body)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			got := passwordOf(t, w)
			assert.Equal(t, cl1.ID, got.ID)
			if tc.wantPassword != "" {
				assert.Equal(t, tc.wantPassword, got.Password)
			} else {
				assert.GreaterOrEqual(t, len(got.Password), 20, "generated")
			}
			ctx := tenant.WithID(context.Background(), tenant.Default)
			ok, err := clientsauth.Verify(ctx, p, cl1.ID, []byte(got.Password))
			require.NoError(t, err)
			assert.True(t, ok, "the new password works")
			ok, err = clientsauth.Verify(ctx, p, cl1.ID, []byte(cl1.Password))
			require.NoError(t, err)
			assert.False(t, ok, "the old one doesn't")
			other, err := p.Get(ctx, cl2.ID)
			require.NoError(t, err)
			assert.Equal(t, cl2.Password, other.Password, "other credentials are kept")
		})
	}
}

func TestHandlePostClientAuthPasswordHashed(t *testing.T) {
	p := &hashingAuthProvider{hashes: map[string]string{}}
	ctx := tenant.WithID(context.Background(), tenant.Default)
	_, err := p.Add(ctx, &clientsauth.ClientAuth{ID: "dev-1", Password: "old-pswd"})
	require.NoError(t, err)

	w := postClientAuthPassword(t, p, true, "dev-1", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got := passwordOf(t, w)
	assert.True(t, clientsauth.IsHash(p.hashes["dev-1"]), "stored as a hash")
	ok, err := clientsauth.Verify(ctx, p, "dev-1", []byte(got.Password))
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = clientsauth.Verify(ctx, p, "dev-1", []byte("old-pswd"))
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestHandlePostClientAuthPasswordRefused(t *testing.T) {
	file := func() clientsauth.Provider { return clientsauth.NewMockFileProvider([]*clientsauth.ClientAuth{cl1}, t) }
	for _, tc := range []struct {
		name      string
		provider  clientsauth.Provider
		authWrite bool
		id, body  string
		wantCode  int
		wantErr   string
	}{
		{"unknown id", file(), true, "nope", "", http.StatusNotFound, ErrCodeClientAuthNotFound},
		{"short password", file(), true, cl1.ID, `{"password":"ab"}`, http.StatusBadRequest, ErrCodeInvalidRequest},
		{"invalid json", file(), true, cl1.ID, `{"password":`, http.StatusBadRequest, ""},
		{"unknown field", file(), true, cl1.ID, `{"pass":"abcdef"}`, http.StatusBadRequest, ""},
		{"read only", file(), false, cl1.ID, "", http.StatusMethodNotAllowed, ErrCodeClientAuthRO},
		{"single client", clientsauth.NewSingleProvider(cl1.ID, cl1.Password), true, cl1.ID, "", http.StatusMethodNotAllowed, ErrCodeClientAuthSingleClient},
		{"provider can't set", noSetterProvider{file()}, true, cl1.ID, "", http.StatusMethodNotAllowed, ErrCodeClientAuthPasswordNotSupported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := postClientAuthPassword(t, tc.provider, tc.authWrite, tc.id, tc.body)
			require.Equal(t, tc.wantCode, w.Code, w.Body.String())
			if tc.wantErr != "" {
				assert.Contains(t, w.Body.String(), tc.wantErr)
			}
			assert.NotContains(t, w.Body.String(), cl1.Password)
		})
	}
}
