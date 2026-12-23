package agentaccess

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	aa "github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/agentaccess/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

func newRepos(t *testing.T) storetest.Repos {
	t.Helper()
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	s := New(d.App)
	var mu sync.Mutex
	return storetest.Repos{Store: s, Advance: func(dur time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		s.shift += dur
	}}
}

func TestStore(t *testing.T) {
	storetest.Contract(t, newRepos)
}

// Row-level security keeps the rows of a tenant apart, also for a query that names no tenant or another's.
func TestRowSecurity(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	s := New(d.App)
	a := repotest.Ctx(repotest.TenantA)
	ag := &aa.Agent{ID: "ag1", Name: "ops", Enabled: true, CreatedBy: "admin"}
	require.NoError(t, ag.Validate())
	require.NoError(t, s.CreateAgent(a, ag))
	_, err := s.SetSettings(a, true, "admin")
	require.NoError(t, err)
	require.NoError(t, s.CreateToken(a, &aa.Token{ID: "tok1", AgentID: "ag1", Hash: "h", CreatedBy: "admin"}))
	tl := &aa.Tool{ID: "t1", Name: "x", Kind: aa.KindHTTP, Enabled: true, HTTP: &aa.HTTPSpec{Port: 80, PathPrefixes: []string{"/"}}}
	require.NoError(t, tl.Validate())
	require.NoError(t, s.CreateTool(a, tl))
	require.NoError(t, s.BeginCall(a, &aa.Call{ID: "c1", AgentID: "ag1", ToolID: "t1", State: aa.CallRunning}, *ag))
	require.NoError(t, s.AddRequest(a, &aa.AgentRequest{RequestID: "r1", AgentID: "ag1", Purpose: aa.PurposeCall, ClientID: "c"}))
	_, err = s.CountRequest(a, "ag1")
	require.NoError(t, err)

	for _, table := range []string{"agent_settings", "agents", "agent_tokens", "agent_tools", "agent_calls", "agent_requests", "agent_request_counts"} {
		var n int
		require.NoError(t, d.App.GetContext(context.Background(), &n, "SELECT count(*) FROM "+table), table)
		assert.Zero(t, n, "%s: no rows without a tenant", table)
	}
	_, err = d.App.ExecContext(context.Background(), `INSERT INTO agents (tenant_id, id, name, rate_per_minute, max_concurrent,
		created_by, updated_by) VALUES ($1, 'x', 'x', 1, 1, 'a', 'a')`, string(repotest.TenantB))
	assert.Error(t, err, "no row for another tenant without being in it")
}
