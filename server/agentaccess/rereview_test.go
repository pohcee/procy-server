package agentaccess_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	aa "github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/tenant"
)

// The re-review's findings: R1 (the approver sees the whole call), R2 (no approval without the details), R3 (agent
// text is bounded), and the low ones.

func longParams(n int) []aa.Param {
	out := []aa.Param{{Name: "service", Type: aa.ParamString, Required: true, Pattern: "[a-z0-9-]+"},
		{Name: "token", Type: aa.ParamString, Sensitive: true}}
	for i := range n {
		out = append(out, aa.Param{Name: fmt.Sprintf("note%d", i), Type: aa.ParamString, MaxLength: aa.MaxStringLength})
	}
	return out
}

func argOf(d *aa.RequestDetails, name string) *aa.RequestArg {
	for i := range d.Args {
		if d.Args[i].Name == name {
			return &d.Args[i]
		}
	}
	return nil
}

// R1: every argument is shown whole (in Visible form), hidden ones by their length; the email says it is shortened.
func TestApproversSeeEveryArgumentWhole(t *testing.T) {
	f := newFixture(t)
	ops, _ := f.agent(f.a, "ops")
	f.script(f.a, "restart", aa.ApprovalAlways, longParams(5), ops.Agent.ID)
	note := strings.Repeat("a", 280) + "<U+202E>\u202eend"
	res, err := f.svc.Call(f.a, ops, "restart", args("device", "db-1", "service", "nginx", "token", "s3cret-value",
		"note0", note, "note1", "left\u202eright"), aa.CallMeta{})
	require.NoError(t, err)
	require.Equal(t, "waiting_for_approval", res.Structured["status"], res.Text)
	d, err := f.svc.RequestDetails(f.a, res.Structured["access_request_id"].(string))
	require.NoError(t, err)
	got := argOf(d, "note0")
	require.NotNil(t, got)
	assert.Equal(t, strings.Repeat("a", 280)+"<U+003C>U+202E><U+202E>end", got.Value, "whole, and unambiguous")
	assert.Equal(t, "nginx", argOf(d, "service").Value)
	tok := argOf(d, "token")
	require.NotNil(t, tok)
	assert.True(t, tok.Hidden)
	assert.Empty(t, tok.Value)
	assert.Equal(t, len("s3cret-value"), tok.Characters, "a hidden value shows its length")
	b, _ := json.Marshal(d)
	assert.NotContains(t, string(b), "s3cret-value")

	reason := f.approval.asked[0].Reason
	assert.Contains(t, reason, "shortened")
	assert.Contains(t, reason, "note1=left<U+202E>right", "the sentence can't be turned around")
	assert.NotContains(t, reason, "\u202e")
	assert.Contains(t, reason, "The request's page shows the whole call")

	// more than 16 KB in all: refused, with the reason
	big := strings.Repeat("b", aa.MaxStringLength)
	res, err = f.svc.Call(f.a, ops, "restart", args("device", "db-1", "service", "nginx", "note0", big, "note1", big,
		"note2", big, "note3", big, "note4", "c"), aa.CallMeta{})
	require.NoError(t, err)
	assert.Equal(t, "invalid", res.Structured["status"], res.Text)
	assert.Contains(t, res.Text, "16 KB")
	assert.Equal(t, 1, f.approval.askedCount())
}

// R1: an HTTP call's path is shown whole; path and body together are at most 16 KB.
func TestApproversSeeTheWholePath(t *testing.T) {
	f := newFixture(t)
	ops, _ := f.agent(f.a, "ops")
	f.httpTool(f.a, "api", aa.HTTPSpec{Host: "127.0.0.1", Port: 8080, Methods: []string{"GET", "POST"}, PathPrefixes: []string{"/api/"}}, ops.Agent.ID)
	path := "/api/" + strings.Repeat("p", 1500)
	res, err := f.svc.Call(f.a, ops, "api", args("path", path, "method", "POST", "body", "{}"), aa.CallMeta{})
	require.NoError(t, err)
	require.Equal(t, "waiting_for_approval", res.Structured["status"], res.Text)
	d, err := f.svc.RequestDetails(f.a, res.Structured["access_request_id"].(string))
	require.NoError(t, err)
	require.NotNil(t, argOf(d, "path"))
	assert.Equal(t, path, argOf(d, "path").Value)
	assert.Equal(t, "POST", argOf(d, "method").Value)
	assert.Equal(t, "{}", d.Body)

	res, err = f.svc.Call(f.a, ops, "api", args("path", "/api/"+strings.Repeat("q", 2000), "method", "POST",
		"body", strings.Repeat("x", aa.MaxApprovedCall-1000)), aa.CallMeta{})
	require.NoError(t, err)
	assert.Equal(t, "invalid", res.Structured["status"], res.Text)
	assert.Contains(t, res.Text, "16 KB")
}

// R2: approving an agent's request needs the hash of the details shown; a missing or different one is refused.
func TestApprovalNeedsTheDetailsShown(t *testing.T) {
	f := newFixture(t)
	ops, _ := f.agent(f.a, "ops")
	f.script(f.a, "restart", aa.ApprovalAlways, serviceParam(), ops.Agent.ID)
	id := approveRestartPending(t, f, ops)
	d, err := f.svc.RequestDetails(f.a, id)
	require.NoError(t, err)
	require.NotEmpty(t, d.DetailsHash)

	assert.ErrorIs(t, f.svc.CheckApproval(f.a, id, ""), aa.ErrDetailsNotShown)
	assert.ErrorIs(t, f.svc.CheckApproval(f.a, id, strings.Repeat("0", 64)), aa.ErrDetailsChanged)
	assert.NoError(t, f.svc.CheckApproval(f.a, id, d.DetailsHash))
	assert.ErrorIs(t, f.svc.CheckApproval(f.b, id, d.DetailsHash), aa.ErrDetailsMissing, "another organization's")
	assert.ErrorIs(t, f.svc.CheckApproval(f.a, "nope", d.DetailsHash), aa.ErrDetailsMissing)

	// denied: the details go at once, and nothing can be approved with them
	f.approval.decide(id, ar.StateDenied, "")
	f.svc.ClearRequestDetails(f.a, id)
	d2, err := f.svc.RequestDetails(f.a, id)
	require.NoError(t, err)
	assert.True(t, d2.Cleared)
	assert.Empty(t, d2.Args)
	assert.ErrorIs(t, f.svc.CheckApproval(f.a, id, d.DetailsHash), aa.ErrDetailsMissing)
}

func approveRestartPending(t *testing.T, f *fixture, p *aa.Principal) string {
	t.Helper()
	res, err := f.svc.Call(f.a, p, "restart", args("device", "db-1", "service", "nginx", "token", "s3cret-value"), aa.CallMeta{})
	require.NoError(t, err)
	require.Equal(t, "waiting_for_approval", res.Structured["status"], res.Text)
	return res.Structured["access_request_id"].(string)
}

// Low: details are cleared soon after a request is denied, canceled or expired (the sweep), not a day later.
func TestDetailsGoWhenTheRequestEnds(t *testing.T) {
	f := newFixture(t)
	ops, _ := f.agent(f.a, "ops")
	f.script(f.a, "restart", aa.ApprovalAlways, serviceParam(), ops.Agent.ID)
	id := approveRestartPending(t, f, ops)
	require.NoError(t, f.svc.Sweep(f.a))
	d, err := f.svc.RequestDetails(f.a, id)
	require.NoError(t, err)
	assert.False(t, d.Cleared, "kept while it waits")

	f.approval.decide(id, ar.StateDenied, "")
	require.NoError(t, f.svc.Sweep(f.a))
	d, err = f.svc.RequestDetails(f.a, id)
	require.NoError(t, err)
	assert.True(t, d.Cleared)
	assert.Empty(t, d.Args)
}

func refusedEvents(f *fixture) []aa.AuditEvent {
	var out []aa.AuditEvent
	for _, e := range f.audit.all() {
		if e.Action == aa.ActionRefused {
			out = append(out, e)
		}
	}
	return out
}

// R3: agent-chosen text is cut in refusals and the audit log, and doesn't split refusals that collapse.
func TestAgentTextIsBounded(t *testing.T) {
	f := newFixture(t)
	ops, _ := f.agent(f.a, "ops")
	f.script(f.a, "restart", aa.ApprovalNever, serviceParam(), ops.Agent.ID)
	f.httpTool(f.a, "api", aa.HTTPSpec{Host: "127.0.0.1", Port: 8080, Methods: []string{"GET"}, PathPrefixes: []string{"/api/"}}, ops.Agent.ID)
	for i := range 20 {
		name := fmt.Sprintf("%d%s", i, strings.Repeat("n", 10<<10))
		for _, tool := range []string{"restart", "api"} {
			res, err := f.svc.Call(f.a, ops, tool, args("device", "db-1", "service", "nginx", name, "x"), aa.CallMeta{})
			require.NoError(t, err)
			assert.Equal(t, "invalid", res.Structured["status"])
			assert.Less(t, len(res.Text), 300, res.Text)
		}
	}
	got := refusedEvents(f)
	require.Len(t, got, 2, "one a tool: the refusal's kind, tool and device, not the agent's words")
	for _, e := range got {
		b, _ := json.Marshal(e)
		assert.Less(t, len(b), 1000, string(b))
	}
}

// R3: the map of repeated refusals is capped; past it, refusals are counted in one entry, not lost.
func TestRefusalsPastTheCapAreCounted(t *testing.T) {
	f := newFixture(t)
	f.svc = aa.New(aa.Options{Store: f.store, Devices: f.devices, Dispatcher: f.device, Jobs: f.device, Library: f.lib,
		Audit: f.audit, MaxRefusals: 2})
	ops, _ := f.agent(f.a, "ops")
	for _, n := range []string{"a", "b", "c", "d"} {
		f.script(f.a, n, aa.ApprovalNever, nil, ops.Agent.ID)
		for range 3 {
			_, err := f.svc.Call(f.a, ops, n, args("device", "nope"), aa.CallMeta{})
			require.NoError(t, err)
		}
	}
	assert.Len(t, refusedEvents(f), 2, "a and b recorded; c and d counted")
	require.NoError(t, f.svc.Sweep(f.a))
	var other map[string]any
	for _, e := range refusedEvents(f) {
		if e.ID == aa.OtherRefusals {
			other = e.Response.(map[string]any)
		}
	}
	require.NotNil(t, other)
	assert.Equal(t, 6, other["count"])
}

// Low: Visible is unambiguous: a literal <U+ is escaped.
func TestVisibleEscapesItsOwnMarker(t *testing.T) {
	assert.Equal(t, "<U+003C>U+202E>", aa.Visible("<U+202E>"))
	assert.Equal(t, "<U+202E>", aa.Visible("\u202e"))
	assert.Equal(t, "a <b> <U+003C>U+", aa.Visible("a <b> <U+"))
}

// countingStore counts the writes of request counts and the token lookups.
type countingStore struct {
	aa.Store
	mu     sync.Mutex
	counts int
	tokens int
}

func (c *countingStore) CountRequest(ctx context.Context, agentID string) (int, error) {
	c.mu.Lock()
	c.counts++
	c.mu.Unlock()
	return c.Store.CountRequest(ctx, agentID)
}

func (c *countingStore) Token(ctx context.Context, id string) (*aa.Token, error) {
	c.mu.Lock()
	c.tokens++
	c.mu.Unlock()
	return c.Store.Token(ctx, id)
}

func (c *countingStore) get() (int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts, c.tokens
}

// Low: past the budget, a node answers from memory until the minute ends, without writing.
func TestBusyIsRememberedUntilTheMinuteEnds(t *testing.T) {
	f := newFixture(t)
	cs := &countingStore{Store: f.store}
	f.svc = aa.New(aa.Options{Store: cs, Devices: f.devices, Dispatcher: f.device})
	_, raw := f.agent(f.a, "ops")
	if time.Until(time.Now().Truncate(time.Minute).Add(time.Minute)) < 5*time.Second {
		time.Sleep(6 * time.Second) // not across a minute
	}
	var err error
	for err == nil {
		_, err = f.svc.Authenticate(f.a, raw)
	}
	require.ErrorIs(t, err, aa.ErrBusy)
	before, _ := cs.get()
	for range 10 {
		_, err = f.svc.Authenticate(f.a, raw)
		assert.ErrorIs(t, err, aa.ErrBusy)
	}
	after, _ := cs.get()
	assert.Equal(t, before, after, "no writes while busy")
}

// Low: an unknown token id is looked up once in a while, not at every request; a new token works at once.
func TestUnknownTokensAreRemembered(t *testing.T) {
	f := newFixture(t)
	cs := &countingStore{Store: f.store}
	f.svc = aa.New(aa.Options{Store: cs, Devices: f.devices, Dispatcher: f.device})
	tid, _ := tenant.FromContext(f.a)
	unknown, _, _, err := aa.NewToken(tid)
	require.NoError(t, err)
	for range 5 {
		_, err := f.svc.Authenticate(f.a, unknown)
		assert.ErrorIs(t, err, aa.ErrUnauthorized)
	}
	_, lookups := cs.get()
	assert.Equal(t, 1, lookups)
	_, raw := f.agent(f.a, "ops")
	_, err = f.svc.Authenticate(f.a, raw)
	assert.NoError(t, err, "a new token works at once")
	_, err = f.svc.Authenticate(f.b, unknown)
	assert.ErrorIs(t, err, aa.ErrUnauthorized)
}

// countingApprovals counts the lookups of single requests.
type countingApprovals struct {
	*fakeApprovals
	lookups int
}

func (c *countingApprovals) AgentRequest(ctx context.Context, requester, id string) (*ar.Request, error) {
	c.mu.Lock()
	c.lookups++
	c.mu.Unlock()
	return c.fakeApprovals.AgentRequest(ctx, requester, id)
}

// Low: the window check is one query of running approvals, not a lookup a request.
func TestTheWindowCheckReadsRunningApprovalsOnce(t *testing.T) {
	f := newFixture(t)
	ca := &countingApprovals{fakeApprovals: f.approval}
	f.svc = aa.New(aa.Options{Store: f.store, Devices: f.devices, Dispatcher: f.device, Jobs: f.device, Library: f.lib,
		Approvals: ca, Audit: f.audit, JobPollEvery: 5 * time.Millisecond})
	ops, _ := f.agent(f.a, "ops")
	f.script(f.a, "status", aa.ApprovalNever, nil, ops.Agent.ID)
	f.approval.required["lin1"] = true
	res, err := f.svc.Call(f.a, ops, "status", args("device", "db-1"), aa.CallMeta{})
	require.NoError(t, err)
	require.Equal(t, "waiting_for_approval", res.Structured["status"], res.Text)
	f.approval.decide(res.Structured["access_request_id"].(string), ar.StateApproved, "")
	res, err = f.svc.Call(f.a, ops, "status", args("device", "db-1"), aa.CallMeta{})
	require.NoError(t, err)
	require.False(t, res.IsError, res.Text)
	ca.mu.Lock()
	ca.lookups = 0
	ca.mu.Unlock()
	res, err = f.svc.Call(f.a, ops, "status", args("device", "db-1"), aa.CallMeta{})
	require.NoError(t, err)
	require.False(t, res.IsError, res.Text)
	ca.mu.Lock()
	defer ca.mu.Unlock()
	assert.Zero(t, ca.lookups)
}

// Low: a caller without a valid token learns nothing of the organization: the guards answer only after the token.
func TestGuardsAnswerOnlyAfterTheToken(t *testing.T) {
	f := newFixture(t)
	_, raw := f.agent(f.a, "ops")
	h := &aa.MCPHandler{Service: f.svc, Version: "test", Guard: func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(tenant.WithID(r.Context(), repotest.TenantA)))
	}))
	defer srv.Close()
	res, _ := (&mcpClient{t: t, url: srv.URL, token: "pmcp_x"}).modern("tools/list", nil, nil)
	assert.Equal(t, http.StatusUnauthorized, res.StatusCode)
	res, _ = (&mcpClient{t: t, url: srv.URL, token: raw[:len(raw)-2] + "zz"}).modern("tools/list", nil, nil)
	assert.Equal(t, http.StatusUnauthorized, res.StatusCode)
	res, _ = (&mcpClient{t: t, url: srv.URL, token: raw}).modern("tools/list", nil, nil)
	assert.Equal(t, http.StatusForbidden, res.StatusCode)
}

// R3: the MCP layer cuts an unknown tool's name.
func TestUnknownToolNameIsCut(t *testing.T) {
	f := newFixture(t)
	ops, raw := f.agent(f.a, "ops")
	f.script(f.a, "status", aa.ApprovalNever, nil, ops.Agent.ID)
	c := &mcpClient{t: t, url: newMCP(t, f, repotest.TenantA).URL, token: raw}
	name := strings.Repeat("z", 5000)
	_, out := c.modern("tools/call", map[string]any{"name": name, "arguments": map[string]any{}}, nil)
	msg, _ := out["error"].(map[string]any)["message"].(string)
	assert.Contains(t, msg, "Unknown tool")
	assert.Less(t, len(msg), 120, msg)
}
