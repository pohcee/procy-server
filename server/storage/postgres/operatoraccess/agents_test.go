package operatoraccess

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	aa "github.com/pohcee/procy-server/server/agentaccess"
	pgaa "github.com/pohcee/procy-server/server/storage/postgres/agentaccess"
	"github.com/pohcee/procy-server/share/tenant"
)

// An operator who changes an AI agent's tokens or what it may do is told to the administrators like a service
// account's token (migration 2300): a notice of kind account about the agent's requester name, with what changed,
// to the administrators only. An administrator's changes tell nobody.
func TestAnOperatorChangingAnAgentIsNoticed(t *testing.T) {
	e := newEnv(t)
	s := pgaa.New(e.app)
	acme := tenant.WithID(context.Background(), "acme")
	op := tenant.WithID(byOperator("ticket 9"), "acme")
	const requester = "agent:ops/ag1"

	// an administrator's
	ag := &aa.Agent{ID: "ag1", Name: "ops", Enabled: true, CreatedBy: "alice@example.com"}
	require.NoError(t, ag.Validate())
	require.NoError(t, s.CreateAgent(acme, ag))
	require.NoError(t, s.CreateToken(acme, &aa.Token{ID: "tok1", AgentID: "ag1", Hash: "h1", CreatedBy: "alice@example.com"}))
	_, err := s.SetSettings(acme, true, "alice@example.com")
	require.NoError(t, err)
	assert.Empty(t, e.accountNotices(t), "nothing to tell")

	// the operator's: a token, and a tool published to the agent, in transactions of their own
	require.NoError(t, s.CreateToken(op, &aa.Token{ID: "tok2", AgentID: "ag1", Hash: "h2", CreatedBy: "op@example.com"}))
	require.NoError(t, s.TouchToken(acme, "tok2"))
	tl := &aa.Tool{ID: "t1", Name: "status", Kind: aa.KindHTTP, Enabled: true, AgentIDs: []string{"ag1"},
		ClientIDs: []string{"c1"}, HTTP: &aa.HTTPSpec{Port: 80, PathPrefixes: []string{"/"}}}
	require.NoError(t, tl.Validate())
	require.NoError(t, s.CreateTool(op, tl))
	ns := e.accountNotices(t)
	require.Len(t, ns, 2)
	assert.Equal(t, accountRow{Username: requester, Changes: "agent_token", Recipients: "alice@example.com,carol@example.com"}, ns[0])
	assert.Equal(t, accountRow{Username: requester, Changes: "agent_tool", Recipients: "alice@example.com,carol@example.com"}, ns[1])
	var raw string
	require.NoError(t, e.super.Get(&raw, "SELECT row_to_json(n)::text FROM operator_access_notices n WHERE kind = 'account' ORDER BY id LIMIT 1"))
	assert.NotContains(t, raw, "h2", "no secret")
	assert.Contains(t, raw, `"reason":"ticket 9"`)
	assert.Contains(t, raw, `"actor":"op@example.com"`)

	// the agent's limits, its access switched off, its token revoked
	ag.RatePerMinute++
	require.NoError(t, s.UpdateAgent(op, ag))
	_, err = s.SetSettings(op, false, "op@example.com")
	require.NoError(t, err)
	require.NoError(t, s.DeleteToken(op, "ag1", "tok1"))
	ns = e.accountNotices(t)
	require.Len(t, ns, 5)
	assert.Equal(t, []string{"agent", "agent_access", "agent_token"}, []string{ns[2].Changes, ns[3].Changes, ns[4].Changes})

	// an administrator's again, and deleting the agent and its tokens by the operator: one notice
	_, err = s.SetSettings(acme, true, "alice@example.com")
	require.NoError(t, err)
	require.NoError(t, s.DeleteAgent(op, "ag1"))
	ns = e.accountNotices(t)
	require.Len(t, ns, 6)
	assert.Equal(t, accountRow{Username: requester, Changes: "agent_token,agent", Recipients: "alice@example.com,carol@example.com"}, ns[5])

	// in another organization: its own administrators
	beta := tenant.WithID(byOperator(""), "beta")
	require.NoError(t, s.CreateAgent(beta, &aa.Agent{ID: "ag2", Name: "ops", Enabled: true, RatePerMinute: 10,
		MaxConcurrent: 1, CreatedBy: "op@example.com"}))
	ns = e.accountNotices(t)
	require.Len(t, ns, 7)
	assert.Equal(t, accountRow{Username: "agent:ops/ag2", Changes: "agent", Recipients: "bob@example.com"}, ns[6])
}
