package agentaccess_test

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	aa "github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

type mcpClient struct {
	t     *testing.T
	url   string
	token string
}

func newMCP(t *testing.T, f *fixture, tid tenant.ID) *httptest.Server {
	h := &aa.MCPHandler{Service: f.svc, Version: "test"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(tenant.WithID(r.Context(), tid)))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func modernBody(method string, params map[string]any) map[string]any {
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{
		"io.modelcontextprotocol/protocolVersion":    aa.ProtocolModern,
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
		"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "test", "version": "1"},
	}
	return map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}
}

func (c *mcpClient) post(body any, headers map[string]string) (*http.Response, map[string]any) {
	c.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, c.url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(c.t, err)
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	if len(raw) > 0 {
		require.NoError(c.t, json.Unmarshal(raw, &out), string(raw))
	}
	return res, out
}

func (c *mcpClient) modern(method string, params map[string]any, extra map[string]string) (*http.Response, map[string]any) {
	h := map[string]string{"MCP-Protocol-Version": aa.ProtocolModern, "Mcp-Method": method}
	if name, ok := params["name"].(string); ok {
		h["Mcp-Name"] = name
	}
	for k, v := range extra {
		h[k] = v
	}
	return c.post(modernBody(method, params), h)
}

func errCode(out map[string]any) float64 {
	e, _ := out["error"].(map[string]any)
	c, _ := e["code"].(float64)
	return c
}

func TestMCPModern(t *testing.T) {
	f := newFixture(t)
	ops, raw := f.agent(f.a, "ops")
	f.script(f.a, "restart", aa.ApprovalNever, serviceParam(), ops.Agent.ID)
	srv := newMCP(t, f, repotest.TenantA)
	c := &mcpClient{t: t, url: srv.URL, token: raw}

	res, out := c.modern("server/discover", nil, nil)
	require.Equal(t, 200, res.StatusCode, out)
	result := out["result"].(map[string]any)
	assert.Equal(t, "complete", result["resultType"])
	assert.Contains(t, result["supportedVersions"], aa.ProtocolModern)
	assert.Contains(t, result["instructions"], "untrusted")

	res, out = c.modern("tools/list", nil, nil)
	require.Equal(t, 200, res.StatusCode, out)
	tools := out["result"].(map[string]any)["tools"].([]any)
	require.Len(t, tools, 2)

	res, out = c.modern("tools/call", map[string]any{"name": "restart", "arguments": map[string]any{"device": "db-1", "service": "nginx"}}, nil)
	require.Equal(t, 200, res.StatusCode, out)
	result = out["result"].(map[string]any)
	assert.Equal(t, false, result["isError"])
	content := result["content"].([]any)[0].(map[string]any)
	assert.Contains(t, content["text"], "ok from device")
	assert.Equal(t, map[string]any{aa.UntrustedMeta: true}, content["_meta"])

	// a tool name in the base64 sentinel form
	res, out = c.modern("tools/call", map[string]any{"name": "restart", "arguments": map[string]any{"device": "db-1", "service": "x"}},
		map[string]string{"Mcp-Name": "=?base64?" + base64.StdEncoding.EncodeToString([]byte("restart")) + "?="})
	assert.Equal(t, 200, res.StatusCode, out)

	res, out = c.modern("tools/call", map[string]any{"name": "nope", "arguments": map[string]any{}}, nil)
	assert.Equal(t, 400, res.StatusCode)
	assert.Equal(t, float64(-32602), errCode(out))

	res, out = c.modern("tools/call", map[string]any{"name": "restart"}, map[string]string{"Mcp-Name": "other"})
	assert.Equal(t, 400, res.StatusCode)
	assert.Equal(t, float64(-32020), errCode(out), "Mcp-Name must match")
	res, out = c.modern("tools/list", nil, map[string]string{"Mcp-Method": "tools/call"})
	assert.Equal(t, 400, res.StatusCode)
	assert.Equal(t, float64(-32020), errCode(out))
	res, out = c.modern("tools/list", nil, map[string]string{"MCP-Protocol-Version": "2025-06-18"})
	assert.Equal(t, 400, res.StatusCode)
	assert.Equal(t, float64(-32020), errCode(out))

	body := modernBody("tools/list", nil)
	body["params"].(map[string]any)["_meta"].(map[string]any)["io.modelcontextprotocol/protocolVersion"] = "2099-01-01"
	res, out = c.post(body, map[string]string{"MCP-Protocol-Version": "2099-01-01", "Mcp-Method": "tools/list"})
	assert.Equal(t, 400, res.StatusCode)
	assert.Equal(t, float64(-32022), errCode(out))
	assert.Equal(t, "2099-01-01", out["error"].(map[string]any)["data"].(map[string]any)["requested"])

	res, out = c.post(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": map[string]any{}},
		map[string]string{"MCP-Protocol-Version": aa.ProtocolModern, "Mcp-Method": "tools/list"})
	assert.Equal(t, 400, res.StatusCode)
	assert.Equal(t, float64(-32602), errCode(out), "a modern request without _meta")

	res, out = c.modern("resources/list", nil, nil)
	assert.Equal(t, 404, res.StatusCode)
	assert.Equal(t, float64(-32601), errCode(out))

	res, _ = c.post(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}, nil)
	assert.Equal(t, 202, res.StatusCode)

	res, _ = c.post([]any{modernBody("ping", nil)}, nil)
	assert.Equal(t, 400, res.StatusCode, "no batches")

	for _, m := range []string{http.MethodGet, http.MethodDelete} {
		req, _ := http.NewRequest(m, srv.URL, nil)
		r, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = r.Body.Close()
		assert.Equal(t, 405, r.StatusCode)
	}

	res, _ = c.modern("tools/list", nil, map[string]string{"Origin": "https://evil.example"})
	assert.Equal(t, 403, res.StatusCode)
	res, _ = c.modern("tools/list", nil, map[string]string{"Origin": srv.URL})
	assert.Equal(t, 200, res.StatusCode)
	assert.Empty(t, res.Header.Get("Mcp-Session-Id"))
}

func TestMCPLegacy(t *testing.T) {
	f := newFixture(t)
	ops, raw := f.agent(f.a, "ops")
	f.script(f.a, "restart", aa.ApprovalNever, serviceParam(), ops.Agent.ID)
	c := &mcpClient{t: t, url: newMCP(t, f, repotest.TenantA).URL, token: raw}

	res, out := c.post(map[string]any{"jsonrpc": "2.0", "id": "a", "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "x", "version": "1"}}}, nil)
	require.Equal(t, 200, res.StatusCode, out)
	result := out["result"].(map[string]any)
	assert.Equal(t, "2025-06-18", result["protocolVersion"])
	assert.Equal(t, "procy", result["serverInfo"].(map[string]any)["name"])
	assert.Nil(t, result["resultType"])
	assert.Empty(t, res.Header.Get("Mcp-Session-Id"))

	res, out = c.post(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "initialize", "params": map[string]any{"protocolVersion": "2024-11-05"}}, nil)
	require.Equal(t, 200, res.StatusCode)
	assert.Equal(t, "2025-11-25", out["result"].(map[string]any)["protocolVersion"], "the newest legacy version")

	res, out = c.post(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/list"}, map[string]string{"MCP-Protocol-Version": "2025-06-18"})
	require.Equal(t, 200, res.StatusCode)
	assert.Len(t, out["result"].(map[string]any)["tools"], 2)

	res, out = c.post(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call",
		"params": map[string]any{"name": "restart", "arguments": map[string]any{"device": "db-1", "service": "nginx"}}}, nil)
	require.Equal(t, 200, res.StatusCode, "no header: 2025-03-26")
	assert.Equal(t, false, out["result"].(map[string]any)["isError"])

	res, out = c.post(map[string]any{"jsonrpc": "2.0", "id": 5, "method": "tools/call", "params": map[string]any{"name": "nope"}}, nil)
	assert.Equal(t, 200, res.StatusCode)
	assert.Equal(t, float64(-32602), errCode(out))

	res, out = c.post(map[string]any{"jsonrpc": "2.0", "id": 6, "method": "tools/list"}, map[string]string{"MCP-Protocol-Version": "1999-01-01"})
	assert.Equal(t, 400, res.StatusCode)
	assert.Equal(t, float64(-32022), errCode(out))
}

func TestMCPAuth(t *testing.T) {
	f := newFixture(t)
	_, raw := f.agent(f.a, "ops")
	srv := newMCP(t, f, repotest.TenantA)
	for name, tok := range map[string]string{"none": "", "garbage": "abc", "wrong secret": raw[:len(raw)-2] + "zz"} {
		c := &mcpClient{t: t, url: srv.URL, token: tok}
		res, _ := c.modern("tools/list", nil, nil)
		assert.Equal(t, 401, res.StatusCode, name)
		assert.Contains(t, res.Header.Get("WWW-Authenticate"), `Bearer realm="procy"`, name)
	}
	// a token of organization a on organization b's endpoint
	f.on(f.b, true)
	c := &mcpClient{t: t, url: newMCP(t, f, repotest.TenantB).URL, token: raw}
	res, _ := c.modern("tools/list", nil, nil)
	assert.Equal(t, 401, res.StatusCode)

	f.on(f.a, false)
	c = &mcpClient{t: t, url: srv.URL, token: raw}
	res, out := c.modern("tools/list", nil, nil)
	assert.Equal(t, 403, res.StatusCode)
	assert.Contains(t, out["error"].(map[string]any)["message"], "turned off")

	// past the agent's budget: 429
	f.on(f.a, true)
	for range aa.RequestsPerMinute {
		_, _ = f.svc.Authenticate(f.a, raw)
	}
	res, _ = c.modern("tools/list", nil, nil)
	assert.Equal(t, 429, res.StatusCode)
	assert.Equal(t, "60", res.Header.Get("Retry-After"))
}

func TestMCPSSEKeepsAliveAndCancels(t *testing.T) {
	old := aa.KeepAliveEvery
	aa.KeepAliveEvery = 20 * time.Millisecond
	t.Cleanup(func() { aa.KeepAliveEvery = old })
	f := newFixture(t)
	f.device.finish = nil
	ops, raw := f.agent(f.a, "ops")
	f.script(f.a, "slow", aa.ApprovalNever, nil, ops.Agent.ID)
	srv := newMCP(t, f, repotest.TenantA)

	b, _ := json.Marshal(modernBody("tools/call", map[string]any{"name": "slow", "arguments": map[string]any{"device": "db-1"}}))
	req, _ := http.NewRequest(http.MethodPost, srv.URL, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+raw)
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", aa.ProtocolModern)
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", "slow")
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	assert.Equal(t, "text/event-stream", res.Header.Get("Content-Type"))
	assert.Equal(t, "no", res.Header.Get("X-Accel-Buffering"))
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, ":\n", line, "a keep-alive comment while the script runs")
	_ = res.Body.Close() // the agent goes away
	require.Eventually(t, func() bool {
		calls, _ := f.store.ListCalls(f.a, aa.CallFilter{})
		return len(calls) == 1 && calls[0].State == aa.CallCancelled
	}, 5*time.Second, 10*time.Millisecond)

	// a call that ends: the response is the last event
	f.device.mu.Lock()
	f.device.finish = func(j *models.Job) { j.Status = models.JobStatusSuccessful }
	f.device.mu.Unlock()
	req, _ = http.NewRequest(http.MethodPost, srv.URL, bytes.NewReader(b))
	req.Header = res.Request.Header.Clone()
	res, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	all, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	s := string(all)
	require.True(t, strings.HasPrefix(s[strings.LastIndex(s, "event: message"):], "event: message\ndata: {"), s)
	assert.Contains(t, s, `"isError":false`)
}
