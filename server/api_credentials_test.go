package chserver

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/enums"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/query"
)

const (
	userPassword = "login-password"
	vaultPass    = "vault-pass"
)

// groupUsers is a user store with group permissions. Every user has userPassword.
type groupUsers struct {
	users.Provider
	groups      map[string][]string    // of each user
	permissions map[string][]string    // of each group
	noGroups    bool                   // it can't evaluate group permissions
	mu          sync.Mutex             // guards stored, and permissions where they change during requests
	stored      map[string]*users.User // those that were added or changed; nil when deleted
	saved       map[string][]string    // groups with a stored row: their permissions as stored
}

func (g *groupUsers) store(name string, u *users.User) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stored == nil {
		g.stored = map[string]*users.User{}
	}
	g.stored[name] = u
}

func (g *groupUsers) Add(_ context.Context, u *users.User) error {
	added := *u
	g.store(u.Username, &added)
	return nil
}

func (g *groupUsers) Update(ctx context.Context, c *users.User, name string) error {
	u, _ := g.GetByUsername(ctx, name)
	if u == nil {
		return fmt.Errorf("no user %q", name)
	}
	if c.Password != "" {
		u.Password = c.Password
	}
	if c.PasswordExpired != nil {
		u.PasswordExpired = c.PasswordExpired
	}
	if c.TotP != "" {
		u.TotP = c.TotP
	}
	if c.TwoFASendTo != "" {
		u.TwoFASendTo = c.TwoFASendTo
	}
	if c.Groups != nil {
		u.Groups = c.Groups
	}
	if c.Username != "" {
		g.store(name, nil)
		u.Username = c.Username
	}
	g.store(u.Username, u)
	return nil
}

func (g *groupUsers) Delete(_ context.Context, name string) error {
	g.store(name, nil)
	return nil
}

func (g *groupUsers) ListGroups(context.Context) ([]users.Group, error) { return nil, nil }

func (g *groupUsers) Type() enums.ProviderSource     { return enums.ProviderSourceDB }
func (g *groupUsers) SupportsGroupPermissions() bool { return !g.noGroups }

func (g *groupUsers) GetByUsername(_ context.Context, name string) (*users.User, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if u, ok := g.stored[name]; ok {
		if u == nil {
			return nil, nil
		}
		c := *u
		return &c, nil
	}
	groups, ok := g.groups[name]
	if !ok {
		return nil, nil
	}
	return &users.User{Username: name, Password: userPassword, Groups: groups}, nil
}

func (g *groupUsers) GetGroup(_ context.Context, name string) (users.Group, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if perms, ok := g.saved[name]; ok { // a row as stored, also of Administrators
		return users.Group{Name: name, Permissions: users.NewPermissions(perms...)}, nil
	}
	return users.NewGroup(name, nil, nil, g.permissions[name]...), nil
}

// credentialsAPI is a server's whole API on real storage. Clients c1, c2 and c3 are open to the groups tunnels, vault,
// commands and ops; private only to ops. root is an administrator, the other users are in the group(s) of their name.
type credentialsAPI struct {
	t     *testing.T
	al    *APIListener
	repos *Repositories
	users *groupUsers
	log   string
	// seen is every response body
	seen strings.Builder
}

func newCredentialsAPI(t *testing.T, change ...func(*chconfig.Config)) *credentialsAPI {
	t.Helper()
	ctx := storageTestCtx()
	logFile := filepath.Join(t.TempDir(), "server.log")
	out := logger.NewLogOutput(logFile)
	require.NoError(t, out.Start())
	t.Cleanup(out.Shutdown)
	l := logger.NewLogger("test", out, logger.LogLevelDebug)

	config := storageTestConfig(t)
	config.API.AuditLog.Enable = true
	config.API.MaxRequestBytes = 10 * 1024 // the default
	config.Logging = chconfig.LogConfig{LogOutput: out, LogLevel: logger.LogLevelDebug}
	for _, f := range change {
		f(config)
	}
	u := &groupUsers{
		groups: map[string][]string{
			"root": {users.Administrators}, "tunnels": {"tunnels"}, "vault": {"vault"}, "commands": {"commands"},
			"ops": {"ops", "vault"}, "vault-tunnels": {"vault", "tunnels"},
		},
		permissions: map[string][]string{"tunnels": {users.PermissionTunnels}, "vault": {users.PermissionVault}, "commands": {users.PermissionCommands}},
	}
	repos, storage, err := openSQLiteRepositories(ctx, config, &Repositories{Users: u}, false, l)
	require.NoError(t, err)
	t.Cleanup(func() { _ = storage.closeAll() })

	var all []*clientdata.Client
	for _, id := range []string{"c1", "c2", "c3", "private"} {
		c := &clientdata.Client{ID: id, ClientAuthID: "auth", Name: "name of " + id, AllowedUserGroups: []string{"tunnels", "vault", "commands", "ops"}}
		if id == "private" {
			c.AllowedUserGroups = []string{"ops"}
		}
		require.NoError(t, repos.Clients.Save(ctx, c))
		all = append(all, c)
	}
	// the clients are stored too: deleting one runs what the database does then (a door's next device moves up)
	service := clients.NewClientService(nil, nil, clients.NewClientRepositoryWithDB(all, nil, repos.Clients, l), l, nil)
	a := &credentialsAPI{t: t, repos: repos, users: u, log: logFile}
	a.al = newListenerOn(t, config, repos, service, &recordingDispatcher{})
	return a
}

// do sends a request as user (with userPassword, with the API token given after a colon, or with the login session
// given after "session ").
func (a *credentialsAPI) do(user, method, path string, body any) (int, string) {
	a.t.Helper()
	var b string
	switch v := body.(type) {
	case nil:
	case string:
		b = v
	default:
		j, err := json.Marshal(v)
		require.NoError(a.t, err)
		b = string(j)
	}
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if session, ok := strings.CutPrefix(user, "session "); ok {
		req.Header.Set("Authorization", "Bearer "+session)
	} else if user != "" {
		name, password, token := strings.Cut(user, ":")
		if !token {
			password = userPassword
		}
		req.SetBasicAuth(name, password)
	}
	w := httptest.NewRecorder()
	a.al.router.ServeHTTP(w, req)
	if !strings.HasSuffix(path, "/reveal") || w.Code != http.StatusOK {
		a.seen.WriteString(w.Body.String())
	} else {
		assert.Equal(a.t, "no-store", w.Header().Get("Cache-Control"))
	}
	return w.Code, w.Body.String()
}

// ok is do, expecting status; it returns the data of the answer.
func (a *credentialsAPI) ok(status int, user, method, path string, body any) json.RawMessage {
	a.t.Helper()
	code, got := a.do(user, method, path, body)
	require.Equal(a.t, status, code, got)
	var res struct {
		Data json.RawMessage `json:"data"`
	}
	if got != "" {
		require.NoError(a.t, json.Unmarshal([]byte(got), &res))
	}
	return res.Data
}

func (a *credentialsAPI) create(user, clientID string, in credentials.Input) credentials.Credential {
	a.t.Helper()
	var c credentials.Credential
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusCreated, user, http.MethodPost, "/clients/"+clientID+"/credentials", in), &c))
	return c
}

func (a *credentialsAPI) initVault() {
	a.t.Helper()
	a.ok(http.StatusCreated, "root", http.MethodPost, "/vault-admin/init", map[string]string{"password": vaultPass})
}

func (a *credentialsAPI) legacy(clientID, key, value, group string) {
	a.t.Helper()
	code, body := a.do("root", http.MethodPost, "/vault", vault.InputValue{ClientID: clientID, Key: key, Value: value, RequiredGroup: group, Type: vault.SecretType})
	require.Equal(a.t, http.StatusCreated, code, body)
}

func (a *credentialsAPI) audit() []*auditlog.Entry {
	a.t.Helper()
	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{
		Sorts: []query.SortOption{{Column: "timestamp", IsASC: true}}, Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(a.t, err)
	var res []*auditlog.Entry
	for _, e := range entries {
		if e.Application == auditlog.ApplicationClientCredential {
			res = append(res, e)
		}
	}
	return res
}

func password(username, pw string) credentials.Input {
	return credentials.Input{Type: credentials.TypeSSH, Username: username, SecretKind: credentials.SecretPassword, Password: pw}
}

func TestCredentialPermissions(t *testing.T) {
	a := newCredentialsAPI(t)
	a.initVault()
	c := a.create("vault", "c1", password("deploy", "s3cret-of-c1"))
	id := fmt.Sprint(c.ID)
	input := password("deploy", "s3cret-of-c1")

	type request struct {
		method, path string
		body         any
		ok           int
	}
	read := []request{
		{http.MethodGet, "/clients/%s/credentials", nil, http.StatusOK},
		{http.MethodGet, "/clients/%s/ssh-username", nil, http.StatusOK},
	}
	manage := []request{
		{http.MethodPost, "/clients/%s/credentials", input, http.StatusCreated},
		{http.MethodPut, "/clients/%s/credentials/" + id, input, http.StatusOK},
		{http.MethodPost, "/clients/%s/credentials/" + id + "/reveal", nil, http.StatusOK},
	}
	convert := request{http.MethodPost, "/credentials/convert-legacy", `{"dry_run":true}`, http.StatusOK}

	check := func(user string, want int, reqs ...request) {
		t.Helper()
		for _, r := range reqs {
			path := r.path
			if strings.Contains(path, "%s") {
				path = fmt.Sprintf(path, "c1")
			}
			status := want
			if status == http.StatusOK {
				status = r.ok
			}
			code, body := a.do(user, r.method, path, r.body)
			assert.Equal(t, status, code, "%s %s %s: %s", user, r.method, path, body)
		}
	}
	for user, want := range map[string]int{"tunnels": http.StatusOK, "vault": http.StatusOK, "root": http.StatusOK, "commands": http.StatusForbidden, "": http.StatusUnauthorized} {
		check(user, want, read...)
	}
	for user, want := range map[string]int{"tunnels": http.StatusForbidden, "vault": http.StatusOK, "root": http.StatusOK, "commands": http.StatusForbidden, "": http.StatusUnauthorized} {
		check(user, want, append(manage, convert)...)
	}
	status, _ := a.do("tunnels", http.MethodDelete, "/clients/c1/credentials/"+id, nil)
	assert.Equal(t, http.StatusForbidden, status)

	// the access to the client counts first, also for who has the permission
	for _, r := range append(read, manage...) {
		for client, want := range map[string]int{"private": http.StatusForbidden, "unknown": http.StatusNotFound} {
			code, body := a.do("vault", r.method, fmt.Sprintf(r.path, client), r.body)
			assert.Equal(t, want, code, "%s %s: %s", r.method, client, body)
		}
	}
	a.ok(http.StatusNoContent, "vault", http.MethodDelete, "/clients/c1/credentials/"+id, nil)
	status, _ = a.do("vault", http.MethodPut, "/clients/c1/credentials/"+id, input)
	assert.Equal(t, http.StatusNotFound, status)
	status, _ = a.do("vault", http.MethodPut, "/clients/c1/credentials/x", input)
	assert.Equal(t, http.StatusBadRequest, status)

	// a user store without group permissions: administrators only
	a.users.noGroups = true
	check("tunnels", http.StatusForbidden, read...)
	check("root", http.StatusOK, read...)
}

func TestCredentialsCRUD(t *testing.T) {
	a := newCredentialsAPI(t)
	assert.JSONEq(t, `[]`, string(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/clients/c1/credentials", nil)))
	assert.JSONEq(t, `{"username":"","source":""}`, string(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/clients/c1/ssh-username", nil)))

	// the vault was never set up: a username can be saved, a password can't
	code, body := a.do("vault", http.MethodPost, "/clients/c1/credentials", password("deploy", "pw-1"))
	assert.Equal(t, http.StatusConflict, code, body)
	assert.Contains(t, body, "vault is locked")
	user := a.create("vault", "c1", credentials.Input{Type: credentials.TypeSSH, Username: "ubuntu"})
	assert.JSONEq(t, `{"username":"ubuntu","source":"credential"}`, string(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/clients/c1/ssh-username", nil)))

	a.initVault()
	in := password("deploy", "pw-1")
	in.Default, in.Label, in.RequiredGroup = true, "Deployments", "ops"
	in.Settings = credentials.Settings{Port: 2222, FirstCommand: "tmux"}
	c := a.create("ops", "c1", in)
	path := fmt.Sprintf("/clients/c1/credentials/%d", c.ID)
	var list []map[string]any
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "ops", http.MethodGet, "/clients/c1/credentials", nil), &list))
	require.Len(t, list, 2)
	for k := range map[string]bool{"created_at": true, "updated_at": true} {
		assert.NotEmpty(t, list[0][k])
		delete(list[0], k)
	}
	assert.Equal(t, map[string]any{
		"id": float64(c.ID), "client_id": "c1", "type": "ssh", "username": "deploy", "domain": "", "label": "Deployments",
		"secret_kind": "password", "has_passphrase": false, "fingerprint": "", "default": true, "required_group": "ops",
		"settings":   map[string]any{"port": float64(2222), "first_command": "tmux"},
		"created_by": "ops", "updated_by": "ops",
	}, list[0])
	assert.Equal(t, float64(user.ID), list[1]["id"])

	assert.JSONEq(t, `{"password":"pw-1"}`, string(a.ok(http.StatusOK, "ops", http.MethodPost, path+"/reveal", nil)))
	in.SecretKind, in.Password, in.Username = "", "", "deploy2"
	a.ok(http.StatusOK, "ops", http.MethodPut, path, in)
	assert.JSONEq(t, `{"password":"pw-1"}`, string(a.ok(http.StatusOK, "ops", http.MethodPost, path+"/reveal", nil)))

	// hidden from who isn't in its group, whatever the permission
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "vault", http.MethodGet, "/clients/c1/credentials", nil), &list))
	assert.Len(t, list, 1)
	for method, p := range map[string]string{http.MethodPut: path, http.MethodDelete: path, http.MethodPost: path + "/reveal"} {
		code, body = a.do("vault", method, p, in)
		assert.Equal(t, http.StatusNotFound, code, body)
	}

	code, body = a.do("vault", http.MethodPost, "/clients/c1/credentials", `{"type":"ssh","username":"x","secret":"y"}`)
	assert.Equal(t, http.StatusBadRequest, code, body)
}

// A private key is larger than the default request limit and the request of a credential may be.
func TestLargePrivateKey(t *testing.T) {
	a := newCredentialsAPI(t)
	a.initVault()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(priv, strings.Repeat("c", 15000)) // a comment, so not a slow RSA key
	require.NoError(t, err)
	in := credentials.Input{Type: credentials.TypeSSH, Username: "x", SecretKind: credentials.SecretPrivateKey, PrivateKey: string(pem.EncodeToMemory(block))}
	require.Greater(t, len(in.PrivateKey), 10*1024)
	c := a.create("vault", "c1", in)
	assert.NotEmpty(t, c.Fingerprint)
	code, body := a.do("vault", http.MethodPost, fmt.Sprintf("/clients/c1/credentials/%d/reveal", c.ID), nil)
	assert.Equal(t, http.StatusBadRequest, code, body)
	in.PrivateKey = strings.Repeat("x", 200*1024)
	code, body = a.do("vault", http.MethodPost, "/clients/c1/credentials", in)
	assert.Equal(t, http.StatusBadRequest, code, body)
}

func TestConvertLegacyCredentials(t *testing.T) {
	a := newCredentialsAPI(t)
	convert := func(user, body string) (res credentials.ConvertResult) {
		t.Helper()
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, user, http.MethodPost, "/credentials/convert-legacy", body), &res))
		return res
	}
	assert.Empty(t, convert("vault", `{}`).Converted, "a vault that was never set up")
	a.initVault()
	a.legacy("c1", "ssh-user", "deploy", "")
	a.legacy("c1", "ssh-pass", "legacy-pw", "")
	a.legacy("c2", "ssh-user", "root", "ops")
	a.legacy("private", "ssh-user", "root", "")
	a.legacy("gone", "ssh-user", "root", "")
	assert.JSONEq(t, `{"username":"deploy","source":"ssh-user"}`, string(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/clients/c1/ssh-username", nil)))

	assert.JSONEq(t, `{"dry_run":true,
		"converted":[{"client_id":"c1","client_name":"name of c1","username":"deploy","has_password":true,"required_group":""}],
		"skipped":[{"client_id":"c2","client_name":"name of c2","reason":"not_readable"},
			{"client_id":"gone","client_name":"","reason":"device_not_found"},
			{"client_id":"private","client_name":"","reason":"not_readable"}]}`,
		string(a.ok(http.StatusOK, "vault", http.MethodPost, "/credentials/convert-legacy", `{"client_id":"","dry_run":true}`)))
	assert.Empty(t, a.audit(), "a dry run does nothing")
	assert.JSONEq(t, `[]`, string(a.ok(http.StatusOK, "vault", http.MethodGet, "/clients/c1/credentials", nil)))

	for client, want := range map[string]int{"private": http.StatusForbidden, "gone": http.StatusNotFound} {
		code, body := a.do("vault", http.MethodPost, "/credentials/convert-legacy", map[string]any{"client_id": client})
		assert.Equal(t, want, code, body)
	}
	res := convert("ops", `{"client_id":"c2"}`)
	require.Len(t, res.Converted, 1)
	assert.Equal(t, "ops", res.Converted[0].RequiredGroup)
	assert.Empty(t, res.Skipped)
	assert.Len(t, convert("root", `{}`).Converted, 2, "c1 and private")
	assert.Empty(t, convert("root", `{}`).Converted)

	entries := a.audit()
	require.Len(t, entries, 3)
	clients := []string{}
	for _, e := range entries {
		assert.Equal(t, auditlog.ActionConvert, e.Action)
		assert.NotEqual(t, "0", e.ID)
		clients = append(clients, e.ClientID)
	}
	assert.ElementsMatch(t, []string{"c1", "c2", "private"}, clients)
	assert.Equal(t, "ops", entries[0].Username)
	assert.Contains(t, entries[0].Request, `"username":"root"`)

	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/vault-admin/sesame", nil)
	code, body := a.do("vault", http.MethodPost, "/credentials/convert-legacy", `{}`)
	assert.Equal(t, http.StatusConflict, code, body)
	assert.NotContains(t, a.everything(), "legacy-pw")
}

// everything is every response seen but successful reveals, every audit entry, the log and the databases' rows of
// credentials.
func (a *credentialsAPI) everything() string {
	a.t.Helper()
	log, err := os.ReadFile(a.log)
	require.NoError(a.t, err)
	require.NotEmpty(a.t, log)
	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{Pagination: &query.Pagination{Limit: "1000", Offset: "0"}})
	require.NoError(a.t, err)
	require.NotEmpty(a.t, entries)
	var b strings.Builder
	b.WriteString(a.seen.String())
	b.Write(log)
	for _, e := range entries {
		fmt.Fprintf(&b, "%+v\n", *e)
	}
	for _, c := range []string{"c1", "c2"} {
		recs, err := a.repos.Credentials.List(storageTestCtx(), c)
		require.NoError(a.t, err)
		fmt.Fprintf(&b, "%+v\n", recs)
	}
	return b.String()
}

// Every change and reveal is in the audit log, and no secret is in any answer but that of a reveal, in the audit log
// or in the log.
func TestCredentialAuditAndSecrecy(t *testing.T) {
	a := newCredentialsAPI(t)
	a.initVault()
	const pw1, pw2, pw3, passphrase = "first-Secret-1", "second-Secret-2", "third-Secret-3", "key-Passphrase-4"
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte(passphrase))
	require.NoError(t, err)
	key := string(pem.EncodeToMemory(block))

	c := a.create("vault", "c1", password("deploy", pw1))
	path := fmt.Sprintf("/clients/c1/credentials/%d", c.ID)
	a.ok(http.StatusOK, "vault", http.MethodPost, path+"/reveal", nil)
	a.ok(http.StatusOK, "vault", http.MethodPut, path, password("deploy", pw2))
	keyInput := credentials.Input{Type: credentials.TypeSSH, Username: "deploy", SecretKind: credentials.SecretPrivateKey, PrivateKey: key, Passphrase: passphrase}
	a.ok(http.StatusOK, "vault", http.MethodPut, path, keyInput)
	a.ok(http.StatusOK, "vault", http.MethodGet, "/clients/c1/credentials", nil)

	// what is refused is neither audited nor repeated
	bad := keyInput
	bad.PrivateKey = strings.Replace(key, "\n", "\n!", 1)
	for _, in := range []any{
		bad,
		credentials.Input{Type: "vnc", Username: pw3 + "\n", SecretKind: credentials.SecretPassword, Password: pw3},
		credentials.Input{Type: credentials.TypeSSH, Username: "x", Password: pw3},
		`{"type":"ssh","username":"x","password":["` + pw3 + `"]}`,
		`{"type":"ssh","username":"x","password":"` + pw3,
	} {
		code, body := a.do("vault", http.MethodPut, path, in)
		assert.Equal(t, http.StatusBadRequest, code, body)
	}
	code, _ := a.do("vault", http.MethodPost, path+"/reveal", nil)
	assert.Equal(t, http.StatusBadRequest, code)
	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/vault-admin/sesame", nil)
	code, _ = a.do("vault", http.MethodPost, "/clients/c2/credentials", password("x", pw3))
	assert.Equal(t, http.StatusConflict, code)
	all := a.everything()
	a.ok(http.StatusNoContent, "vault", http.MethodDelete, path, nil)
	all += a.everything()

	actions := []string{}
	for _, e := range a.audit() {
		actions = append(actions, e.Action)
		assert.Equal(t, "vault", e.Username)
		assert.Equal(t, "c1", e.ClientID)
		assert.Equal(t, fmt.Sprint(c.ID), e.ID)
		if e.Action != auditlog.ActionReveal {
			assert.Contains(t, e.Request, `"username":"deploy"`)
		}
	}
	assert.Equal(t, []string{"create", "reveal", "update", "update", "delete"}, actions)

	secrets := []string{pw1, pw2, pw3, passphrase, "PRIVATE KEY"}
	for _, line := range strings.Split(strings.TrimSpace(key), "\n")[1:] {
		if !strings.HasPrefix(line, "-----") {
			secrets = append(secrets, line)
		}
	}
	for _, s := range secrets {
		assert.NotContains(t, all, s)
	}
}

// API tokens use the routes with the permissions of their user, and a read token only reads.
func TestCredentialsWithAPIToken(t *testing.T) {
	a := newCredentialsAPI(t)
	a.initVault()
	token := func(user string, scope authorization.APITokenScope) string {
		t.Helper()
		const prefix, secret = "pref1234", "token-secret"
		require.NoError(t, a.repos.APITokens.Save(storageTestCtx(), &authorization.APIToken{Username: user, Prefix: prefix, Name: "ci", Scope: scope, Token: secret}))
		return user + ":" + prefix + "_" + secret
	}
	vaultUser := token("vault", authorization.APITokenReadWrite)
	c := a.create(vaultUser, "c1", password("deploy", "pw-1"))
	reveal := fmt.Sprintf("/clients/c1/credentials/%d/reveal", c.ID)
	assert.JSONEq(t, `{"password":"pw-1"}`, string(a.ok(http.StatusOK, vaultUser, http.MethodPost, reveal, nil)))
	tunnels := token("tunnels", authorization.APITokenReadWrite)
	a.ok(http.StatusOK, tunnels, http.MethodGet, "/clients/c1/ssh-username", nil)
	code, _ := a.do(tunnels, http.MethodPost, reveal, nil)
	assert.Equal(t, http.StatusForbidden, code)
	ops := token("ops", authorization.APITokenRead)
	a.ok(http.StatusOK, ops, http.MethodGet, "/clients/c1/credentials", nil)
	code, _ = a.do(ops, http.MethodPost, reveal, nil)
	assert.NotEqual(t, http.StatusOK, code)
}

func TestPreferencesAPI(t *testing.T) {
	a := newCredentialsAPI(t)
	get := func(user string) string {
		t.Helper()
		return string(a.ok(http.StatusOK, user, http.MethodGet, "/me/preferences", nil))
	}
	code, _ := a.do("", http.MethodGet, "/me/preferences", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	assert.JSONEq(t, `{}`, get("commands"))
	a.ok(http.StatusOK, "commands", http.MethodPut, "/me/preferences", `{"theme":"dark","terminal":{"font_size":14}}`)
	got := a.ok(http.StatusOK, "commands", http.MethodPut, "/me/preferences", `{"theme":null,"command_history":50}`)
	assert.JSONEq(t, `{"terminal":{"font_size":14},"command_history":50}`, string(got))
	assert.JSONEq(t, string(got), get("commands"))
	assert.JSONEq(t, `{}`, get("tunnels"))

	// more than the default request limit, up to the limit of the document
	big := strings.Repeat("x", 60*1024)
	a.ok(http.StatusOK, "commands", http.MethodPut, "/me/preferences", `{"big":"`+big+`"}`)
	for body, want := range map[string]int{
		`{"more":"` + big + `"}`:                           http.StatusRequestEntityTooLarge,
		`{"huge":"` + strings.Repeat("x", 200*1024) + `"}`: http.StatusRequestEntityTooLarge,
		`[1]`: http.StatusBadRequest,
		``:    http.StatusBadRequest,
	} {
		code, got := a.do("commands", http.MethodPut, "/me/preferences", body)
		assert.Equal(t, want, code, got)
	}
}

// A storage without credentials or preferences has no routes for them, and doesn't report the capability.
func TestNoCredentialsWithoutStorage(t *testing.T) {
	al := &APIListener{
		insecureForTests: true,
		apiServices:      &apiServices{config: &chconfig.Config{API: chconfig.APIConfig{MaxRequestBytes: 1024}}},
		Logger:           testLog,
	}
	al.initRouter()
	for _, p := range []string{"/api/v1/clients/c1/credentials", "/api/v1/clients/c1/ssh-username", "/api/v1/me/preferences"} {
		w := httptest.NewRecorder()
		al.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		assert.Equal(t, http.StatusNotFound, w.Code, p)
	}
	bare := newStatusTestListener(&chconfig.Config{}, nil)
	assert.NotContains(t, string(getStatusData(t, bare)["capabilities"]), "credentials")
	bare.credentials = credentials.NewService(nil, nil)
	assert.Contains(t, string(getStatusData(t, bare)["capabilities"]), `"credentials":true`)
}
