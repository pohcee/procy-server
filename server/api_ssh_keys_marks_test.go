package chserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/sshkeys"
)

// markStore is a store whose marks can fail, or that something happens to right before they are read or written.
type markStore struct {
	sshkeys.Store
	readErr, writeErr       error
	beforeRead, beforeWrite func()
	writes                  int
}

func once(f *func()) {
	if g := *f; g != nil {
		*f = nil
		g()
	}
}

func (s *markStore) ForeignPassword(ctx context.Context, username string) (string, error) {
	once(&s.beforeRead)
	if s.readErr != nil {
		return "", s.readErr
	}
	return s.Store.ForeignPassword(ctx, username)
}

func (s *markStore) write() error {
	once(&s.beforeWrite)
	if s.writeErr == nil {
		s.writes++
	}
	return s.writeErr
}

func (s *markStore) SetForeignPassword(ctx context.Context, username, mark string) error {
	if err := s.write(); err != nil {
		return err
	}
	return s.Store.SetForeignPassword(ctx, username, mark)
}

func (s *markStore) SwapForeignPassword(ctx context.Context, username, was, mark string) (bool, error) {
	if err := s.write(); err != nil {
		return false, err
	}
	return s.Store.SwapForeignPassword(ctx, username, was, mark)
}

// withMarkStore puts a markStore in front of the store of a.
func (a *sshKeysAPI) withMarkStore() *markStore {
	a.t.Helper()
	s := &markStore{Store: a.repos.SSHKeys}
	repos := *a.repos
	repos.SSHKeys = s
	a.al.initSSHKeys(&repos, a.al.userService.(*users.APIService))
	return s
}

func (a *sshKeysAPI) session(user string) sshkeys.Session {
	a.t.Helper()
	token, err := bearer.ParseToken(strings.TrimPrefix(user, "session "), a.al.config.API.JWTSecret)
	require.NoError(a.t, err)
	return sshkeys.Session{ID: token.AppClaims.SessionID, SignedInAt: token.AppClaims.SignedInAt}
}

func (a *sshKeysAPI) setPassword(user string, change func(u *users.User)) {
	a.t.Helper()
	u, err := a.users.GetByUsername(storageTestCtx(), user)
	require.NoError(a.t, err)
	change(u)
	a.users.store(user, u)
}

// idOf returns the id of a key as it is in a path.
func (a *sshKeysAPI) idOf(user, name string) string {
	a.t.Helper()
	keys, err := a.repos.SSHKeys.List(storageTestCtx(), user)
	require.NoError(a.t, err)
	i := slices.IndexFunc(keys, func(k sshkeys.Key) bool { return k.Name == name })
	require.GreaterOrEqual(a.t, i, 0)
	return strconv.FormatInt(keys[i].ID, 10)
}

var errBusy = errors.New("database is locked")

// The marks only protect keys without a passphrase: a login goes on without them, as one that can't use such a key.
func TestLoginWhenThePasswordCantBeMarked(t *testing.T) {
	count := func(a *sshKeysAPI) int {
		log, err := os.ReadFile(a.log)
		require.NoError(a.t, err)
		n := 0
		for _, line := range strings.Split(string(log), "\n") {
			if strings.Contains(line, "error:") && strings.Contains(line, "can't record") && strings.HasSuffix(line, errBusy.Error()) {
				n++
			}
		}
		return n
	}
	for name, factor := range map[string]bool{"password only": false, "second factor": true} {
		t.Run(name, func(t *testing.T) {
			a := newSSHKeysAPI(t)
			key := a.addKey("tunnels", "open", "")
			s := a.withMarkStore()
			login := func(password string) string { return a.signIn("tunnels", password, "") }
			if factor {
				msg := a.twoFA()
				login = func(password string) string {
					var res loginResponse
					require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, a.signIn("tunnels", password, ""), http.MethodPost, "/verify-2fa",
						map[string]any{"username": "tunnels", "token": msg.lastToken}), &res))
					return "session " + *res.Token
				}
			}
			// somebody puts in a password of theirs for a moment, when that can't be recorded
			a.setPassword("tunnels", func(u *users.User) { u.Password = "of-somebody-else" })
			s.writeErr = errBusy
			theirs := []string{login("of-somebody-else")}
			s.readErr = errBusy
			theirs = append(theirs, login("of-somebody-else"))
			assert.Equal(t, 2, count(a), "once for each login")
			a.setPassword("tunnels", func(u *users.User) { u.Password = userPassword })
			theirs = append(theirs, login(userPassword)) // nobody can tell
			s.readErr, s.writeErr = nil, nil

			u, err := a.users.GetByUsername(storageTestCtx(), "tunnels")
			require.NoError(t, err)
			for _, their := range theirs {
				assert.ErrorIs(t, a.al.sshKeys.Use(storageTestCtx(), u, key.ID, a.session(their)), sshkeys.ErrOldSession)
				a.ok(http.StatusForbidden, their, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "theirs", "generate": true})
				a.ok(http.StatusCreated, their, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "x", "generate": true, "passphrase": "long enough"})
				a.ok(http.StatusNoContent, their, http.MethodDelete, "/me/ssh-keys/"+a.idOf("tunnels", "x"), nil)
			}
			assert.Equal(t, []string{"open"}, a.keyNames("tunnels"))
			mine := login(userPassword)
			assert.NoError(t, a.al.sshKeys.Use(storageTestCtx(), u, key.ID, a.session(mine)))
		})
	}
	t.Run("a password that nothing is known of", func(t *testing.T) {
		a := newSSHKeysAPI(t)
		s := a.withMarkStore()
		s.writeErr = errBusy
		first, second := a.signIn("tunnels", userPassword, ""), a.signIn("tunnels", userPassword, "")
		s.writeErr = nil
		a.ok(http.StatusConflict, first, http.MethodPost, "/me/ssh-keys", plainKey)
		// what it chooses now is known to be its own, and not that of the other one
		a.ok(http.StatusNoContent, first, http.MethodPut, "/me", map[string]any{"password": "my-new-password", "old_password": userPassword})
		a.ok(http.StatusCreated, first, http.MethodPost, "/me/ssh-keys", plainKey)
		a.ok(http.StatusUnauthorized, second, http.MethodGet, "/me", nil)
		assert.Equal(t, []string{"open"}, a.keyNames("tunnels"))
	})
	t.Run("a password that has to be changed", func(t *testing.T) {
		a := newSSHKeysAPI(t)
		s := a.withMarkStore()
		s.writeErr = errBusy
		a.setPassword("tunnels", func(u *users.User) { u.PasswordExpired = users.PasswordExpired(true) })
		mine := a.signIn("tunnels", userPassword, "my-new-password")
		assert.Equal(t, 1, count(a))
		s.writeErr = nil
		a.ok(http.StatusConflict, mine, http.MethodPost, "/me/ssh-keys", plainKey)
	})
	t.Run("with keys that a change would leave in doubt", func(t *testing.T) {
		a := newSSHKeysAPI(t)
		a.addKey("tunnels", "open", "")
		s := a.withMarkStore()
		s.writeErr = errBusy
		code, _ := a.do("", http.MethodPost, "/login", map[string]any{"username": "tunnels", "password": userPassword, "new_password": "my-new-password"})
		assert.Equal(t, http.StatusInternalServerError, code)
		a.signIn("tunnels", userPassword, "") // nothing was changed
		assert.Equal(t, []string{"open"}, a.keyNames("tunnels"))
	})
}

// Who signs in with the old password while its owner changes it doesn't get in, and their password isn't remembered as
// the one of the account: that would end the new key.
func TestLoginMarksNothingForAPasswordThatIsChangedMeanwhile(t *testing.T) {
	for name, hook := range map[string]func(s *markStore) *func(){
		"before the mark is read":    func(s *markStore) *func() { return &s.beforeRead },
		"before the mark is written": func(s *markStore) *func() { return &s.beforeWrite },
	} {
		t.Run(name, func(t *testing.T) {
			a := newSSHKeysAPI(t)
			s := a.withMarkStore()
			var mine string
			*hook(s) = func() {
				mine = a.signIn("tunnels", userPassword, "my-new-password")
				a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", plainKey)
			}
			a.ok(http.StatusUnauthorized, "", http.MethodPost, "/login", map[string]any{"username": "tunnels", "password": userPassword})
			require.NotEmpty(t, mine)
			assert.Equal(t, 1, a.sessionsOf("tunnels"))
			assert.Contains(t, string(a.ok(http.StatusOK, mine, http.MethodGet, "/me/ssh-keys", nil)), `"open"`)
			a.ok(http.StatusCreated, mine, http.MethodPost, "/me/ssh-keys", map[string]any{"name": "second", "generate": true})
			assert.Equal(t, []string{"open", "second"}, a.keyNames("tunnels"))
		})
	}
	t.Run("in a request of the owner", func(t *testing.T) { // the list, with the user as read before the change
		a := newSSHKeysAPI(t)
		s := a.withMarkStore()
		first := a.signIn("tunnels", userPassword, "my-new-password")
		a.ok(http.StatusCreated, first, http.MethodPost, "/me/ssh-keys", plainKey)
		s.beforeRead = func() {
			a.ok(http.StatusNoContent, first, http.MethodPut, "/me", map[string]any{"password": "my-second-password", "old_password": "my-new-password"})
		}
		_, _ = a.do(first, http.MethodGet, "/me/ssh-keys", nil)
		assert.Equal(t, []string{"open"}, a.keyNames("tunnels"))
	})
}

func TestFailedLoginsMarkNothing(t *testing.T) {
	a := newSSHKeysAPI(t)
	s := a.withMarkStore()
	a.setPassword("tunnels", func(u *users.User) { u.PasswordExpired = users.PasswordExpired(true) })
	for _, in := range []map[string]any{
		{"username": "vault", "password": "wrong-password"},
		{"username": "nobody", "password": "wrong-password"},
		{"username": "tunnels", "password": userPassword},
		{"username": "tunnels", "password": "wrong-password", "new_password": "my-new-password"},
	} {
		code, body := a.do("", http.MethodPost, "/login", in)
		assert.Equal(t, http.StatusUnauthorized, code, body)
	}
	assert.Zero(t, s.writes)
}
