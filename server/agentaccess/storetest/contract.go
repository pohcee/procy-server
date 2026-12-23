// Package storetest checks an agentaccess.Store: the SQLite store and the Postgres store run the same contract.
package storetest

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	aa "github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/repotest"
)

// Repos is a store under test and a way to move its clock forward.
type Repos struct {
	Store   aa.Store
	Advance func(d time.Duration)
}

var (
	mu  sync.Mutex
	seq int
)

func id(prefix string) string {
	mu.Lock()
	defer mu.Unlock()
	seq++
	return fmt.Sprintf("%s%d-%d", prefix, time.Now().UnixNano(), seq)
}

func agent(ctx context.Context, t *testing.T, s aa.Store, name string) *aa.Agent {
	t.Helper()
	a := &aa.Agent{ID: id("a"), Name: name, Enabled: true, CreatedBy: "admin"}
	require.NoError(t, a.Validate())
	require.NoError(t, s.CreateAgent(ctx, a))
	return a
}

func tool(ctx context.Context, t *testing.T, s aa.Store, name string, agents ...string) *aa.Tool {
	t.Helper()
	tl := &aa.Tool{ID: id("t"), Name: name, Kind: aa.KindHTTP, Enabled: true, ClientIDs: []string{"c1"}, AgentIDs: agents,
		HTTP: &aa.HTTPSpec{Port: 8080, PathPrefixes: []string{"/api/"}}, CreatedBy: "admin"}
	require.NoError(t, tl.Validate())
	require.NoError(t, s.CreateTool(ctx, tl))
	return tl
}

// sameID creates in ctx's organization an agent with x's id.
func sameID(ctx context.Context, t *testing.T, s aa.Store, x *aa.Agent) {
	t.Helper()
	y := *x
	require.NoError(t, s.CreateAgent(ctx, &y))
}

func call(a *aa.Agent, toolID, state string) *aa.Call {
	return &aa.Call{ID: id("c"), AgentID: a.ID, ToolID: toolID, ToolVersion: 1, ClientID: "c1", Fingerprint: "fp",
		State: state, Params: map[string]any{"x": "y"}}
}

// Contract checks the store of newRepos.
func Contract(t *testing.T, newRepos func(t *testing.T) Repos) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)

	t.Run("RequiresTenant", func(t *testing.T) {
		s := newRepos(t).Store
		ctx := context.Background()
		_, err := s.Settings(ctx)
		assert.Error(t, err)
		_, err = s.Agents(ctx)
		assert.Error(t, err)
		assert.Error(t, s.BeginCall(ctx, &aa.Call{ID: "x"}, aa.Agent{ID: "a", RatePerMinute: 1, MaxConcurrent: 1}))
	})

	t.Run("SettingsOffByDefault", func(t *testing.T) {
		s := newRepos(t).Store
		got, err := s.Settings(a)
		require.NoError(t, err)
		assert.False(t, got.Enabled)
		_, err = s.SetSettings(a, true, "admin")
		require.NoError(t, err)
		got, err = s.Settings(a)
		require.NoError(t, err)
		assert.True(t, got.Enabled)
		assert.Equal(t, "admin", got.UpdatedBy)
		other, err := s.Settings(b)
		require.NoError(t, err)
		assert.False(t, other.Enabled, "another organization's switch")
		_, err = s.SetSettings(a, false, "admin2")
		require.NoError(t, err)
		got, _ = s.Settings(a)
		assert.False(t, got.Enabled)
	})

	t.Run("Agents", func(t *testing.T) {
		s := newRepos(t).Store
		x := agent(a, t, s, "ops")
		dup := &aa.Agent{ID: id("a"), Name: "ops", RatePerMinute: 1, MaxConcurrent: 1, CreatedBy: "admin"}
		assert.ErrorIs(t, s.CreateAgent(a, dup), aa.ErrExists)
		agent(b, t, s, "ops") // the same name in another organization
		got, err := s.Agent(a, x.ID)
		require.NoError(t, err)
		assert.Equal(t, "ops", got.Name)
		assert.Equal(t, aa.DefaultRatePerMinute, got.RatePerMinute)
		_, err = s.Agent(b, x.ID)
		assert.ErrorIs(t, err, aa.ErrNotFound, "another organization's agent")

		got.Enabled, got.Description, got.MaxConcurrent, got.UpdatedBy = false, "d", 5, "admin2"
		got.Name = "renamed"
		require.NoError(t, s.UpdateAgent(a, got))
		got, err = s.Agent(a, x.ID)
		require.NoError(t, err)
		assert.False(t, got.Enabled)
		assert.Equal(t, 5, got.MaxConcurrent)
		assert.Equal(t, "ops", got.Name, "the name doesn't change")
		assert.ErrorIs(t, s.UpdateAgent(b, got), aa.ErrNotFound)

		tok := &aa.Token{ID: "tok123456789", AgentID: x.ID, Name: "laptop", Hash: aa.HashSecret("s"), CreatedBy: "admin"}
		require.NoError(t, s.CreateToken(a, tok))
		_, err = s.Token(b, tok.ID)
		assert.ErrorIs(t, err, aa.ErrNotFound, "another organization's token")
		list, err := s.Tokens(a, x.ID)
		require.NoError(t, err)
		require.Len(t, list, 1)
		require.NoError(t, s.TouchToken(a, tok.ID))
		got2, err := s.Token(a, tok.ID)
		require.NoError(t, err)
		assert.NotNil(t, got2.LastUsedAt)

		assert.ErrorIs(t, s.DeleteAgent(b, x.ID), aa.ErrNotFound)
		require.NoError(t, s.DeleteAgent(a, x.ID))
		_, err = s.Token(a, tok.ID)
		assert.ErrorIs(t, err, aa.ErrNotFound, "the agent's tokens go with it")
		list2, _ := s.Agents(a)
		assert.Empty(t, list2)
	})

	t.Run("TokenNeedsItsAgent", func(t *testing.T) {
		s := newRepos(t).Store
		x := agent(a, t, s, "ops")
		assert.ErrorIs(t, s.CreateToken(b, &aa.Token{ID: "tok000000001", AgentID: x.ID, Hash: "h", CreatedBy: "admin"}), aa.ErrNotFound)
		_, err := s.Token(b, "tok000000001")
		assert.ErrorIs(t, err, aa.ErrNotFound, "no token for another organization's agent")
		require.NoError(t, s.CreateToken(a, &aa.Token{ID: "tok000000002", AgentID: x.ID, Hash: "h", CreatedBy: "admin"}))
		assert.ErrorIs(t, s.DeleteToken(a, "other", "tok000000002"), aa.ErrNotFound)
		require.NoError(t, s.DeleteToken(a, x.ID, "tok000000002"))
	})

	t.Run("Tools", func(t *testing.T) {
		s := newRepos(t).Store
		x := agent(a, t, s, "ops")
		tl := tool(a, t, s, "status", x.ID)
		assert.Equal(t, 1, tl.Version)
		dup := *tl
		dup.ID = id("t")
		assert.ErrorIs(t, s.CreateTool(a, &dup), aa.ErrExists)
		got, err := s.Tool(a, tl.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{x.ID}, got.AgentIDs)
		assert.Equal(t, []string{"/api/"}, got.HTTP.PathPrefixes)
		_, err = s.Tool(b, tl.ID)
		assert.ErrorIs(t, err, aa.ErrNotFound)
		got.HTTP.Methods = []string{"GET", "POST"}
		got.UpdatedBy = "admin2"
		require.NoError(t, s.UpdateTool(a, got))
		assert.Equal(t, 2, got.Version, "each change is a new version")
		again, err := s.Tool(a, tl.ID)
		require.NoError(t, err)
		assert.Equal(t, 2, again.Version)
		assert.Equal(t, []string{"GET", "POST"}, again.HTTP.Methods)
		list, err := s.Tools(b)
		require.NoError(t, err)
		assert.Empty(t, list)
		assert.ErrorIs(t, s.DeleteTool(b, tl.ID), aa.ErrNotFound)
		require.NoError(t, s.DeleteTool(a, tl.ID))
	})

	t.Run("ConcurrencyLimit", func(t *testing.T) {
		r := newRepos(t)
		s := r.Store
		x := agent(a, t, s, "ops")
		x.MaxConcurrent = 2
		c1, c2 := call(x, "t", aa.CallRunning), call(x, "t", aa.CallRunning)
		require.NoError(t, s.BeginCall(a, c1, *x))
		require.NoError(t, s.BeginCall(a, c2, *x))
		assert.ErrorIs(t, s.BeginCall(a, call(x, "t", aa.CallRunning), *x), aa.ErrLimit)
		require.NoError(t, s.BeginCall(a, call(x, "t", aa.CallWaiting), *x), "a waiting call doesn't run")
		require.NoError(t, s.FinishCall(a, c1.ID, aa.CallDone, aa.Outcome{HTTPStatus: 200}, "ok"))
		require.NoError(t, s.BeginCall(a, call(x, "t", aa.CallRunning), *x))
		// a call needs its agent in the organization
		assert.ErrorIs(t, s.BeginCall(b, call(x, "t", aa.CallRunning), *x), aa.ErrNotFound)
		// another organization's agent of the same id has its own count
		sameID(b, t, s, x)
		require.NoError(t, s.BeginCall(b, call(x, "t", aa.CallRunning), *x))
		// calls whose node stopped saying it's alive stop counting
		r.Advance(aa.RunningStale + time.Second)
		require.NoError(t, s.BeginCall(a, call(x, "t", aa.CallRunning), *x))
		// a heartbeat keeps a call counted
		require.NoError(t, s.Heartbeat(a, []string{c2.ID}))
		got, err := s.Call(a, c2.ID)
		require.NoError(t, err)
		assert.Equal(t, aa.CallRunning, got.State)
	})

	t.Run("RateLimit", func(t *testing.T) {
		r := newRepos(t)
		s := r.Store
		x := agent(a, t, s, "ops")
		x.RatePerMinute, x.MaxConcurrent = 3, 20
		for range 3 {
			c := call(x, "t", aa.CallRunning)
			require.NoError(t, s.BeginCall(a, c, *x))
			require.NoError(t, s.FinishCall(a, c.ID, aa.CallDone, aa.Outcome{}, ""))
		}
		assert.ErrorIs(t, s.BeginCall(a, call(x, "t", aa.CallRunning), *x), aa.ErrLimit)
		assert.ErrorIs(t, s.BeginCall(a, call(x, "t", aa.CallWaiting), *x), aa.ErrLimit, "waiting calls count too")
		r.Advance(61 * time.Second)
		require.NoError(t, s.BeginCall(a, call(x, "t", aa.CallRunning), *x))
	})

	t.Run("ApprovalRunsOnce", func(t *testing.T) {
		r := newRepos(t)
		s := r.Store
		x := agent(a, t, s, "ops")
		w := call(x, "t", aa.CallWaiting)
		w.Fingerprint = "fp-1"
		require.NoError(t, s.BeginCall(a, w, *x))
		assert.ErrorIs(t, s.SetCallRequest(b, w.ID, "req-1"), aa.ErrNotFound, "another organization's call")
		require.NoError(t, s.SetCallRequest(a, w.ID, "req-1"))
		got, err := s.WaitingCall(a, x.ID, "fp-1")
		require.NoError(t, err)
		assert.Equal(t, w.ID, got.ID)
		assert.Equal(t, "req-1", got.RequestID)
		assert.Equal(t, map[string]any{"x": "y"}, got.Params)
		_, err = s.WaitingCall(b, x.ID, "fp-1")
		assert.ErrorIs(t, err, aa.ErrNotFound)
		_, err = s.WaitingCall(a, x.ID, "fp-2")
		assert.ErrorIs(t, err, aa.ErrNotFound)

		started, err := s.StartWaiting(a, w.ID, *x)
		require.NoError(t, err)
		assert.Equal(t, aa.CallRunning, started.State)
		assert.NotNil(t, started.StartedAt)
		_, err = s.StartWaiting(a, w.ID, *x)
		assert.ErrorIs(t, err, aa.ErrConflict, "a call runs once")
		_, err = s.WaitingCall(a, x.ID, "fp-1")
		assert.ErrorIs(t, err, aa.ErrNotFound)
	})

	t.Run("StartWaitingKeepsTheLimit", func(t *testing.T) {
		s := newRepos(t).Store
		x := agent(a, t, s, "ops")
		x.MaxConcurrent = 1
		w := call(x, "t", aa.CallWaiting)
		require.NoError(t, s.BeginCall(a, w, *x))
		require.NoError(t, s.BeginCall(a, call(x, "t", aa.CallRunning), *x))
		_, err := s.StartWaiting(a, w.ID, *x)
		assert.ErrorIs(t, err, aa.ErrLimit)
	})

	t.Run("Sweep", func(t *testing.T) {
		r := newRepos(t)
		s := r.Store
		x := agent(a, t, s, "ops")
		x.MaxConcurrent = 5
		w := call(x, "t", aa.CallWaiting)
		require.NoError(t, s.BeginCall(a, w, *x))
		run := call(x, "t", aa.CallRunning)
		require.NoError(t, s.BeginCall(a, run, *x))
		done := call(x, "t", aa.CallRunning)
		require.NoError(t, s.BeginCall(a, done, *x))
		require.NoError(t, s.FinishCall(a, done.ID, aa.CallDone, aa.Outcome{}, "the text"))

		swept, err := s.SweepCalls(a)
		require.NoError(t, err)
		assert.Empty(t, swept)
		r.Advance(aa.StaleFailAfter + time.Second)
		swept, err = s.SweepCalls(a)
		require.NoError(t, err)
		require.Len(t, swept, 1)
		assert.Equal(t, run.ID, swept[0].ID)
		assert.Equal(t, aa.CallFailed, swept[0].State)
		r.Advance(aa.WaitingFor)
		swept, err = s.SweepCalls(b)
		require.NoError(t, err)
		assert.Empty(t, swept, "another organization's sweep")
		swept, err = s.SweepCalls(a)
		require.NoError(t, err)
		require.Len(t, swept, 1)
		assert.Equal(t, aa.CallExpired, swept[0].State)
		got, err := s.Call(a, done.ID)
		require.NoError(t, err)
		assert.Empty(t, got.Result, "results are forgotten after a day")
		assert.Equal(t, aa.CallDone, got.State)

		r.Advance(aa.CallsKeptFor)
		_, err = s.SweepCalls(a)
		require.NoError(t, err)
		_, err = s.Call(a, done.ID)
		assert.ErrorIs(t, err, aa.ErrNotFound, "calls are kept for CallsKeptFor")
	})

	t.Run("Requests", func(t *testing.T) {
		r := newRepos(t)
		s := r.Store
		x := agent(a, t, s, "ops")
		w := call(x, "t1", aa.CallWaiting)
		require.NoError(t, s.BeginCall(a, w, *x))
		add := func(ctx context.Context, id, purpose, client, toolID, callID, body string) {
			t.Helper()
			rec := &aa.AgentRequest{RequestID: id, AgentID: x.ID, Purpose: purpose, ClientID: client,
				ToolID: toolID, CallID: callID, Summary: "s", Body: body, BodyBytes: len(body), HiddenText: "token,key"}
			if purpose == aa.PurposeCall {
				rec.SetArgs([]aa.RequestArg{{Name: "service", Value: "nginx", Characters: 5}, {Name: "token", Hidden: true, Characters: 9}})
			}
			require.NoError(t, s.AddRequest(ctx, rec))
		}
		add(a, "r-call", aa.PurposeCall, "c1", "t1", w.ID, "the body")
		add(a, "r-win", aa.PurposeWindow, "c1", "", "", "")
		add(a, "r-c2", aa.PurposeWindow, "c2", "", "", "")
		add(b, "r-b", aa.PurposeWindow, "c1", "", "", "")

		got, err := s.Request(a, "r-call")
		require.NoError(t, err)
		assert.Equal(t, "the body", got.Body)
		assert.Equal(t, []aa.RequestArg{{Name: "service", Value: "nginx", Characters: 5}, {Name: "token", Hidden: true, Characters: 9}}, got.Args())
		assert.False(t, got.Cleared)
		assert.Equal(t, []string{"token", "key"}, got.Hidden())
		assert.False(t, got.CreatedAt.IsZero())
		_, err = s.Request(b, "r-call")
		assert.ErrorIs(t, err, aa.ErrNotFound, "another organization's")

		list, err := s.Requests(a, aa.RequestFilter{AgentID: x.ID, ClientID: "c1", Purpose: aa.PurposeWindow})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "r-win", list[0].RequestID)
		list, err = s.Requests(a, aa.RequestFilter{ToolID: "t1", Purpose: aa.PurposeCall})
		require.NoError(t, err)
		require.Len(t, list, 1)
		list, err = s.Requests(a, aa.RequestFilter{Holding: true})
		require.NoError(t, err)
		assert.Len(t, list, 3, "not cleared yet")

		// the body goes once the call doesn't wait
		_, err = s.SweepCalls(a)
		require.NoError(t, err)
		got, _ = s.Request(a, "r-call")
		assert.Equal(t, "the body", got.Body, "the call waits")
		require.NoError(t, s.FinishCall(a, w.ID, aa.CallDone, aa.Outcome{}, ""))
		_, err = s.SweepCalls(a)
		require.NoError(t, err)
		got, _ = s.Request(a, "r-call")
		assert.Empty(t, got.Body)
		assert.Empty(t, got.Args())
		assert.True(t, got.Cleared)
		add(a, "r-2", aa.PurposeCall, "c1", "t1", "", "another")
		require.NoError(t, s.ClearRequestDetails(a, "r-2"))
		require.NoError(t, s.ClearRequestDetails(b, "r-win"), "another organization's: nothing")
		got, _ = s.Request(a, "r-2")
		assert.Empty(t, got.Body)
		assert.Empty(t, got.Args())
		assert.True(t, got.Cleared)
		got, _ = s.Request(a, "r-win")
		assert.False(t, got.Cleared)
		list, err = s.Requests(a, aa.RequestFilter{Holding: true})
		require.NoError(t, err)
		assert.Len(t, list, 2, "r-win and r-c2")

		r.Advance(aa.RequestsLookBack + time.Second)
		list, err = s.Requests(a, aa.RequestFilter{AgentID: x.ID})
		require.NoError(t, err)
		assert.Empty(t, list, "older than RequestsLookBack")
		r.Advance(aa.CallsKeptFor)
		_, err = s.SweepCalls(a)
		require.NoError(t, err)
		_, err = s.Request(a, "r-win")
		assert.ErrorIs(t, err, aa.ErrNotFound)
		_, err = s.Request(b, "r-b")
		assert.NoError(t, err, "another organization's sweep")
	})

	t.Run("CountRequest", func(t *testing.T) {
		r := newRepos(t)
		s := r.Store
		for i := 1; i <= 3; i++ {
			n, err := s.CountRequest(a, "ag")
			require.NoError(t, err)
			assert.Equal(t, i, n)
		}
		n, err := s.CountRequest(b, "ag")
		require.NoError(t, err)
		assert.Equal(t, 1, n, "per organization")
		r.Advance(time.Minute)
		n, err = s.CountRequest(a, "ag")
		require.NoError(t, err)
		assert.Equal(t, 1, n, "a minute at a time")
	})

	t.Run("ListCalls", func(t *testing.T) {
		s := newRepos(t).Store
		x := agent(a, t, s, "ops")
		y := agent(a, t, s, "other")
		x.MaxConcurrent, y.MaxConcurrent = 10, 10
		require.NoError(t, s.BeginCall(a, call(x, "t1", aa.CallRunning), *x))
		require.NoError(t, s.BeginCall(a, call(x, "t2", aa.CallWaiting), *x))
		require.NoError(t, s.BeginCall(a, call(y, "t1", aa.CallRunning), *y))
		sameID(b, t, s, x)
		require.NoError(t, s.BeginCall(b, call(x, "t1", aa.CallRunning), *x))
		all, err := s.ListCalls(a, aa.CallFilter{})
		require.NoError(t, err)
		assert.Len(t, all, 3)
		byAgent, _ := s.ListCalls(a, aa.CallFilter{AgentID: x.ID})
		assert.Len(t, byAgent, 2)
		byTool, _ := s.ListCalls(a, aa.CallFilter{ToolID: "t1"})
		assert.Len(t, byTool, 2)
		waiting, _ := s.ListCalls(a, aa.CallFilter{State: aa.CallWaiting})
		assert.Len(t, waiting, 1)
		one, _ := s.ListCalls(a, aa.CallFilter{Limit: 1})
		assert.Len(t, one, 1)
		_, err = s.Call(b, all[0].ID)
		assert.ErrorIs(t, err, aa.ErrNotFound)
	})
}
