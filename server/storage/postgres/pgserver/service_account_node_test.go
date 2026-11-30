package pgserver

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// createServiceToken creates an API token of the service account user as the administrator admin and returns it.
func (h *nodeFixture) createServiceToken(t *testing.T, admin, user, name string) (prefix, token string) {
	t.Helper()
	code, out := h.do(t, http.MethodPost, "/users/"+user+"/tokens", admin, map[string]string{"name": name, "scope": "read+write"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	data := out["data"].(map[string]any)
	return data["prefix"].(string), data["token"].(string)
}

// Service accounts never sign in; their administrators manage their API tokens, which keep working where the
// organization requires Google sign-in.
func TestNodeServiceAccounts(t *testing.T) {
	h, fake, d := startOIDCNode(t)
	ctx := context.Background()
	bob := h.login(t, "bob")

	// a service account: any login, no password
	code, out := h.do(t, http.MethodPost, "/users", bob, map[string]any{"username": "ci-bot", "sign_in": "service", "groups": []string{"Viewers"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/users", bob, map[string]any{"username": "ci-pw", "sign_in": "service", "password": "a-long-password-123"})
	assert.Equal(t, http.StatusBadRequest, code, "a service account has no password: %s", out["_raw"])
	code, out = h.do(t, http.MethodGet, "/users", bob, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	byName := map[string]map[string]any{}
	for _, u := range out["data"].([]any) {
		byName[u.(map[string]any)["username"].(string)] = u.(map[string]any)
	}
	assert.Equal(t, "service", byName["ci-bot"]["sign_in"])

	// its administrators create its tokens; it uses them with basic auth
	prefix, tok := h.createServiceToken(t, bob, "ci-bot", "ci")
	code, out = h.basic(t, http.MethodGet, "/clients", "ci-bot", tok)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/users/ci-bot/tokens", bob, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	require.Len(t, out["data"], 1)
	assert.Equal(t, prefix, out["data"].([]any)[0].(map[string]any)["prefix"])

	// … but never a person's: members manage their own
	code, out = h.do(t, http.MethodGet, "/users/bob/tokens", bob, nil)
	assert.Equal(t, http.StatusConflict, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/users/bob/tokens", bob, map[string]string{"name": "x", "scope": "read"})
	assert.Equal(t, http.StatusConflict, code, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/users/nobody/tokens", bob, nil)
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])
	// nor another organization's
	alice := h.login(t, "alice")
	code, out = h.do(t, http.MethodGet, "/users/ci-bot/tokens", alice, nil)
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])

	// an existing member becomes a service account: its sessions and password sign-in end, its tokens stay
	code, out = h.do(t, http.MethodPost, "/users", bob, map[string]any{"username": "rollout", "password": "rollouts-long-password-1",
		"groups": []string{"Viewers"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/login", "", map[string]string{"username": "rollout", "password": "rollouts-long-password-1"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	rolloutSession := out["data"].(map[string]any)["token"].(string)
	code, out = h.do(t, http.MethodPost, "/me/tokens", rolloutSession, map[string]string{"name": "own", "scope": "read+write"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	ownTok := out["data"].(map[string]any)["token"].(string)
	code, out = h.do(t, http.MethodPut, "/users/rollout", bob, map[string]any{"sign_in": "service"})
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/clients", rolloutSession, nil)
	assert.Equal(t, http.StatusUnauthorized, code, "the session ended: %s", out["_raw"])
	code, out = h.do(t, http.MethodPost, "/login", "", map[string]string{"username": "rollout", "password": "rollouts-long-password-1"})
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])
	assert.Equal(t, "service_account", errorCode(out))
	code, out = h.basic(t, http.MethodGet, "/clients", "rollout", "rollouts-long-password-1")
	assert.Equal(t, http.StatusUnauthorized, code, "no password with basic auth either: %s", out["_raw"])
	code, out = h.basic(t, http.MethodGet, "/clients", "rollout", ownTok)
	assert.Equal(t, http.StatusOK, code, "the token it made itself stays: %s", out["_raw"])

	// nobody makes themselves one, and a member can't choose it
	code, out = h.do(t, http.MethodPut, "/users/bob", bob, map[string]any{"sign_in": "service"})
	assert.Equal(t, http.StatusConflict, code, out["_raw"])
	code, out = h.do(t, http.MethodPut, "/me/sign-in", bob, map[string]string{"method": "service"})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])

	// a service account with an email login doesn't sign in with Google either
	code, out = h.do(t, http.MethodPost, "/users", bob, map[string]any{"username": "robot@example.com", "sign_in": "service"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	fake.SignInAs(oidcfake.User{Subject: "google-robot", Email: "robot@example.com", EmailVerified: true})
	assert.Equal(t, "oidc_not_allowed", h.oidcSignIn(t, h).Get("error"))

	// the organization goes Google-only: people sign in with Google, the service account's token still works
	code, out = h.do(t, http.MethodPost, "/users", bob, map[string]any{"username": "bea@example.com", "password": "beas-long-password-1",
		"groups": []string{"Administrators"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	bea := h.oidcLogin(t, fake, "google-bea", "bea@example.com")
	code, out = h.do(t, http.MethodPut, "/organization/sign-in", bea, map[string]bool{"require_oidc": true})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.basic(t, http.MethodGet, "/clients", "ci-bot", tok)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/users", bea, map[string]any{"username": "deploy-bot", "sign_in": "service"})
	require.Equal(t, http.StatusCreated, code, "a service account needs no email where Google is required: %s", out["_raw"])
	code, out = h.do(t, http.MethodPost, "/users", bea, map[string]any{"username": "dana", "groups": []string{"Viewers"}})
	assert.Equal(t, http.StatusBadRequest, code, "a person's login must be an email address there: %s", out["_raw"])

	// rotation: a new token, then the old one is revoked (a failed basic auth briefly bans the login, so the
	// new token is checked first)
	_, tok2 := h.createServiceToken(t, bea, "ci-bot", "ci-2026-12")
	code, out = h.do(t, http.MethodDelete, "/users/ci-bot/tokens/"+prefix, bea, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	code, out = h.basic(t, http.MethodGet, "/clients", "ci-bot", tok2)
	assert.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.basic(t, http.MethodGet, "/clients", "ci-bot", tok)
	assert.Equal(t, http.StatusUnauthorized, code, out["_raw"])

	var n int
	require.NoError(t, d.Owner.GetContext(ctx, &n, "SELECT count(*) FROM auditlog WHERE tenant_id = 'b' AND application = 'auth.user.token'"))
	assert.Equal(t, 3, n, "the administrators' token changes are in the organization's audit log")
}

// Without [oidc], service accounts work the same (Postgres).
func TestNodeServiceAccountsWithoutOIDC(t *testing.T) {
	d := pgtest.New(t)
	seedTenants(t, d)
	h := startNodeOn(t, d, nodeSettings{})
	bob := h.login(t, "bob")
	code, out := h.do(t, http.MethodPost, "/users", bob, map[string]any{"username": "ci-bot", "sign_in": "service"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	_, tok := h.createServiceToken(t, bob, "ci-bot", "ci")
	code, out = h.basic(t, http.MethodGet, "/clients", "ci-bot", tok)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/users", bob, map[string]any{"username": "carl", "password": "carls-long-password-1"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	carl := h.login2(t, "carl", "carls-long-password-1")
	code, out = h.do(t, http.MethodPut, "/users/carl", bob, map[string]any{"sign_in": "service"})
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/clients", carl, nil)
	assert.Equal(t, http.StatusUnauthorized, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/login", "", map[string]string{"username": "carl", "password": "carls-long-password-1"})
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])
	assert.Equal(t, "service_account", errorCode(out))
}

func (h *nodeFixture) login2(t *testing.T, user, password string) string {
	t.Helper()
	code, out := h.do(t, http.MethodPost, "/login", "", map[string]string{"username": user, "password": password})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	return out["data"].(map[string]any)["token"].(string)
}

// An expired password blocks only the password: the account's API tokens keep working (Google-only members
// never change a password they don't use), and the password gets 401, not a server error.
func TestNodeTokenWorksWithExpiredPassword(t *testing.T) {
	d := pgtest.New(t)
	seedTenants(t, d)
	h := startNodeOn(t, d, nodeSettings{})
	alice := h.login(t, "alice")
	code, out := h.do(t, http.MethodPost, "/me/tokens", alice, map[string]string{"name": "cli", "scope": "read+write"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	tok := out["data"].(map[string]any)["token"].(string)

	_, err := d.Owner.Exec("UPDATE accounts SET password_expired = true WHERE username = 'alice'")
	require.NoError(t, err)

	code, out = h.basic(t, http.MethodGet, "/clients", "alice", tok)
	assert.Equal(t, http.StatusOK, code, "the token works: %s", out["_raw"])
	code, out = h.basic(t, http.MethodGet, "/clients", "alice", testPassword)
	assert.Equal(t, http.StatusUnauthorized, code, out["_raw"])
	assert.Contains(t, out["_raw"], "password has expired")
}
