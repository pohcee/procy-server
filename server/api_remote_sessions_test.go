package chserver

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pkg/sftp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	chclient "github.com/pohcee/procy-server/client"
	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/remotedesktop/rdtest"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/files"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/query"
	"github.com/pohcee/procy-server/share/tenant"
	"github.com/pohcee/procy-server/share/test"
)

// sshTarget is an SSH server whose shell prints "ready> " and echoes what is typed, until "exit".
type sshTarget struct {
	addr string
	port int
	key  ssh.PublicKey

	mu    sync.Mutex
	tried []string          // "user:password"
	keys  map[string]string // fingerprint by user
	home  string            // "sh -s" runs there
}

// accept lets a key sign in as user.
func (s *sshTarget) accept(user, fingerprint string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.keys == nil {
		s.keys = map[string]string{}
	}
	s.keys[user] = fingerprint
}

func newSSHTarget(t *testing.T, accepted map[string]string) *sshTarget {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(priv)
	require.NoError(t, err)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	s := &sshTarget{addr: l.Addr().String(), port: l.Addr().(*net.TCPAddr).Port, key: signer.PublicKey()}
	config := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.tried = append(s.tried, c.User()+":"+string(pw))
		if want, ok := accepted[c.User()]; ok && want == string(pw) {
			return nil, nil
		}
		return nil, errors.New("no")
	}, PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.keys[c.User()] == ssh.FingerprintSHA256(key) {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	config.AddHostKey(signer)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go serveShells(conn, config, s.folder)
		}
	}()
	return s
}

func serveShells(conn net.Conn, config *ssh.ServerConfig, home func() string) {
	defer conn.Close()
	_, channels, reqs, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range channels {
		ch, reqs, err := nc.Accept()
		if err != nil {
			return
		}
		go func() {
			for r := range reqs {
				_ = r.Reply(true, nil)
				if r.Type == "exec" {
					cmd := exec.CommandContext(context.Background(), "sh", "-s")
					cmd.Env, cmd.Stdin = []string{"HOME=" + home(), "PATH=" + os.Getenv("PATH")}, ch
					out, _ := cmd.Output()
					_, _ = ch.Write(out)
					_ = ch.Close()
				}
				if r.Type == "subsystem" {
					go func() {
						defer ch.Close()
						if files, err := sftp.NewServer(ch); err == nil {
							_ = files.Serve()
						}
					}()
				}
				if r.Type != "shell" {
					continue
				}
				go func() {
					defer ch.Close()
					_, _ = io.WriteString(ch, "ready> ")
					var line strings.Builder
					b := make([]byte, 1)
					for !strings.HasSuffix(line.String(), "exit\r") {
						if _, err := ch.Read(b); err != nil {
							return
						}
						line.Write(b)
						_, _ = ch.Write(b)
					}
					_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{3}))
				}()
			}
		}()
	}
}

func (s *sshTarget) folder() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.home
}

func (s *sshTarget) attempts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.tried...)
}

// dialingDispatcher reaches every target, at addr.
type dialingDispatcher struct {
	recordingDispatcher
	mu   sync.Mutex
	addr string
	err  error
	reqs []dispatch.StreamRequest
}

func (d *dialingDispatcher) OpenStream(ctx context.Context, _ string, req dispatch.StreamRequest) (io.ReadWriteCloser, error) {
	d.mu.Lock()
	d.reqs = append(d.reqs, req)
	addr, err := d.addr, d.err
	d.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
}

type terminalAPI struct {
	*credentialsAPI
	device *dialingDispatcher
	server *httptest.Server
}

func newTerminalAPI(t *testing.T, change ...func(*chconfig.Config)) *terminalAPI {
	a := newCredentialsAPI(t, change...)
	d := &dialingDispatcher{}
	a.al.dispatcher = d
	a.initVault()
	s := httptest.NewServer(a.al.router)
	t.Cleanup(s.Close)
	t.Cleanup(a.al.CloseRemoteSessions)
	return &terminalAPI{credentialsAPI: a, device: d, server: s}
}

func (a *terminalAPI) backend(user string) *remoteSessionBackend {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ws/remote-sessions", nil)
	req.SetBasicAuth(user, userPassword)
	b := &remoteSessionBackend{al: a.al, owner: remotesession.Owner{Tenant: "default", Username: user}, recheck: a.al.loginRecheck(req)}
	return b
}

func (a *terminalAPI) prepare(user string, o remotesession.Open) (*remotesession.Plan, error) {
	if o.ClientID == "" {
		o.ClientID = "c1"
	}
	if o.Kind == "" {
		o.Kind = remotesession.KindSSH
	}
	return a.backend(user).Prepare(storageTestCtx(), o)
}

func (a *terminalAPI) plan(user string, o remotesession.Open) *remotesession.Plan {
	a.t.Helper()
	p, err := a.prepare(user, o)
	require.NoError(a.t, err)
	return p
}

func requireCode(t *testing.T, code string, err error) {
	t.Helper()
	var e *remotesession.Error
	require.ErrorAs(t, err, &e)
	assert.Equal(t, code, e.Code, e.Message)
}

func at(host string, port int) credentials.Settings {
	return credentials.Settings{Host: host, Port: port}
}

func names(p *remotesession.Plan) (res []string) {
	for _, s := range p.SignIns {
		res = append(res, s.Username+":"+s.Password)
	}
	return res
}

func TestTerminalTargetAndSignIn(t *testing.T) {
	local := remotesession.Target{Host: "127.0.0.1", Port: 22}
	jump := remotesession.Target{Host: "10.0.0.5", Port: 2222}

	t.Run("a saved credential, at its own address only", func(t *testing.T) {
		a := newTerminalAPI(t)
		a.create("vault", "c1", password("first", "pw1"))
		in := password("second", "pw2")
		in.Settings = credentials.Settings{Host: "10.0.0.5", Port: 2222, FirstCommand: "tmux"}
		in.Label = "jump"
		c := a.create("vault", "c1", in)

		for _, o := range []remotesession.Open{{}, {Host: "10.0.0.5"}, {Port: 2222}, {Host: " 10.0.0.5", Port: 2222}} {
			o.CredentialID = c.ID
			p := a.plan("tunnels", o)
			assert.Equal(t, jump, p.Target)
			assert.True(t, p.Explicit)
			assert.Equal(t, []remotesession.SignIn{{CredentialID: c.ID, Label: "jump", Username: "second", Password: "pw2", FirstCommand: "tmux"}}, p.SignIns)
		}
		for _, o := range []remotesession.Open{{Host: "127.0.0.1"}, {Host: "10.0.0.6", Port: 2222}, {Host: "10.0.0.5", Port: 22}, {Port: 22}} {
			o.CredentialID = c.ID
			_, err := a.prepare("root", o)
			requireCode(t, remotesession.CodeCredentialWrongAddress, err)
		}
		_, err := a.prepare("root", remotesession.Open{CredentialID: c.ID + 100})
		requireCode(t, remotesession.CodeCredentialNotFound, err)
		_, err = a.prepare("root", remotesession.Open{ClientID: "c2", CredentialID: c.ID})
		requireCode(t, remotesession.CodeCredentialNotFound, err)
		rdp := a.create("vault", "c1", credentials.Input{Type: credentials.TypeRDP, Username: "u", SecretKind: credentials.SecretPassword, Password: "x"})
		_, err = a.prepare("root", remotesession.Open{CredentialID: rdp.ID})
		requireCode(t, remotesession.CodeCredentialNotFound, err)
	})

	t.Run("a credential of a group", func(t *testing.T) {
		a := newTerminalAPI(t)
		in := password("secret-admin", "pw")
		in.RequiredGroup = "ops"
		c := a.create("ops", "c1", in)
		_, err := a.prepare("tunnels", remotesession.Open{CredentialID: c.ID})
		requireCode(t, remotesession.CodeCredentialNotFound, err)
		p := a.plan("tunnels", remotesession.Open{})
		assert.Empty(t, p.SignIns)
		assert.Empty(t, p.AskUsername)
	})

	t.Run("typed", func(t *testing.T) {
		a := newTerminalAPI(t)
		a.create("vault", "c1", password("saved", "pw"))
		p := a.plan("tunnels", remotesession.Open{Username: "me", Password: "typed"})
		assert.Equal(t, local, p.Target)
		assert.True(t, p.Explicit)
		assert.Equal(t, []string{"me:typed"}, names(p))
		p = a.plan("tunnels", remotesession.Open{Username: "me", Password: "typed", Host: "10.0.0.5", Port: 2222})
		assert.Equal(t, jump, p.Target)
		_, err := a.prepare("tunnels", remotesession.Open{Password: "typed"})
		requireCode(t, remotesession.CodeBadRequest, err)
	})

	t.Run("saved ones for the target, the default first", func(t *testing.T) {
		a := newTerminalAPI(t)
		a.create("vault", "c1", password("one", "pw1"))
		elsewhere := password("elsewhere", "pw2")
		elsewhere.Settings = at("10.0.0.5", 2222)
		a.create("vault", "c1", elsewhere)
		a.create("vault", "c1", password("three", "pw3"))
		byName := password("four", "pw4")
		byName.Settings, byName.Default = at("localhost", 22), true
		a.create("vault", "c1", byName)

		p := a.plan("tunnels", remotesession.Open{})
		assert.Equal(t, local, p.Target)
		assert.False(t, p.Explicit)
		assert.Equal(t, []string{"four:pw4", "one:pw1", "three:pw3"}, names(p))
		p = a.plan("tunnels", remotesession.Open{Host: "10.0.0.5", Port: 2222})
		assert.Equal(t, jump, p.Target)
		assert.Equal(t, []string{"elsewhere:pw2"}, names(p))
		// never a password saved for another address
		for _, o := range []remotesession.Open{{Host: "10.0.0.5"}, {Port: 2222}, {Host: "evil.example"}} {
			assert.Empty(t, a.plan("tunnels", o).SignIns, "%+v", o)
		}
		elsewhere.Default = true
		a.create("vault", "c1", elsewhere)
		assert.Equal(t, jump, a.plan("tunnels", remotesession.Open{}).Target, "the default's address")
	})

	t.Run("a default that is only a username", func(t *testing.T) {
		a := newTerminalAPI(t)
		a.create("vault", "c1", credentials.Input{Type: credentials.TypeSSH, Username: "only", Settings: credentials.Settings{FirstCommand: "top"}})
		a.create("vault", "c1", password("other", "pw"))
		p := a.plan("tunnels", remotesession.Open{})
		assert.Equal(t, []string{"only:", "other:pw"}, names(p), "the engine asks at the first without a secret")
		assert.Equal(t, "top", p.SignIns[0].FirstCommand)
	})

	t.Run("the old entries", func(t *testing.T) {
		a := newTerminalAPI(t)
		a.legacy("c1", "ssh-user", "olduser", "")
		a.legacy("c1", "ssh-pass", "oldpass", "")
		assert.Equal(t, []string{"olduser:oldpass"}, names(a.plan("vault-tunnels", remotesession.Open{})))
		assert.Equal(t, []string{"olduser:"}, names(a.plan("tunnels", remotesession.Open{})), "the password needs vault")
		assert.Empty(t, a.plan("vault-tunnels", remotesession.Open{Port: 2222}).SignIns)
		assert.Empty(t, a.plan("vault-tunnels", remotesession.Open{Host: "10.0.0.5"}).SignIns)
		a.create("vault", "c1", password("new", "pw"))
		assert.Equal(t, []string{"new:pw"}, names(a.plan("vault-tunnels", remotesession.Open{})))
	})

	t.Run("nothing saved", func(t *testing.T) {
		a := newTerminalAPI(t)
		p := a.plan("tunnels", remotesession.Open{})
		assert.Equal(t, &remotesession.Plan{Target: local}, p)
		p = a.plan("vault-tunnels", remotesession.Open{})
		assert.Equal(t, &remotesession.Plan{Target: local, CanSave: true, CanAcceptHostKey: true}, p)
	})

	t.Run("a locked vault", func(t *testing.T) {
		a := newTerminalAPI(t)
		c := a.create("vault", "c1", password("saved", "pw"))
		a.legacy("c2", "ssh-user", "olduser", "")
		a.ok(http.StatusNoContent, "root", http.MethodDelete, "/vault-admin/sesame", nil)
		for _, o := range []remotesession.Open{{}, {CredentialID: c.ID}} {
			p := a.plan("vault-tunnels", o)
			assert.Equal(t, []string{"saved:"}, names(p))
			assert.Equal(t, remotesession.AskVaultLocked, p.AskReason)
			assert.False(t, p.CanSave)
		}
		p := a.plan("vault-tunnels", remotesession.Open{ClientID: "c2"})
		assert.Empty(t, p.SignIns)
		assert.Equal(t, remotesession.AskVaultLocked, p.AskReason)
	})

	t.Run("no access", func(t *testing.T) {
		a := newTerminalAPI(t)
		for _, id := range []string{"private", "unknown"} {
			_, err := a.prepare("tunnels", remotesession.Open{ClientID: id})
			requireCode(t, remotesession.CodeBadRequest, err)
		}
		_, err := a.prepare("vault", remotesession.Open{})
		requireCode(t, remotesession.CodeBadRequest, err)
	})
}

// page is a browser's websocket.
type page struct {
	t    *testing.T
	conn *websocket.Conn
	out  string
}

func (a *terminalAPI) dial(user, token string) (*page, int) {
	a.t.Helper()
	return dialPage(a.t, a.server.URL, user, token)
}

func dialPage(t *testing.T, server, user, token string) (*page, int) {
	t.Helper()
	url, header := "ws"+strings.TrimPrefix(server, "http")+"/api/v1/ws/remote-sessions", http.Header{}
	if token != "" {
		url += "?access_token=" + token
	} else {
		name, pw, ok := strings.Cut(user, ":")
		if !ok {
			pw = userPassword
		}
		r := &http.Request{Header: header}
		r.SetBasicAuth(name, pw)
	}
	conn, res, err := websocket.DefaultDialer.Dial(url, header)
	if err != nil {
		require.NotNil(t, res, "%v", err)
		res.Body.Close()
		return nil, res.StatusCode
	}
	t.Cleanup(func() { conn.Close() })
	return &page{t: t, conn: conn}, http.StatusSwitchingProtocols
}

func (p *page) send(v map[string]any) {
	p.t.Helper()
	require.NoError(p.t, p.conn.WriteJSON(v))
}

func (p *page) typed(s string) {
	p.t.Helper()
	require.NoError(p.t, p.conn.WriteMessage(websocket.BinaryMessage, []byte(s)))
}

// next reads until a frame of one of types, or without types until the output ends with text.
func (p *page) next(text string, types ...string) map[string]any {
	p.t.Helper()
	require.NoError(p.t, p.conn.SetReadDeadline(time.Now().Add(20*time.Second)))
	for {
		kind, data, err := p.conn.ReadMessage()
		require.NoError(p.t, err, "waiting for %q %v, output %q", text, types, p.out)
		if kind == websocket.BinaryMessage {
			p.out += string(data)
			if len(types) == 0 && strings.HasSuffix(p.out, text) {
				return nil
			}
			continue
		}
		var f map[string]any
		require.NoError(p.t, json.Unmarshal(data, &f))
		for _, want := range types {
			if f["type"] == want {
				return f
			}
		}
		if f["type"] != "status" && f["type"] != "pong" {
			require.FailNow(p.t, "unexpected frame", "%v while waiting for %q %v", f, text, types)
		}
	}
}

func openC1() map[string]any {
	return map[string]any{"type": "open", "client_id": "c1", "kind": "ssh", "cols": 80, "rows": 24}
}

// terminalAudit returns the entries of terminals, oldest first.
func (a *terminalAPI) terminalAudit() []*auditlog.Entry {
	a.t.Helper()
	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{
		Sorts: []query.SortOption{{Column: "timestamp", IsASC: true}}, Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(a.t, err)
	var res []*auditlog.Entry
	for _, e := range entries {
		if e.Application == auditlog.ApplicationClientRemoteSession {
			res = append(res, e)
		}
	}
	return res
}

func TestTerminalSession(t *testing.T) {
	a := newTerminalAPI(t)
	target := newSSHTarget(t, map[string]string{"deploy": "s3cret-pw"})
	a.device.addr = target.addr
	in := password("deploy", "s3cret-pw")
	in.Label = "Deploys"
	c := a.create("vault", "c1", in)

	p, status := a.dial("tunnels", "")
	require.Equal(t, http.StatusSwitchingProtocols, status)
	p.send(openC1())
	ready := p.next("", "ready")
	assert.Equal(t, "deploy", ready["username"])
	assert.Equal(t, "Deploys", ready["credential_label"])
	p.next("ready> ")
	p.typed("typed-text exit\r")
	end := p.next("", "exit")
	assert.Equal(t, "exited", end["reason"])
	assert.EqualValues(t, 3, end["code"])
	assert.Contains(t, p.out, "typed-text")

	k, err := a.repos.KnownHosts.Get(storageTestCtx(), "c1", "127.0.0.1", 22)
	require.NoError(t, err)
	require.NotNil(t, k)
	assert.Equal(t, ssh.FingerprintSHA256(target.key), k.Fingerprint)
	assert.Equal(t, "tunnels", k.AddedBy)
	assert.Equal(t, target.key.Marshal(), k.PublicKey)
	assert.Equal(t, "127.0.0.1", a.device.reqs[0].Host)
	assert.Equal(t, 22, a.device.reqs[0].Port)
	assert.Equal(t, "ssh", a.device.reqs[0].Scheme)
	assert.Equal(t, "127.0.0.1", a.device.reqs[0].SourceIP)
	assert.NotZero(t, a.device.reqs[0].SourcePort)

	require.Eventually(t, func() bool { return len(a.terminalAudit()) == 2 }, 10*time.Second, 20*time.Millisecond)
	entries := a.terminalAudit()
	for i, action := range []string{auditlog.ActionStart, auditlog.ActionEnd} {
		e := entries[i]
		assert.Equal(t, action, e.Action)
		assert.Equal(t, "tunnels", e.Username)
		assert.Equal(t, "c1", e.ClientID)
		assert.Equal(t, ready["session_id"], e.ID)
		assert.Equal(t, "127.0.0.1", e.RemoteIP)
		assert.JSONEq(t, fmt.Sprintf(`{"kind":"ssh","host":"127.0.0.1","port":22,"username":"deploy","credential_id":%d,"credential_label":"Deploys"}`, c.ID), e.Request)
		assert.NotContains(t, e.Request+e.Response, "s3cret-pw")
		assert.NotContains(t, e.Request+e.Response, "typed-text")
	}
	assert.Contains(t, entries[1].Response, `"reason":"exited"`)
	log, err := os.ReadFile(a.log)
	require.NoError(t, err)
	assert.NotContains(t, string(log), "s3cret-pw")
	assert.NotContains(t, string(log), "typed-text")
	assert.NotContains(t, string(log), ready["resume_token"])
}

func TestTerminalWebsocketPermissions(t *testing.T) {
	a := newTerminalAPI(t)
	for user, want := range map[string]int{"tunnels": http.StatusSwitchingProtocols, "root": http.StatusSwitchingProtocols,
		"vault": http.StatusForbidden, "commands": http.StatusForbidden, "tunnels:wrong": http.StatusUnauthorized} {
		_, status := a.dial(user, "")
		assert.Equal(t, want, status, user)
	}
	assert.True(t, a.al.statusCapabilities().BrowserTerminal)

	a.al.dispatcher = &dialingDispatcher{err: dispatch.ErrTargetNotAllowed}
	p, _ := a.dial("tunnels", "")
	o := openC1()
	o["username"], o["password"] = "u", "p"
	p.send(o)
	assert.Equal(t, "target_not_allowed", p.next("", "error")["code"])
}

func TestTerminalStreamErrors(t *testing.T) {
	target := targetOf(remotesession.KindSSH, "", 0)
	for err, code := range map[error]string{
		dispatch.ErrClientNotConnected: remotesession.CodeDeviceOffline, dispatch.ErrTargetNotAllowed: remotesession.CodeTargetNotAllowed,
		dispatch.ErrTargetUnreachable: remotesession.CodeTargetUnreachable, dispatch.ErrStreamUnsupported: remotesession.CodeServerUpdating,
	} {
		requireCode(t, code, streamError(fmt.Errorf("wrapped: %w", err), remotesession.KindSSH, target))
	}
	other := errors.New("other")
	assert.Equal(t, other, streamError(other, remotesession.KindSSH, target))
}

func TestTerminalChangedHostKeyAndSave(t *testing.T) {
	a := newTerminalAPI(t)
	old := newSSHTarget(t, map[string]string{"u": "typed-pw"})
	a.device.addr = old.addr
	p, _ := a.dial("vault-tunnels", "")
	p.send(openC1())
	ask := p.next("", "auth_required")
	assert.Equal(t, true, ask["can_save"])
	p.send(map[string]any{"type": "auth", "username": "u", "password": "typed-pw", "save": true})
	p.next("", "ready")
	p.send(map[string]any{"type": "disconnect"})
	p.next("", "exit")

	var list []credentials.Credential
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/clients/c1/credentials", nil), &list))
	require.Len(t, list, 1)
	assert.Equal(t, "u", list[0].Username)
	assert.Equal(t, "vault-tunnels", list[0].CreatedBy)
	assert.Equal(t, credentials.Settings{}, list[0].Settings)
	assert.True(t, list[0].Default)

	// another server answers: nobody without the vault permission may go on, and nothing is sent to it
	changed := newSSHTarget(t, map[string]string{"u": "typed-pw"})
	a.device.mu.Lock()
	a.device.addr = changed.addr
	a.device.mu.Unlock()
	p, _ = a.dial("tunnels", "")
	p.send(openC1())
	f := p.next("", "host_key_changed")
	assert.Equal(t, false, f["can_accept"])
	assert.Equal(t, ssh.FingerprintSHA256(old.key), f["old_fingerprint"])
	assert.Equal(t, "host_key_rejected", p.next("", "error")["code"])
	assert.Empty(t, changed.attempts())

	p, _ = a.dial("vault-tunnels", "")
	p.send(openC1())
	f = p.next("", "host_key_changed")
	assert.Empty(t, changed.attempts())
	p.send(map[string]any{"type": "accept_host_key", "fingerprint": f["new_fingerprint"]})
	assert.Equal(t, "u", p.next("", "ready")["username"])
	assert.Equal(t, []string{"u:typed-pw"}, changed.attempts())
	var updates []string
	for _, e := range a.terminalAudit() {
		if e.Action == auditlog.ActionUpdate {
			updates = append(updates, e.Request)
		}
	}
	require.Len(t, updates, 1)
	assert.Contains(t, updates[0], ssh.FingerprintSHA256(changed.key))
}

func TestTerminalSaveKeepsTheCredential(t *testing.T) {
	a := newTerminalAPI(t)
	ctx := storageTestCtx()
	c := a.create("vault", "c1", credentials.Input{Type: credentials.TypeSSH, Username: "u", Label: "L", RequiredGroup: "vault",
		Settings: credentials.Settings{FirstCommand: "top"}})
	b := a.backend("vault-tunnels")
	const kind = remotesession.KindSSH
	require.NoError(t, b.Save(ctx, "c1", kind, targetOf(kind, "", 0), remotesession.SignIn{Username: "u", Password: "new-pw"}))
	require.NoError(t, b.Save(ctx, "c1", kind, targetOf(kind, "10.0.0.5", 2222), remotesession.SignIn{Username: "u", Password: "pw-there"}))
	u, err := a.users.GetByUsername(ctx, "vault-tunnels")
	require.NoError(t, err)
	got, secret, err := a.al.credentials.Use(ctx, "c1", c.ID, u)
	require.NoError(t, err)
	assert.Equal(t, "new-pw", secret.Password)
	assert.Equal(t, "L", got.Label)
	assert.Equal(t, "vault", got.RequiredGroup)
	assert.Equal(t, "top", got.Settings.FirstCommand)
	assert.True(t, got.Default)
	list, err := a.al.credentials.List(ctx, "c1", u)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, at("10.0.0.5", 2222), list[1].Settings)
	assert.False(t, list[1].Default)
	for _, e := range a.audit() {
		assert.NotContains(t, e.Request+e.Response, "new-pw")
	}

	requireCode(t, remotesession.CodeBadRequest, a.backend("tunnels").Save(ctx, "c1", kind, targetOf(kind, "", 0), remotesession.SignIn{Username: "u", Password: "x"}))
}

func (a *terminalAPI) login(user string) (token string, id int64) {
	a.t.Helper()
	token, err := bearer.CreateAuthToken(storageTestCtx(), a.al.apiSessions, a.al.config.API.JWTSecret, time.Minute, user, bearer.ScopesAllExcluding2FaCheck, "test", "127.0.0.1")
	require.NoError(a.t, err)
	tok, err := bearer.ParseToken(token, a.al.config.API.JWTSecret)
	require.NoError(a.t, err)
	return token, tok.AppClaims.SessionID
}

func TestTerminalAuthorize(t *testing.T) {
	a := newTerminalAPI(t)
	ctx := storageTestCtx()
	lost := func(t *testing.T, err error) {
		t.Helper()
		require.Error(t, err)
		assert.NotErrorIs(t, err, remotesession.ErrCheckFailed)
	}
	byToken := func(user string) (*remoteSessionBackend, int64) {
		token, id := a.login(user)
		b := a.backend(user)
		b.recheck = a.al.loginRecheck(httptest.NewRequest(http.MethodGet, "/api/v1/ws/remote-sessions?access_token="+token, nil))
		return b, id
	}

	b, id := byToken("tunnels")
	require.NoError(t, b.Authorize(ctx, "c1"))
	_, login, err := a.al.apiSessions.Get(ctx, id)
	require.NoError(t, err)
	assert.Greater(t, time.Until(login.ExpiresAt), 9*time.Minute, "an open terminal keeps the login")
	lost(t, b.Authorize(ctx, "private"))
	lost(t, b.Authorize(ctx, "unknown"))

	// signed out
	require.NoError(t, a.al.apiSessions.Delete(ctx, id))
	lost(t, b.Authorize(ctx, "c1"))

	// the permission, then the user
	b, _ = byToken("tunnels")
	a.users.groups["tunnels"] = []string{"commands"}
	lost(t, b.Authorize(ctx, "c1"))
	delete(a.users.groups, "tunnels")
	lost(t, b.Authorize(ctx, "c1"))
	a.users.groups["tunnels"] = []string{"tunnels"}
	require.NoError(t, b.Authorize(ctx, "c1"))

	// a password and an API token: a ban for failed logins ends nothing, and hides nothing
	require.NoError(t, a.backend("tunnels").Authorize(ctx, "c1"))
	var created struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodPost, "/me/tokens",
		map[string]any{"scope": authorization.APITokenReadWrite, "name": "t"}), &created))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ws/remote-sessions", nil)
	req.SetBasicAuth("tunnels", created.Token)
	b = a.backend("tunnels")
	b.recheck = a.al.loginRecheck(req)
	a.al.bannedUsers.Add("tunnels")
	require.NoError(t, b.Authorize(ctx, "c1"))
	prefix, _, err := authorization.Extract(created.Token)
	require.NoError(t, err)
	require.NoError(t, a.al.tokenManager.Delete(ctx, "tunnels", prefix))
	lost(t, b.Authorize(ctx, "c1"))
	assert.ErrorIs(t, refusal(errors.New("database is gone")), remotesession.ErrCheckFailed)
}

type fakeResolver struct {
	id  tenant.ID
	err error
}

func (r *fakeResolver) Resolve(*http.Request) (tenant.ID, error) { return r.id, r.err }

// A suspended or deleted organization resolves to none.
func TestTerminalEndsWithTheOrganization(t *testing.T) {
	a := newTerminalAPI(t)
	ctx := storageTestCtx()
	r := &fakeResolver{id: tenant.Default}
	a.al.tenantResolver = r
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ws/remote-sessions", nil).WithContext(ctx)
	req.SetBasicAuth("tunnels", userPassword)
	b := a.backend("tunnels")
	b.recheck = a.al.loginRecheck(req)
	require.NoError(t, b.Authorize(ctx, "c1"))
	r.err = errors.New("database is gone")
	assert.ErrorIs(t, b.Authorize(ctx, "c1"), remotesession.ErrCheckFailed)
	for _, id := range []tenant.ID{"", "other"} {
		r.id, r.err = id, nil
		err := b.Authorize(ctx, "c1")
		require.Error(t, err)
		assert.NotErrorIs(t, err, remotesession.ErrCheckFailed)
	}
}

func TestTerminalOnAPausedDevice(t *testing.T) {
	a := newTerminalAPI(t)
	c, err := a.al.clientService.GetActiveByID(storageTestCtx(), "c1")
	require.NoError(t, err)
	c.Logger = testLog
	c.SetPaused(true, "too many")
	_, err = a.prepare("tunnels", remotesession.Open{})
	requireCode(t, remotesession.CodeBadRequest, err)
	assert.Contains(t, err.Error(), "too many")
}

func TestTerminalWithAPIToken(t *testing.T) {
	a := newTerminalAPI(t)
	target := newSSHTarget(t, map[string]string{"u": "pw"})
	a.device.addr = target.addr
	a.create("vault", "c1", password("u", "pw"))
	for scope, want := range map[authorization.APITokenScope]int{authorization.APITokenReadWrite: http.StatusSwitchingProtocols, authorization.APITokenRead: 0} {
		var created struct {
			Token string `json:"token"`
		}
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodPost, "/me/tokens",
			map[string]any{"scope": scope, "name": "token " + string(scope)}), &created))
		p, status := a.dial("tunnels:"+created.Token, "")
		if want == 0 {
			assert.NotEqual(t, http.StatusSwitchingProtocols, status)
			continue
		}
		require.Equal(t, want, status)
		p.send(openC1())
		p.next("", "ready")
	}
}

func TestTerminalsEndWithTheServer(t *testing.T) {
	a := newTerminalAPI(t)
	target := newSSHTarget(t, map[string]string{"u": "pw"})
	a.device.addr = target.addr
	a.create("vault", "c1", password("u", "pw"))
	p, _ := a.dial("tunnels", "")
	p.send(openC1())
	p.next("", "ready")
	go a.al.CloseRemoteSessions()
	assert.Equal(t, "server_stopping", p.next("", "exit")["reason"])
	require.Eventually(t, func() bool { return len(a.terminalAudit()) == 2 }, 10*time.Second, 20*time.Millisecond)
	assert.Contains(t, a.terminalAudit()[1].Response, "server_stopping")
}

// TestTerminalEndToEnd runs a whole server and a real client, which connects to an SSH server.
func TestTerminalEndToEnd(t *testing.T) {
	target := newSSHTarget(t, map[string]string{"deploy": "pw"})
	config := storageTestConfig(t)
	config.API.Address = freeAddr(t)
	config.API.Auth = "admin:" + userPassword
	config.API.JWTSecret = "a-secret-for-the-tests-only"
	config.API.MaxRequestBytes = 1 << 20
	config.Server.ListenAddress = freeAddr(t)
	config.Server.MaxRequestBytesClient = 1 << 20
	config.Server.MaxConcurrentSSHConnectionHandshakes = 4
	config.Server.CheckClientsConnectionInterval = time.Minute
	config.Server.CheckClientsConnectionTimeout = 10 * time.Second
	config.Server.RunRemoteCmdTimeoutSec = 60
	config.Server.URL = []string{"http://" + config.Server.ListenAddress}
	config.Server.UsedPortsRaw = []string{"20000-30000"}
	config.Server.Auth = "client:a-long-client-secret"
	guacd, desktop := rdtest.NewGuacd(t), rdtest.NewMachine(t, "Desk-1")
	config.RemoteDesktop.GuacdAddress = guacd.Address()
	mLog := logger.NewMemLogger()
	require.NoError(t, config.ParseAndValidate(&mLog))
	s, err := NewServer(context.Background(), config, &ServerOpts{FilesAPI: files.NewFileSystem()})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = s.Run(ctx) }()
	defer func() { cancel(); <-stopped }()

	clientCfg := &chclient.ClientConfigHolder{Config: &clientconfig.Config{
		Client:         clientconfig.ClientConfig{ID: "c1", Server: "http://" + config.Server.ListenAddress, Auth: "client:a-long-client-secret", DataDir: t.TempDir()},
		RemoteCommands: clientconfig.CommandsConfig{Order: [2]string{"allow", "deny"}},
		Logging:        clientconfig.LogConfig{LogLevel: logger.LogLevelError, LogOutput: logger.LogOutput{File: os.Stdout}},
		Connection:     clientconfig.ConnectionConfig{MaxRetryCount: -1},
	}}
	require.NoError(t, clientCfg.ParseAndValidate(true))
	c, err := chclient.NewClient(clientCfg, test.NewFileAPIMock())
	require.NoError(t, err)
	clientCtx, stopClient := context.WithCancel(context.Background())
	defer stopClient()
	require.Eventually(t, func() bool {
		conn, err := net.Dial("tcp", config.Server.ListenAddress)
		if err == nil {
			conn.Close()
		}
		return err == nil
	}, 10*time.Second, 20*time.Millisecond)
	require.NoError(t, c.Start(clientCtx))
	defer c.Close()
	require.Eventually(t, func() bool { return s.clientService.CountActive(storageTestCtx()) == 1 }, 20*time.Second, 50*time.Millisecond)

	base := "http://" + config.API.Address
	post := func(path string, body any) {
		j, err := json.Marshal(body)
		require.NoError(t, err)
		req, err := http.NewRequest(http.MethodPost, base+"/api/v1"+path, strings.NewReader(string(j)))
		require.NoError(t, err)
		req.SetBasicAuth("admin", userPassword)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		text, _ := io.ReadAll(res.Body)
		require.Equal(t, http.StatusCreated, res.StatusCode, "%s: %s", path, text)
	}
	post("/vault-admin/init", map[string]string{"password": vaultPass})
	in := password("deploy", "pw")
	in.Settings = at("", target.port)
	post("/clients/c1/credentials", in)

	p, status := dialPage(t, base, "admin", "")
	require.Equal(t, http.StatusSwitchingProtocols, status)
	p.send(openC1())
	ready := p.next("", "ready")
	p.next("ready> ")
	p.typed("hello")
	p.next("hello")
	p.send(map[string]any{"type": "token_received"})

	// the network drops, and the page comes back
	require.NoError(t, p.conn.Close())
	p2, _ := dialPage(t, base, "admin", "")
	p2.send(map[string]any{"type": "resume", "session_id": ready["session_id"], "token": ready["resume_token"], "received": len(p.out), "cols": 80, "rows": 24})
	assert.Equal(t, true, p2.next("", "ready")["resumed"])
	p2.typed(" again")
	p2.next(" again")
	assert.Equal(t, " again", p2.out)

	// a closed port, through the real client
	p3, _ := dialPage(t, base, "admin", "")
	o := openC1()
	_, port, _ := net.SplitHostPort(freeAddr(t))
	o["username"], o["password"] = "u", "p"
	o["port"], _ = strconv.Atoi(port)
	p3.send(o)
	assert.Equal(t, "target_unreachable", p3.next("", "error")["code"])

	// a desktop, through the same client
	p5, _ := dialPage(t, base, "admin", "")
	p5.send(map[string]any{"type": "open", "client_id": "c1", "kind": "rdp", "port": desktop.Port(), "username": "ann",
		"password": "Desk-1", "security": "nla", "desktop": map[string]any{"width": 1024, "height": 768}})
	p5.next("", "ready")
	p5.next("4.sync,1.1,1.1;")
	assert.Contains(t, p5.out, "4.size,1.0,4.1024,3.768;")
	assert.Equal(t, []string{`\ann Desk-1 en-us-qwerty`}, desktop.Received())

	// the device goes away
	stopClient()
	c.Close()
	assert.Equal(t, "device_offline", p5.next("", "exit")["reason"], "the device's lost connection is told from a machine that closes it")
	assert.Equal(t, "device_offline", p2.next("", "exit")["reason"])
	p4, _ := dialPage(t, base, "admin", "")
	p4.send(openC1())
	assert.Equal(t, "device_offline", p4.next("", "error")["code"])
}

// A browser terminal's or drive's stream names the signed-in user, for the activity record ("server" encryption).
func TestRemoteSessionDialPassesThePerson(t *testing.T) {
	a := newTerminalAPI(t)
	target := newSSHTarget(t, map[string]string{"deploy": "pw"})
	a.device.addr = target.addr
	s, err := a.backend("tunnels").Dial(storageTestCtx(), "c1", remotesession.KindSSH, remotesession.Target{Host: "127.0.0.1", Port: 22})
	require.NoError(t, err)
	_ = s.Close()
	require.Len(t, a.device.reqs, 1)
	assert.Equal(t, "tunnels", a.device.reqs[0].Person)
}
