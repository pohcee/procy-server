package chserver

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/remotedesktop/rdtest"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/sshkeys"
)

// signedIn is backend for a browser with a new login session.
func (a *sshKeysAPI) signedIn(user string) *remoteSessionBackend {
	a.t.Helper()
	token, _ := a.login(user)
	b, err := a.al.newRemoteSessionBackend(httptest.NewRequest(http.MethodGet, "/api/v1/ws/remote-sessions?access_token="+token, nil).
		WithContext(api.WithUser(storageTestCtx(), user)))
	require.NoError(a.t, err)
	return b
}

func (a *sshKeysAPI) keyPlan(b *remoteSessionBackend, o remotesession.Open) []string {
	a.t.Helper()
	o.ClientID = "c1"
	p, err := b.Prepare(storageTestCtx(), o)
	require.NoError(a.t, err)
	res := []string{}
	for _, s := range p.SignIns {
		switch {
		case s.Key != nil:
			res = append(res, s.Key.Name+" as "+s.Username)
			assert.Empty(a.t, s.Password)
			assert.Empty(a.t, s.PrivateKey)
		default:
			res = append(res, s.Username+":"+s.Password)
		}
	}
	return res
}

func (a *sshKeysAPI) setLogin(user string, k sshkeys.Key, login string) {
	a.t.Helper()
	a.ok(http.StatusOK, a.as(user), http.MethodPut, fmt.Sprintf("/me/ssh-keys/%d", k.ID), map[string]any{"name": k.Name, "username": login})
}

func TestSignInOrderWithSSHKeys(t *testing.T) {
	a := newSSHKeysAPI(t)
	b := a.signedIn("vault-tunnels")
	first := a.addKey("vault-tunnels", "first", "")
	a.addKey("vault-tunnels", "second", "")
	a.addKey("vault-tunnels", "third", "")
	a.addKey("tunnels", "of somebody else", "")

	// nothing is known of the device
	assert.Equal(t, []string{"first as ", "second as "}, a.keyPlan(b, remotesession.Open{}))
	// the old entries
	a.legacy("c1", "ssh-user", "olduser", "")
	a.legacy("c1", "ssh-pass", "oldpass", "")
	assert.Equal(t, []string{"first as olduser", "second as olduser", "olduser:oldpass"}, a.keyPlan(b, remotesession.Open{}))
	assert.Equal(t, []string{"first as olduser"}, a.keyPlan(b, remotesession.Open{KeyID: first.ID}))
	// the default credential of the target
	saved := password("ubuntu", "pw")
	saved.Settings.FirstCommand = "tmux"
	a.create("vault", "c1", saved)
	elsewhere := password("elsewhere", "pw2")
	elsewhere.Settings = at("10.0.0.5", 2222)
	a.create("vault", "c1", elsewhere)
	assert.Equal(t, []string{"first as ubuntu", "second as ubuntu", "ubuntu:pw"}, a.keyPlan(b, remotesession.Open{}))
	assert.Equal(t, []string{"first as elsewhere", "second as elsewhere", "elsewhere:pw2"}, a.keyPlan(b, remotesession.Open{Host: "10.0.0.5", Port: 2222}))
	// the one last used at the target
	ctx, local := storageTestCtx(), targetOf(remotesession.KindSSH, "", 0)
	b.Remember(ctx, "c1", local, "jason", true)
	assert.Equal(t, []string{"first as jason", "second as jason", "ubuntu:pw"}, a.keyPlan(b, remotesession.Open{}))
	assert.Equal(t, []string{"first as elsewhere", "second as elsewhere", "elsewhere:pw2"}, a.keyPlan(b, remotesession.Open{Host: "10.0.0.5", Port: 2222}))
	b.Remember(ctx, "c1", local, "other", false)
	assert.Equal(t, "first as jason", a.keyPlan(b, remotesession.Open{})[0])
	b.Remember(ctx, "c1", local, "jason", false)
	assert.Equal(t, "first as ubuntu", a.keyPlan(b, remotesession.Open{})[0], "a refused one is forgotten")
	b.Remember(ctx, "c1", local, "jason", true)
	// the key's own
	a.setLogin("vault-tunnels", first, "me")
	assert.Equal(t, []string{"first as me", "second as jason", "ubuntu:pw"}, a.keyPlan(b, remotesession.Open{}))

	// an explicit choice is the only one
	assert.Equal(t, []string{"first as me"}, a.keyPlan(b, remotesession.Open{KeyID: first.ID}))
	assert.Equal(t, []string{"first as root"}, a.keyPlan(b, remotesession.Open{KeyID: first.ID, Username: "root"}))
	assert.Equal(t, []string{"x:y"}, a.keyPlan(b, remotesession.Open{Username: "x", Password: "y"}))
	p, err := b.Prepare(ctx, remotesession.Open{ClientID: "c1", KeyID: first.ID, Username: "ubuntu"})
	require.NoError(t, err)
	assert.True(t, p.Explicit)
	assert.Empty(t, p.SignIns[0].FirstCommand, "others chose it")
	p, err = b.Prepare(ctx, remotesession.Open{ClientID: "c1"})
	require.NoError(t, err)
	require.Len(t, p.SignIns, 3)
	for i, want := range []string{"", "", "tmux"} {
		assert.Equal(t, want, p.SignIns[i].FirstCommand, p.SignIns[i].Username)
	}
	p, err = b.Prepare(ctx, remotesession.Open{ClientID: "c1", KeyID: first.ID, Host: "10.1.1.1", Port: 23})
	require.NoError(t, err)
	assert.Equal(t, remotesession.Target{Host: "10.1.1.1", Port: 23}, p.Target)
	assert.Empty(t, p.SignIns[0].FirstCommand)
	_, err = b.Prepare(ctx, remotesession.Open{ClientID: "c1", KeyID: first.ID, CredentialID: 1})
	requireCode(t, remotesession.CodeBadRequest, err)

	// the vault is locked: no keys, and nobody is told that there are none
	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/vault-admin/sesame", nil)
	p, err = b.Prepare(ctx, remotesession.Open{ClientID: "c1"})
	require.NoError(t, err)
	assert.Equal(t, remotesession.AskVaultLocked, p.AskReason)
	for _, s := range p.SignIns {
		assert.Nil(t, s.Key)
	}
	_, err = b.LoadKey(ctx, first.ID)
	var unusable *remotesession.KeyError
	require.ErrorAs(t, err, &unusable)
	assert.Contains(t, unusable.Message, "locked")
}

// Every way to a key that isn't its owner's own browser.
func TestSSHKeysInTerminalsAreTheOwnersAlone(t *testing.T) {
	a := newSSHKeysAPI(t)
	target := newSSHTarget(t, map[string]string{"ubuntu": "pw"})
	a.device.addr = target.addr
	a.create("vault", "c1", password("ubuntu", "pw"))
	key := a.addKey("tunnels", "laptop", "")
	locked := a.addKey("tunnels", "phone", "long enough")
	a.setLogin("tunnels", key, "jane")
	target.accept("jane", key.Fingerprint)
	ctx := storageTestCtx()

	var created struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodPost, "/me/tokens",
		map[string]any{"scope": authorization.APITokenReadWrite, "name": "t"}), &created))
	open := func(user, token string, more map[string]any) *page {
		t.Helper()
		p, status := a.dial(user, token)
		require.Equal(t, http.StatusSwitchingProtocols, status)
		f := openC1()
		for k, v := range more {
			f[k] = v
		}
		p.send(f)
		return p
	}
	rootToken, _ := a.login("root")
	otherToken, _ := a.login("vault-tunnels")
	for name, who := range map[string][2]string{
		"API token":     {"tunnels:" + created.Token, ""},
		"password":      {"tunnels", ""},
		"administrator": {"", rootToken},
		"other user":    {"", otherToken},
	} {
		t.Run(name, func(t *testing.T) {
			ready := open(who[0], who[1], nil).next("", "ready")
			assert.Equal(t, "ubuntu", ready["username"])
			assert.Nil(t, ready["key_id"])
			assert.Nil(t, ready["notice"])
			for _, id := range []int64{key.ID, locked.ID} {
				f := open(who[0], who[1], map[string]any{"key_id": id}).next("", "error", "ready")
				assert.Equal(t, "error", f["type"])
				p := open(who[0], who[1], map[string]any{"host": "10.9.9.9"})
				p.next("", "auth_required")
				p.send(map[string]any{"type": "auth", "username": "jane", "key_id": id})
				assert.Equal(t, "error", p.next("", "error", "ready", "prompt")["type"])
				p = open(who[0], who[1], nil)
				p.next("ready> ", "ready")
				p.send(map[string]any{"type": "add_key", "key_id": id})
				assert.Equal(t, false, p.next("", "key_added")["ok"])
			}
		})
	}
	for _, e := range a.keyAudit() {
		assert.NotEqual(t, auditlog.ActionUse, e.Action)
	}

	// the engine asks the backend before each step, and it refuses each
	for name, b := range map[string]*remoteSessionBackend{
		"password": a.backend("tunnels"), "administrator": a.signedIn("root"), "other user": a.signedIn("vault-tunnels"),
	} {
		_, err := b.Key(ctx, key.ID)
		require.Error(t, err, name)
		_, err = b.LoadKey(ctx, key.ID)
		require.Error(t, err, name)
		require.Error(t, b.UseKey(ctx, "c1", targetOf(remotesession.KindSSH, "", 0), "jane", remotesession.Key{ID: key.ID}), name)
	}
	system := a.signedIn("tunnels")
	system.owner.Tenant = operator.SystemTenant
	assert.False(t, system.MayUseKeys())

	// the owner's session isn't continued by a script of the owner
	token, _ := a.login("tunnels")
	p := open("", token, nil)
	ready := p.next("", "ready")
	assert.Equal(t, "jane", ready["username"])
	assert.Equal(t, "laptop", ready["key_name"])
	resume := map[string]any{"type": "resume", "session_id": ready["session_id"], "token": ready["resume_token"], "received": 0, "cols": 80, "rows": 24}
	for _, who := range [][2]string{{"tunnels:" + created.Token, ""}, {"tunnels", ""}, {"", rootToken}} {
		q, status := a.dial(who[0], who[1])
		require.Equal(t, http.StatusSwitchingProtocols, status)
		q.send(resume)
		assert.Equal(t, remotesession.CodeResumeFailed, q.next("", "error")["code"])
	}
	q, _ := a.dial("", token)
	q.send(resume)
	assert.Equal(t, true, q.next("", "ready")["resumed"])
}

func TestTerminalWithSSHKey(t *testing.T) {
	a := newSSHKeysAPI(t)
	target := newSSHTarget(t, map[string]string{"ubuntu": "pw"})
	home := t.TempDir()
	target.mu.Lock()
	target.home = home
	target.mu.Unlock()
	a.device.addr = target.addr
	a.create("vault", "c1", password("ubuntu", "pw"))
	key := a.addKey("tunnels", "laptop", "long enough")
	token, _ := a.login("tunnels")
	open := func(more map[string]any) *page {
		p, _ := a.dial("", token)
		f := openC1()
		for k, v := range more {
			f[k] = v
		}
		p.send(f)
		return p
	}

	// not on the device yet
	p := open(nil)
	ready := p.next("", "ready")
	assert.Equal(t, "Your key wasn't accepted for ubuntu. Signed in as ubuntu with the device credential.", ready["notice"])
	p.next("ready> ")
	p.send(map[string]any{"type": "add_key", "key_id": key.ID})
	added := p.next("", "key_added")
	assert.Equal(t, "added", added["result"], added)
	stored, err := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys"))
	require.NoError(t, err)
	assert.Contains(t, key.PublicKey, string(stored[:80]))

	target.accept("ubuntu", key.Fingerprint)
	p = open(nil)
	ask := p.next("", "prompt")
	assert.EqualValues(t, key.ID, ask["key_id"])
	p.send(map[string]any{"type": "answers", "answers": []string{"long enough"}})
	ready = p.next("", "ready")
	assert.Equal(t, "laptop", ready["key_name"])
	p.next("ready> ")
	p.typed("exit\r")
	p.next("", "exit")

	used, err := a.repos.SSHKeys.Get(storageTestCtx(), "tunnels", key.ID)
	require.NoError(t, err)
	assert.NotNil(t, used.LastUsedAt)
	require.Eventually(t, func() bool {
		all := a.terminalAudit()
		return len(all) > 0 && all[len(all)-1].Action == auditlog.ActionEnd
	}, 10*time.Second, 20*time.Millisecond)
	var actions []string
	for _, e := range a.keyAudit() {
		actions = append(actions, e.Action)
		assert.Contains(t, e.Request, key.Fingerprint)
		if e.Action != auditlog.ActionCreate {
			assert.Equal(t, "c1", e.ClientID)
			assert.Contains(t, e.Request, `"username":"ubuntu"`)
		}
	}
	assert.Equal(t, []string{auditlog.ActionCreate, auditlog.ActionAuthorize, auditlog.ActionUse}, actions)
	session := a.terminalAudit()[len(a.terminalAudit())-1]
	assert.Contains(t, session.Request, key.Fingerprint)
}

// What happens to the key or the login while a person types the passphrase counts.
func TestSSHKeyChangesDuringThePassphrase(t *testing.T) {
	for name, test := range map[string]struct {
		change func(a *sshKeysAPI, k sshkeys.Key, session int64)
		check  func(t *testing.T, f map[string]any)
	}{
		"removed by an administrator": {func(a *sshKeysAPI, k sshkeys.Key, _ int64) {
			a.ok(http.StatusNoContent, a.as("root"), http.MethodDelete, fmt.Sprintf("/users/tunnels/ssh-keys/%d", k.ID), nil)
		}, func(t *testing.T, f map[string]any) {
			assert.Equal(t, "Your key wasn't used: it was removed. Signed in as ubuntu with the device credential.", f["notice"])
		}},
		"signed out": {func(a *sshKeysAPI, _ sshkeys.Key, session int64) {
			require.NoError(a.t, a.al.apiSessions.Delete(storageTestCtx(), session))
		}, func(t *testing.T, f map[string]any) { assert.Equal(t, "error", f["type"]) }},
		"no access to the device": {func(a *sshKeysAPI, _ sshkeys.Key, _ int64) {
			a.users.groups["tunnels"] = []string{"commands"}
		}, func(t *testing.T, f map[string]any) { assert.Equal(t, "error", f["type"]) }},
	} {
		t.Run(name, func(t *testing.T) {
			a := newSSHKeysAPI(t)
			target := newSSHTarget(t, map[string]string{"ubuntu": "pw"})
			a.device.addr = target.addr
			a.create("vault", "c1", password("ubuntu", "pw"))
			key := a.addKey("tunnels", "laptop", "long enough")
			target.accept("ubuntu", key.Fingerprint)
			token, id := a.login("tunnels")
			p, _ := a.dial("", token)
			p.send(openC1())
			p.next("", "prompt")
			test.change(a, key, id)
			p.send(map[string]any{"type": "answers", "answers": []string{"long enough"}})
			test.check(t, p.next("", "ready", "error"))
			for _, e := range a.keyAudit() {
				assert.NotEqual(t, auditlog.ActionUse, e.Action)
			}
		})
	}
}

// The password was changed behind the server's back, with the command line or in the user database.
func TestSSHKeysAfterAPasswordChangeElsewhere(t *testing.T) {
	a := newSSHKeysAPI(t)
	a.create("vault", "c1", credentials.Input{Type: credentials.TypeSSH, Username: "u", SecretKind: credentials.SecretPassword, Password: "pw"})
	key := a.addKey("tunnels", "plain", "")
	a.addKey("tunnels", "locked", "long enough")
	b := a.signedIn("tunnels")
	assert.Equal(t, []string{"plain as u", "locked as u", "u:pw"}, a.keyPlan(b, remotesession.Open{}))
	u, err := a.users.GetByUsername(storageTestCtx(), "tunnels")
	require.NoError(t, err)
	u.Password = "$2y$05$changedchangedchangedchangedchangedchangedchangedchan"
	a.users.store("tunnels", u)
	_, err = b.Prepare(storageTestCtx(), remotesession.Open{ClientID: "c1", KeyID: key.ID})
	requireCode(t, remotesession.CodeCredentialNotFound, err)
	assert.Equal(t, []string{"locked as u", "u:pw"}, a.keyPlan(b, remotesession.Open{}))
}

// Somebody who can write to the user database signs in with a password of theirs, and puts the hash of the old one back.
func TestSSHKeysAfterAPasswordThatWasThereForAMoment(t *testing.T) {
	a := newSSHKeysAPI(t)
	key := a.addKey("tunnels", "plain", "")
	a.addKey("tunnels", "locked", "long enough")
	set := func(hash string) (before string) {
		u, err := a.users.GetByUsername(storageTestCtx(), "tunnels")
		require.NoError(t, err)
		before, u.Password = u.Password, hash
		a.users.store("tunnels", u)
		return before
	}
	before := set("their-password") // the database may hold it as it is
	session := a.signIn("tunnels", "their-password", "")
	set(before)

	p, _ := a.dial("", strings.TrimPrefix(session, "session "))
	p.send(map[string]any{"type": "open", "client_id": "c1", "kind": "ssh", "cols": 80, "rows": 24, "key_id": key.ID, "username": "jane"})
	assert.Equal(t, remotesession.CodeCredentialNotFound, p.next("", "error", "ready", "auth_required")["code"])
	a.ok(http.StatusOK, session, http.MethodGet, "/me/ssh-keys", nil)
	assert.Equal(t, []string{"locked"}, a.keyNames("tunnels"))
	a.ok(http.StatusConflict, session, http.MethodPost, "/me/ssh-keys", plainKey)
	a.ok(http.StatusConflict, a.signIn("tunnels", userPassword, ""), http.MethodPost, "/me/ssh-keys", plainKey)
}

// Personal keys are for terminals: a desktop is signed in to with its own credentials only, and needs the login as a
// terminal does.
func TestDesktopBesideSSHKeys(t *testing.T) {
	guacd, machine := rdtest.NewGuacd(t), rdtest.NewMachine(t, "Desk-Pass-1")
	a := newSSHKeysAPI(t, func(c *chconfig.Config) {
		c.RemoteDesktop = chconfig.RemoteDesktopConfig{GuacdAddress: guacd.Address(), BridgeAddress: "127.0.0.1"}
	})
	a.device.addr = net.JoinHostPort("127.0.0.1", strconv.Itoa(machine.Port()))
	key := a.addKey("tunnels", "laptop", "")
	a.create("vault", "c1", password("ubuntu", "pw"))
	b := a.signedIn("tunnels")
	rdp := remotesession.KindRDP

	assert.Empty(t, a.keyPlan(b, remotesession.Open{Kind: rdp}))
	assert.Empty(t, a.keyPlan(b, remotesession.Open{Kind: rdp, Port: 22}), "also at the port of SSH")
	a.create("vault", "c1", desktopCredential())
	assert.Equal(t, []string{`CORP\ann:Desk-Pass-1`}, a.keyPlan(b, remotesession.Open{Kind: rdp}))
	assert.Equal(t, []string{"laptop as ubuntu", "ubuntu:pw"}, a.keyPlan(b, remotesession.Open{Kind: remotesession.KindSSH}),
		"nobody signs in to SSH as the account of the desktop")
	_, err := b.Prepare(storageTestCtx(), remotesession.Open{ClientID: "c1", Kind: rdp, KeyID: key.ID})
	requireCode(t, remotesession.CodeBadRequest, err)

	token, id := a.login("tunnels")
	p, _ := a.dial("", token)
	p.send(openDesktop())
	ready := p.next("", "ready")
	assert.Nil(t, ready["key_id"])
	require.NoError(t, p.conn.Close())
	q, _ := a.dial("", token)
	require.NoError(t, a.al.apiSessions.Delete(storageTestCtx(), id)) // signed out
	q.send(map[string]any{"type": "resume", "session_id": ready["session_id"], "token": ready["resume_token"],
		"desktop": map[string]any{"width": 1024, "height": 768}})
	assert.Equal(t, remotesession.CodeResumeFailed, q.next("", "error")["code"])
	for _, e := range a.keyAudit() {
		assert.NotEqual(t, auditlog.ActionUse, e.Action)
	}
}
