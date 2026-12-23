package chserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/agentaccess"
)

// newAgentFixture is the access requests fixture with agent access on SQLite.
func newAgentFixture(t *testing.T) *accessFixture {
	t.Helper()
	f := newAccessFixture(t)
	db, err := sqlite.New(":memory:", clientsmigration.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	f.al.initAgentAccess(&Repositories{AgentAccess: agentaccess.NewSQLiteStore(db)})
	require.NotNil(t, f.al.agentAccess)
	f.al.initRouter()
	return f
}

func (f *accessFixture) data(t *testing.T, w *httptest.ResponseRecorder, want int, out any) {
	t.Helper()
	require.Equal(t, want, w.Code, w.Body.String())
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &env))
	require.NoError(t, json.Unmarshal(env.Data, out))
}

// mcp posts a legacy-era JSON-RPC request to the MCP endpoint with the agent token.
func (f *accessFixture) mcp(t *testing.T, token, method string, params any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	f.al.router.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestAgentAccessEndToEnd(t *testing.T) {
	f := newAgentFixture(t)

	// administrators only
	for _, path := range []string{"/agent-access/settings", "/agent-access/agents", "/agent-access/tools", "/agent-access/calls"} {
		assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodGet, path, "").Code, path)
	}
	var set agentaccess.Settings
	f.data(t, f.do(t, "root", http.MethodGet, "/agent-access/settings", ""), http.StatusOK, &set)
	assert.False(t, set.Enabled, "off by default")
	var ep map[string]string
	f.data(t, f.do(t, "root", http.MethodGet, "/agent-access/endpoint", ""), http.StatusOK, &ep)
	assert.True(t, strings.HasSuffix(ep["url"], "/api/v1/mcp"), ep)

	var ag agentaccess.Agent
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/agents", `{"name":"ops","description":"triage"}`), http.StatusCreated, &ag)
	assert.Equal(t, agentaccess.DefaultRatePerMinute, ag.RatePerMinute)
	assert.Equal(t, http.StatusConflict, f.do(t, "root", http.MethodPost, "/agent-access/agents", `{"name":"ops"}`).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "root", http.MethodPost, "/agent-access/agents", `{"name":"Not Valid"}`).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "root", http.MethodPut, "/agent-access/agents/"+ag.ID, `{"name":"renamed"}`).Code)

	var tok agentaccess.Token
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/agents/"+ag.ID+"/tokens", `{"name":"laptop"}`), http.StatusCreated, &tok)
	require.True(t, strings.HasPrefix(tok.Token, agentaccess.TokenPrefix))
	var toks []map[string]any
	f.data(t, f.do(t, "root", http.MethodGet, "/agent-access/agents/"+ag.ID+"/tokens", ""), http.StatusOK, &toks)
	require.Len(t, toks, 1)
	assert.Nil(t, toks[0]["token"], "a token is shown once")
	assert.Nil(t, toks[0]["hash"])

	// off: the endpoint refuses
	code, _ := f.mcp(t, tok.Token, "tools/list", nil)
	assert.Equal(t, http.StatusForbidden, code)
	f.data(t, f.do(t, "root", http.MethodPut, "/agent-access/settings", `{"enabled":true}`), http.StatusOK, &set)
	assert.True(t, set.Enabled)
	assert.Equal(t, "root", set.UpdatedBy)

	// nothing is published yet
	code, out := f.mcp(t, tok.Token, "tools/list", nil)
	require.Equal(t, http.StatusOK, code, out)
	assert.Empty(t, out["result"].(map[string]any)["tools"])

	// a tool on c2 (no group), and one on c1 (in a group that needs approval)
	body := `{"name":"api","kind":"http","client_ids":["c2","c1"],"agent_ids":["` + ag.ID + `"],"http":{"port":8080,"path_prefixes":["/status/"]}}`
	var tl agentaccess.Tool
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/tools", body), http.StatusCreated, &tl)
	assert.Equal(t, agentaccess.ApprovalWrites, tl.Approval, "HTTP tools are read-only by default")
	assert.Equal(t, []string{"GET", "HEAD"}, tl.HTTP.Methods)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "root", http.MethodPost, "/agent-access/tools",
		`{"name":"x","kind":"http","client_ids":["nope"],"http":{"port":80,"path_prefixes":["/"]}}`).Code, "an unknown device")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "root", http.MethodPost, "/agent-access/tools",
		`{"name":"procy_x","kind":"http","client_ids":["c1"],"http":{"port":80,"path_prefixes":["/"]}}`).Code, "a reserved name")
	var def map[string]any
	f.data(t, f.do(t, "root", http.MethodGet, "/agent-access/tools/"+tl.ID+"/definition", ""), http.StatusOK, &def)
	assert.Equal(t, "api", def["name"])

	code, out = f.mcp(t, tok.Token, "tools/list", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Len(t, out["result"].(map[string]any)["tools"], 2)

	// c2: runs at once (the test device has no connection, so the request fails, and is recorded)
	code, out = f.mcp(t, tok.Token, "tools/call", map[string]any{"name": "api", "arguments": map[string]any{"device": "Random Rport Client (c2)", "path": "/status/x"}})
	require.Equal(t, http.StatusOK, code, out)
	res := out["result"].(map[string]any)
	assert.Equal(t, true, res["isError"])
	assert.Contains(t, res["content"].([]any)[0].(map[string]any)["text"], "The request failed")

	// c1 needs approved access requests: the agent asks for a window, a person approves it
	f.turnOn(t)
	code, out = f.mcp(t, tok.Token, "tools/call", map[string]any{"name": "api", "arguments": map[string]any{"device": "Random Rport Client (c1)", "path": "/status/x"}})
	require.Equal(t, http.StatusOK, code, out)
	res = out["result"].(map[string]any)
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	assert.Contains(t, text, "needs a person's approval")
	reqID := res["_meta"].(map[string]any)["sh.procy/call"].(map[string]any)["access_request_id"].(string)
	var view accessrequests.View
	f.data(t, f.do(t, "approver", http.MethodGet, "/access-requests/"+reqID, ""), http.StatusOK, &view)
	assert.Equal(t, "agent:ops", view.RequestedBy)
	assert.Equal(t, agentaccess.WindowApprovalMinutes, view.Minutes)
	f.approve(t, reqID)
	code, out = f.mcp(t, tok.Token, "tools/call", map[string]any{"name": "api", "arguments": map[string]any{"device": "Random Rport Client (c1)", "path": "/status/x"}})
	require.Equal(t, http.StatusOK, code, out)
	text = out["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	assert.Contains(t, text, "The request failed", "approved: it ran")

	var calls []agentaccess.Call
	f.data(t, f.do(t, "root", http.MethodGet, "/agent-access/calls?agent_id="+ag.ID, ""), http.StatusOK, &calls)
	require.NotEmpty(t, calls)
	assert.Equal(t, "ops", calls[0].AgentName)
	assert.Equal(t, "api", calls[0].ToolName)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "root", http.MethodGet, "/agent-access/calls?limit=x", "").Code)

	apps := strings.Join(f.audit.applications(), ",")
	for _, app := range []string{agentaccess.ApplicationAgent, agentaccess.ApplicationAgentToken, agentaccess.ApplicationAgentSettings, agentaccess.ApplicationTool} {
		assert.Contains(t, apps, app)
	}

	// the switch stops all agents
	f.data(t, f.do(t, "root", http.MethodPut, "/agent-access/settings", `{"enabled":false}`), http.StatusOK, &set)
	code, _ = f.mcp(t, tok.Token, "tools/list", nil)
	assert.Equal(t, http.StatusForbidden, code)
	f.data(t, f.do(t, "approver", http.MethodGet, "/access-requests/"+reqID, ""), http.StatusOK, &view)
	assert.False(t, view.Running, "turning agent access off ends the agents' approvals")
	f.data(t, f.do(t, "root", http.MethodPut, "/agent-access/settings", `{"enabled":true}`), http.StatusOK, &set)

	// deleting the last token, or the agent, ends its access and its approvals
	code, out = f.mcp(t, tok.Token, "tools/call", map[string]any{"name": "api", "arguments": map[string]any{"device": "Random Rport Client (c1)", "path": "/status/x"}})
	require.Equal(t, http.StatusOK, code, out)
	pending := out["result"].(map[string]any)["_meta"].(map[string]any)["sh.procy/call"].(map[string]any)["access_request_id"].(string)
	assert.NotEqual(t, reqID, pending)
	assert.Equal(t, http.StatusNoContent, f.do(t, "root", http.MethodDelete, "/agent-access/agents/"+ag.ID+"/tokens/"+tok.ID, "").Code)
	code, _ = f.mcp(t, tok.Token, "tools/list", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	f.data(t, f.do(t, "approver", http.MethodGet, "/access-requests/"+pending, ""), http.StatusOK, &view)
	assert.Equal(t, accessrequests.StateCancelled, view.State, "the agent's pending request is cancelled with its last token")
	assert.Equal(t, http.StatusNoContent, f.do(t, "root", http.MethodDelete, "/agent-access/agents/"+ag.ID, "").Code)
	assert.Equal(t, http.StatusNoContent, f.do(t, "root", http.MethodDelete, "/agent-access/tools/"+tl.ID, "").Code)
}
