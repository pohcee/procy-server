package chserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/billing"
	"github.com/pohcee/procy-server/server/billing/billingtest"
	"github.com/pohcee/procy-server/share/tenant"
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
	assert.Equal(t, "agent:ops/"+ag.ID, view.RequestedBy, "the agent's name, and its id")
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
	assert.Equal(t, accessrequests.StateCancelled, view.State, "the agent's pending request ends with its last token")
	assert.Equal(t, http.StatusNoContent, f.do(t, "root", http.MethodDelete, "/agent-access/agents/"+ag.ID, "").Code)
	assert.Equal(t, http.StatusNoContent, f.do(t, "root", http.MethodDelete, "/agent-access/tools/"+tl.ID, "").Code)
}

// agentWithTool sets up agent access with an agent and a published HTTP tool on c2 that may POST (which needs
// approval), and returns the agent's token and the tool.
func agentWithTool(t *testing.T, f *accessFixture) (string, agentaccess.Tool) {
	t.Helper()
	var set agentaccess.Settings
	f.data(t, f.do(t, "root", http.MethodPut, "/agent-access/settings", `{"enabled":true}`), http.StatusOK, &set)
	var ag agentaccess.Agent
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/agents", `{"name":"ops"}`), http.StatusCreated, &ag)
	var tok agentaccess.Token
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/agents/"+ag.ID+"/tokens", `{}`), http.StatusCreated, &tok)
	var tl agentaccess.Tool
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/tools", `{"name":"api","kind":"http","client_ids":["c2"],"agent_ids":["`+
		ag.ID+`"],"http":{"port":8080,"methods":["GET","POST"],"path_prefixes":["/api/"]}}`), http.StatusCreated, &tl)
	return tok.Token, tl
}

// The approver sees the agent's call, with the exact body; editing the tool ends its calls' requests.
func TestAgentRequestDetailsAndToolEdits(t *testing.T) {
	f := newAgentFixture(t)
	token, tl := agentWithTool(t, f)
	path := "/api/items"
	post := func(body string) map[string]any {
		code, out := f.mcp(t, token, "tools/call", map[string]any{"name": "api", "arguments": map[string]any{"path": path, "method": "POST", "body": body}})
		require.Equal(t, http.StatusOK, code, out)
		return out["result"].(map[string]any)["_meta"].(map[string]any)["sh.procy/call"].(map[string]any)
	}
	id := post("{\"count\":5}\u202e")["access_request_id"].(string)

	var d agentaccess.RequestDetails
	f.data(t, f.do(t, "root", http.MethodGet, "/agent-access/requests/"+id, ""), http.StatusOK, &d)
	assert.Equal(t, "{\"count\":5}<U+202E>", d.Body)
	assert.Equal(t, "api", d.Tool)
	assert.Equal(t, "ops", d.Agent)
	assert.Equal(t, http.StatusNotFound, f.do(t, "vendor", http.MethodGet, "/agent-access/requests/"+id, "").Code, "only who may see the request")
	assert.Equal(t, http.StatusNotFound, f.do(t, "root", http.MethodGet, "/agent-access/requests/nope", "").Code)

	// the tool changes: the request for its call ends
	assert.Equal(t, http.StatusOK, f.do(t, "root", http.MethodPut, "/agent-access/tools/"+tl.ID, `{"name":"api","kind":"http","client_ids":["c2"],`+
		`"agent_ids":`+mustJSON(tl.AgentIDs)+`,"http":{"port":8080,"methods":["GET","POST"],"path_prefixes":["/api/v2/"]}}`).Code)
	var view accessrequests.View
	f.data(t, f.do(t, "root", http.MethodGet, "/access-requests/"+id, ""), http.StatusOK, &view)
	assert.Equal(t, accessrequests.StateCancelled, view.State)

	path = "/api/v2/items"
	id = post("{}")["access_request_id"].(string)
	assert.Equal(t, http.StatusNoContent, f.do(t, "root", http.MethodDelete, "/agent-access/tools/"+tl.ID, "").Code)
	f.data(t, f.do(t, "root", http.MethodGet, "/access-requests/"+id, ""), http.StatusOK, &view)
	assert.Equal(t, accessrequests.StateCancelled, view.State, "and when it is deleted")
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// A read-only organization (payment overdue) can't run an agent's tools.
func TestReadOnlyOrganizationRunsNoAgentTools(t *testing.T) {
	f := newAgentFixture(t)
	token, _ := agentWithTool(t, f)
	store := billingtest.NewMemStore()
	failed := time.Now().AddDate(0, 0, -20)
	store.Accts[string(tenant.Default)] = billing.ProviderAccount{Organization: string(tenant.Default), Provider: "stripe", CustomerID: "cus_1",
		Dunning: billing.Dunning{State: billing.DunningReadOnly, FailedAt: &failed}}
	svc, err := billing.NewService(billing.Options{Provider: stripeProviderForTests(t), Store: store, Plans: onePlan{}})
	require.NoError(t, err)
	f.al.billing = &BillingAPI{Provider: svc}
	f.al.initRouter()
	code, out := f.mcp(t, token, "tools/call", map[string]any{"name": "api", "arguments": map[string]any{"path": "/api/x"}})
	assert.Equal(t, http.StatusForbidden, code, out)
	code, out = f.mcp(t, token[:len(token)-2]+"zz", "tools/call", map[string]any{"name": "api", "arguments": map[string]any{"path": "/api/x"}})
	assert.Equal(t, http.StatusUnauthorized, code, "without a valid token, nothing about the organization: %v", out)
}

// R2: approving an agent's request needs the hash of the details the page showed; a person's request doesn't.
func TestApprovingAnAgentRequestNeedsItsDetails(t *testing.T) {
	f := newAgentFixture(t)
	token, _ := agentWithTool(t, f)
	code, out := f.mcp(t, token, "tools/call", map[string]any{"name": "api", "arguments": map[string]any{"path": "/api/items", "method": "POST", "body": "{}"}})
	require.Equal(t, http.StatusOK, code, out)
	id := out["result"].(map[string]any)["_meta"].(map[string]any)["sh.procy/call"].(map[string]any)["access_request_id"].(string)
	var d agentaccess.RequestDetails
	f.data(t, f.do(t, "root", http.MethodGet, "/agent-access/requests/"+id, ""), http.StatusOK, &d)
	require.NotEmpty(t, d.DetailsHash)

	for name, body := range map[string]string{"no hash (an older page)": "", "another hash": `{"details_hash":"` + strings.Repeat("0", 64) + `"}`} {
		w := f.do(t, "root", http.MethodPost, "/access-requests/"+id+"/approve", body)
		assert.Equal(t, http.StatusConflict, w.Code, name)
		assert.Contains(t, w.Body.String(), "details", name)
	}
	w := f.do(t, "root", http.MethodPost, "/access-requests/"+id+"/approve", `{"details_hash":"`+d.DetailsHash+`"}`)
	assert.NotEqual(t, http.StatusConflict, w.Code, "the details were shown: on to the decision (which needs a sign-in on the website)")
	assert.NotContains(t, w.Body.String(), "details", w.Body.String())
}

// A person whose login starts with agent: (from before it was reserved) is a person: their request is decided without
// an agent's details, and the view says so; a real agent's request is marked as one.
func TestAPersonWithAnAgentLikeLoginIsAPerson(t *testing.T) {
	f := newAgentFixture(t)
	token, _ := agentWithTool(t, f)
	f.turnOn(t)
	for _, login := range []string{"agent:legacy", "agent:old/0b8f5a4e-3c1d-4e7a-9a52-6f1b2c3d4e5f"} {
		_, err := f.udb.Exec(`INSERT INTO "users" VALUES (?, ?, false)`, login, login)
		require.NoError(t, err)
		_, err = f.udb.Exec(`INSERT INTO "groups" VALUES (?, 'vendors')`, login)
		require.NoError(t, err)
		// a login with a colon can't sign in with a password (basic auth): the person asks as they would on the website
		person, err := f.users.GetByUsername(f.ctx, login)
		require.NoError(t, err)
		r, err := f.al.accessRequests.Ask(f.ctx, accessrequests.Actor{User: person, SignedIn: true},
			accessrequests.Ask{ClientID: "c1", Reason: "x", Minutes: 30})
		require.NoError(t, err)
		var view accessrequests.View
		f.data(t, f.do(t, "root", http.MethodGet, "/access-requests/"+r.ID, ""), http.StatusOK, &view)
		assert.False(t, view.FromAgent, login)
		w := f.do(t, "root", http.MethodPost, "/access-requests/"+r.ID+"/approve", "")
		assert.NotEqual(t, http.StatusConflict, w.Code, "no agent's details asked of a person: %s", w.Body.String())
	}

	code, out := f.mcp(t, token, "tools/call", map[string]any{"name": "api", "arguments": map[string]any{"path": "/api/items", "method": "POST", "body": "{}"}})
	require.Equal(t, http.StatusOK, code, out)
	id := out["result"].(map[string]any)["_meta"].(map[string]any)["sh.procy/call"].(map[string]any)["access_request_id"].(string)
	var view accessrequests.View
	f.data(t, f.do(t, "root", http.MethodGet, "/access-requests/"+id, ""), http.StatusOK, &view)
	assert.True(t, view.FromAgent)
}

// An approval of a recorded terminal gives an agent nothing: once the group of c1 allows recorded terminals only, the
// window the agent was given before no longer lets its tool run, and its own request is refused.
func TestAgentsAndRecordedTerminalsOnly(t *testing.T) {
	f := newAgentFixture(t)
	var set agentaccess.Settings
	f.data(t, f.do(t, "root", http.MethodPut, "/agent-access/settings", `{"enabled":true}`), http.StatusOK, &set)
	var ag agentaccess.Agent
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/agents", `{"name":"ops"}`), http.StatusCreated, &ag)
	var tok agentaccess.Token
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/agents/"+ag.ID+"/tokens", `{}`), http.StatusCreated, &tok)
	var tl agentaccess.Tool
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/tools", `{"name":"api","kind":"http","client_ids":["c1"],"agent_ids":["`+
		ag.ID+`"],"http":{"port":8080,"path_prefixes":["/status/"]}}`), http.StatusCreated, &tl)
	f.turnOn(t)
	call := func() map[string]any {
		t.Helper()
		code, out := f.mcp(t, tok.Token, "tools/call", map[string]any{"name": "api",
			"arguments": map[string]any{"device": "Random Rport Client", "path": "/status/x"}})
		require.Equal(t, http.StatusOK, code, out)
		return out["result"].(map[string]any)
	}
	text := func(res map[string]any) string { return res["content"].([]any)[0].(map[string]any)["text"].(string) }

	res := call()
	require.Contains(t, text(res), "needs a person's approval", res)
	reqID := res["_meta"].(map[string]any)["sh.procy/call"].(map[string]any)["access_request_id"].(string)
	f.approve(t, reqID)
	assert.Contains(t, text(call()), "The request failed", "approved: it ran")

	w := f.do(t, "root", http.MethodPut, "/access-requests/policies/site",
		`{"approver_group":"site-approvers","max_minutes":120,"recorded_terminal_only":true}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	res = call()
	assert.Equal(t, true, res["isError"])
	assert.NotContains(t, text(res), "The request failed", "the window approved before no longer counts")
	assert.Contains(t, text(res), "recorded terminal in the browser only", "and the agent's new request is refused")

	var view accessrequests.View
	f.data(t, f.do(t, "approver", http.MethodGet, "/access-requests/"+reqID, ""), http.StatusOK, &view)
	until, ok, err := f.al.accessRequests.ApprovedUntil(f.ctx, accessrequests.Target{Username: view.RequestedBy, ClientID: "c1"})
	require.NoError(t, err)
	assert.False(t, ok, "nor any other feature: %v", until)
}

// Agents and tunnels: an agent reaches a device only through a tool an administrator published for named devices (a
// script, or HTTP to one service on the device), never a tunnel, so none of its exits can be opened or named to it.
// A tool can't be of another kind, nor name a device that isn't one, and an agent's list is its tools only.
func TestAgentsHaveNoTunnels(t *testing.T) {
	f := newAgentFixture(t)
	token, _ := agentWithTool(t, f)
	for _, kind := range []string{"tunnel", "door", "port"} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "root", http.MethodPost, "/agent-access/tools",
			`{"name":"x","kind":"`+kind+`","client_ids":["c2"],"http":{"port":80,"path_prefixes":["/"]}}`).Code, kind)
	}
	code, out := f.mcp(t, token, "tools/list", nil)
	require.Equal(t, http.StatusOK, code, out)
	var names []string
	for _, tl := range out["result"].(map[string]any)["tools"].([]any) {
		names = append(names, tl.(map[string]any)["name"].(string))
	}
	assert.ElementsMatch(t, []string{"api", agentaccess.CallStatusTool}, names)
	for _, method := range []string{"resources/list", "prompts/list"} {
		_, out = f.mcp(t, token, method, nil)
		if res, ok := out["result"].(map[string]any); ok {
			for _, v := range res {
				assert.Empty(t, v, method)
			}
		}
	}
}

// The administrators' changes of agents, their tokens and tools count as a platform operator's when an operator makes
// them (wrapOperatorActing), so they are told like a service account's token; when it can't be told whether the user
// is an operator, the change isn't made. Reading changes nothing and isn't held back.
func TestAgentChangesAreToldOfAnActingOperator(t *testing.T) {
	f := newAgentFixture(t)
	var ag agentaccess.Agent
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/agents", `{"name":"ops"}`), http.StatusCreated, &ag)
	var tl agentaccess.Tool
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/tools", `{"name":"api","kind":"http","client_ids":["c2"],"agent_ids":["`+
		ag.ID+`"],"http":{"port":8080,"path_prefixes":["/"]}}`), http.StatusCreated, &tl)
	var tok agentaccess.Token
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/agents/"+ag.ID+"/tokens", `{}`), http.StatusCreated, &tok)

	f.al.operatorAccess = &operatorAccess{backend: marksBackend{err: errors.New("db down")}}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, "/agent-access/settings", `{"enabled":true}`},
		{http.MethodPost, "/agent-access/agents", `{"name":"other"}`},
		{http.MethodPut, "/agent-access/agents/" + ag.ID, `{"name":"ops","enabled":false}`},
		{http.MethodDelete, "/agent-access/agents/" + ag.ID, ``},
		{http.MethodPost, "/agent-access/agents/" + ag.ID + "/tokens", `{}`},
		{http.MethodDelete, "/agent-access/agents/" + ag.ID + "/tokens/" + tok.ID, ``},
		{http.MethodPost, "/agent-access/tools", `{"name":"x","kind":"http","client_ids":["c2"],"http":{"port":80,"path_prefixes":["/"]}}`},
		{http.MethodPut, "/agent-access/tools/" + tl.ID, `{"name":"api","kind":"http","client_ids":["c2"],"http":{"port":80,"path_prefixes":["/"]}}`},
		{http.MethodDelete, "/agent-access/tools/" + tl.ID, ``},
	} {
		assert.Equal(t, http.StatusInternalServerError, f.do(t, "root", c.method, c.path, c.body).Code, c.method+" "+c.path)
	}
	for _, path := range []string{"/agent-access/settings", "/agent-access/agents", "/agent-access/agents/" + ag.ID + "/tokens", "/agent-access/tools"} {
		assert.Equal(t, http.StatusOK, f.do(t, "root", http.MethodGet, path, "").Code, path)
	}
	var toks []map[string]any
	f.data(t, f.do(t, "root", http.MethodGet, "/agent-access/agents/"+ag.ID+"/tokens", ""), http.StatusOK, &toks)
	assert.Len(t, toks, 1, "nothing changed")
}

// The status reports agent access only where it is served, so the UI asks for its pages only then.
func TestAgentAccessCapability(t *testing.T) {
	assert.False(t, newAccessFixture(t).al.statusCapabilities().AgentAccess)
	assert.True(t, newAgentFixture(t).al.statusCapabilities().AgentAccess)
}

// Turning agent access off answers an error when the agents' approvals couldn't all be ended, and saying it again ends
// them (L4).
func TestTurningAgentAccessOffEndsTheApprovalsOrSaysSo(t *testing.T) {
	f := newAgentFixture(t)
	var set agentaccess.Settings
	f.data(t, f.do(t, "root", http.MethodPut, "/agent-access/settings", `{"enabled":true}`), http.StatusOK, &set)
	var ag agentaccess.Agent
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/agents", `{"name":"ops"}`), http.StatusCreated, &ag)
	var tok agentaccess.Token
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/agents/"+ag.ID+"/tokens", `{}`), http.StatusCreated, &tok)
	var tl agentaccess.Tool
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/tools", `{"name":"api","kind":"http","client_ids":["c1"],"agent_ids":["`+
		ag.ID+`"],"http":{"port":8080,"path_prefixes":["/status/"]}}`), http.StatusCreated, &tl)
	f.turnOn(t)
	_, out := f.mcp(t, tok.Token, "tools/call", map[string]any{"name": "api",
		"arguments": map[string]any{"device": "Random Rport Client", "path": "/status/x"}})
	reqID := out["result"].(map[string]any)["_meta"].(map[string]any)["sh.procy/call"].(map[string]any)["access_request_id"].(string)
	f.approve(t, reqID)

	_, err := f.db.Exec("ALTER TABLE access_requests RENAME TO access_requests_away")
	require.NoError(t, err)
	w := f.do(t, "root", http.MethodPut, "/agent-access/settings", `{"enabled":false}`)
	assert.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "Agent access is off")
	f.data(t, f.do(t, "root", http.MethodGet, "/agent-access/settings", ""), http.StatusOK, &set)
	assert.False(t, set.Enabled, "off all the same")
	_, err = f.db.Exec("ALTER TABLE access_requests_away RENAME TO access_requests")
	require.NoError(t, err)

	f.data(t, f.do(t, "root", http.MethodPut, "/agent-access/settings", `{"enabled":false}`), http.StatusOK, &set)
	var view accessrequests.View
	f.data(t, f.do(t, "approver", http.MethodGet, "/access-requests/"+reqID, ""), http.StatusOK, &view)
	assert.False(t, view.Running, "said again: ended")
}

// While a node of an earlier release runs, agent access can't be turned on, nor agents, tokens or tools made or
// changed (their notices and approvals need every node); turning it off always works (L3).
func TestAgentAccessWaitsForEveryNode(t *testing.T) {
	f := newAgentFixture(t)
	var ag agentaccess.Agent
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/agents", `{"name":"ops"}`), http.StatusCreated, &ag)
	var tl agentaccess.Tool
	f.data(t, f.do(t, "root", http.MethodPost, "/agent-access/tools", `{"name":"api","kind":"http","client_ids":["c2"],"agent_ids":["`+
		ag.ID+`"],"http":{"port":8080,"path_prefixes":["/"]}}`), http.StatusCreated, &tl)
	f.al.accessRequestsVersionCheck = fakeNodes{updating: true}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, "/agent-access/settings", `{"enabled":true}`},
		{http.MethodPost, "/agent-access/agents", `{"name":"other"}`},
		{http.MethodPost, "/agent-access/agents/" + ag.ID + "/tokens", `{}`},
		{http.MethodPost, "/agent-access/tools", `{"name":"x","kind":"http","client_ids":["c2"],"http":{"port":80,"path_prefixes":["/"]}}`},
		{http.MethodPut, "/agent-access/tools/" + tl.ID, `{"name":"api","kind":"http","client_ids":["c2"],"http":{"port":80,"path_prefixes":["/"]}}`},
	} {
		w := f.do(t, "root", c.method, c.path, c.body)
		assert.Equal(t, http.StatusConflict, w.Code, c.method+" "+c.path)
		assert.Contains(t, w.Body.String(), "earlier release", c.path)
	}
	assert.Equal(t, http.StatusOK, f.do(t, "root", http.MethodPut, "/agent-access/settings", `{"enabled":false}`).Code)
	assert.Equal(t, http.StatusNoContent, f.do(t, "root", http.MethodDelete, "/agent-access/tools/"+tl.ID, "").Code)
	assert.Equal(t, http.StatusNoContent, f.do(t, "root", http.MethodDelete, "/agent-access/agents/"+ag.ID, "").Code)
}
