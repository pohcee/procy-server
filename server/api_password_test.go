package chserver

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/oidc"
)

// RemovePassword implements users.PasswordRemover.
func (g *groupUsers) RemovePassword(ctx context.Context, name string) error {
	u, _ := g.GetByUsername(ctx, name)
	if u == nil {
		return nil
	}
	u.Password, u.PasswordExpired = "", nil
	g.store(name, u)
	return nil
}

// linkedIdentities has every user linked to Google.
type linkedIdentities struct{ fakeIdentities }

func (linkedIdentities) Linked(_ context.Context, names []string) (map[string][]string, error) {
	res := map[string][]string{}
	for _, n := range names {
		res[n] = []string{"google"}
	}
	return res, nil
}

// passwordOnly is an organization policy that sets its members to password sign-in.
type passwordOnly struct{ memberPolicies }

func (passwordOnly) Policy(context.Context, string) (oidc.Policy, error) {
	return oidc.Policy{Method: oidc.MethodPassword}, nil
}

func newPasswordAPI(t *testing.T, store oidc.Store) *sshKeysAPI {
	a := newSSHKeysAPI(t)
	a.al.oidcLogin = &oidcLogin{store: store, providers: []*oidc.Provider{oidc.NewProvider(chconfig.OIDCProvider{
		ID: "google", Type: chconfig.OIDCTypeGoogle, ClientID: "c", ClientSecret: "s", ButtonLabel: "Sign in with Google"}, "", nil)}}
	a.al.initRouter()
	return a
}

// withGoogle is a session of user that signed in with Google.
func (a *sshKeysAPI) withGoogle(user string) string {
	ctx := bearer.WithAuthProvider(bearer.WithAuthMethod(storageTestCtx(), bearer.AuthMethodOIDC), "google")
	token, err := bearer.CreateAuthToken(ctx, a.al.apiSessions, a.al.config.API.JWTSecret, time.Minute, user, bearer.ScopesAllExcluding2FaCheck, "test", "127.0.0.1")
	require.NoError(a.t, err)
	return "session " + token
}

func (a *sshKeysAPI) hasPassword(session string) bool {
	a.t.Helper()
	var me struct {
		HasPassword *bool `json:"has_password"`
	}
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusOK, session, http.MethodGet, "/me", nil), &me))
	require.NotNil(a.t, me.HasPassword)
	return *me.HasPassword
}

func (a *sshKeysAPI) passphraseReason(session string) string {
	a.t.Helper()
	status, body := a.do(session, http.MethodGet, "/me/ssh-keys", nil)
	require.Equal(a.t, http.StatusOK, status, body)
	var res struct {
		Meta struct {
			Required bool   `json:"passphrase_required"`
			Reason   string `json:"passphrase_reason"`
		} `json:"meta"`
	}
	require.NoError(a.t, json.Unmarshal([]byte(body), &res))
	assert.Equal(a.t, res.Meta.Reason != "", res.Meta.Required)
	return res.Meta.Reason
}

func TestRemoveMyPassword(t *testing.T) {
	t.Run("a password that an administrator set", func(t *testing.T) {
		a := newPasswordAPI(t, &linkedIdentities{})
		a.reset("tunnels", "reset-password")
		theirs := a.signIn("tunnels", "reset-password", "")
		mine := a.withGoogle("tunnels")
		assert.True(t, a.hasPassword(mine))
		assert.Equal(t, "password", a.passphraseReason(mine))
		a.ok(http.StatusConflict, mine, http.MethodPost, "/me/ssh-keys", plainKey)

		a.ok(http.StatusNoContent, mine, http.MethodDelete, "/me/password", nil)
		assert.False(t, a.hasPassword(mine))
		a.ok(http.StatusUnauthorized, theirs, http.MethodGet, "/me", nil)
		_, body := a.do("", http.MethodPost, "/login", map[string]any{"username": "tunnels", "password": "reset-password"})
		assert.NotContains(t, body, `"token"`)
		assert.Empty(t, a.passphraseReason(mine))
		a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", plainKey)
		// again: nothing left to remove
		a.ok(http.StatusNoContent, mine, http.MethodDelete, "/me/password", nil)
		assert.Equal(t, []string{"open"}, a.keyNames("tunnels"))
	})
	t.Run("not from a session that signed in with the password", func(t *testing.T) {
		a := newPasswordAPI(t, &linkedIdentities{})
		a.ok(http.StatusForbidden, a.as("tunnels"), http.MethodDelete, "/me/password", nil)
		assert.True(t, a.hasPassword(a.withGoogle("tunnels")))
	})
	t.Run("not before an identity is linked", func(t *testing.T) {
		a := newPasswordAPI(t, &fakeIdentities{})
		a.ok(http.StatusConflict, a.withGoogle("tunnels"), http.MethodDelete, "/me/password", nil)
	})
	t.Run("not where the member signs in with the password only", func(t *testing.T) {
		a := newPasswordAPI(t, &linkedIdentities{})
		a.al.signInPolicies = &passwordOnly{}
		_, body := a.do(a.withGoogle("tunnels"), http.MethodDelete, "/me/password", nil)
		assert.Contains(t, body, "you need your password there")
		u, err := a.users.GetByUsername(storageTestCtx(), "tunnels")
		require.NoError(t, err)
		assert.NotEmpty(t, u.Password)
	})
}
