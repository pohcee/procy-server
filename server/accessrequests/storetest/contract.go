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

// Repos is a store under test, a way to move its clock forward, and to store a client (the stored clients, which the
// store reads credentials from).
type Repos struct {
	Store     ar.Store
	Advance   func(d time.Duration)
	AddClient func(ctx context.Context, id, clientAuthID string)
	// AddClientState stores what a device reported through a device process (Postgres: client_state), which wins over
	// the clients row; nil where devices are stored only as clients (SQLite).
	AddClientState func(ctx context.Context, id, clientAuthID string)
	// DeleteClient deletes a device wherever it is stored.
	DeleteClient func(ctx context.Context, id string)
	Exec         func(q string, args ...any) // on the database, as its owner (SQLite placeholders)
	// ReleaseOne runs what a server of release 1 (0.35.0) runs on the same database; nil: not checked.
	ReleaseOne *ReleaseOne
}

// Placements are the ways a device can be stored: as a client, only as reported state (a device process on
// Postgres), or both with the reported state's credential winning.
var Placements = []string{"clients", "state", "both"}

// Place stores the device id with the credential authID as placement says; false when the store has no such place.
func (r Repos) Place(ctx context.Context, placement, id, authID string) bool {
	switch placement {
	case "clients":
		r.AddClient(ctx, id, authID)
	case "state":
		if r.AddClientState == nil {
			return false
		}
		r.AddClientState(ctx, id, authID)
	case "both":
		if r.AddClientState == nil {
			return false
		}
		r.AddClient(ctx, id, "stale-"+authID) // the reported state's credential wins
		r.AddClientState(ctx, id, authID)
	}
	return true
}

// ReleaseOne is the statements of the store of release 1 (0.35.0), copied as they were, which know no kinds: a node of
// that release in a mixed cluster, or after going back, runs them on the rows this release writes.
type ReleaseOne struct {
	// Running returns the scope columns of the approvals of username it reads as running.
	Running func(ctx context.Context, username string) ([]ReleaseOneScope, error)
	// Approve approves a pending request as release 1 does, for 60 minutes.
	Approve func(ctx context.Context, id, by string) error
}

// ReleaseOneScope is what release 1 reads as the scope of a request.
type ReleaseOneScope struct {
	ServiceHost string `db:"service_host"`
	ServicePort int    `db:"service_port"`
}

// Covers is the check of release 1 (accessrequests.Request.Covers of 0.35.0): a service port 0 is the whole device.
func (r ReleaseOneScope) Covers(service *ar.Service) bool {
	if r.ServicePort == 0 {
		return true
	}
	return service != nil && (ar.Service{Host: r.ServiceHost, Port: r.ServicePort}).Matches(service.Host, service.Port)
}

var n int

func newRequest(client, by string, service *ar.Service) *ar.Request {
	n++
	return &ar.Request{ID: fmt.Sprintf("r%d-%d", time.Now().UnixNano(), n), ClientID: client, RequestedBy: by,
		Service: service, Reason: "maintenance", Minutes: 60}
}

// Contract checks the store of newRepos.
func Contract(t *testing.T, newRepos func(t *testing.T) Repos) {
	contractKinds(t, newRepos)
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
		_, err := s.Approve(a, r.ID, "vendor", 30, "", ar.PendingFor, "")
		assert.ErrorIs(t, err, ar.ErrConflict, "nobody approves their own request")
		_, err = s.Approve(b, r.ID, "admin", 30, "", ar.PendingFor, "")
		assert.ErrorIs(t, err, ar.ErrNotFound, "not through another organization")

		asked, err := s.Get(a, r.ID)
		require.NoError(t, err)
		require.Greater(t, asked.Minutes, 30)
		assert.Equal(t, asked.Minutes, asked.AskedMinutes)
		got, err := s.Approve(a, r.ID, "admin", 30, "ok", ar.PendingFor, "")
		require.NoError(t, err)
		assert.Equal(t, ar.StateApproved, got.State)
		assert.Equal(t, "admin", got.DecidedBy)
		assert.Equal(t, 30, got.Minutes, "the approved time")
		assert.Equal(t, asked.Minutes, got.AskedMinutes, "the asked time, kept")
		again, err := s.Get(a, r.ID)
		require.NoError(t, err)
		assert.Equal(t, asked.Minutes, again.AskedMinutes)
		require.NotNil(t, got.StartsAt)
		require.NotNil(t, got.EndsAt)
		assert.Equal(t, 30*time.Minute, got.EndsAt.Sub(*got.StartsAt))
		_, err = s.Approve(a, r.ID, "admin", 30, "", ar.PendingFor, "")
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
		_, err := s.Approve(a, r.ID, "admin", 60, "", ar.PendingFor, "")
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
		_, err = s.Approve(a, r.ID, "admin", 30, "", ar.PendingFor, "")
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
		_, err := s.Approve(a, late.ID, "admin", 30, "", ar.PendingFor, "")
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
			_, err := s.Approve(x.ctx, x.id, "admin", x.minutes, "", ar.PendingFor, "")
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

		found, err := s.ReleaseMember(a, "c1", "site")
		require.NoError(t, err)
		assert.True(t, found)
		found, err = s.ReleaseMember(a, "c1", "site")
		require.NoError(t, err)
		assert.False(t, found, "released once")
		g, err = s.Gating(a, []string{"c1"})
		require.NoError(t, err)
		assert.Empty(t, g.Held, "released")
		members, err = s.Members(a)
		require.NoError(t, err)
		assert.Len(t, members, 4, "the row stays")
		changed, err = s.SetLeft(a, "c1", "site", true)
		require.NoError(t, err)
		assert.False(t, changed, "a released membership isn't marked")
		require.NoError(t, s.NoteMembers(a, map[string][]string{"c1": {"site"}}))
		g, err = s.Gating(a, []string{"c1"})
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"c1": {"site"}}, g.Held, "matching again: a member again")
		found, err = s.ReleaseMember(a, "c1", "site")
		require.NoError(t, err)
		assert.True(t, found)

		// what the sweep told
		require.NoError(t, s.SetNotice(a, ar.Member{GroupID: "site", ClientID: "c2", MailedOn: "2026-12-23", AuditDay: "2026-12-23", AuditCount: 3}))
		members, err = s.Members(a)
		require.NoError(t, err)
		for _, m := range members {
			if m.ClientID == "c2" && m.GroupID == "site" {
				assert.Equal(t, "2026-12-23", m.MailedOn)
				assert.Equal(t, 3, m.AuditCount)
			}
		}

		// what the client had
		known, err := s.ClientKnown(a, "c2")
		require.NoError(t, err)
		assert.True(t, known, "a membership")
		known, err = s.ClientKnown(a, "nobody")
		require.NoError(t, err)
		assert.False(t, known)
		create(t, s, a, "requested", "vendor")
		known, err = s.ClientKnown(a, "requested")
		require.NoError(t, err)
		assert.True(t, known, "a request")
		known, err = s.ClientKnown(b, "requested")
		require.NoError(t, err)
		assert.False(t, known, "not in another organization")

		// turning the setting off forgets its members
		_, err = s.DeletePolicy(a, "lab")
		require.NoError(t, err)
		all, err = s.Gating(a, nil)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"c2": {"site"}}, all.Held)
	})

	// A member's credential holds a new client ID that signs in with it, unless another device that isn't held used it
	// already when the device became a member.
	t.Run("Credential", func(t *testing.T) {
		r := newRepos(t)
		s := r.Store
		_, err := s.SetPolicy(a, ar.Policy{GroupID: "site", UpdatedBy: "admin"})
		require.NoError(t, err)
		_, err = s.SetPolicy(b, ar.Policy{GroupID: "site", UpdatedBy: "admin"})
		require.NoError(t, err)
		r.AddClient(a, "c1", "own")
		r.AddClient(a, "f1", "fleet")
		r.AddClient(a, "f2", "fleet")
		require.NoError(t, s.NoteMembers(a, map[string][]string{"c1": {"site"}, "f1": {"site"}}))
		members, err := s.Members(a)
		require.NoError(t, err)
		for _, m := range members {
			assert.Equal(t, map[string]string{"c1": "own", "f1": "fleet"}[m.ClientID], m.ClientAuthID)
			assert.Equal(t, m.ClientID == "f1", m.AuthShared, "f2 used fleet already: %v", m)
		}

		// the same machine under a new ID, from its first check
		r.AddClient(a, "c1-new", "own")
		r.AddClient(a, "f3", "fleet")
		r.AddClient(b, "c1-b", "own")
		g, err := s.Gating(a, []string{"c1-new", "f2", "f3"})
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"c1-new": {"site"}}, g.Held, "a shared credential holds nobody")
		dg, err := s.DeviceGating(a, "c1-new", nil)
		require.NoError(t, err)
		assert.Equal(t, []string{"site"}, dg.Held["c1-new"])
		all, err := s.Gating(a, nil)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"c1": {"site"}, "c1-new": {"site"}, "f1": {"site"}}, all.Held)
		gb, err := s.Gating(b, nil)
		require.NoError(t, err)
		assert.Empty(t, gb.Held, "not in another organization")

		// the sweep makes it a member of its own, once
		held, err := s.HoldByAuth(a)
		require.NoError(t, err)
		require.Len(t, held, 1)
		assert.Equal(t, "c1-new", held[0].ClientID)
		assert.True(t, held[0].ViaAuth)
		assert.NotNil(t, held[0].LeftAt)
		held, err = s.HoldByAuth(a)
		require.NoError(t, err)
		assert.Empty(t, held)

		// a held ID doesn't make the credential shared: a membership noted again keeps it unshared
		found, err := s.ReleaseMember(a, "c1", "site")
		require.NoError(t, err)
		assert.True(t, found)
		require.NoError(t, s.NoteMembers(a, map[string][]string{"c1": {"site"}}))
		members, err = s.Members(a)
		require.NoError(t, err)
		for _, m := range members {
			if m.ClientID == "c1" {
				assert.False(t, m.AuthShared, "c1-new is held")
			}
		}

		// released: not held again by the credential
		found, err = s.ReleaseMember(a, "c1-new", "site")
		require.NoError(t, err)
		assert.True(t, found)
		g, err = s.Gating(a, []string{"c1-new"})
		require.NoError(t, err)
		assert.Empty(t, g.Held)
		held, err = s.HoldByAuth(a)
		require.NoError(t, err)
		assert.Empty(t, held)
	})

	// A client ID held through the credential, in any group, doesn't make that credential shared in another group.
	t.Run("CredentialInTwoGroups", func(t *testing.T) {
		for _, materialized := range []bool{false, true} {
			r := newRepos(t)
			s := r.Store
			for _, g := range []string{"site", "lab"} {
				_, err := s.SetPolicy(a, ar.Policy{GroupID: g, UpdatedBy: "admin"})
				require.NoError(t, err)
			}
			r.AddClient(a, "c1", "box")
			require.NoError(t, s.NoteMembers(a, map[string][]string{"c1": {"site"}}))
			r.AddClient(a, "c1-new", "box") // held in site through the credential
			if materialized {
				_, err := s.HoldByAuth(a)
				require.NoError(t, err)
			}
			require.NoError(t, s.NoteMembers(a, map[string][]string{"c1": {"lab"}}))
			members, err := s.Members(a)
			require.NoError(t, err)
			for _, m := range members {
				if m.ClientID == "c1" {
					assert.False(t, m.AuthShared, "%s, materialized %v", m.GroupID, materialized)
				}
			}
			g, err := s.Gating(a, []string{"c1-new"})
			require.NoError(t, err)
			assert.Equal(t, []string{"lab", "site"}, g.Held["c1-new"], "materialized %v", materialized)
		}
	})

	// A device is a device wherever it is stored: as a client, only as the state a device process reported, or both
	// (the reported credential wins).
	t.Run("DevicesWhereverStored", func(t *testing.T) {
		for _, placement := range Placements {
			t.Run(placement, func(t *testing.T) {
				r := newRepos(t)
				s := r.Store
				if !r.Place(a, placement, "c1", "box") {
					t.Skip("the store keeps devices as clients only")
				}
				ok, err := s.DeviceExists(a, "c1")
				require.NoError(t, err)
				assert.True(t, ok, "exists")
				ok, err = s.DeviceExists(b, "c1")
				require.NoError(t, err)
				assert.False(t, ok, "not in another organization")

				_, err = s.SetPolicy(a, ar.Policy{GroupID: "site", UpdatedBy: "admin"})
				require.NoError(t, err)
				require.NoError(t, s.NoteMembers(a, map[string][]string{"c1": {"site"}}))
				members, err := s.Members(a)
				require.NoError(t, err)
				require.Len(t, members, 1)
				assert.Equal(t, "box", members[0].ClientAuthID, "its credential")
				assert.False(t, members[0].AuthShared)

				// a new client ID with the credential, from its first check; one with the stale credential isn't
				r.Place(a, placement, "c1-new", "box")
				r.Place(a, placement, "other", "stale-box")
				g, err := s.Gating(a, []string{"c1-new", "other"})
				require.NoError(t, err)
				assert.Equal(t, map[string][]string{"c1-new": {"site"}}, g.Held)
				held, err := s.HoldByAuth(a)
				require.NoError(t, err)
				require.Len(t, held, 1)
				assert.Equal(t, "c1-new", held[0].ClientID)
				assert.Equal(t, "box", held[0].ClientAuthID)

				// a credential others already used holds nobody
				r.Place(a, placement, "f1", "fleet")
				r.Place(a, placement, "f2", "fleet")
				require.NoError(t, s.NoteMembers(a, map[string][]string{"f1": {"site"}}))
				members, err = s.Members(a)
				require.NoError(t, err)
				for _, m := range members {
					if m.ClientID == "f1" {
						assert.True(t, m.AuthShared, "f2 used it")
					}
				}

				// deleted from wherever it was stored: gone
				r.DeleteClient(a, "c1")
				ok, err = s.DeviceExists(a, "c1")
				require.NoError(t, err)
				assert.False(t, ok, "gone")
			})
		}
	})

	// The sweep ends nothing of a device that exists wherever it is stored, also with a cache that doesn't have it
	// (Manager.EndGone reads only the store), and ends the requests of one deleted from everywhere.
	t.Run("EndGoneWhereverStored", func(t *testing.T) {
		for _, placement := range Placements {
			t.Run(placement, func(t *testing.T) {
				r := newRepos(t)
				s := r.Store
				if !r.Place(a, placement, "c1", "box") {
					t.Skip("the store keeps devices as clients only")
				}
				now := time.Now()
				m := ar.New(ar.Options{Store: s, Now: func() time.Time { return now }})
				running := create(t, s, a, "c1", "vendor")
				_, err := s.Approve(a, running.ID, "admin", 60, "", ar.PendingFor, "")
				require.NoError(t, err)
				waiting := create(t, s, a, "c1", "member")
				for i := 0; i < 4; i++ { // sweeps a minute apart
					n, err := m.EndGone(a)
					require.NoError(t, err)
					assert.Zero(t, n, "sweep %d", i)
					now = now.Add(time.Minute + time.Second)
				}
				for id, want := range map[string]string{running.ID: ar.StateApproved, waiting.ID: ar.StatePending} {
					got, err := s.Get(a, id)
					require.NoError(t, err)
					assert.Equal(t, want, got.State)
					assert.Empty(t, got.EndReason)
				}

				r.DeleteClient(a, "c1")
				n, err := m.EndGone(a)
				require.NoError(t, err)
				assert.Zero(t, n, "seen gone once")
				now = now.Add(time.Minute + time.Second)
				n, err = m.EndGone(a)
				require.NoError(t, err)
				assert.Equal(t, 2, n, "deleted: ended")
				got, err := s.Get(a, running.ID)
				require.NoError(t, err)
				assert.Equal(t, ar.EndRemoved, got.EndReason)
			})
		}
	})

	t.Run("DeviceExists", func(t *testing.T) {
		r := newRepos(t)
		r.AddClient(a, "c1", "x")
		for ctx, want := range map[context.Context]bool{a: true, b: false} {
			ok, err := r.Store.DeviceExists(ctx, "c1")
			require.NoError(t, err)
			assert.Equal(t, want, ok, "only in its organization")
		}
		ok, err := r.Store.DeviceExists(a, "c2")
		require.NoError(t, err)
		assert.False(t, ok)
		_, err = r.Store.DeviceExists(context.Background(), "c1")
		assert.Error(t, err, "no organization")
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

// contractKinds checks the kinds of requests: approvals of a recorded terminal, what release 1 reads of them, and
// narrowing in the data.
func contractKinds(t *testing.T, newRepos func(t *testing.T) Repos) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	t.Run("Kinds", func(t *testing.T) {
		s := newRepos(t).Store
		rec := newRequest("c1", "sam", &ar.Service{Host: "10.0.0.7", Port: 22})
		rec.Kind = ar.KindRecordedTerminal
		require.NoError(t, s.Create(a, rec))
		dev := newRequest("c1", "sam", nil)
		require.NoError(t, s.Create(a, dev))
		assert.Equal(t, ar.KindDevice, dev.Kind, "the default")
		got, err := s.Get(a, rec.ID)
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedTerminal, got.Kind)
		assert.Equal(t, &ar.Service{Host: "10.0.0.7", Port: 22}, got.Service, "its own scope")

		_, err = s.Approve(a, rec.ID, "alex", 30, "", ar.PendingFor, ar.KindDevice)
		assert.ErrorIs(t, err, ar.ErrWider, "never wider")
		got, err = s.Approve(a, rec.ID, "alex", 30, "", ar.PendingFor, "")
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedTerminal, got.Kind)

		svc := newRequest("c2", "sam", &ar.Service{Host: "127.0.0.1", Port: 22})
		require.NoError(t, s.Create(a, svc))
		got, err = s.Approve(a, svc.ID, "alex", 30, "", ar.PendingFor, ar.KindRecordedTerminal)
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedTerminal, got.Kind, "narrowed")
		assert.Equal(t, &ar.Service{Host: "127.0.0.1", Port: 22}, got.Service, "with the service asked for")

		running, err := s.Running(a, "sam", "")
		require.NoError(t, err)
		kinds := map[string]string{}
		for _, g := range running {
			kinds[g.ID] = g.Kind
		}
		assert.Equal(t, map[string]string{rec.ID: ar.KindRecordedTerminal, svc.ID: ar.KindRecordedTerminal}, kinds)
		list, err := s.List(a, ar.Filter{RequestedBy: "sam"})
		require.NoError(t, err)
		assert.Len(t, list, 3)
		for _, c := range []struct {
			clients []string
			kind    string
			want    int
		}{
			{nil, ar.KindRecordedTerminal, 2},
			{[]string{rec.ClientID, "gone"}, ar.KindRecordedTerminal, 1},
			{[]string{rec.ClientID, svc.ClientID}, "", 3},
			{[]string{"gone"}, "", 0},
		} {
			list, err = s.List(a, ar.Filter{RequestedBy: "sam", ClientIDs: c.clients, Kind: c.kind})
			require.NoError(t, err)
			assert.Len(t, list, c.want, "%v %s", c.clients, c.kind)
		}

		p, err := s.SetPolicy(a, ar.Policy{GroupID: "site", RecordedTerminalOnly: true, UpdatedBy: "admin"})
		require.NoError(t, err)
		assert.True(t, p.RecordedTerminalOnly)
		policies, err := s.Policies(a)
		require.NoError(t, err)
		require.Len(t, policies, 1)
		assert.True(t, policies[0].RecordedTerminalOnly)
		g, err := s.Gating(a, []string{"c1"})
		require.NoError(t, err)
		require.Len(t, g.Policies, 1)
		assert.True(t, g.Policies[0].RecordedTerminalOnly)
		_, err = s.SetPolicy(a, ar.Policy{GroupID: "site", UpdatedBy: "admin"})
		require.NoError(t, err)
		policies, err = s.Policies(a)
		require.NoError(t, err)
		assert.False(t, policies[0].RecordedTerminalOnly, "turned off again")

		// a client of release 1 sends no recorded_terminal_only: the stored value stays (M1)
		_, err = s.SetPolicy(a, ar.Policy{GroupID: "site", RecordedTerminalOnly: true, UpdatedBy: "admin"})
		require.NoError(t, err)
		p, err = s.SetPolicy(a, ar.Policy{GroupID: "site", ApproverGroup: "approvers", MaxMinutes: 90, KeepRecorded: true, UpdatedBy: "old-ui"})
		require.NoError(t, err)
		assert.True(t, p.RecordedTerminalOnly, "the value in effect")
		assert.Equal(t, 90, p.MaxMinutes)
		policies, err = s.Policies(a)
		require.NoError(t, err)
		assert.True(t, policies[0].RecordedTerminalOnly, "kept")
		assert.Equal(t, "approvers", policies[0].ApproverGroup)
		p, err = s.SetPolicy(a, ar.Policy{GroupID: "lab", RecordedTerminalOnly: true, KeepRecorded: true, UpdatedBy: "old-ui"})
		require.NoError(t, err)
		assert.False(t, p.RecordedTerminalOnly, "a new policy: off")
	})

	t.Run("ReleaseOneLetsNothingThrough", func(t *testing.T) {
		rp := newRepos(t)
		if rp.ReleaseOne == nil {
			t.Skip("no statements of release 1 for this store")
		}
		s, old := rp.Store, rp.ReleaseOne
		// asked as a recorded terminal: a node of release 1 approves it
		asked := newRequest("c1", "sam", nil)
		asked.Kind = ar.KindRecordedTerminal
		require.NoError(t, s.Create(a, asked))
		require.NoError(t, old.Approve(a, asked.ID, "alex"))
		got, err := s.Get(a, asked.ID)
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedTerminal, got.Kind, "still recorded only for this release")
		assert.Nil(t, got.Service)
		// asked as the device, narrowed by this release
		narrowed := newRequest("c1", "sam", nil)
		require.NoError(t, s.Create(a, narrowed))
		_, err = s.Approve(a, narrowed.ID, "alex", 60, "", ar.PendingFor, ar.KindRecordedTerminal)
		require.NoError(t, err)
		// and one of one SSH server
		one := newRequest("c1", "sam", &ar.Service{Host: "127.0.0.1", Port: 22})
		one.Kind = ar.KindRecordedTerminal
		require.NoError(t, s.Create(a, one))
		_, err = s.Approve(a, one.ID, "alex", 60, "", ar.PendingFor, "")
		require.NoError(t, err)

		scopes, err := old.Running(a, "sam")
		require.NoError(t, err)
		require.Len(t, scopes, 3, "release 1 reads them as running approvals ...")
		for _, sc := range scopes {
			for _, use := range []*ar.Service{nil, {Host: "127.0.0.1", Port: 22}, {Host: "localhost", Port: 3389},
				{Host: "", Port: 0}, {Host: "10.0.0.7", Port: 443}} {
				assert.False(t, sc.Covers(use), "... that cover nothing: %+v for %+v", sc, use)
			}
		}

		running, err := s.Running(a, "sam", "c1")
		require.NoError(t, err)
		assert.Len(t, running, 3)
		for _, g := range running {
			assert.Equal(t, ar.KindRecordedTerminal, g.Kind)
		}

		// a device approval is what it was for release 1
		dev := newRequest("c1", "sam", nil)
		require.NoError(t, s.Create(a, dev))
		require.NoError(t, old.Approve(a, dev.ID, "alex"))
		scopes, err = old.Running(a, "sam")
		require.NoError(t, err)
		covering := 0
		for _, sc := range scopes {
			if sc.Covers(nil) {
				covering++
			}
		}
		assert.Equal(t, 1, covering)
	})

	// Narrowed in the data, the requests of the device that wait or run on a device that requires recorded terminals
	// cover nothing for release 1, and stay so (nothing widens them back).
	t.Run("NarrowToRecorded", func(t *testing.T) {
		rp := newRepos(t)
		s := rp.Store
		running := newRequest("c1", "sam", nil)
		pending := newRequest("c1", "sam", &ar.Service{Host: "127.0.0.1", Port: 3389})
		other := newRequest("c2", "sam", nil)
		ended := newRequest("c1", "alex", nil)
		for _, r := range []*ar.Request{running, pending, other, ended} {
			require.NoError(t, s.Create(a, r))
		}
		for _, r := range []*ar.Request{running, other, ended} {
			_, err := s.Approve(a, r.ID, "admin", 60, "", ar.PendingFor, "")
			require.NoError(t, err)
		}
		_, err := s.End(a, ended.ID, "alex", ar.EndEnded)
		require.NoError(t, err)

		none, err := s.NarrowToRecorded(a, ar.KindRecordedTerminal, nil)
		require.NoError(t, err)
		assert.Empty(t, none)
		none, err = s.NarrowToRecorded(b, ar.KindRecordedTerminal, []string{"c1"})
		require.NoError(t, err)
		assert.Empty(t, none, "another organization")

		got, err := s.NarrowToRecorded(a, ar.KindRecordedTerminal, []string{"c1"})
		require.NoError(t, err)
		ids := []string{}
		for _, r := range got {
			ids = append(ids, r.ID)
			assert.Equal(t, ar.KindRecordedTerminal, r.Kind)
		}
		assert.ElementsMatch(t, []string{running.ID, pending.ID}, ids)
		p, err := s.Get(a, pending.ID)
		require.NoError(t, err)
		assert.Equal(t, &ar.Service{Host: "127.0.0.1", Port: 3389}, p.Service, "the scope is kept")
		for id, kind := range map[string]string{other.ID: ar.KindDevice, ended.ID: ar.KindDevice} {
			r, err := s.Get(a, id)
			require.NoError(t, err)
			assert.Equal(t, kind, r.Kind, "not narrowed")
		}
		again, err := s.NarrowToRecorded(a, ar.KindRecordedTerminal, []string{"c1"})
		require.NoError(t, err)
		assert.Empty(t, again, "once")
		// approved now, the pending one is a recorded terminal
		_, err = s.Approve(a, pending.ID, "admin", 60, "", ar.PendingFor, "")
		require.NoError(t, err)

		if old := rp.ReleaseOne; old != nil {
			scopes, err := old.Running(a, "sam")
			require.NoError(t, err)
			require.Len(t, scopes, 3)
			covering := 0
			for _, sc := range scopes {
				for _, use := range []*ar.Service{nil, {Host: "127.0.0.1", Port: 22}, {Host: "127.0.0.1", Port: 3389}} {
					if sc.Covers(use) {
						covering++
						break
					}
				}
			}
			assert.Equal(t, 1, covering, "release 1 reads only c2's approval as covering anything")
		}
	})

	// Recorded desktops and recorded sessions (both) are stored as recorded terminals are; an approval narrows recorded
	// sessions to a terminal or a desktop, never the other way, and never one recorded kind into another.
	t.Run("RecordedDesktopKinds", func(t *testing.T) {
		rp := newRepos(t)
		s := rp.Store
		desk := newRequest("c1", "sam", &ar.Service{Host: "10.0.0.7", Port: 3389})
		desk.Kind = ar.KindRecordedDesktop
		both := newRequest("c1", "sam", nil)
		both.Kind = ar.KindRecordedSession
		both2 := newRequest("c1", "sam", nil)
		both2.Kind = ar.KindRecordedSession
		dev := newRequest("c2", "sam", nil)
		for _, r := range []*ar.Request{desk, both, both2, dev} {
			require.NoError(t, s.Create(a, r))
		}
		got, err := s.Get(a, desk.ID)
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedDesktop, got.Kind)
		assert.Equal(t, &ar.Service{Host: "10.0.0.7", Port: 3389}, got.Service, "its own scope")
		for _, kind := range []string{ar.KindDevice, ar.KindRecordedTerminal, ar.KindRecordedSession} {
			_, err = s.Approve(a, desk.ID, "alex", 30, "", ar.PendingFor, kind)
			assert.ErrorIs(t, err, ar.ErrWider, "a desktop never becomes %s", kind)
		}
		_, err = s.Approve(a, both.ID, "alex", 30, "", ar.PendingFor, ar.KindDevice)
		assert.ErrorIs(t, err, ar.ErrWider)
		got, err = s.Approve(a, both.ID, "alex", 30, "", ar.PendingFor, ar.KindRecordedDesktop)
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedDesktop, got.Kind, "narrowed to a part")
		got, err = s.Approve(a, both2.ID, "alex", 30, "", ar.PendingFor, "")
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedSession, got.Kind)
		got, err = s.Approve(a, desk.ID, "alex", 30, "", ar.PendingFor, ar.KindRecordedDesktop)
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedDesktop, got.Kind)
		assert.Equal(t, &ar.Service{Host: "10.0.0.7", Port: 3389}, got.Service)

		narrowed, err := s.NarrowToRecorded(a, ar.KindRecordedDesktop, []string{"c1"})
		require.NoError(t, err)
		require.Len(t, narrowed, 0, "only requests of the device are narrowed")
		devPending := newRequest("c2", "sam", &ar.Service{Host: "127.0.0.1", Port: 3389})
		require.NoError(t, s.Create(a, devPending))
		narrowed, err = s.NarrowToRecorded(a, ar.KindRecordedDesktop, []string{"c2"})
		require.NoError(t, err)
		require.Len(t, narrowed, 2)
		for _, r := range narrowed {
			assert.Equal(t, ar.KindRecordedDesktop, r.Kind)
		}
		got, err = s.Get(a, devPending.ID)
		require.NoError(t, err)
		assert.Equal(t, &ar.Service{Host: "127.0.0.1", Port: 3389}, got.Service, "the scope is kept")
		_, err = s.NarrowToRecorded(a, ar.KindDevice, []string{"c2"})
		assert.Error(t, err, "only to a recorded kind")

		if old := rp.ReleaseOne; old != nil {
			scopes, err := old.Running(a, "sam")
			require.NoError(t, err)
			for _, sc := range scopes {
				for _, use := range []*ar.Service{nil, {Host: "127.0.0.1", Port: 22}, {Host: "127.0.0.1", Port: 3389},
					{Host: "10.0.0.7", Port: 3389}} {
					assert.False(t, sc.Covers(use), "release 1 reads them as covering nothing: %+v for %+v", sc, use)
				}
			}
		}
	})

	// A group's recorded kind: set with the flag, kept by a client of release 2 that sends only the flag, and by one of
	// release 1 that sends neither; gone when the flag is turned off.
	t.Run("PolicyRecordedKind", func(t *testing.T) {
		s := newRepos(t).Store
		recorded := func(ctx context.Context) (bool, string) {
			t.Helper()
			policies, err := s.Policies(ctx)
			require.NoError(t, err)
			for _, p := range policies {
				if p.GroupID == "site" {
					return p.RecordedTerminalOnly, p.RecordedKind
				}
			}
			t.Fatalf("no policy")
			return false, ""
		}
		p, err := s.SetPolicy(a, ar.Policy{GroupID: "site", RecordedTerminalOnly: true, RecordedKind: ar.KindRecordedDesktop, UpdatedBy: "admin"})
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedDesktop, p.RecordedKind)
		on, kind := recorded(a)
		assert.True(t, on)
		assert.Equal(t, ar.KindRecordedDesktop, kind)
		g, err := s.Gating(a, nil)
		require.NoError(t, err)
		require.Len(t, g.Policies, 1)
		assert.Equal(t, ar.KindRecordedDesktop, g.Policies[0].Recorded())

		// release 2's page saves the group with the flag on: the kind stays
		p, err = s.SetPolicy(a, ar.Policy{GroupID: "site", RecordedTerminalOnly: true, KeepKind: true, MaxMinutes: 30, UpdatedBy: "old-ui"})
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedDesktop, p.RecordedKind, "the value in effect")
		_, kind = recorded(a)
		assert.Equal(t, ar.KindRecordedDesktop, kind)
		// release 1's page sends neither
		_, err = s.SetPolicy(a, ar.Policy{GroupID: "site", KeepRecorded: true, MaxMinutes: 60, UpdatedBy: "older-ui"})
		require.NoError(t, err)
		on, kind = recorded(a)
		assert.True(t, on)
		assert.Equal(t, ar.KindRecordedDesktop, kind)
		// turned off, then on again by release 2's page: recorded terminals, as that page says
		_, err = s.SetPolicy(a, ar.Policy{GroupID: "site", KeepKind: true, UpdatedBy: "old-ui"})
		require.NoError(t, err)
		on, kind = recorded(a)
		assert.False(t, on)
		assert.Equal(t, "", kind)
		p, err = s.SetPolicy(a, ar.Policy{GroupID: "site", RecordedTerminalOnly: true, KeepKind: true, UpdatedBy: "old-ui"})
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedTerminal, p.RecordedKind)
		_, kind = recorded(a)
		assert.Equal(t, ar.KindRecordedTerminal, kind)
		// both, and a new group of release 2's page
		_, err = s.SetPolicy(a, ar.Policy{GroupID: "site", RecordedTerminalOnly: true, RecordedKind: ar.KindRecordedSession, UpdatedBy: "admin"})
		require.NoError(t, err)
		_, kind = recorded(a)
		assert.Equal(t, ar.KindRecordedSession, kind)
		p, err = s.SetPolicy(a, ar.Policy{GroupID: "lab", RecordedTerminalOnly: true, KeepKind: true, UpdatedBy: "old-ui"})
		require.NoError(t, err)
		assert.Equal(t, ar.KindRecordedTerminal, p.RecordedKind)
		_, err = s.SetPolicy(a, ar.Policy{GroupID: "x", RecordedKind: ar.KindRecordedDesktop, UpdatedBy: "admin"})
		assert.Error(t, err, "a kind without the flag")
		_, err = s.SetPolicy(a, ar.Policy{GroupID: "x", RecordedTerminalOnly: true, RecordedKind: "recorded_hologram", UpdatedBy: "admin"})
		assert.Error(t, err, "a kind this release doesn't know")
		policies, err := s.Policies(b)
		require.NoError(t, err)
		assert.Empty(t, policies, "another organization")
	})

	// A group that requires recorded terminals narrows, in the data, the approvals of its devices wherever they are
	// stored, also of a new client ID held by the credential (Manager.NarrowRequired, as the sweep runs it).
	t.Run("NarrowRequiredWhereverStored", func(t *testing.T) {
		for _, placement := range Placements {
			t.Run(placement, func(t *testing.T) {
				r := newRepos(t)
				s := r.Store
				if !r.Place(a, placement, "c1", "box") {
					t.Skip("the store keeps devices as clients only")
				}
				r.Place(a, placement, "free", "own")
				_, err := s.SetPolicy(a, ar.Policy{GroupID: "site", RecordedTerminalOnly: true, UpdatedBy: "admin"})
				require.NoError(t, err)
				require.NoError(t, s.NoteMembers(a, map[string][]string{"c1": {"site"}}))
				r.Place(a, placement, "c1-new", "box") // after: held by the credential
				ids := map[string]string{}
				for _, c := range []string{"c1", "c1-new", "free"} {
					req := newRequest(c, "sam", nil)
					require.NoError(t, s.Create(a, req))
					_, err := s.Approve(a, req.ID, "admin", 60, "", ar.PendingFor, "")
					require.NoError(t, err)
					ids[c] = req.ID
				}

				narrowed, err := ar.New(ar.Options{Store: s}).NarrowRequired(a)
				require.NoError(t, err)
				got := []string{}
				for _, n := range narrowed {
					got = append(got, n.ClientID)
				}
				assert.ElementsMatch(t, []string{"c1", "c1-new"}, got)
				for c, kind := range map[string]string{"c1": ar.KindRecordedTerminal, "c1-new": ar.KindRecordedTerminal, "free": ar.KindDevice} {
					req, err := s.Get(a, ids[c])
					require.NoError(t, err)
					assert.Equal(t, kind, req.Kind, c)
				}
				if old := r.ReleaseOne; old != nil {
					scopes, err := old.Running(a, "sam")
					require.NoError(t, err)
					covering := 0
					for _, sc := range scopes {
						if sc.Covers(nil) {
							covering++
						}
					}
					assert.Equal(t, 1, covering, "release 1 reads only the free device's approval as the device")
				}
				// the policy turned off: nothing is widened
				_, err = s.SetPolicy(a, ar.Policy{GroupID: "site", UpdatedBy: "admin"})
				require.NoError(t, err)
				req, err := s.Get(a, ids["c1"])
				require.NoError(t, err)
				assert.Equal(t, ar.KindRecordedTerminal, req.Kind)
			})
		}
	})
}
