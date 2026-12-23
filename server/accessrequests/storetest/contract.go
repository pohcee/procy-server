// Package storetest checks an accessrequests.Store: the SQLite store and the Postgres store run the same contract.
package storetest

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/repotest"
)

// Repos is a store under test and a way to move its clock forward.
type Repos struct {
	Store   ar.Store
	Advance func(d time.Duration)
}

var n int

func newRequest(client, by string, service *ar.Service) *ar.Request {
	n++
	return &ar.Request{ID: fmt.Sprintf("r%d-%d", time.Now().UnixNano(), n), ClientID: client, RequestedBy: by,
		Service: service, Reason: "maintenance", Minutes: 60}
}

// Contract checks the store of newRepos.
func Contract(t *testing.T, newRepos func(t *testing.T) Repos) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	create := func(t *testing.T, s ar.Store, ctx context.Context, client, by string) *ar.Request {
		t.Helper()
		r := newRequest(client, by, nil)
		require.NoError(t, s.Create(ctx, r))
		return r
	}

	t.Run("RequiresTenant", func(t *testing.T) {
		s := newRepos(t).Store
		ctx := context.Background()
		_, err := s.Policies(ctx)
		assert.Error(t, err)
		assert.Error(t, s.Create(ctx, newRequest("c1", "u", nil)))
		_, err = s.Running(ctx, "u", "c1")
		assert.Error(t, err)
	})

	t.Run("Policies", func(t *testing.T) {
		s := newRepos(t).Store
		got, err := s.Policies(a)
		require.NoError(t, err)
		assert.Empty(t, got)
		p, err := s.SetPolicy(a, ar.Policy{GroupID: "site", UpdatedBy: "admin"})
		require.NoError(t, err)
		assert.Equal(t, ar.DefaultMaxMinutes, p.MaxMinutes, "the default")
		_, err = s.SetPolicy(a, ar.Policy{GroupID: "site", ApproverGroup: "approvers", MaxMinutes: 90, UpdatedBy: "admin2"})
		require.NoError(t, err)
		_, err = s.SetPolicy(a, ar.Policy{GroupID: "site", MaxMinutes: 1, UpdatedBy: "admin"})
		assert.Error(t, err, "too short")

		got, err = s.Policies(a)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "approvers", got[0].ApproverGroup)
		assert.Equal(t, 90, got[0].MaxMinutes)
		assert.Equal(t, "admin2", got[0].UpdatedBy)
		assert.False(t, got[0].UpdatedAt.IsZero())

		other, err := s.Policies(b)
		require.NoError(t, err)
		assert.Empty(t, other, "another organization's")
		gone, err := s.DeletePolicy(b, "site")
		require.NoError(t, err)
		assert.False(t, gone, "not deleted through another organization")

		gone, err = s.DeletePolicy(a, "site")
		require.NoError(t, err)
		assert.True(t, gone)
		got, err = s.Policies(a)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("CreateGetList", func(t *testing.T) {
		s := newRepos(t).Store
		r := newRequest("c1", "vendor", &ar.Service{Host: "127.0.0.1", Port: 3389})
		require.NoError(t, s.Create(a, r))
		assert.Equal(t, ar.StatePending, r.State)
		got, err := s.Get(a, r.ID)
		require.NoError(t, err)
		assert.Equal(t, r.ClientID, got.ClientID)
		assert.Equal(t, &ar.Service{Host: "127.0.0.1", Port: 3389}, got.Service)
		assert.WithinDuration(t, r.CreatedAt, got.CreatedAt, time.Millisecond)

		_, err = s.Get(b, r.ID)
		assert.ErrorIs(t, err, ar.ErrNotFound, "another organization's")
		create(t, s, a, "c2", "other")
		create(t, s, b, "c1", "vendor")

		list, err := s.List(a, ar.Filter{})
		require.NoError(t, err)
		assert.Len(t, list, 2)
		list, err = s.List(a, ar.Filter{RequestedBy: "vendor"})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, r.ID, list[0].ID)
		list, err = s.List(a, ar.Filter{ClientID: "c2", States: []string{ar.StatePending, ar.StateApproved}})
		require.NoError(t, err)
		assert.Len(t, list, 1)
		list, err = s.List(a, ar.Filter{States: []string{ar.StateDenied}})
		require.NoError(t, err)
		assert.Empty(t, list)
	})

	t.Run("ApproveRunsForItsTime", func(t *testing.T) {
		rp := newRepos(t)
		s := rp.Store
		r := create(t, s, a, "c1", "vendor")
		_, err := s.Approve(a, r.ID, "vendor", 30, "", ar.PendingFor)
		assert.ErrorIs(t, err, ar.ErrConflict, "nobody approves their own request")
		_, err = s.Approve(b, r.ID, "admin", 30, "", ar.PendingFor)
		assert.ErrorIs(t, err, ar.ErrNotFound, "not through another organization")

		got, err := s.Approve(a, r.ID, "admin", 30, "ok", ar.PendingFor)
		require.NoError(t, err)
		assert.Equal(t, ar.StateApproved, got.State)
		assert.Equal(t, "admin", got.DecidedBy)
		assert.Equal(t, 30, got.Minutes, "the approved time")
		require.NotNil(t, got.StartsAt)
		require.NotNil(t, got.EndsAt)
		assert.Equal(t, 30*time.Minute, got.EndsAt.Sub(*got.StartsAt))
		_, err = s.Approve(a, r.ID, "admin", 30, "", ar.PendingFor)
		assert.ErrorIs(t, err, ar.ErrConflict, "once")
		_, err = s.Deny(a, r.ID, "admin", "")
		assert.ErrorIs(t, err, ar.ErrConflict, "decided")

		running, err := s.Running(a, "vendor", "c1")
		require.NoError(t, err)
		require.Len(t, running, 1)
		assert.InDelta(t, (30 * time.Minute).Seconds(), running[0].Remaining.Seconds(), 5)
		for _, other := range []struct {
			ctx            context.Context
			user, clientID string
		}{{a, "other", "c1"}, {a, "vendor", "c2"}, {b, "vendor", "c1"}, {a, "other", ""}, {b, "vendor", ""}} {
			none, err := s.Running(other.ctx, other.user, other.clientID)
			require.NoError(t, err)
			assert.Empty(t, none, other)
		}
		all, err := s.Running(a, "vendor", "")
		require.NoError(t, err)
		require.Len(t, all, 1, "every device of the user")
		assert.Equal(t, "c1", all[0].ClientID)
		list, err := s.List(a, ar.Filter{Running: true})
		require.NoError(t, err)
		assert.Len(t, list, 1)

		rp.Advance(29 * time.Minute)
		running, err = s.Running(a, "vendor", "c1")
		require.NoError(t, err)
		require.Len(t, running, 1)
		assert.InDelta(t, time.Minute.Seconds(), running[0].Remaining.Seconds(), 5)

		rp.Advance(time.Minute + time.Second)
		running, err = s.Running(a, "vendor", "c1")
		require.NoError(t, err)
		assert.Empty(t, running, "over at its end time")
		list, err = s.List(a, ar.Filter{Running: true})
		require.NoError(t, err)
		assert.Empty(t, list)
		_, err = s.End(a, r.ID, "admin", ar.EndRevoked)
		assert.ErrorIs(t, err, ar.ErrConflict, "it doesn't run any more")
	})

	t.Run("EndEarly", func(t *testing.T) {
		s := newRepos(t).Store
		r := create(t, s, a, "c1", "vendor")
		_, err := s.Approve(a, r.ID, "admin", 60, "", ar.PendingFor)
		require.NoError(t, err)
		_, err = s.End(b, r.ID, "admin", ar.EndRevoked)
		assert.ErrorIs(t, err, ar.ErrNotFound)
		got, err := s.End(a, r.ID, "admin", ar.EndRevoked)
		require.NoError(t, err)
		assert.NotNil(t, got.EndedAt)
		assert.Equal(t, "admin", got.EndedBy)
		assert.Equal(t, ar.EndRevoked, got.EndReason)
		running, err := s.Running(a, "vendor", "c1")
		require.NoError(t, err)
		assert.Empty(t, running)
		_, err = s.End(a, r.ID, "vendor", ar.EndEnded)
		assert.ErrorIs(t, err, ar.ErrConflict, "once")
	})

	t.Run("DenyCancel", func(t *testing.T) {
		s := newRepos(t).Store
		r := create(t, s, a, "c1", "vendor")
		_, err := s.Deny(a, r.ID, "vendor", "")
		assert.ErrorIs(t, err, ar.ErrConflict, "not one's own either")
		got, err := s.Deny(a, r.ID, "admin", "not now")
		require.NoError(t, err)
		assert.Equal(t, ar.StateDenied, got.State)
		assert.Equal(t, "not now", got.Comment)

		r = create(t, s, a, "c1", "vendor")
		got, err = s.Cancel(a, r.ID, "vendor")
		require.NoError(t, err)
		assert.Equal(t, ar.StateCancelled, got.State)
		_, err = s.Approve(a, r.ID, "admin", 30, "", ar.PendingFor)
		assert.ErrorIs(t, err, ar.ErrConflict, "a request the requester took back")
		_, err = s.Cancel(a, r.ID, "vendor")
		assert.ErrorIs(t, err, ar.ErrConflict)
	})

	t.Run("PendingExpires", func(t *testing.T) {
		rp := newRepos(t)
		s := rp.Store
		r := create(t, s, a, "c1", "vendor")
		late := create(t, s, a, "c1", "vendor")
		rp.Advance(ar.PendingFor + time.Second)
		_, err := s.Approve(a, late.ID, "admin", 30, "", ar.PendingFor)
		assert.ErrorIs(t, err, ar.ErrConflict, "waited too long")

		expired, ended, err := s.Sweep(a, ar.PendingFor)
		require.NoError(t, err)
		assert.Empty(t, ended)
		assert.ElementsMatch(t, []string{r.ID, late.ID}, ids(expired))
		got, err := s.Get(a, r.ID)
		require.NoError(t, err)
		assert.Equal(t, ar.StateExpired, got.State)
		expired, _, err = s.Sweep(a, ar.PendingFor)
		require.NoError(t, err)
		assert.Empty(t, expired, "once")
	})

	t.Run("SweepRecordsEachEndOnce", func(t *testing.T) {
		rp := newRepos(t)
		s := rp.Store
		timed := create(t, s, a, "c1", "vendor")
		early := create(t, s, a, "c2", "vendor")
		running := create(t, s, a, "c3", "vendor")
		ofB := create(t, s, b, "c1", "vendor")
		for _, x := range []struct {
			ctx     context.Context
			id      string
			minutes int
		}{{a, timed.ID, 10}, {a, early.ID, 60}, {a, running.ID, 60}, {b, ofB.ID, 10}} {
			_, err := s.Approve(x.ctx, x.id, "admin", x.minutes, "", ar.PendingFor)
			require.NoError(t, err)
		}
		_, err := s.End(a, early.ID, "vendor", ar.EndEnded)
		require.NoError(t, err)
		rp.Advance(11 * time.Minute)

		_, ended, err := s.Sweep(a, ar.PendingFor)
		require.NoError(t, err)
		require.ElementsMatch(t, []string{timed.ID, early.ID}, ids(ended), "not the running one, not another organization's")
		for _, r := range ended {
			require.NotNil(t, r.EndedAt)
			if r.ID == timed.ID {
				assert.Equal(t, ar.EndExpired, r.EndReason)
				assert.WithinDuration(t, *r.EndsAt, *r.EndedAt, time.Millisecond, "ended at its end time")
			} else {
				assert.Equal(t, ar.EndEnded, r.EndReason)
			}
		}
		_, ended, err = s.Sweep(a, ar.PendingFor)
		require.NoError(t, err)
		assert.Empty(t, ended, "each end once")
		got, err := s.Get(a, timed.ID)
		require.NoError(t, err)
		assert.Equal(t, ar.EndExpired, got.EndReason)
	})

	t.Run("Members", func(t *testing.T) {
		s := newRepos(t).Store
		_, err := s.SetPolicy(a, ar.Policy{GroupID: "site", UpdatedBy: "admin"})
		require.NoError(t, err)
		_, err = s.SetPolicy(a, ar.Policy{GroupID: "lab", UpdatedBy: "admin"})
		require.NoError(t, err)
		_, err = s.SetPolicy(b, ar.Policy{GroupID: "site", UpdatedBy: "admin"})
		require.NoError(t, err)

		// only groups with a policy are kept; noting again changes nothing
		require.NoError(t, s.NoteMembers(a, map[string][]string{"c1": {"site", "office"}, "c2": {"site", "lab"}}))
		require.NoError(t, s.NoteMembers(a, map[string][]string{"c1": {"site"}}))
		g, err := s.Gating(a, []string{"c1", "c3"})
		require.NoError(t, err)
		assert.Len(t, g.Policies, 2)
		assert.Equal(t, map[string][]string{"c1": {"site"}}, g.Held, "the clients asked, those held")
		all, err := s.Gating(a, nil)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"c1": {"site"}, "c2": {"lab", "site"}}, all.Held, "nil: every client")
		gb, err := s.Gating(b, nil)
		require.NoError(t, err)
		assert.Empty(t, gb.Held, "not another organization's")
		none, err := s.Gating(a, []string{})
		require.NoError(t, err)
		assert.Empty(t, none.Held)
		assert.Len(t, none.Policies, 2, "the policies, also for no client")

		dg, err := s.DeviceGating(a, "c3", []string{"lab", "nope"})
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"c3": {"lab"}}, dg.Held, "a device notes what it matches, and reads it back")
		assert.Len(t, dg.Policies, 2)

		members, err := s.Members(a)
		require.NoError(t, err)
		assert.Len(t, members, 4)
		changed, err := s.SetLeft(a, "c1", "site", true)
		require.NoError(t, err)
		assert.True(t, changed)
		changed, err = s.SetLeft(a, "c1", "site", true)
		require.NoError(t, err)
		assert.False(t, changed, "once")
		members, err = s.Members(a)
		require.NoError(t, err)
		for _, m := range members {
			assert.Equal(t, m.ClientID == "c1", m.LeftAt != nil, m)
			assert.False(t, m.Since.IsZero())
		}
		changed, err = s.SetLeft(a, "c1", "site", false)
		require.NoError(t, err)
		assert.True(t, changed)
		changed, err = s.SetLeft(b, "c1", "site", true)
		require.NoError(t, err)
		assert.False(t, changed, "not another organization's")

		found, err := s.DeleteMember(a, "c1", "site")
		require.NoError(t, err)
		assert.True(t, found)
		found, err = s.DeleteMember(a, "c1", "site")
		require.NoError(t, err)
		assert.False(t, found)

		// turning the setting off forgets its members
		_, err = s.DeletePolicy(a, "lab")
		require.NoError(t, err)
		all, err = s.Gating(a, nil)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"c2": {"site"}}, all.Held)
	})

	t.Run("MarkUsedOnce", func(t *testing.T) {
		s := newRepos(t).Store
		r := create(t, s, a, "c1", "vendor")
		first, err := s.MarkUsed(a, r.ID)
		require.NoError(t, err)
		assert.True(t, first)
		first, err = s.MarkUsed(a, r.ID)
		require.NoError(t, err)
		assert.False(t, first)
		first, err = s.MarkUsed(b, r.ID)
		require.NoError(t, err)
		assert.False(t, first, "not another organization's")
	})
}

func ids(list []ar.Request) []string {
	out := []string{}
	for _, r := range list {
		out = append(out, r.ID)
	}
	return out
}
