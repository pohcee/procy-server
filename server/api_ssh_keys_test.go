package chserver

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/membership"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/share/query"
	"github.com/pohcee/procy-server/share/tenant"
)

type sshKeysAPI struct {
	*terminalAPI
}

func newSSHKeysAPI(t *testing.T, change ...func(*chconfig.Config)) *sshKeysAPI {
	return &sshKeysAPI{terminalAPI: newTerminalAPI(t, change...)}
}

// as returns the user argument of do for a new login session of user.
func (a *sshKeysAPI) as(user string) string {
	token, _ := a.login(user)
	return "session " + token
}

// asGoogle is as for a session that signed in with OIDC.
func (a *sshKeysAPI) asGoogle(user string) string {
	ctx := bearer.WithAuthMethod(storageTestCtx(), bearer.AuthMethodOIDC)
	token, err := bearer.CreateAuthToken(ctx, a.al.apiSessions, a.al.config.API.JWTSecret, time.Minute, user, bearer.ScopesAllExcluding2FaCheck, "test", "127.0.0.1")
	require.NoError(a.t, err)
	return "session " + token
}

// addKey adds a key of a user who chose their password, unless something else is known of it.
func (a *sshKeysAPI) addKey(user, name, passphrase string) sshkeys.Key {
	a.t.Helper()
	known, err := a.repos.SSHKeys.ForeignPassword(storageTestCtx(), user)
	require.NoError(a.t, err)
	if known == "" {
		require.NoError(a.t, a.repos.SSHKeys.SetForeignPassword(storageTestCtx(), user, sshkeys.OwnPasswordMark(&users.User{Username: user, Password: userPassword})))
	}
	var k sshkeys.Key
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusCreated, a.as(user), http.MethodPost, "/me/ssh-keys",
		map[string]any{"name": name, "generate": true, "passphrase": passphrase}), &k))
	return k
}

func (a *sshKeysAPI) keyNames(user string) []string {
	a.t.Helper()
	keys, err := a.repos.SSHKeys.List(storageTestCtx(), user)
	require.NoError(a.t, err)
	out := []string{}
	for _, k := range keys {
		out = append(out, k.Name)
	}
	return out
}

func (a *sshKeysAPI) keyAudit() []*auditlog.Entry {
	a.t.Helper()
	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{
		Sorts: []query.SortOption{{Column: "timestamp", IsASC: true}}, Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(a.t, err)
	var res []*auditlog.Entry
	for _, e := range entries {
		if e.Application == auditlog.ApplicationUserSSHKey {
			res = append(res, e)
		}
	}
	return res
}

func TestSSHKeyRoutes(t *testing.T) {
	a := newSSHKeysAPI(t)
	jane := a.as("tunnels")
	var status struct {
		Capabilities map[string]bool `json:"capabilities"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, jane, http.MethodGet, "/status", nil), &status))
	assert.True(t, status.Capabilities["ssh_keys"])

	assert.JSONEq(t, `[]`, string(a.ok(http.StatusOK, jane, http.MethodGet, "/me/ssh-keys", nil)))
	one := a.addKey("tunnels", "laptop", "")
	two := a.addKey("tunnels", "phone", "long enough")
	a.ok(http.StatusUnauthorized, jane, http.MethodGet, "/me", nil) // the first one without a passphrase ended it
	jane = a.as("tunnels")
	assert.True(t, one.Default)
	assert.True(t, two.HasPassphrase)
	assert.Regexp(t, `^ssh-ed25519 \S+ tunnels \(Procy\)$`, one.PublicKey)

	var changed sshkeys.Key
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, jane, http.MethodPut, fmt.Sprintf("/me/ssh-keys/%d", two.ID),
		map[string]any{"name": "tablet", "username": "root", "default": true}), &changed))
	assert.Equal(t, "tablet root true", fmt.Sprint(changed.Name, " ", changed.Login, " ", changed.Default))
	assert.Equal(t, []string{"tablet", "laptop"}, a.keyNames("tunnels"))

	// nobody else reaches them by their id, not even an administrator
	for _, other := range []string{a.as("vault"), a.as("root")} {
		assert.JSONEq(t, `[]`, string(a.ok(http.StatusOK, other, http.MethodGet, "/me/ssh-keys", nil)))
		a.ok(http.StatusNotFound, other, http.MethodPut, fmt.Sprintf("/me/ssh-keys/%d", one.ID), map[string]any{"name": "x"})
		a.ok(http.StatusNotFound, other, http.MethodDelete, fmt.Sprintf("/me/ssh-keys/%d", one.ID), nil)
	}
	a.ok(http.StatusNoContent, jane, http.MethodDelete, fmt.Sprintf("/me/ssh-keys/%d", one.ID), nil)
	a.ok(http.StatusNotFound, jane, http.MethodDelete, fmt.Sprintf("/me/ssh-keys/%d", one.ID), nil)
	a.ok(http.StatusBadRequest, jane, http.MethodDelete, "/me/ssh-keys/x", nil)
	a.ok(http.StatusBadRequest, jane, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "x", "private_key": "PuTTY-User-Key-File-3: x"})

	// administrators see who has which key, and remove them
	path := fmt.Sprintf("/users/tunnels/ssh-keys/%d", two.ID)
	for user, code := range map[string]int{a.as("vault"): http.StatusForbidden, jane: http.StatusForbidden} {
		a.ok(code, user, http.MethodGet, "/users/tunnels/ssh-keys", nil)
		a.ok(code, user, http.MethodDelete, path, nil)
	}
	root := a.as("root")
	var list []map[string]any
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, root, http.MethodGet, "/users/tunnels/ssh-keys", nil), &list))
	require.Len(t, list, 1)
	assert.Equal(t, map[string]any{"id": float64(two.ID), "name": "tablet", "fingerprint": two.Fingerprint, "created_at": list[0]["created_at"],
		"last_used_at": nil}, list[0])
	a.ok(http.StatusNotFound, root, http.MethodGet, "/users/nobody/ssh-keys", nil)
	a.ok(http.StatusNotFound, root, http.MethodDelete, fmt.Sprintf("/users/vault/ssh-keys/%d", two.ID), nil)
	a.ok(http.StatusNoContent, root, http.MethodDelete, path, nil)
	assert.Empty(t, a.keyNames("tunnels"))

	actions := []string{}
	for _, e := range a.keyAudit() {
		actions = append(actions, e.Username+" "+e.Action)
		assert.Contains(t, e.Request, "SHA256:")
		assert.Contains(t, e.Request, `"user":"tunnels"`)
	}
	assert.Equal(t, []string{"tunnels create", "tunnels create", "tunnels update", "tunnels delete", "root delete"}, actions)
}

// A key belongs to the person who signs in: API tokens and passwords sent with requests can't list, make or change any.
func TestSSHKeysNeedALoginSession(t *testing.T) {
	a := newSSHKeysAPI(t)
	k := a.addKey("tunnels", "laptop", "")
	hash, err := users.GenerateTokenHash("token-of-tunnels-0123456789")
	require.NoError(t, err)
	require.NoError(t, a.al.tokenManager.Create(storageTestCtx(), &authorization.APIToken{
		Username: "tunnels", Prefix: "tunnel12", Name: "script", Scope: authorization.APITokenReadWrite, Token: hash}))
	one := fmt.Sprintf("/me/ssh-keys/%d", k.ID)
	for _, user := range []string{"tunnels", "tunnels:tunnel12_token-of-tunnels-0123456789"} {
		a.ok(http.StatusOK, user, http.MethodGet, "/me", nil)
		a.ok(http.StatusForbidden, user, http.MethodGet, "/me/ssh-keys", nil)
		a.ok(http.StatusForbidden, user, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "x", "generate": true})
		a.ok(http.StatusForbidden, user, http.MethodPut, one, map[string]any{"name": "x"})
		a.ok(http.StatusForbidden, user, http.MethodDelete, one, nil)
	}
	assert.Equal(t, []string{"laptop"}, a.keyNames("tunnels"))
}

// What somebody else changes of how a user signs in deletes the keys that only the sign-in protects.
func TestSSHKeysGoWhenOthersChangeTheSignIn(t *testing.T) {
	for name, tc := range map[string]struct {
		method, path string
		body         any
		left         []string
		at           string // the user's name afterwards
	}{
		"password":        {http.MethodPut, "/users/tunnels", map[string]any{"password": "reset-password"}, []string{"locked"}, "tunnels"},
		"2fa address":     {http.MethodPut, "/users/tunnels", map[string]any{"two_fa_send_to": "x@example.com"}, []string{"locked"}, "tunnels"},
		"2fa and groups":  {http.MethodPut, "/users/tunnels", map[string]any{"two_fa_send_to": "x@example.com", "groups": []string{"tunnels"}}, []string{"locked"}, "tunnels"},
		"totp secret":     {http.MethodDelete, "/users/tunnels/totp-secret", nil, []string{"locked"}, "tunnels"},
		"name":            {http.MethodPut, "/users/tunnels", map[string]any{"username": "other"}, []string{"locked"}, "other"},
		"name of another": {http.MethodDelete, "/users/tunnels", nil, []string{}, "tunnels"},
		"groups":          {http.MethodPut, "/users/tunnels", map[string]any{"groups": []string{"tunnels", "vault"}}, []string{"open", "locked"}, "tunnels"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newSSHKeysAPI(t)
			a.al.config.API.TotPEnabled = true
			a.al.userService.(*users.APIService).TwoFAOn = true
			a.addKey("tunnels", "open", "")
			a.addKey("tunnels", "locked", "long enough")
			a.ok(http.StatusNoContent, a.as("root"), tc.method, tc.path, tc.body)
			assert.Equal(t, tc.left, a.keyNames(tc.at))
			if tc.at != "tunnels" {
				assert.Empty(t, a.keyNames("tunnels"))
			}
			if len(tc.left) < 2 {
				var removed []string
				for _, e := range a.keyAudit() {
					if e.Action == auditlog.ActionDelete {
						removed = append(removed, e.Username)
						assert.Contains(t, e.Request, `"reason":`)
					}
				}
				assert.Len(t, removed, 2-len(tc.left))
				assert.Subset(t, []string{"root"}, removed)
			}
		})
	}
}

// Clients send back what they have read.
func TestSSHKeysStayWhenNothingChanges(t *testing.T) {
	a := newSSHKeysAPI(t)
	a.al.userService.(*users.APIService).TwoFAOn = true
	a.addKey("tunnels", "old", "")
	same := map[string]any{"username": "tunnels", "two_fa_send_to": "x@example.com", "groups": []string{"tunnels"}}
	a.ok(http.StatusNoContent, a.as("root"), http.MethodPut, "/users/tunnels", same)
	assert.Empty(t, a.keyNames("tunnels"))
	a.addKey("tunnels", "open", "")
	a.ok(http.StatusNoContent, a.as("root"), http.MethodPut, "/users/tunnels", same)
	assert.Equal(t, []string{"open"}, a.keyNames("tunnels"))
	same["two_fa_send_to"] = "y@example.com"
	a.ok(http.StatusNoContent, a.as("root"), http.MethodPut, "/users/tunnels", same)
	assert.Empty(t, a.keyNames("tunnels"))
}

func TestSSHKeysGoWithTheOIDCIdentityAndForServiceAccounts(t *testing.T) {
	a := newSSHKeysAPI(t)
	a.addKey("tunnels", "open", "")
	a.addKey("tunnels", "locked", "long enough")
	store := &fakeIdentities{}
	a.al.oidcLogin = &oidcLogin{store: store}
	a.al.initRouter()
	a.ok(http.StatusNoContent, a.as("root"), http.MethodDelete, "/users/tunnels/oidc-identity", nil)
	assert.Equal(t, []string{"tunnels"}, store.unlinked)
	assert.Equal(t, []string{"locked"}, a.keyNames("tunnels"))

	a = newSSHKeysAPI(t)
	a.addKey("tunnels", "open", "")
	a.al.signInPolicies = &memberPolicies{}
	a.ok(http.StatusNoContent, a.as("root"), http.MethodPut, "/users/tunnels", map[string]any{"sign_in": "service"})
	assert.Empty(t, a.keyNames("tunnels"))
}

type fakeIdentities struct {
	oidc.Store
	unlinked []string
}

func (f *fakeIdentities) Unlink(_ context.Context, username, _ string) error {
	f.unlinked = append(f.unlinked, username)
	return nil
}

func (f *fakeIdentities) EndSignIns(context.Context, string, string) error { return nil }

func (f *fakeIdentities) Identities(context.Context, string) ([]oidc.PinnedIdentity, error) {
	return nil, nil
}

func (f *fakeIdentities) Linked(context.Context, []string) (map[string][]string, error) {
	return nil, nil
}

type memberPolicies struct {
	oidc.Policies
	method oidc.Method
}

func (f *memberPolicies) SetMethod(_ context.Context, _ string, m oidc.Method) error {
	f.method = m
	return nil
}

func (f *memberPolicies) Policy(context.Context, string) (oidc.Policy, error) {
	return oidc.Policy{}, nil
}

// A new user never gets the keys of an earlier one of the same name.
func TestSSHKeysAndReusedNames(t *testing.T) {
	a := newSSHKeysAPI(t)
	a.addKey("tunnels", "locked", "long enough")
	// left over, as if the user had been deleted behind the server's back
	a.users.store("tunnels", nil)
	a.ok(http.StatusCreated, a.as("root"), http.MethodPost, "/users", map[string]any{"username": "tunnels", "password": "another-password", "groups": []string{}})
	assert.Empty(t, a.keyNames("tunnels"))

	a.addKey("vault", "locked", "long enough")
	a.users.store("vault", nil)
	a.ok(http.StatusNoContent, a.as("root"), http.MethodPut, "/users/commands", map[string]any{"username": "vault"})
	assert.Empty(t, a.keyNames("vault"))
}

// Users keep their keys through their own changes, if they make them from a login session.
func TestSSHKeysAndOwnChanges(t *testing.T) {
	own := map[string]any{"password": "my-new-password", "old_password": userPassword}
	for name, tc := range map[string]struct {
		session bool
		method  string
		path    string
		body    any
		keeps   bool
	}{
		"password":              {true, http.MethodPut, "/me", own, true},
		"password with a token": {false, http.MethodPut, "/me", own, false},
		"2fa address":           {true, http.MethodPut, "/me", map[string]any{"two_fa_send_to": "x@example.com"}, true},
		"2fa with a token":      {false, http.MethodPut, "/me", map[string]any{"two_fa_send_to": "x@example.com"}, false},
		"name with a token":     {false, http.MethodPut, "/me", map[string]any{"username": "other"}, false},
		"as administrator":      {true, http.MethodPut, "/users/root", map[string]any{"password": "my-new-password"}, true},
		"as administrator with a token": {false, http.MethodPut, "/users/root", map[string]any{"password": "my-new-password"},
			false},
	} {
		t.Run(name, func(t *testing.T) {
			a := newSSHKeysAPI(t)
			a.al.userService.(*users.APIService).TwoFAOn = true
			a.addKey("root", "open", "")
			user := "root"
			if tc.session {
				user = a.as("root")
			}
			a.ok(http.StatusNoContent, user, tc.method, tc.path, tc.body)
			left := append(a.keyNames("root"), a.keyNames("other")...)
			if tc.keeps {
				assert.Equal(t, []string{"open"}, left)
			} else {
				assert.Empty(t, left)
			}
		})
	}
	t.Run("totp secret", func(t *testing.T) {
		a := newSSHKeysAPI(t)
		a.al.config.API.TotPEnabled = true
		a.al.initRouter()
		a.addKey("root", "open", "")
		a.ok(http.StatusNoContent, a.as("root"), http.MethodDelete, "/me/totp-secret", nil)
		assert.Equal(t, []string{"open"}, a.keyNames("root"))
	})
}

// An administrator who set the password can sign in as the user: until the user changes it, only keys with a
// passphrase are stored, and the change ends the administrator's sessions as the user.
func TestSSHKeysWithAPasswordOfSomebodyElse(t *testing.T) {
	a := newSSHKeysAPI(t)
	a.ok(http.StatusNoContent, a.as("root"), http.MethodPut, "/users/tunnels", map[string]any{"password": "reset-password"})
	theirs, mine := a.as("tunnels"), a.as("tunnels")
	add := map[string]any{"name": "open", "generate": true}
	_, body := a.do(mine, http.MethodPost, "/me/ssh-keys", add)
	assert.Contains(t, body, "give the key a passphrase")
	a.ok(http.StatusConflict, a.asGoogle("tunnels"), http.MethodPost, "/me/ssh-keys", add)
	a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "locked", "generate": true, "passphrase": "long enough"})

	a.ok(http.StatusNoContent, mine, http.MethodPut, "/me", map[string]any{"password": "my-new-password", "old_password": "reset-password"})
	a.ok(http.StatusUnauthorized, theirs, http.MethodGet, "/me", nil)
	a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", add)
	// the administrator could have been the one who changed it
	a.ok(http.StatusConflict, a.asGoogle("tunnels"), http.MethodPost, "/me/ssh-keys", map[string]any{"name": "another", "generate": true})

	// and at the next login
	a.ok(http.StatusNoContent, a.as("root"), http.MethodPut, "/users/vault", map[string]any{"password": "reset-password"})
	theirs = a.as("vault")
	mine = a.signIn("vault", "reset-password", "my-new-password")
	a.ok(http.StatusUnauthorized, theirs, http.MethodGet, "/me", nil)
	a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", add)
}

// approveCLI starts a CLI sign-in, approves it as user, and returns how to fetch its session.
func (a *sshKeysAPI) approveCLI(user string) (poll func() (int, string)) {
	a.t.Helper()
	var start struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
	}
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusOK, "", http.MethodPost, "/cli-login", nil), &start))
	a.ok(http.StatusOK, user, http.MethodPost, "/cli-login/"+start.UserCode+"/approve", nil)
	return func() (int, string) {
		return a.do("", http.MethodPost, "/cli-login/token", map[string]any{"device_code": start.DeviceCode})
	}
}

// Who knew the password can't keep a way in for later.
func TestSSHKeysAndApprovedCLISignIns(t *testing.T) {
	a := newSSHKeysAPI(t)
	a.ok(http.StatusNoContent, a.as("root"), http.MethodPut, "/users/tunnels", map[string]any{"password": "reset-password"})
	poll := a.approveCLI(a.as("tunnels"))
	mine := a.as("tunnels")
	a.ok(http.StatusNoContent, mine, http.MethodPut, "/me", map[string]any{"password": "my-new-password", "old_password": "reset-password"})
	code, body := poll()
	assert.Equal(t, http.StatusBadRequest, code, body)
	assert.Contains(t, body, "expired_token")
	sessions, err := a.al.apiSessions.GetAllByUser(storageTestCtx(), "tunnels")
	require.NoError(t, err)
	assert.Len(t, sessions, 1, "the one that changed the password")

	// otherwise it works, once
	poll = a.approveCLI(mine)
	code, body = poll()
	require.Equal(t, http.StatusOK, code, body)
	sessions, err = a.al.apiSessions.GetAllByUser(storageTestCtx(), "tunnels")
	require.NoError(t, err)
	assert.Len(t, sessions, 2)

	// nor for the next one of that name
	poll = a.approveCLI(mine)
	a.ok(http.StatusNoContent, a.as("root"), http.MethodDelete, "/users/tunnels", nil)
	a.ok(http.StatusCreated, a.as("root"), http.MethodPost, "/users", map[string]any{"username": "tunnels", "password": "another-password", "groups": []string{}})
	code, body = poll()
	assert.Equal(t, http.StatusBadRequest, code, body)
}

// The sessions of a name don't become those of the next user who has it.
func TestSSHKeysAndSessionsOfAnEarlierUser(t *testing.T) {
	add := map[string]any{"username": "tunnels", "password": "another-password", "groups": []string{}}
	token := func(a *sshKeysAPI) string {
		a.ok(http.StatusOK, a.as("tunnels"), http.MethodPost, "/me/tokens", map[string]any{"name": "t", "scope": "read"})
		all, err := a.al.tokenManager.GetAll(storageTestCtx(), "tunnels")
		require.NoError(t, err)
		require.Len(t, all, 1)
		return all[0].Prefix
	}
	for name, change := range map[string]func(a *sshKeysAPI, old string){
		"renamed themselves": func(a *sshKeysAPI, old string) {
			a.ok(http.StatusNoContent, old, http.MethodPut, "/me", map[string]any{"username": "former"})
			a.ok(http.StatusCreated, a.as("root"), http.MethodPost, "/users", add)
		},
		"renamed by an administrator": func(a *sshKeysAPI, _ string) {
			a.ok(http.StatusNoContent, a.as("root"), http.MethodPut, "/users/tunnels", map[string]any{"username": "former"})
			a.ok(http.StatusNoContent, a.as("root"), http.MethodPut, "/users/vault", map[string]any{"username": "tunnels"})
		},
		"deleted behind the server's back, then added": func(a *sshKeysAPI, _ string) {
			a.users.store("tunnels", nil)
			a.ok(http.StatusCreated, a.as("root"), http.MethodPost, "/users", add)
		},
		"deleted behind the server's back, then another is renamed": func(a *sshKeysAPI, _ string) {
			a.users.store("tunnels", nil)
			a.ok(http.StatusNoContent, a.as("vault"), http.MethodPut, "/me", map[string]any{"username": "tunnels"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newSSHKeysAPI(t)
			store := &fakeIdentities{}
			old := a.as("tunnels")
			prefix := token(a)
			a.al.oidcLogin = &oidcLogin{store: store}
			change(a, old)
			a.ok(http.StatusUnauthorized, old, http.MethodGet, "/me/ssh-keys", nil)
			left, err := a.al.tokenManager.Get(storageTestCtx(), "tunnels", prefix)
			require.NoError(t, err)
			assert.Nil(t, left)
			assert.Contains(t, store.unlinked, "tunnels", "nor can they sign in with Google as the next one")
			// the next one is not affected
			a.ok(http.StatusOK, a.as("tunnels"), http.MethodGet, "/me/ssh-keys", nil)
		})
	}
}

// A password that nobody is known to have chosen may be known to an administrator.
func TestSSHKeysWithAPasswordOfUnknownOrigin(t *testing.T) {
	a := newSSHKeysAPI(t)
	theirs, mine := a.as("tunnels"), a.as("tunnels")
	add := map[string]any{"name": "open", "generate": true}
	a.ok(http.StatusConflict, mine, http.MethodPost, "/me/ssh-keys", add)
	a.ok(http.StatusNoContent, mine, http.MethodPut, "/me", map[string]any{"password": "my-new-password", "old_password": userPassword})
	a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", add)
	a.ok(http.StatusUnauthorized, theirs, http.MethodGet, "/me", nil)
}

// Suspended organizations come back, and so would the sessions there.
func TestEndSessionsInEveryOrganization(t *testing.T) {
	a := newSSHKeysAPI(t)
	a.al.memberships = &fakeMemberships{orgs: []membership.Organization{{ID: "default"}, {ID: "b"}}}
	there := tenant.WithID(context.Background(), "b")
	_, err := bearer.CreateAuthToken(there, a.al.apiSessions, a.al.config.API.JWTSecret, time.Minute, "tunnels", bearer.ScopesAllExcluding2FaCheck, "", "")
	require.NoError(t, err)
	_, keep := a.login("tunnels")
	a.login("tunnels")
	require.NoError(t, a.al.endSessions(storageTestCtx(), "tunnels", keep))
	left, err := a.al.apiSessions.GetAllByUser(storageTestCtx(), "tunnels")
	require.NoError(t, err)
	require.Len(t, left, 1)
	assert.Equal(t, keep, left[0].SessionID)
	left, err = a.al.apiSessions.GetAllByUser(there, "tunnels")
	require.NoError(t, err)
	assert.Empty(t, left)
}

// changingUsers changes the password of a user right after a sign-in has read it.
type changingUsers struct {
	*groupUsers
	reads int
}

func (u *changingUsers) GetByUsername(ctx context.Context, name string) (*users.User, error) {
	found, err := u.groupUsers.GetByUsername(ctx, name)
	if u.reads++; u.reads == 1 && found != nil {
		changed := *found
		changed.Password = "my-new-password"
		u.store(name, &changed)
	}
	return found, err
}

func TestLoginWithAPasswordThatIsChangedMeanwhile(t *testing.T) {
	for name, factor := range map[string]func(a *sshKeysAPI){
		"password only": func(*sshKeysAPI) {},
		"code":          func(a *sshKeysAPI) { a.twoFA() },
		"TOTP": func(a *sshKeysAPI) {
			a.twoFA()
			a.al.config.API.TwoFATokenDelivery = ""
			a.al.config.API.TotPEnabled = true
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newSSHKeysAPI(t)
			factor(a)
			a.al.userService.(*users.APIService).Provider = &changingUsers{groupUsers: a.users}
			code, body := a.do("", http.MethodPost, "/login", map[string]any{"username": "tunnels", "password": userPassword})
			assert.Equal(t, http.StatusUnauthorized, code, body)
			assert.Zero(t, a.sessionsOf("tunnels"))
			a.ok(http.StatusOK, "", http.MethodPost, "/login", map[string]any{"username": "tunnels", "password": "my-new-password"})
		})
	}
}

// A login that waits for its second factor ends with the others.
func TestSecondFactorAfterTheSessionsEnded(t *testing.T) {
	a := newSSHKeysAPI(t)
	msg := a.twoFA()
	a.reset("tunnels", "reset-password")
	half := a.signIn("tunnels", "reset-password", "")
	a.ok(http.StatusNoContent, a.as("tunnels"), http.MethodPut, "/me", map[string]any{"password": "my-new-password", "old_password": "reset-password"})
	a.ok(http.StatusUnauthorized, half, http.MethodPost, "/verify-2fa", map[string]any{"username": "tunnels", "token": msg.lastToken})
	assert.Equal(t, 1, a.sessionsOf("tunnels"))
}

// TestSSHKeyInOtherOrganizations: each organization gets its own copy, if the session may be used there.
func TestSSHKeyInOtherOrganizations(t *testing.T) {
	a := newSSHKeysAPI(t)
	a.al.memberships = &fakeMemberships{orgs: []membership.Organization{{ID: "default", Name: "Here"}, {ID: "_system", Name: "System"}, {ID: "b", Name: "There"}}}
	res := a.ok(http.StatusCreated, a.as("tunnels"), http.MethodPost, "/me/ssh-keys",
		map[string]any{"name": "laptop", "generate": true, "passphrase": "long enough", "all_organizations": true})
	assert.Equal(t, []string{"laptop"}, a.keyNames("tunnels"))
	// the vault of a standalone server serves only its own organization
	assert.Contains(t, string(res), `"organizations":[{"id":"b","name":"There","added":false,"reason":`)
	there, err := a.repos.SSHKeys.List(tenant.WithID(context.Background(), "b"), "tunnels")
	require.NoError(t, err)
	assert.Empty(t, there)
}

// No answer, log line or audit entry ever has a private key or a passphrase.
func TestSSHKeysStaySecret(t *testing.T) {
	a := newSSHKeysAPI(t)
	private, public := testPrivateKey(t)
	s := a.as("tunnels")
	a.ok(http.StatusCreated, s, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "imported", "private_key": private, "passphrase": "S3CRET-passphrase"})
	a.ok(http.StatusConflict, s, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "again", "private_key": private, "passphrase": "S3CRET-passphrase"})
	a.ok(http.StatusBadRequest, s, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "broken", "private_key": private[:80], "passphrase": "S3CRET-passphrase"})
	a.ok(http.StatusBadRequest, s, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "unknown field", "private": private})
	a.addKey("tunnels", "generated", "")
	s = a.as("tunnels") // that ended the other sessions
	for _, path := range []string{"/me/ssh-keys", "/me", "/me/preferences", "/clients/c1/credentials"} {
		a.ok(http.StatusOK, s, http.MethodGet, path, nil)
	}
	for _, path := range []string{"/users/tunnels/ssh-keys", "/users", "/vault", "/auditlog", "/clients/c1"} {
		a.do(a.as("root"), http.MethodGet, path, nil)
	}
	log, err := os.ReadFile(a.log)
	require.NoError(t, err)
	all := a.seen.String() + string(log)
	for _, e := range a.keyAudit() {
		all += e.Request + e.Response
	}
	assert.Contains(t, all, public)
	line := regexp.MustCompile(`(?m)^[A-Za-z0-9+/=]{40,}$`).FindString(private)
	require.NotEmpty(t, line)
	for _, secret := range []string{"PRIVATE KEY", "S3CRET", line, "encrypted"} {
		assert.NotContains(t, all, secret)
	}
	records, err := a.repos.SSHKeys.List(storageTestCtx(), "tunnels")
	require.NoError(t, err)
	for _, k := range records {
		r, err := a.repos.SSHKeys.Get(storageTestCtx(), "tunnels", k.ID)
		require.NoError(t, err)
		assert.NotContains(t, r.Secret, "PRIVATE KEY")
		assert.NotContains(t, all, r.Secret)
	}

	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/vault-admin/sesame", nil)
	code, body := a.do(s, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "x", "generate": true})
	assert.Equal(t, http.StatusConflict, code, body)
}

// testPrivateKey returns a new private key and the fingerprint of its public half.
func testPrivateKey(t *testing.T) (private, fingerprint string) {
	t.Helper()
	public, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(key, "")
	require.NoError(t, err)
	p, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(block)), ssh.FingerprintSHA256(p)
}
