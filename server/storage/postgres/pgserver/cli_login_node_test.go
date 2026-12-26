package pgserver

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	pgusers "github.com/pohcee/procy-server/server/storage/postgres/users"
	"github.com/pohcee/procy-server/share/tenant"
)

// A CLI sign-in ("procy login") on a cluster without [oidc]: started at one node, approved at the other with a
// password session of the organization the CLI is to use, fetched at the first. The approval is checked again when
// the session is issued (without [oidc] only service accounts are refused, as when switching organizations).
func TestNodeCLILogin(t *testing.T) {
	d := pgtest.New(t)
	seedTenants(t, d)
	ctx := context.Background()
	require.NoError(t, AddUser(ctx, d.App, "a", "mia@example.com", testPassword, nil))
	ctxB := tenant.WithID(ctx, "b")
	store := pgusers.New(d.App)
	require.NoError(t, store.Invite(ctxB, "mia@example.com", []string{"Viewers"}, "bob"))
	require.NoError(t, store.AcceptInvitation(ctxB, "mia@example.com"))
	one := startNodeOn(t, d, nodeSettings{nodeID: "node-a"})
	two := startNodeOn(t, d, nodeSettings{nodeID: "node-b"})

	start := func(t *testing.T) (deviceCode, userCode string) {
		t.Helper()
		code, out := one.do(t, http.MethodPost, "/cli-login", "", map[string]string{"client_name": "laptop"})
		require.Equal(t, http.StatusOK, code, out["_raw"])
		data := out["data"].(map[string]any)
		return data["device_code"].(string), data["user_code"].(string)
	}
	poll := func(t *testing.T, deviceCode string) (int, map[string]any) {
		t.Helper()
		return one.do(t, http.MethodPost, "/cli-login/token", "", map[string]string{"device_code": deviceCode})
	}

	code, out := two.do(t, http.MethodPost, "/login?organization=b", "", map[string]string{"username": "mia@example.com", "password": testPassword})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	sessionB := out["data"].(map[string]any)["token"].(string)

	deviceCode, userCode := start(t)
	code, out = two.do(t, http.MethodGet, "/cli-login/"+userCode, sessionB, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "pending", out["data"].(map[string]any)["state"])
	code, out = two.do(t, http.MethodPost, "/cli-login/"+userCode+"/approve", sessionB, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])

	code, out = poll(t, deviceCode)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	data := out["data"].(map[string]any)
	assert.Equal(t, "mia@example.com", data["username"])
	assert.Equal(t, "b", data["organization"], "the organization of the approving session")
	tok := data["token"].(string)
	code, out = two.do(t, http.MethodGet, "/me", tok, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, []any{"Viewers"}, out["data"].(map[string]any)["groups"])
	// the CLI session switches organizations like any session
	code, out = two.do(t, http.MethodPost, "/me/organization", tok, map[string]string{"organization": "a"})
	require.Equal(t, http.StatusOK, code, out["_raw"])

	// mia becomes a service account of b after the approval: no session
	deviceCode, userCode = start(t)
	code, out = two.do(t, http.MethodPost, "/cli-login/"+userCode+"/approve", sessionB, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	_, err := d.Owner.Exec("UPDATE users SET sign_in = 'service' WHERE tenant_id = 'b' AND username = 'mia@example.com'")
	require.NoError(t, err)
	code, out = poll(t, deviceCode)
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	assert.Equal(t, "access_denied", errorCode(out))

	// platform operators approve their own CLI sign-in from the system tenant (procy login); the sign-in policy
	// still applies (with [oidc], operators' sessions are OIDC only; this server has none, so passwords sign in)
	deviceCode, userCode = start(t)
	opSession := one.login(t, "op")
	code, out = one.do(t, http.MethodGet, "/cli-login/"+userCode, opSession, nil)
	assert.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = one.do(t, http.MethodPost, "/cli-login/"+userCode+"/approve", opSession, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = poll(t, deviceCode)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "_system", out["data"].(map[string]any)["organization"])
	code, out = one.do(t, http.MethodGet, "/me", out["data"].(map[string]any)["token"].(string), nil)
	assert.Equal(t, http.StatusOK, code, out["_raw"])
}
