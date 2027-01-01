package chserver

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/query"
	"github.com/pohcee/procy-server/share/tenant"
)

func signedToken(key ed25519.PrivateKey, kid string, claims map[string]any) string {
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	s := enc(map[string]string{"alg": "EdDSA", "kid": kid}) + "." + enc(claims)
	return s + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(s)))
}

func TestApplicationsAPI(t *testing.T) {
	a, _ := newDirectDevicesAPI(t)
	pub, key, _ := ed25519.GenerateKey(nil)
	enc := base64.RawURLEncoding.EncodeToString
	app := map[string]any{"id": "viewer", "name": "Viewer", "keys": []map[string]string{{"id": "v1", "key": enc(pub)}},
		"origins": []string{"https://app.example.com"}, "targets": []string{"127.0.0.1:8090"}, "path": "direct"}
	code, _ := a.do("tunnels", http.MethodPost, "/organization/direct/applications", app)
	assert.Equal(t, http.StatusForbidden, code, "only administrators approve")
	var set directSettingPayload
	a.data("root", http.MethodPost, "/organization/direct/applications", app, &set)
	require.Len(t, set.Applications, 1)
	assert.Equal(t, "root", set.Applications[0].ApprovedBy)
	assert.True(t, set.Applications[0].Enabled)

	signer, kid := key, "v1"
	ask := func(method, path, act string, body any, change ...func(r *http.Request)) (int, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/api/v1/direct/"+string(tenant.Default)+path, bytes.NewReader(b))
		device := ""
		if len(path) > 9 {
			device = path[9:]
		}
		req.Header.Set("Authorization", "Bearer "+signedToken(signer, kid, map[string]any{"aud": introduce.ManageAudience, "iss": "viewer",
			"device": device, "act": act, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix()}))
		for _, c := range change {
			c(req)
		}
		rec := httptest.NewRecorder()
		a.al.router.ServeHTTP(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	refused := func(want string, code int, out map[string]any) {
		t.Helper()
		assert.GreaterOrEqual(t, code, 400)
		assert.Equal(t, want, out["code"])
	}

	code, out := ask(http.MethodGet, "/devices/c1", "read", nil)
	require.Equal(t, 200, code, out)
	assert.Nil(t, out["tunnel"])
	code, out = ask(http.MethodPut, "/devices/c1", "read", map[string]any{"target": "127.0.0.1:8090"})
	refused("refused", code, out)
	code, out = ask(http.MethodGet, "/devices/c1", "read", nil, func(r *http.Request) { r.Header.Set("Origin", "https://app.example.com") })
	refused("refused", code, out)
	code, out = ask(http.MethodGet, "/devices/c1", "read", nil, func(r *http.Request) { r.Header.Del("Authorization") })
	refused("refused", code, out)
	code, out = ask(http.MethodGet, "/devices/gone", "read", nil)
	refused("not_found", code, out)
	code, out = ask(http.MethodPut, "/devices/c1", "write", map[string]any{"target": "127.0.0.1:22"})
	refused("target_not_allowed", code, out)
	code, out = ask(http.MethodPut, "/devices/c1", "write", map[string]any{"target": "127.0.0.1:8090", "path": "direct_first"})
	refused("path_not_allowed", code, out)
	code, out = ask(http.MethodPut, "/devices/c1", "write", map[string]any{"target": "127.0.0.1:8090"})
	require.Equal(t, 200, code, out)
	assert.Equal(t, map[string]any{"target": "127.0.0.1:8090", "enabled": true, "path": "direct"}, out["tunnel"])

	// a tunnel that an administrator made is never touched
	a.data("root", http.MethodPut, "/clients/private/direct", map[string]any{"tunnel": map[string]any{"name": "x", "target": "127.0.0.1:8090", "enabled": true}}, &struct{}{})
	code, out = ask(http.MethodPut, "/devices/private", "write", map[string]any{"enabled": false})
	refused("taken", code, out)

	// new keys, signed for with the old one
	pub2, key2, _ := ed25519.GenerateKey(nil)
	code, out = ask(http.MethodPut, "/keys", "keys", map[string]any{"keys": []map[string]string{{"id": "v2", "key": enc(pub2)}}})
	require.Equal(t, 200, code, out)
	code, out = ask(http.MethodGet, "/devices/c1", "read", nil)
	refused("refused", code, out)
	signer, kid = key2, "v2"
	code, _ = ask(http.MethodGet, "/devices/c1", "read", nil)
	assert.Equal(t, 200, code)

	// off, it can do nothing; its tunnels go with it
	a.data("root", http.MethodPut, "/organization/direct/applications/viewer", map[string]any{"enabled": false}, &set)
	code, out = ask(http.MethodGet, "/devices/c1", "read", nil)
	refused("refused", code, out)
	set = directSettingPayload{}
	a.data("root", http.MethodDelete, "/organization/direct/applications/viewer", nil, &set)
	assert.Empty(t, set.Applications)
	var v directDeviceView
	a.data("root", http.MethodGet, "/clients/c1/direct", nil, &v)
	assert.Nil(t, v.Web)

	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{
		Sorts: []query.SortOption{{Column: "timestamp", IsASC: true}}, Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(t, err)
	n := 0
	for _, e := range entries {
		if e.Username == "Viewer (application)" {
			n++
			assert.Contains(t, []string{auditlog.ApplicationClientDirect, auditlog.ApplicationOrganizationDirect}, e.Application)
			assert.Empty(t, e.RemoteIP)
		}
	}
	assert.Equal(t, 2, n, "the tunnel and the keys")
}

func TestDirectStatusAPI(t *testing.T) {
	a, _ := newDirectDevicesAPI(t)
	list := func(user string) (out []directStatus) {
		a.data(user, http.MethodGet, "/direct-status", nil, &out)
		return out
	}
	assert.Empty(t, list("root"), "nobody uses it")
	a.data("root", http.MethodPut, "/organization/direct", map[string]any{"keys": []any{}, "origins": []any{}, "procy_path": "direct_first"}, &struct{}{})
	all := list("root")
	assert.Greater(t, len(all), len(list("tunnels")))
	for _, s := range all {
		assert.Contains(t, []string{directconn.DirectUnknown, directconn.DirectUnlikely, directconn.DirectWorks, directconn.DirectDepends}, s.State)
	}
	var clients []struct{ ID string }
	a.data("root", http.MethodGet, "/clients?filter[direct]=unknown,unlikely,works,depends&fields[clients]=id", nil, &clients)
	assert.Len(t, clients, len(all))
	a.data("root", http.MethodGet, "/clients?filter[direct]=other&fields[clients]=id", nil, &clients)
	assert.Empty(t, clients)
}
