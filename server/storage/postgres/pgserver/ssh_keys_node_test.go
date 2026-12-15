package pgserver

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// keysIn returns the fingerprints of a user's SSH keys in an organization, as stored.
func keysIn(t *testing.T, d *pgtest.DB, org, user string) []string {
	t.Helper()
	got := []string{}
	require.NoError(t, d.Owner.Select(&got, "SELECT fingerprint FROM user_ssh_keys WHERE tenant_id = $1 AND username = $2 ORDER BY id", org, user))
	return got
}

// A person's key is added to all their organizations, each with its own copy, which goes with the membership.
func TestNodeSSHKeys(t *testing.T) {
	d, h := moveFixture(t)
	alice, bob := h.loginTo(t, "alice", "a"), h.login(t, "bob")

	code, out := h.do(t, http.MethodGet, "/status", alice, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, true, out["data"].(map[string]any)["capabilities"].(map[string]any)["ssh_keys"])

	// an operator gave her the password on the command line
	plain := map[string]any{"name": "plain", "generate": true}
	code, out = h.do(t, http.MethodPost, "/me/ssh-keys", alice, plain)
	require.Equal(t, http.StatusConflict, code, out["_raw"])

	code, out = h.do(t, http.MethodPost, "/me/ssh-keys", alice, map[string]any{
		"name": "laptop", "generate": true, "passphrase": "long enough", "all_organizations": true})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.NotContains(t, out["_raw"], "PRIVATE")
	key := out["data"].(map[string]any)
	fp := key["fingerprint"].(string)
	added := map[string]any{}
	for _, o := range key["organizations"].([]any) {
		o := o.(map[string]any)
		added[o["id"].(string)] = o["added"]
	}
	assert.Equal(t, map[string]any{"b": true, "c": true}, added, "not the suspended one")
	for org, want := range map[string][]string{"a": {fp}, "b": {fp}, "c": {fp}, "s": {}, "x": {}} {
		assert.Equal(t, want, keysIn(t, d, org, "alice"), org)
	}
	var secrets []string
	require.NoError(t, d.Owner.Select(&secrets, "SELECT DISTINCT secret FROM user_ssh_keys"))
	require.Len(t, secrets, 3)
	for _, s := range secrets {
		assert.NotContains(t, s, "PRIVATE")
	}

	// the administrator of another organization sees that organization's copy
	code, out = h.do(t, http.MethodGet, "/users/alice/ssh-keys", bob, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	require.Len(t, out["data"], 1)
	theirs := out["data"].([]any)[0].(map[string]any)
	assert.Equal(t, fp, theirs["fingerprint"])
	assert.NotContains(t, theirs, "public_key")
	// and an id of another organization is nobody's here
	code, _ = h.do(t, http.MethodDelete, "/users/alice/ssh-keys/"+strconv.Itoa(int(key["id"].(float64))), bob, nil)
	assert.Equal(t, http.StatusNotFound, code)

	// with a password that she chooses she needs no passphrase until she signs out
	own := "a password of her own"
	code, out = h.do(t, http.MethodPut, "/me", alice, map[string]any{"password": own, "old_password": testPassword})
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	_, data := h.loginAs(t, map[string]string{"username": "alice", "password": own})
	require.NotNil(t, data["organizations"], data)
	code, out = h.do(t, http.MethodPost, "/login?organization=a", "", map[string]string{"username": "alice", "password": own})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	plain["all_organizations"] = true
	code, out = h.do(t, http.MethodPost, "/me/ssh-keys", out["data"].(map[string]any)["token"].(string), plain)
	require.Equal(t, http.StatusConflict, code, "somebody may have passed the password on: %s", out["_raw"])
	// also in another organization and back
	for _, org := range []string{"b", "a"} {
		code, out = h.do(t, http.MethodPost, "/me/organization", alice, map[string]string{"organization": org})
		require.Equal(t, http.StatusOK, code, out["_raw"])
		alice = out["data"].(map[string]any)["token"].(string)
	}
	code, out = h.do(t, http.MethodPost, "/me/ssh-keys", alice, plain)
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	plainFP := out["data"].(map[string]any)["fingerprint"].(string)
	for _, org := range []string{"a", "b", "c"} {
		assert.Equal(t, []string{fp, plainFP}, keysIn(t, d, org, "alice"), org)
	}

	// leaving, and being removed from, an organization
	code, out = h.do(t, http.MethodDelete, "/users/alice", bob, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	assert.Empty(t, keysIn(t, d, "b", "alice"))
	assert.Len(t, keysIn(t, d, "c", "alice"), 2)
	// a new membership doesn't bring them back
	join(t, d, "b", "alice", "Viewers")
	assert.Empty(t, keysIn(t, d, "b", "alice"))

	d.Owner.MustExec("DELETE FROM tenants WHERE id = 'c'")
	assert.Empty(t, keysIn(t, d, "c", "alice"))
	assert.Len(t, keysIn(t, d, "a", "alice"), 2)

	// a password that the command line sets, which the server isn't told of
	d.Owner.MustExec("UPDATE accounts SET password = (SELECT password FROM accounts WHERE username = 'bob') WHERE username = 'alice'")
	code, out = h.do(t, http.MethodPost, "/me/ssh-keys", h.loginTo(t, "alice", "a"), map[string]any{"name": "other", "generate": true})
	require.Equal(t, http.StatusConflict, code, out["_raw"])
	assert.Equal(t, []string{fp}, keysIn(t, d, "a", "alice"), "those without a passphrase are gone")
}

// A name that another person gets doesn't come with the sessions of the one before, also when the command line is used.
func TestNodeSessionsOfAnEarlierUser(t *testing.T) {
	d, h := moveFixture(t)
	root := h.login(t, "bob")
	add := func(name string) {
		code, out := h.do(t, http.MethodPost, "/users", root, map[string]any{"username": name, "password": testPassword, "groups": []string{"Administrators"}})
		require.Equal(t, http.StatusCreated, code, out["_raw"])
	}
	add("former")
	old := h.login(t, "former")
	code, out := h.do(t, http.MethodPut, "/me", old, map[string]any{"username": "renamed"})
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	add("former")
	code, out = h.do(t, http.MethodGet, "/me/ssh-keys", old, nil)
	assert.Equal(t, http.StatusUnauthorized, code, out["_raw"])

	old = h.login(t, "former")
	var n int
	require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM api_sessions WHERE username = 'former'"))
	require.Equal(t, 1, n)
	d.Owner.MustExec("DELETE FROM users WHERE username = 'former'")
	add("former")
	code, out = h.do(t, http.MethodGet, "/me/ssh-keys", old, nil)
	assert.Equal(t, http.StatusUnauthorized, code, out["_raw"])
}

// An account that an administrator adds to the organization gets nothing of an earlier one of that name.
func TestNodeMembersWithTheNameOfAnEarlierUser(t *testing.T) {
	d, h := moveFixture(t)
	bob := h.login(t, "bob")
	code, out := h.do(t, http.MethodPost, "/users", bob, map[string]any{"username": "former", "password": testPassword, "groups": []string{"Administrators"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	old := h.login(t, "former")
	// behind the server's back, with an approved CLI sign-in left
	d.Owner.MustExec("DELETE FROM users WHERE username = 'former'")
	d.Owner.MustExec("INSERT INTO cli_logins (device_code_hash, user_code_hash, created_at, expires_at, poll_interval, approved_by, tenant_id) " +
		"VALUES ('d', 'u', now(), now() + interval '10 minutes', 5, 'former', 'b')")

	code, out = h.do(t, http.MethodPost, "/organization/members", bob, map[string]any{"username": "former"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/me", old, nil)
	assert.Equal(t, http.StatusUnauthorized, code, out["_raw"])
	var used bool
	require.NoError(t, d.Owner.Get(&used, "SELECT used FROM cli_logins WHERE device_code_hash = 'd'"))
	assert.True(t, used)
}
