package chserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/oidc"
)

// Who has an account gets it renamed and passes it on with its password.
func TestSSHKeysOfARenamedAccount(t *testing.T) {
	for name, by := range map[string]func(a *sshKeysAPI) string{
		"by an administrator": func(a *sshKeysAPI) string { return "/users/tunnels" },
		"by themselves":       func(a *sshKeysAPI) string { return "/me" },
	} {
		for _, hash := range []string{userPassword, ""} {
			t.Run(name+" "+hash, func(t *testing.T) {
				a := newSSHKeysAPI(t)
				user := "root"
				if hash == "" {
					u, err := a.users.GetByUsername(storageTestCtx(), "tunnels")
					require.NoError(t, err)
					u.Password = ""
					a.users.store("tunnels", u)
					a.ok(http.StatusCreated, a.asGoogle("tunnels"), http.MethodPost, "/me/ssh-keys", plainKey)
				} else {
					a.addKey("tunnels", "open", "")
				}
				if path := by(a); path == "/me" {
					user = a.asGoogle("tunnels")
					a.ok(http.StatusNoContent, user, http.MethodPut, path, map[string]any{"username": "alice"})
				} else {
					a.ok(http.StatusNoContent, a.as(user), http.MethodPut, path, map[string]any{"username": "alice"})
				}
				assert.Empty(t, a.keyNames("alice"))
				if hash == "" { // only her Google account signs in as alice now
					a.ok(http.StatusCreated, a.asGoogle("alice"), http.MethodPost, "/me/ssh-keys", plainKey)
					return
				}
				alice := a.signIn("alice", userPassword, "")
				a.ok(http.StatusConflict, alice, http.MethodPost, "/me/ssh-keys", plainKey)
				a.ok(http.StatusNoContent, alice, http.MethodPut, "/me", map[string]any{"password": "my-new-password", "old_password": userPassword})
				a.ok(http.StatusCreated, alice, http.MethodPost, "/me/ssh-keys", plainKey)
			})
		}
	}
}

// slowBody calls then before it arrives.
type slowBody struct {
	io.Reader
	then func()
}

func (b *slowBody) Read(p []byte) (int, error) {
	if f := b.then; f != nil {
		b.then = nil
		f()
	}
	return b.Reader.Read(p)
}

// send is do with a context and a body.
func (a *sshKeysAPI) send(ctx context.Context, session, method, path string, body io.Reader) int {
	req := httptest.NewRequest(method, "/api/v1"+path, body).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimPrefix(session, "session "))
	w := httptest.NewRecorder()
	a.al.router.ServeHTTP(w, req)
	return w.Code
}

// What changes while the key is uploaded, unlocked or waits for its turn counts.
func TestSSHKeyOfAUserWhoChangesMeanwhile(t *testing.T) {
	for name, meanwhile := range map[string]func(a *sshKeysAPI, session string){
		"password set by somebody else": func(a *sshKeysAPI, _ string) { a.reset("tunnels", "reset-password") },
		"signed out": func(a *sshKeysAPI, _ string) {
			require.NoError(a.t, a.al.endSessions(storageTestCtx(), "tunnels", 0))
		},
		"deleted": func(a *sshKeysAPI, _ string) {
			a.ok(http.StatusNoContent, a.as("root"), http.MethodDelete, "/users/tunnels", nil)
		},
	} {
		for _, hash := range []string{userPassword, ""} {
			for _, passphrase := range []string{"", "long enough"} {
				if passphrase != "" && strings.HasPrefix(name, "password") {
					continue // that one stays the user's
				}
				t.Run(name+" "+hash+" "+passphrase, func(t *testing.T) {
					a := newSSHKeysAPI(t)
					a.addKey("tunnels", "other", "long enough") // the password is known to be their own
					if hash == "" {
						u, err := a.users.GetByUsername(storageTestCtx(), "tunnels")
						require.NoError(t, err)
						u.Password = ""
						a.users.store("tunnels", u)
					}
					mine := a.asGoogle("tunnels")
					body, err := json.Marshal(map[string]any{"name": "new", "generate": true, "passphrase": passphrase})
					require.NoError(t, err)
					code := a.send(context.Background(), mine, http.MethodPost, "/me/ssh-keys",
						&slowBody{strings.NewReader(string(body)), func() { meanwhile(a, mine) }})
					assert.GreaterOrEqual(t, code, 400)
					assert.NotContains(t, a.keyNames("tunnels"), "new")
				})
			}
		}
	}
}

// hangingUp is a provider whose client hangs up once the change is stored.
type hangingUp struct {
	*groupUsers
	cancel func()
}

func (u *hangingUp) Update(ctx context.Context, c *users.User, name string) error {
	err := u.groupUsers.Update(ctx, c, name)
	if u.cancel != nil {
		u.cancel()
		u.cancel = nil
	}
	return err
}

// Who set the password doesn't stay signed in because the user's connection drops.
func TestPasswordChangeOfAClientThatHangsUp(t *testing.T) {
	a := newSSHKeysAPI(t)
	a.reset("tunnels", "reset-password")
	theirs, mine := a.signIn("tunnels", "reset-password", ""), a.signIn("tunnels", "reset-password", "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.al.userService.(*users.APIService).Provider = &hangingUp{groupUsers: a.users, cancel: cancel}
	a.send(ctx, mine, http.MethodPut, "/me", strings.NewReader(`{"password": "my-new-password", "old_password": "reset-password"}`))
	require.Error(t, ctx.Err())
	a.ok(http.StatusUnauthorized, theirs, http.MethodGet, "/me", nil)
	a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", plainKey)
}

// decidingStore calls then once a CLI sign-in was approved.
type decidingStore struct {
	oidc.Store
	then func()
}

func (s *decidingStore) DecideCLILogin(ctx context.Context, code string, d oidc.CLIDecision, now time.Time) error {
	err := s.Store.DecideCLILogin(ctx, code, d, now)
	s.then()
	return err
}

func TestCLISignInApprovedWhileTheSessionsEnd(t *testing.T) {
	a := newSSHKeysAPI(t)
	var start struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "", http.MethodPost, "/cli-login", nil), &start))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.al.cliLogin.store = &decidingStore{Store: a.al.cliLogin.store, then: func() {
		require.NoError(t, a.repos.APISessions.DeleteAllByUser(storageTestCtx(), "tunnels")) // as another server does
		cancel()
	}}
	a.send(ctx, a.as("tunnels"), http.MethodPost, "/cli-login/"+start.UserCode+"/approve", nil)
	code, body := a.do("", http.MethodPost, "/cli-login/token", map[string]any{"device_code": start.DeviceCode})
	assert.Equal(t, http.StatusBadRequest, code, body)
	assert.Zero(t, a.sessionsOf("tunnels"))
}

// An approval is worth no more than the session that gave it.
func TestCLISignInApprovedByASessionThatEnds(t *testing.T) {
	a := newSSHKeysAPI(t)
	mine := a.as("tunnels")
	poll := a.approveCLI(mine)
	a.ok(http.StatusNoContent, mine, http.MethodDelete, "/logout", nil)
	code, body := poll()
	assert.Equal(t, http.StatusBadRequest, code, body)
	assert.Contains(t, body, "access_denied")
	assert.Zero(t, a.sessionsOf("tunnels"))
}
