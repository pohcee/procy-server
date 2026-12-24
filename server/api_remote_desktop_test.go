package chserver

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/remotedesktop/rdtest"
	"github.com/pohcee/procy-server/server/remotesession"
)

type desktopAPI struct {
	*terminalAPI
	guacd   *rdtest.Guacd
	machine *rdtest.Machine
}

// newDesktopAPI: every address is a machine that accepts the password Desk-Pass-1. c1 runs Windows, c2 Linux.
func newDesktopAPI(t *testing.T, change ...func(*chconfig.Config)) *desktopAPI {
	guacd, machine := rdtest.NewGuacd(t), rdtest.NewMachine(t, "Desk-Pass-1")
	a := newTerminalAPI(t, append([]func(*chconfig.Config){func(c *chconfig.Config) {
		c.RemoteDesktop = chconfig.RemoteDesktopConfig{GuacdAddress: guacd.Address(), BridgeAddress: "127.0.0.1"}
	}}, change...)...)
	a.device.addr = net.JoinHostPort("127.0.0.1", strconv.Itoa(machine.Port()))
	a.setOS("c1", "windows")
	a.setOS("c2", "linux")
	return &desktopAPI{terminalAPI: a, guacd: guacd, machine: machine}
}

func (a *terminalAPI) setOS(clientID, kernel string) {
	a.t.Helper()
	c, err := a.al.clientService.GetByID(storageTestCtx(), clientID)
	require.NoError(a.t, err)
	c.OSKernel = kernel
}

func desktopCredential() credentials.Input {
	return credentials.Input{Type: credentials.TypeRDP, Username: "ann", Domain: "CORP", Label: "Desk",
		SecretKind: credentials.SecretPassword, Password: "Desk-Pass-1"}
}

func openDesktop() map[string]any {
	return map[string]any{"type": "open", "client_id": "c1", "kind": "rdp", "desktop": map[string]any{"width": 1024, "height": 768}}
}

func TestDesktopPlan(t *testing.T) {
	a := newDesktopAPI(t)
	open := func(o remotesession.Open) *remotesession.Plan {
		t.Helper()
		o.Kind = remotesession.KindRDP
		return a.plan("tunnels", o)
	}
	a.create("vault", "c1", password("for-ssh", "pw"))
	assert.Empty(t, open(remotesession.Open{}).SignIns, "SSH credentials aren't for desktops")
	a.legacy("c2", "ssh-user", "olduser", "")
	assert.Empty(t, open(remotesession.Open{ClientID: "c2"}).SignIns)
	assert.Empty(t, open(remotesession.Open{ClientID: "c2", Port: 22}).SignIns, "also at the port of SSH")

	in := desktopCredential()
	in.Settings = credentials.Settings{Keyboard: "fr-fr-azerty", Console: true}
	c := a.create("vault", "c1", in)
	p := open(remotesession.Open{})
	assert.Equal(t, remotesession.Target{Host: "127.0.0.1", Port: 3389}, p.Target)
	want := remotesession.SignIn{CredentialID: c.ID, Label: "Desk", Username: `CORP\ann`, Password: "Desk-Pass-1",
		Keyboard: "fr-fr-azerty", Console: true, RequireNLA: true}
	assert.Equal(t, []remotesession.SignIn{want}, p.SignIns)
	assert.Equal(t, []remotesession.SignIn{want}, open(remotesession.Open{CredentialID: c.ID}).SignIns)
	_, err := a.prepare("tunnels", remotesession.Open{CredentialID: c.ID})
	requireCode(t, remotesession.CodeCredentialNotFound, err)
	_, err = a.prepare("tunnels", remotesession.Open{Kind: remotesession.KindRDP, CredentialID: c.ID, Host: "10.0.0.5"})
	requireCode(t, remotesession.CodeCredentialWrongAddress, err)
	assert.True(t, open(remotesession.Open{Security: "tls"}).SignIns[0].RequireNLA, "only the credential itself opts out")

	for name, c := range map[string]struct {
		client, host, security string
		required               bool
	}{
		"windows":            {"c1", "", "", true},
		"linux":              {"c2", "", "", false},
		"unknown":            {"c3", "", "", true},
		"behind linux":       {"c2", "10.0.0.5", "", true},
		"windows, opted out": {"c1", "", "tls", false},
		"linux, insists":     {"c2", "", "nla", true},
	} {
		p := open(remotesession.Open{ClientID: c.client, Host: c.host, Security: c.security, Username: "u", Password: "p"})
		assert.Equal(t, c.required, p.RequireNLA, name)
		assert.Equal(t, c.required, p.SignIns[0].RequireNLA, name)
		in := credentials.Input{Type: credentials.TypeRDP, Username: name, Settings: credentials.Settings{Host: c.host, Port: 3000, Security: c.security}}
		id := a.create("vault", c.client, in).ID
		assert.Equal(t, c.required, open(remotesession.Open{ClientID: c.client, CredentialID: id}).SignIns[0].RequireNLA, name)
	}
}

func TestDesktopSession(t *testing.T) {
	a := newDesktopAPI(t)
	c := a.create("vault", "c1", desktopCredential())
	p, _ := a.dial("tunnels", "")
	p.send(openDesktop())
	ready := p.next("", "ready")
	assert.Equal(t, `CORP\ann`, ready["username"])
	p.next("4.sync,1.1,1.1;")
	p.send(map[string]any{"type": "disconnect"})
	p.next("", "exit")

	k, err := a.repos.KnownHosts.Get(storageTestCtx(), "c1", "127.0.0.1", 3389)
	require.NoError(t, err)
	require.NotNil(t, k)
	assert.Equal(t, a.machine.Fingerprint(), k.Fingerprint)
	assert.Equal(t, "x509", k.Algorithm)
	assert.NotEmpty(t, k.PublicKey)
	assert.Equal(t, dispatch.StreamRequest{Host: "127.0.0.1", Port: 3389, Scheme: "rdp", SourceIP: "127.0.0.1", SourcePort: a.device.reqs[0].SourcePort, Person: "tunnels"}, a.device.reqs[0])

	require.Eventually(t, func() bool { return len(a.terminalAudit()) == 2 }, 10*time.Second, 20*time.Millisecond)
	for _, e := range a.terminalAudit() {
		assert.JSONEq(t, fmt.Sprintf(`{"kind":"rdp","host":"127.0.0.1","port":3389,"username":"CORP\\ann","credential_id":%d,"credential_label":"Desk"}`, c.ID), e.Request)
		assert.NotContains(t, e.Request+e.Response, "Desk-Pass-1")
	}
	log, err := os.ReadFile(a.log)
	require.NoError(t, err)
	assert.NotContains(t, string(log), "Desk-Pass-1")
	assert.NotContains(t, string(log), a.guacd.Connects()[0]["load-balance-info"])
	assert.NotContains(t, string(log), ready["resume_token"])
	assert.NotContains(t, p.out, "Desk-Pass-1")
}

func TestDesktopSaveAndChangedCertificate(t *testing.T) {
	a := newDesktopAPI(t)
	a.machine.OfferNLA(false)
	p, _ := a.dial("vault-tunnels", "")
	o := openDesktop()
	o["username"], o["password"], o["save"] = `CORP\bob`, "Desk-Pass-1", true
	p.send(o)
	assert.Equal(t, "nla_required", p.next("", "error")["code"])
	assert.Empty(t, a.machine.Received())
	p, _ = a.dial("vault-tunnels", "")
	o["security"] = "tls"
	p.send(o)
	p.next("", "ready")

	list := func() (res []credentials.Credential) {
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/clients/c1/credentials", nil), &res))
		return res
	}
	saved := list()
	require.Len(t, saved, 1)
	assert.Equal(t, []string{"rdp", "CORP", "bob", "tls"}, []string{string(saved[0].Type), saved[0].Domain, saved[0].Username, saved[0].Settings.Security})
	p, _ = a.dial("tunnels", "")
	p.send(openDesktop())
	p.next("", "ready") // with what was saved

	// Without NLA nobody knows whether a password is right: it doesn't take the place of the saved one.
	o["password"] = "Mistyped-1"
	a.machine.SetPassword("Mistyped-1")
	p, _ = a.dial("vault-tunnels", "")
	p.send(o)
	assert.Contains(t, p.next("", "ready")["notice"], "was kept")
	o["password"] = "Desk-Pass-1"
	a.machine.SetPassword("Desk-Pass-1")
	p, _ = a.dial("tunnels", "")
	p.send(openDesktop())
	p.next("", "ready")

	// Saved for a machine with NLA next to it: the one without isn't made stricter, nor the other one weaker.
	a.machine.OfferNLA(true)
	delete(o, "security")
	p, _ = a.dial("vault-tunnels", "")
	p.send(o)
	p.next("", "ready")
	saved = list()
	require.Len(t, saved, 2)
	assert.ElementsMatch(t, []string{"tls", ""}, []string{saved[0].Settings.Security, saved[1].Settings.Security})
	p, _ = a.dial("vault-tunnels", "")
	p.send(o)
	p.next("", "ready")
	assert.Len(t, list(), 2, "the same one is updated")

	old, before := a.machine.Fingerprint(), len(a.machine.Received())
	a.machine.SetCertificate(rdtest.NewCertificate(t, big.NewInt(9)))
	p, _ = a.dial("tunnels", "")
	p.send(openDesktop())
	f := p.next("", "host_key_changed")
	assert.Equal(t, []any{false, old, a.machine.Fingerprint()}, []any{f["can_accept"], f["old_fingerprint"], f["new_fingerprint"]})
	assert.Equal(t, "host_key_rejected", p.next("", "error")["code"])
	assert.Len(t, a.machine.Received(), before)
	p, _ = a.dial("vault-tunnels", "")
	p.send(openDesktop())
	f = p.next("", "host_key_changed")
	p.send(map[string]any{"type": "accept_host_key", "fingerprint": f["new_fingerprint"]})
	p.next("", "ready")
}

func TestDesktopCheckCredential(t *testing.T) {
	a := newDesktopAPI(t)
	at := remotesession.Target{Host: "127.0.0.1", Port: 3389}
	check := func(user string, used remotesession.SignIn) error {
		return a.backend(user).CheckCredential(storageTestCtx(), "c1", remotesession.KindRDP, at, used)
	}
	in := desktopCredential()
	c := a.create("vault", "c1", in)
	used := a.plan("tunnels", remotesession.Open{Kind: remotesession.KindRDP}).SignIns[0]
	require.NoError(t, check("tunnels", used))

	change := func(f func(*credentials.Input)) {
		t.Helper()
		changed := in
		f(&changed)
		a.ok(http.StatusOK, "root", http.MethodPut, fmt.Sprintf("/clients/c1/credentials/%d", c.ID), changed)
	}
	typed := used
	typed.Password, typed.Typed = "typed", true
	for name, f := range map[string]func(*credentials.Input){
		"username": func(i *credentials.Input) { i.Username = "joe" },
		"domain":   func(i *credentials.Input) { i.Domain = "OTHER" },
		"address":  func(i *credentials.Input) { i.Settings.Port = 3390 },
	} {
		change(f)
		requireCode(t, remotesession.CodeCredentialNotFound, check("tunnels", used))
		requireCode(t, remotesession.CodeCredentialNotFound, check("tunnels", typed))
		change(func(*credentials.Input) {})
		require.NoError(t, check("tunnels", used), name)
	}
	change(func(i *credentials.Input) { i.Password = "Desk-Pass-2" })
	requireCode(t, remotesession.CodeCredentialNotFound, check("tunnels", used))
	require.NoError(t, check("tunnels", typed), "its password was never the saved one")
	change(func(i *credentials.Input) { i.Label = "renamed" })
	require.NoError(t, check("tunnels", used))
	weaker := used
	weaker.RequireNLA = false
	requireCode(t, remotesession.CodeCredentialNotFound, check("tunnels", weaker))

	change(func(i *credentials.Input) { i.RequiredGroup = "not-mine" })
	requireCode(t, remotesession.CodeCredentialNotFound, check("tunnels", used))
	requireCode(t, remotesession.CodeCredentialNotFound, check("tunnels", typed))

	c = a.create("vault", "c1", in)
	used.CredentialID = c.ID
	require.NoError(t, check("tunnels", used))
	a.ok(http.StatusNoContent, "vault", http.MethodDelete, fmt.Sprintf("/clients/c1/credentials/%d", c.ID), nil)
	requireCode(t, remotesession.CodeCredentialNotFound, check("tunnels", used))
}

func TestDesktopCapability(t *testing.T) {
	a := newDesktopAPI(t)
	status := func(a *credentialsAPI) string {
		return string(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/status", nil))
	}
	assert.Contains(t, status(a.credentialsAPI), `"remote_desktop":true`)

	gone := rdtest.NewGuacd(t)
	gone.Stop()
	off := newTerminalAPI(t, func(c *chconfig.Config) {
		c.RemoteDesktop = chconfig.RemoteDesktopConfig{GuacdAddress: gone.Address(), BridgeAddress: "127.0.0.1"}
	})
	assert.NotContains(t, status(off.credentialsAPI), "remote_desktop")
	without := newTerminalAPI(t)
	assert.NotContains(t, status(without.credentialsAPI), "remote_desktop")
	p, _ := without.dial("tunnels", "")
	p.send(openDesktop())
	assert.Equal(t, "desktop_unavailable", p.next("", "error")["code"])
}
