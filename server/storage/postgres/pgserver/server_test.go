package pgserver

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chserver "github.com/pohcee/procy-server/server"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/operator"
	pgclients "github.com/pohcee/procy-server/server/storage/postgres/clients"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/files"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

const testPassword = "correct horse battery staple"

type nodeFixture struct {
	base string
	db   *pgtest.DB
	// stop stops the node (also done at the end of the test); it is safe to call twice
	stop func()
	// coord is the node's cluster coordinator
	coord *Coordinator
	// dispatcher is the node's way to the clients (nil: the server's own)
	dispatcher dispatch.Dispatcher
}

// nextPort is where freeAddr looks next.
var nextPort atomic.Int32

// freeAddr is an address to listen on that nothing else of this process gets: outside the ports that the system gives to
// listeners on port 0 and to connections, and each only once. A test's listener may stop and come back, and must not
// find someone else there (or a test that expects silence, an answer).
func freeAddr(t *testing.T) string {
	t.Helper()
	nextPort.CompareAndSwap(0, 10000+int32(os.Getpid()%200)*100)
	for range 1000 {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", nextPort.Add(1)))
		if err != nil {
			continue
		}
		defer l.Close()
		return l.Addr().String()
	}
	t.Fatal("no free port")
	return ""
}

// loadConfig decodes an rportd.conf the way rportd does: rportd's defaults, the TOML file, then validation.
func loadConfig(t *testing.T, conf string) *chconfig.Config {
	t.Helper()
	cfg, err := parseConfig(t, conf)
	require.NoError(t, err)
	return cfg
}

// parseConfig is loadConfig returning the validation error.
func parseConfig(t *testing.T, conf string) (*chconfig.Config, error) {
	t.Helper()
	v := viper.New()
	v.SetConfigType("toml")
	chconfig.SetDefaults(v)
	cfg := &chconfig.Config{}
	require.NoError(t, chshare.DecodeViperConfig(v, cfg, strings.NewReader(conf)))
	mLog := logger.NewMemLogger()
	return cfg, cfg.ParseAndValidate(&mLog)
}

type nodeSettings struct {
	role   string // [storage] role; default "api"
	vault  string // the [vault] settings; default the local key provider with a fresh key file; "-" none
	nodeID string // [cluster] node_id; default "node-1"
	server string // extra [server] settings
	// listen is the client listener address; default a free port
	listen string
	// apiOff runs without the API ([api] address = "")
	apiOff bool
	// cluster is extra [cluster] settings
	cluster string
	// extra is appended to the config (more sections)
	extra string
	// logFile gets the node's log at debug level; default: errors only, on the standard output
	logFile string
	// opts, when set, changes the node's server options
	opts func(*chserver.ServerOpts)
	// dataDir is [server] data_dir; default a fresh temporary directory
	dataDir string
	// api is extra [api] settings
	api string
}

// nodeConf is the rportd.conf of a Postgres node with the API on apiAddr.
func nodeConf(t *testing.T, dsn, apiAddr string, s nodeSettings) string {
	t.Helper()
	if s.role == "" {
		s.role = chconfig.StorageRoleAPI
	}
	switch s.vault {
	case "":
		s.vault = fmt.Sprintf("key_provider = \"local\"\nlocal_key_file = %q\n", localKeyFile(t))
	case "-": // none (a device process)
		s.vault = ""
	}
	if s.nodeID == "" {
		s.nodeID = "node-1"
	}
	if s.listen == "" {
		s.listen = freeAddr(t)
	}
	if s.apiOff {
		apiAddr = ""
	}
	if s.dataDir == "" {
		s.dataDir = t.TempDir()
	}
	logging := `  log_level = "error"`
	if s.logFile != "" {
		logging = fmt.Sprintf("  log_level = \"debug\"\n  log_file = %q", s.logFile)
	}
	return fmt.Sprintf(`
[server]
  address = %q
  data_dir = %q
%s
[logging]
%s
[api]
  address = %q
  jwt_secret = %q
%s
[storage]
  backend = "postgres"
  dsn = %q
  role = %q
[vault]
%s
[cluster]
  node_id = %q
%s
%s
`, s.listen, s.dataDir, s.server, logging, apiAddr, testSecret, s.api, dsn, s.role, s.vault, s.nodeID, s.cluster, s.extra)
}

func localKeyFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vault.key")
	require.NoError(t, os.WriteFile(path, []byte(hex.EncodeToString(bytes.Repeat([]byte{9}, 32))+"\n"), 0600))
	return path
}

// startNode runs a Postgres node on a fresh database with tenants a (user alice, client web01 named "a-web") and b
// (user bob, client web01 named "b-web").
func startNode(t *testing.T) *nodeFixture { return startNodeWith(t, nodeSettings{}) }

func startNodeWith(t *testing.T, s nodeSettings) *nodeFixture {
	t.Helper()
	d := pgtest.New(t)
	seedTenants(t, d)
	return startNodeOn(t, d, s)
}

// seedTenants adds tenants a (user alice, client web01 named "a-web") and b (user bob, client web01 named "b-web").
func seedTenants(t *testing.T, d *pgtest.DB) {
	t.Helper()
	ctx := context.Background()
	for _, tc := range []struct {
		id         tenant.ID
		user, name string
	}{{"a", "alice", "a-web"}, {"b", "bob", "b-web"}} {
		require.NoError(t, AddTenant(ctx, d.Owner, tc.id, ""))
		require.NoError(t, AddUser(ctx, d.App, tc.id, tc.user, testPassword, []string{"Administrators"}))
		now := time.Now()
		cl := &clientdata.Client{ID: "web01", ClientAuthID: "auth-" + string(tc.id), Name: tc.name, DisconnectedAt: &now}
		require.NoError(t, pgclients.New(d.App, nil).Save(tenant.WithID(ctx, tc.id), cl))
	}
	// platform operators: op (an administrator of the system tenant) and viewer (not an administrator)
	require.NoError(t, AddUser(ctx, d.App, operator.SystemTenant, "op", testPassword, nil))
	require.NoError(t, AddUser(ctx, d.App, operator.SystemTenant, "viewer", testPassword, []string{"Viewers"}))
}

// startNodeOn runs a node on the database d.
func startNodeOn(t *testing.T, d *pgtest.DB, s nodeSettings) *nodeFixture {
	t.Helper()
	ctx := context.Background()
	addr := freeAddr(t)
	dsn := d.AppURL
	if s.role == chconfig.StorageRoleDevice {
		dsn, s.vault, s.apiOff = d.DeviceURL, "-", true
	}
	if s.listen == "" {
		// known here too: without the API, the wait below dials the client listener
		s.listen = freeAddr(t)
	}
	cfg := loadConfig(t, nodeConf(t, dsn, addr, s))
	if s.logFile != "" {
		require.NoError(t, cfg.Logging.LogOutput.Start())
	}

	runCtx, cancel := context.WithCancel(ctx)
	db, err := Open(runCtx, cfg)
	require.NoError(t, err)
	opts, closeOpts, err := NodeOpts(runCtx, cfg, db, &chserver.ServerOpts{FilesAPI: files.NewFileSystem()}, io.Discard)
	require.NoError(t, err)
	if s.opts != nil {
		s.opts(opts)
	}
	srv, err := chserver.NewServer(runCtx, cfg, opts)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- srv.Run(runCtx) }()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Logf("server stopped: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Error("server did not stop")
			}
			closeOpts()
			db.Close()
		})
	}
	t.Cleanup(stop)
	base := "http://" + addr + "/api/v1"
	if s.apiOff {
		addr, base = s.listen, ""
	}
	// wait for the port with a plain dial: an unauthenticated request would delay the next one (user_login_wait)
	require.Eventually(t, func() bool {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			return false
		}
		c.Close()
		return true
	}, 10*time.Second, 50*time.Millisecond)
	coord, _ := opts.Cluster.(*Coordinator)
	return &nodeFixture{base: base, stop: stop, coord: coord, db: d, dispatcher: opts.Dispatcher}
}

func (h *nodeFixture) do(t *testing.T, method, path, token string, body any) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.base+path, rd)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	out["_raw"] = string(raw)
	return resp.StatusCode, out
}

func (h *nodeFixture) login(t *testing.T, user string) string {
	t.Helper()
	code, out := h.do(t, http.MethodPost, "/login", "", map[string]string{"username": user, "password": testPassword})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	tok, _ := out["data"].(map[string]any)["token"].(string)
	require.NotEmpty(t, tok)
	return tok
}

func clientNames(t *testing.T, out map[string]any) []string {
	t.Helper()
	var names []string
	list, ok := out["data"].([]any)
	require.True(t, ok, out["_raw"])
	for _, c := range list {
		names = append(names, fmt.Sprint(c.(map[string]any)["name"]))
	}
	return names
}

func TestNodeLoginAndListClientsPerTenant(t *testing.T) {
	h := startNode(t)
	for user, want := range map[string]string{"alice": "a-web", "bob": "b-web"} {
		tok := h.login(t, user)
		code, out := h.do(t, http.MethodGet, "/clients", tok, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		assert.Equal(t, []string{want}, clientNames(t, out), user)

		code, out = h.do(t, http.MethodGet, "/me", tok, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		assert.Equal(t, user, out["data"].(map[string]any)["username"])

		code, out = h.do(t, http.MethodGet, "/status", tok, nil)
		assert.Equal(t, http.StatusOK, code, out["_raw"])

		code, out = h.do(t, http.MethodGet, "/library/entries", tok, nil)
		assert.Equal(t, http.StatusOK, code, out["_raw"])
		assert.NotEmpty(t, out["data"], "built-in library entries synced for the tenant")
	}
}

func TestNodeLoginUnknownUser401(t *testing.T) {
	h := startNode(t)
	// each case on its own server: a failed attempt delays the next one (user_login_wait), as in standalone
	code, out := h.do(t, http.MethodPost, "/login", "", map[string]string{"username": "mallory", "password": testPassword})
	assert.Equal(t, http.StatusUnauthorized, code, out["_raw"], "unknown user: 401 as in standalone, not 404")
	code, out = startNode(t).do(t, http.MethodGet, "/clients", "", nil)
	assert.Equal(t, http.StatusUnauthorized, code, out["_raw"])
	code, out = startNode(t).do(t, http.MethodPost, "/login", "", map[string]string{"username": "alice", "password": "wrong password here"})
	assert.Equal(t, http.StatusUnauthorized, code, out["_raw"])
}

func TestNodeCommandNotConnected(t *testing.T) {
	h := startNode(t) // role "api"
	tok := h.login(t, "alice")
	code, out := h.do(t, http.MethodPost, "/clients/web01/commands", tok, map[string]any{"command": "uptime"})
	assert.GreaterOrEqual(t, code, 400, out["_raw"])
	assert.Less(t, code, 500, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/clients/web01/commands", tok, nil)
	assert.Equal(t, http.StatusOK, code, out["_raw"])
}

func TestNodeRoleAllServesAPI(t *testing.T) {
	h := startNodeWith(t, nodeSettings{role: chconfig.StorageRoleAll})
	tok := h.login(t, "alice")
	code, out := h.do(t, http.MethodGet, "/clients", tok, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, []string{"a-web"}, clientNames(t, out))
}

// The passphrase unlocks the vault of one process only, so a Postgres node refuses it: the config doesn't validate.
func TestNodeConfigRefusesPassphraseVault(t *testing.T) {
	for _, vault := range []string{"# key_provider defaults to passphrase\n", "key_provider = \"passphrase\"\n"} {
		_, err := parseConfig(t, nodeConf(t, "postgres://rport_app@127.0.0.1:1/none", freeAddr(t), nodeSettings{vault: vault}))
		assert.ErrorContains(t, err, `[vault] key_provider = "passphrase" is not supported with [storage] backend = "postgres"`, vault)
	}
}

func TestNodeManagedVaultPerTenant(t *testing.T) {
	h := startNode(t) // the local key provider by default
	alice, bob := h.login(t, "alice"), h.login(t, "bob")
	code, out := h.do(t, http.MethodPost, "/vault", alice, map[string]any{"client_id": "web01", "key": "db", "value": "s3cret", "type": "secret"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/vault", alice, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Len(t, out["data"], 1)
	code, out = h.do(t, http.MethodGet, "/vault", bob, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Empty(t, out["data"], "bob's tenant sees none of alice's values")
	code, out = h.do(t, http.MethodPost, "/vault-admin/init", alice, map[string]string{"password": "abcdefghijklmnop1234"})
	assert.Equal(t, http.StatusConflict, code, "a managed vault needs no passphrase: %s", out["_raw"])
}

func TestNodeAPITokenBasicAuth(t *testing.T) {
	h := startNode(t)
	tok := h.login(t, "alice")
	code, out := h.do(t, http.MethodPost, "/me/tokens", tok, map[string]string{"scope": "read", "name": "ci"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	apiToken := out["data"].(map[string]any)["token"].(string)

	req, err := http.NewRequest(http.MethodGet, h.base+"/clients", nil)
	require.NoError(t, err)
	req.SetBasicAuth("alice", apiToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestPostgresRefusesOwnerRole(t *testing.T) {
	d := pgtest.New(t)
	cfg := loadConfig(t, nodeConf(t, d.OwnerURL, freeAddr(t), nodeSettings{}))
	db, err := Open(context.Background(), cfg)
	require.NoError(t, err)
	defer db.Close()
	_, _, err = NodeOpts(context.Background(), cfg, db, nil, io.Discard)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "row-level security")
	assert.Contains(t, err.Error(), "connect as the application role")
}

func TestPostgresRefusesUnmigrated(t *testing.T) {
	d := pgtest.NewEmpty(t)
	cfg := loadConfig(t, nodeConf(t, d.AppURL, freeAddr(t), nodeSettings{}))
	db, err := Open(context.Background(), cfg)
	require.NoError(t, err)
	defer db.Close()
	_, _, err = NodeOpts(context.Background(), cfg, db, nil, io.Discard)
	assert.ErrorContains(t, err, `run "rportd migrate"`)
}

func TestServerOptsRoleAPI(t *testing.T) {
	d := pgtest.New(t)
	fs := files.NewFileSystem()
	base := &chserver.ServerOpts{FilesAPI: fs}

	cfg := loadConfig(t, nodeConf(t, d.AppURL, freeAddr(t), nodeSettings{role: chconfig.StorageRoleAPI}))
	opts, closeOpts, err := NodeOpts(context.Background(), cfg, d.App, base, io.Discard)
	require.NoError(t, err)
	defer closeOpts()
	assert.True(t, opts.DisableClientListener)
	assert.Equal(t, NotConnectedDispatcher{}, opts.Dispatcher)
	assert.True(t, opts.SkipMigrations)
	assert.NotNil(t, opts.TenantResolver)
	assert.NotNil(t, opts.Repositories.Users)
	assert.NotNil(t, opts.VaultKeys, "the vault keys are managed: no passphrase vault on Postgres")
	assert.Same(t, fs, opts.FilesAPI, "copied from base")
	assert.Nil(t, opts.DeviceTenants, "no client listener")
	assert.False(t, base.SkipMigrations, "base is not modified")

	cfg = loadConfig(t, nodeConf(t, d.AppURL, freeAddr(t), nodeSettings{role: chconfig.StorageRoleAll}))
	opts, closeOpts, err = NodeOpts(context.Background(), cfg, d.App, base, io.Discard)
	require.NoError(t, err)
	defer closeOpts()
	assert.False(t, opts.DisableClientListener)
	assert.Nil(t, opts.Dispatcher, "role all does the work on its own connected clients")
	assert.NotNil(t, opts.DeviceTenants, "devices of every tenant connect")
}
