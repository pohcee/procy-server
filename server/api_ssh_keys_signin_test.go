package chserver

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	"github.com/pohcee/procy-server/server/remotesession"
)

var plainKey = map[string]any{"name": "open", "generate": true}

// signIn signs in with a password and returns the user argument of do.
func (a *sshKeysAPI) signIn(user, password, newPassword string) string {
	a.t.Helper()
	in := map[string]any{"username": user, "password": password}
	if newPassword != "" {
		in["new_password"] = newPassword
	}
	var res loginResponse
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusOK, "", http.MethodPost, "/login", in), &res))
	require.NotNil(a.t, res.Token)
	return "session " + *res.Token
}

func (a *sshKeysAPI) reset(user, password string) {
	a.t.Helper()
	a.ok(http.StatusNoContent, a.as("root"), http.MethodPut, "/users/"+user, map[string]any{"password": password})
}

func (a *sshKeysAPI) sessionsOf(user string) int {
	a.t.Helper()
	left, err := a.al.apiSessions.GetAllByUser(storageTestCtx(), user)
	require.NoError(a.t, err)
	return len(left)
}

func (a *sshKeysAPI) twoFA() *capturingMsgSrv {
	msg := &capturingMsgSrv{}
	a.al.twoFASrv = NewTwoFAService(600, time.Second, usrService{twoFASendTo: "x@example.com"}, msg)
	a.al.config.API.TwoFATokenDelivery = "smtp"
	return msg
}

// Who set a password can change it as the user, and pass the new one on: it is never the user's own because of that.
func TestSSHKeysWithAPasswordThatSomebodyPassedOn(t *testing.T) {
	for name, change := range map[string]func(a *sshKeysAPI) (theirs string){
		"changed at the login": func(a *sshKeysAPI) string { return a.signIn("tunnels", "reset-password", "passed-on-password") },
		"changed in a session": func(a *sshKeysAPI) string {
			s := a.signIn("tunnels", "reset-password", "")
			a.ok(http.StatusNoContent, s, http.MethodPut, "/me", map[string]any{"password": "passed-on-password", "old_password": "reset-password"})
			return s
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newSSHKeysAPI(t)
			a.reset("tunnels", "reset-password")
			theirs := change(a)
			a.ok(http.StatusCreated, theirs, http.MethodPost, "/me/ssh-keys", plainKey)

			mine := a.signIn("tunnels", "passed-on-password", "")
			_, body := a.do(mine, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "mine", "generate": true})
			require.Contains(t, body, "a passphrase")
			assert.Equal(t, []string{"open"}, a.keyNames("tunnels"))

			a.ok(http.StatusNoContent, mine, http.MethodPut, "/me", map[string]any{"password": "my-new-password", "old_password": "passed-on-password"})
			a.ok(http.StatusUnauthorized, theirs, http.MethodGet, "/me", nil)
			assert.Empty(t, a.keyNames("tunnels"), "what the other one left")
			a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "mine", "generate": true})
			// nor is it later: nobody can tell the two apart
			again := a.signIn("tunnels", "my-new-password", "")
			a.ok(http.StatusConflict, again, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "more", "generate": true})
			a.ok(http.StatusNoContent, again, http.MethodPut, "/me", map[string]any{"password": "my-other-password", "old_password": "my-new-password"})
			a.ok(http.StatusConflict, a.signIn("tunnels", "my-other-password", ""), http.MethodPost, "/me/ssh-keys", map[string]any{"name": "more", "generate": true})
			assert.Empty(t, a.keyNames("tunnels"))
		})
	}
}

// Who is told to change the password is also told which keys that deletes, and it does delete those.
func TestSSHKeysThatAPasswordChangeDeletes(t *testing.T) {
	ends := func(a *sshKeysAPI, session string) map[string]bool {
		var keys []struct {
			Name string `json:"name"`
			Ends bool   `json:"ends_with_password_change"`
		}
		require.NoError(a.t, json.Unmarshal(a.ok(http.StatusOK, session, http.MethodGet, "/me/ssh-keys", nil), &keys))
		res := map[string]bool{}
		for _, k := range keys {
			res[k.Name] = k.Ends
		}
		return res
	}
	change := func(a *sshKeysAPI, session, old, password string) {
		a.ok(http.StatusNoContent, session, http.MethodPut, "/me", map[string]any{"password": password, "old_password": old})
	}
	a := newSSHKeysAPI(t)
	a.reset("tunnels", "reset-password")
	first := a.signIn("tunnels", "reset-password", "")
	change(a, first, "reset-password", "my-new-password")
	a.ok(http.StatusCreated, first, http.MethodPost, "/me/ssh-keys", plainKey)
	a.ok(http.StatusCreated, first, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "locked", "generate": true, "passphrase": "long enough"})
	assert.Equal(t, map[string]bool{"open": false, "locked": false}, ends(a, first))
	change(a, first, "my-new-password", "my-second-password")
	assert.Equal(t, []string{"open", "locked"}, a.keyNames("tunnels"))

	again := a.signIn("tunnels", "my-second-password", "")
	assert.Equal(t, map[string]bool{"open": true, "locked": false}, ends(a, again))
	_, body := a.do(again, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "more", "generate": true})
	assert.Contains(t, body, "deletes the keys without a passphrase that you have")
	change(a, again, "my-second-password", "my-third-password")
	assert.Equal(t, []string{"locked"}, a.keyNames("tunnels"))

	// a password of one's own
	b := newSSHKeysAPI(t)
	b.addKey("tunnels", "open", "")
	mine := b.as("tunnels")
	assert.Equal(t, map[string]bool{"open": false}, ends(b, mine))
	change(b, mine, userPassword, "my-new-password")
	assert.Equal(t, []string{"open"}, b.keyNames("tunnels"))
}

// With a second factor, the session that changed the password is replaced by another one.
func TestSSHKeysAfterAChangeWithTwoFactors(t *testing.T) {
	a := newSSHKeysAPI(t)
	msg := a.twoFA()
	a.reset("tunnels", "reset-password")
	half := a.signIn("tunnels", "reset-password", "passed-on-password")
	var res loginResponse
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, half, http.MethodPost, "/verify-2fa", map[string]any{"username": "tunnels", "token": msg.lastToken}), &res))
	a.ok(http.StatusCreated, "session "+*res.Token, http.MethodPost, "/me/ssh-keys", plainKey)

	half = a.signIn("tunnels", "passed-on-password", "")
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, half, http.MethodPost, "/verify-2fa", map[string]any{"username": "tunnels", "token": msg.lastToken}), &res))
	a.ok(http.StatusConflict, "session "+*res.Token, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "mine", "generate": true})
}

// hookedSignIns calls before and after once, around the end of the sign-ins of a user or the use of a ticket.
type hookedSignIns struct {
	oidc.Store
	before, after func()
}

func (h *hookedSignIns) hook(f *func()) {
	if g := *f; g != nil {
		*f = nil
		g()
	}
}

func (h *hookedSignIns) EndSignIns(ctx context.Context, username, tenantID string) error {
	h.hook(&h.before)
	defer h.hook(&h.after)
	return h.Store.EndSignIns(ctx, username, tenantID)
}

// hookedTickets is hookedSignIns for UseTicket.
type hookedTickets struct{ hookedSignIns }

func (h *hookedTickets) UseTicket(ctx context.Context, codeHash string, now time.Time) error {
	h.hook(&h.before)
	defer h.hook(&h.after)
	return h.Store.UseTicket(ctx, codeHash, now)
}

func (h *hookedTickets) EndSignIns(ctx context.Context, username, tenantID string) error {
	return h.Store.EndSignIns(ctx, username, tenantID)
}

// A CLI that fetches its session while the sign-ins of the user are ended doesn't keep it.
func TestCLIPollWhileSignInsEnd(t *testing.T) {
	for name, end := range map[string]func(a *sshKeysAPI, mine string){
		"password changed": func(a *sshKeysAPI, mine string) {
			a.ok(http.StatusNoContent, mine, http.MethodPut, "/me", map[string]any{"password": "my-new-password", "old_password": "reset-password"})
		},
		"user deleted": func(a *sshKeysAPI, _ string) {
			a.ok(http.StatusNoContent, a.as("root"), http.MethodDelete, "/users/tunnels", nil)
		},
	} {
		for when, hook := range map[string]func(h *hookedSignIns, f func()){
			"before the approvals end": func(h *hookedSignIns, f func()) { h.before = f },
			"after the approvals end":  func(h *hookedSignIns, f func()) { h.after = f },
		} {
			t.Run(name+", "+when, func(t *testing.T) {
				a := newSSHKeysAPI(t)
				a.reset("tunnels", "reset-password")
				poll := a.approveCLI(a.as("tunnels"))
				mine := a.as("tunnels")
				store := &hookedSignIns{Store: a.al.cliLogin.store}
				a.al.cliLogin.store = store
				var code int
				var body string
				hook(store, func() { code, body = poll() })
				end(a, mine)
				require.NotZero(t, code)
				want := 1
				if name == "user deleted" {
					want = 0
				}
				assert.Equal(t, want, a.sessionsOf("tunnels"), body)
				if code == http.StatusOK {
					var res struct{ Data cliLoginTokenResponse }
					require.NoError(t, json.Unmarshal([]byte(body), &res))
					a.ok(http.StatusUnauthorized, "session "+res.Data.Token, http.MethodGet, "/me/ssh-keys", nil)
				}
			})
		}
	}
}

// The same for the code of a Google sign-in.
func TestOIDCTokenWhileSignInsEnd(t *testing.T) {
	for _, when := range []string{"before the code is used", "after the code is used"} {
		t.Run(when, func(t *testing.T) {
			f := startOIDCServer(t)
			f.fake.SignInAs(oidcfake.User{Subject: "google-ann", Email: oidcTestUser, EmailVerified: true})
			al := f.srv.apiListener
			store := &hookedTickets{hookedSignIns{Store: al.oidcLogin.store}}
			al.oidcLogin.store = store
			b := oidcfake.NewBrowser(t)
			code := b.SignIn(t, f.startURL("")).Get("code")
			ended := false
			end := func() {
				ended = true
				require.NoError(t, al.endSessions(storageTestCtx(), oidcTestUser, 0))
			}
			if strings.HasPrefix(when, "before") {
				store.before = end
			} else {
				store.after = end
			}
			status, out := oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/oidc/token", "", map[string]string{"code": code})
			require.True(t, ended)
			if status == http.StatusOK {
				status, out = oidcCall(t, http.MethodGet, f.base+"/api/v1/me", out["data"].(map[string]any)["token"].(string), nil)
			}
			assert.Equal(t, http.StatusUnauthorized, status, out["_raw"])
			left, err := al.apiSessions.GetAllByUser(storageTestCtx(), oidcTestUser)
			require.NoError(t, err)
			assert.Empty(t, left)
		})
	}
}

// foldingUsers finds users whatever the case of the name, as MySQL does.
type foldingUsers struct{ *groupUsers }

func (u foldingUsers) GetByUsername(ctx context.Context, name string) (*users.User, error) {
	return u.groupUsers.GetByUsername(ctx, strings.ToLower(name))
}

func (u foldingUsers) Update(ctx context.Context, c *users.User, name string) error {
	return u.groupUsers.Update(ctx, c, strings.ToLower(name))
}

func TestSSHKeysAndTheCaseOfAUsername(t *testing.T) {
	a := newSSHKeysAPI(t)
	a.al.userService.(*users.APIService).Provider = foldingUsers{a.users}
	a.reset("tunnels", "reset-password")
	theirs := a.signIn("TUNNELS", "reset-password", "")
	mine := a.signIn("Tunnels", "reset-password", "")
	a.ok(http.StatusNoContent, mine, http.MethodPut, "/me", map[string]any{"password": "my-new-password", "old_password": "reset-password"})
	a.ok(http.StatusUnauthorized, theirs, http.MethodGet, "/me", nil)
	a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", plainKey)
	assert.Equal(t, 1, a.sessionsOf("tunnels"))

	// a session from before, which nothing finds
	old := a.as("TUNNELS")
	a.ok(http.StatusForbidden, old, http.MethodGet, "/me/ssh-keys", nil)
	assert.Empty(t, a.keyPlan(a.signedIn("TUNNELS"), remotesession.Open{}))
}

// Another server may have ended the session that this one still remembers.
func TestUseSSHKeyOfASessionThatAnotherServerEnded(t *testing.T) {
	a := newSSHKeysAPI(t)
	k := a.addKey("tunnels", "laptop", "long enough")
	b := a.signedIn("tunnels")
	key, err := b.Key(storageTestCtx(), k.ID)
	require.NoError(t, err)
	at := targetOf(remotesession.KindSSH, "", 0)
	require.NoError(t, b.UseKey(storageTestCtx(), "c1", at, "jane", *key))
	require.NoError(t, a.repos.APISessions.DeleteAllByUser(storageTestCtx(), "tunnels"))
	assert.Error(t, b.UseKey(storageTestCtx(), "c1", at, "jane", *key))
}

// Somebody may have signed in as a user who has no password, before their Google account was the only way in.
func TestFirstOpenSSHKeyWithoutAPassword(t *testing.T) {
	a := newSSHKeysAPI(t)
	u, err := a.users.GetByUsername(storageTestCtx(), "tunnels")
	require.NoError(t, err)
	u.Password = ""
	a.users.store("tunnels", u)
	theirs, mine := a.as("tunnels"), a.asGoogle("tunnels")
	a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "locked", "generate": true, "passphrase": "long enough"})
	a.ok(http.StatusOK, theirs, http.MethodGet, "/me", nil)
	a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", plainKey)
	a.ok(http.StatusUnauthorized, theirs, http.MethodGet, "/me", nil)
	other := a.asGoogle("tunnels")
	a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "second", "generate": true})
	a.ok(http.StatusOK, other, http.MethodGet, "/me", nil)
}
