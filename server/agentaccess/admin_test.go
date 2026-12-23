package agentaccess_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	aa "github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/library"
	"github.com/pohcee/procy-server/server/vault"
)

type admin struct{ groups []string }

func (a admin) GetGroups() []string { return a.groups }
func (admin) GetUsername() string   { return "admin" }

func TestCheckTool(t *testing.T) {
	f := newFixture(t)
	ops, _ := f.agent(f.a, "ops")
	good := f.script(f.a, "restart", aa.ApprovalAlways, serviceParam(), ops.Agent.ID)
	require.NoError(t, f.svc.CheckTool(f.a, good, admin{}))

	check := func(mod func(t *aa.Tool)) error {
		tl := *good
		sc := *good.Script
		tl.Script = &sc
		tl.ClientIDs = append([]string(nil), good.ClientIDs...)
		tl.AgentIDs = append([]string(nil), good.AgentIDs...)
		mod(&tl)
		return f.svc.CheckTool(f.a, &tl, admin{})
	}
	assert.ErrorContains(t, check(func(t *aa.Tool) { t.AgentIDs = []string{"nobody"} }), "no agent")
	assert.ErrorContains(t, check(func(t *aa.Tool) { t.ClientIDs = []string{"nope"} }), "no device")
	assert.ErrorContains(t, check(func(t *aa.Tool) { t.Script.Version = 9 }), "no version 9")
	assert.ErrorContains(t, check(func(t *aa.Tool) { t.Script.Version = 2 }), "nothing for windows", "version 2 has no Windows script")
	assert.ErrorContains(t, check(func(t *aa.Tool) { t.Script.EntryID = "gone" }), "no library entry")
	// a PowerShell script that declares its own parameters would take the agent's values from elsewhere
	f.lib.versions["e-restart"][3] = &library.Version{Version: 3, Content: &library.Content{Implementations: map[string]library.Implementation{
		"linux":   {Kind: library.KindScript, Code: "#!/bin/sh\necho hi"},
		"windows": {Kind: library.KindScript, Code: "param($x)\nWrite-Output $x", Interpreter: "powershell"},
	}}}
	assert.Error(t, check(func(t *aa.Tool) { t.Script.Version = 3 }))
	// an interpreter Procy can't quote for
	f.lib.versions["e-restart"][4] = &library.Version{Version: 4, Content: &library.Content{Implementations: map[string]library.Implementation{
		"linux":   {Kind: library.KindScript, Code: "print(1)", Interpreter: "python3"},
		"windows": {Kind: library.KindScript, Code: "Write-Output 1", Interpreter: "powershell"},
	}}}
	assert.Error(t, check(func(t *aa.Tool) { t.Script.Version = 4 }))
	require.NoError(t, check(func(t *aa.Tool) { t.Script.Version = 4; t.Script.Params = nil }), "without parameters any interpreter runs")

	// vault values: the group is recorded; short values are refused
	f.vault.values[1] = vault.StoredValue{ID: 1, InputValue: vault.InputValue{Value: "long-enough-secret", RequiredGroup: "ops"}}
	f.vault.values[2] = vault.StoredValue{ID: 2, InputValue: vault.InputValue{Value: "abc"}}
	h := &aa.Tool{Name: "api", Kind: aa.KindHTTP, Enabled: true, ClientIDs: []string{"lin1"}, HTTP: &aa.HTTPSpec{Port: 80,
		PathPrefixes: []string{"/"}, SecretHeaders: []aa.SecretHeader{{Name: "X-Key", VaultID: 1, RequiredGroup: "forged"}}}}
	assert.Error(t, f.svc.CheckTool(f.a, h, admin{}), "the administrator can't read a value of a group they aren't in")
	require.NoError(t, f.svc.CheckTool(f.a, h, admin{groups: []string{"ops"}}))
	assert.Equal(t, "ops", h.HTTP.SecretHeaders[0].RequiredGroup, "the value's group, not the one sent")
	h.HTTP.SecretHeaders[0].VaultID = 2
	assert.ErrorContains(t, f.svc.CheckTool(f.a, h, admin{}), "at least")
	h.HTTP.SecretHeaders[0].VaultID = 3
	assert.ErrorContains(t, f.svc.CheckTool(f.a, h, admin{}), "can't be read")
}
