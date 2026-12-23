package accessrequests_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/api/users"
)

// An agent's requests (agentaccess): asked on any device, decided like a person's, ended after its one call.
func TestAgentRequests(t *testing.T) {
	h := newHarness(t, true)
	_, err := h.m.AskForAgent(ctxA, "vendor@example.com", "", ar.Ask{ClientID: "c3", Reason: "x", Minutes: 15})
	assert.Equal(t, 400, status(err), "only agents")

	// c3 needs no approval: administrators decide
	r, err := h.m.AskForAgent(ctxA, "agent:ops", "192.0.2.1", ar.Ask{ClientID: "c3", Reason: "run restart once", Minutes: 15})
	require.NoError(t, err)
	assert.Equal(t, ar.StatePending, r.State)
	assert.Contains(t, h.mail.to(), "admin@example.com")
	r2, err := h.m.AskForAgent(ctxA, "agent:ops", "", ar.Ask{ClientID: "c3", Reason: "another call", Minutes: 15})
	require.NoError(t, err, "one request per call: no check for an earlier pending one")
	long, err := h.m.AskForAgent(ctxA, "agent:ops", "", ar.Ask{ClientID: "c1", Reason: "x", Minutes: 600})
	require.NoError(t, err)
	assert.Equal(t, 120, long.Minutes, "the device's longest approval holds")

	for i := 3; i < ar.MaxAgentPending; i++ {
		_, err := h.m.AskForAgent(ctxA, "agent:ops", "", ar.Ask{ClientID: "c3", Reason: "more", Minutes: 15})
		require.NoError(t, err)
	}
	_, err = h.m.AskForAgent(ctxA, "agent:ops", "", ar.Ask{ClientID: "c3", Reason: "one too many", Minutes: 15})
	assert.Equal(t, 429, status(err), "at most MaxAgentPending wait")
	_, err = h.m.AskForAgent(ctxA, "agent:other", "", ar.Ask{ClientID: "c3", Reason: "another agent", Minutes: 15})
	require.NoError(t, err, "per agent")

	_, err = h.m.AgentRequest(ctxA, "agent:other", r.ID)
	assert.ErrorIs(t, err, ar.ErrNotFound, "another agent's")
	_, err = h.m.AgentRequest(ctxB, "agent:ops", r.ID)
	assert.ErrorIs(t, err, ar.ErrNotFound, "another organization's")

	h.approve(ctxA, t, admin, r.ID, 0)
	got, err := h.m.AgentRequest(ctxA, "agent:ops", r.ID)
	require.NoError(t, err)
	assert.True(t, got.Running(time.Now()), "an agent isn't a member, and its approval still counts")
	until, ok, err := h.m.ApprovedUntil(ctxA, ar.Target{Username: "agent:ops", ClientID: "c3"})
	require.NoError(t, err)
	assert.True(t, ok)
	assert.False(t, until.IsZero())

	require.NoError(t, h.m.EndForAgent(ctxA, "agent:ops", r.ID))
	got, err = h.m.AgentRequest(ctxA, "agent:ops", r.ID)
	require.NoError(t, err)
	assert.False(t, got.Running(time.Now()))
	require.NoError(t, h.m.EndForAgent(ctxA, "agent:ops", r.ID), "ending twice is no error")

	require.NoError(t, h.m.EndForAgent(ctxA, "agent:ops", r2.ID))
	got, err = h.m.AgentRequest(ctxA, "agent:ops", r2.ID)
	require.NoError(t, err)
	assert.Equal(t, ar.StateCancelled, got.State, "a pending one is canceled")
	assert.ErrorIs(t, h.m.EndForAgent(ctxA, "agent:other", r2.ID), ar.ErrNotFound)
}

// A person whose login starts with the agents' prefix (made before it was reserved) is still checked like a person.
func TestAnAgentLikeLoginIsStillAMember(t *testing.T) {
	h := newHarness(t, true)
	legacy := &users.User{Username: "agent:legacy", Groups: []string{"vendors"}}
	r := h.ask(ctxA, t, legacy, "c1", nil, 30)
	moved := &users.User{Username: "agent:legacy", Groups: []string{"others"}}
	h.m = ar.New(ar.Options{Store: h.store.Store, Clients: h.clients, Groups: fakeGroups{group("site", "c1", "c2")},
		Users: fakeUsers{admin, moved}, Now: time.Now})
	_, err := h.m.Decide(ctxA, signedIn(admin), r.ID, ar.Decision{Approve: true})
	assert.Equal(t, 409, status(err), "no access through their groups any more")
}

// AgentRunning returns only the agent's approvals that run now on the device, in one query.
func TestAgentRunning(t *testing.T) {
	h := newHarness(t, true)
	ask := func(client string) string {
		r, err := h.m.AskForAgent(ctxA, "agent:ops/a1", "", ar.Ask{ClientID: client, Reason: "x", Minutes: 15})
		require.NoError(t, err)
		return r.ID
	}
	running, pending, ended, other := ask("c3"), ask("c3"), ask("c3"), ask("c1")
	h.approve(ctxA, t, admin, running, 0)
	h.approve(ctxA, t, admin, ended, 0)
	h.approve(ctxA, t, admin, other, 0)
	require.NoError(t, h.m.EndForAgent(ctxA, "agent:ops/a1", ended))
	got, err := h.m.AgentRunning(ctxA, "agent:ops/a1", "c3")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, running, got[0].ID)
	assert.NotEqual(t, pending, got[0].ID)
	got, err = h.m.AgentRunning(ctxA, "agent:other/a2", "c3")
	require.NoError(t, err)
	assert.Empty(t, got, "another agent's")
	got, err = h.m.AgentRunning(ctxB, "agent:ops/a1", "c3")
	require.NoError(t, err)
	assert.Empty(t, got, "another organization's")
	got, err = h.m.AgentRunning(ctxA, "vendor@example.com", "c3")
	require.NoError(t, err)
	assert.Empty(t, got, "only agents")
}

// FromAgent: a request is an agent's when agent access filed it, or when its requester has an agent's full form
// (agent:<name>/<uuid>) and no person has that login. A person whose login starts with agent: from before it was
// reserved is a person; a real agent's request stays an agent's whatever logins exist.
func TestFromAgent(t *testing.T) {
	h := newHarness(t, true)
	const agentID = "0b8f5a4e-3c1d-4e7a-9a52-6f1b2c3d4e5f"
	legacy := &users.User{Username: "agent:legacy", Groups: []string{"vendors"}}
	legacyFull := &users.User{Username: "agent:old/" + agentID, Groups: []string{"vendors"}}
	filed := map[string]bool{}
	m := ar.New(ar.Options{Store: h.store.Store, Clients: h.clients, Groups: fakeGroups{group("site", "c1", "c2")},
		Users: fakeUsers{admin, legacy, legacyFull}, Now: time.Now})
	m.SetAgentFiled(func(_ context.Context, id string) (bool, error) { return filed[id], nil })
	create := func(by string) *ar.Request {
		r := &ar.Request{ID: uuid.NewString(), ClientID: "c3", RequestedBy: by, Reason: "x", Minutes: 15}
		require.NoError(t, h.store.Create(ctxA, r))
		return r
	}
	for name, tc := range map[string]struct {
		by    string
		filed bool
		want  bool
	}{
		"a person":                           {"vendor@example.com", false, false},
		"an agent":                           {"agent:ops/" + uuid.NewString(), false, true},
		"a person with an old agent: login":  {"agent:legacy", false, false},
		"a person with an agent's full form": {"agent:old/" + agentID, false, false},
		"not the full form":                  {"agent:ops/not-a-uuid", false, false},
		"an agent's filed request, whatever logins exist": {"agent:old/" + agentID, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := create(tc.by)
			filed[r.ID] = tc.filed
			got, err := m.FromAgent(ctxA, r)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			v, err := m.Get(ctxA, admin, r.ID)
			require.NoError(t, err)
			assert.Equal(t, tc.want, v.FromAgent, "the view says so")
		})
	}
	m.SetAgentFiled(func(context.Context, string) (bool, error) { return false, errors.New("the database is gone") })
	_, err := m.FromAgent(ctxA, create("agent:ops/"+uuid.NewString()))
	assert.Error(t, err, "fails closed")
}
