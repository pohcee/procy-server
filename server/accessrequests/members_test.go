package accessrequests_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/models"
)

// A device that matched a group that needs approval keeps needing it after what it reports no longer matches, until
// an administrator releases it; the sweep marks it once.
func TestGatingSticks(t *testing.T) {
	h := newHarness(t, true)
	before := fakeGroups{group("site", "c1", "c2"), group("office", "c3")}
	after := fakeGroups{group("site", "c2"), group("office", "c1", "c3")} // c1 now reports something else
	c1 := h.clients["c1"]
	all := []*clientdata.Client{c1, h.clients["c2"], h.clients["c3"]}

	left, err := h.m.Reconcile(ctxA, all, before)
	require.NoError(t, err)
	assert.Empty(t, left)
	_, err = h.m.Allow(ctxA, vendor, c1, after, device)
	requireRefused(t, err, "held: it matched the group")

	left, err = h.m.Reconcile(ctxA, all, after)
	require.NoError(t, err)
	require.Len(t, left, 1)
	assert.Equal(t, "c1", left[0].ClientID)
	assert.Equal(t, "site", left[0].GroupID)
	left, err = h.m.Reconcile(ctxA, all, after)
	require.NoError(t, err)
	assert.Empty(t, left, "marked once")
	held, err := h.m.Held(ctxA)
	require.NoError(t, err)
	require.Len(t, held, 1)
	assert.NotNil(t, held[0].LeftAt)

	// a restarted node knows it
	_, err = h.manager(time.Now).Allow(ctxA, vendor, c1, after, device)
	requireRefused(t, err)
	r := h.ask(ctxA, t, vendor, "c1", nil, 30)
	assert.NotEmpty(t, r.ID, "it can be asked for, as a device that needs approval")

	assert.Equal(t, 409, status(h.m.Release(ctxA, "site", "c1", c1, before)), "it matches: nothing to release")
	require.NoError(t, h.m.Release(ctxA, "site", "c1", c1, after))
	assert.Equal(t, 404, status(h.m.Release(ctxA, "site", "c1", c1, after)))
	_, err = h.m.Allow(ctxA, vendor, c1, after, device)
	assert.NoError(t, err, "released")

	// matching again ends the mark
	_, err = h.m.Reconcile(ctxA, all, before)
	require.NoError(t, err)
	_, err = h.m.Reconcile(ctxA, all, after)
	require.NoError(t, err)
	_, err = h.m.Reconcile(ctxA, all, before)
	require.NoError(t, err)
	held, err = h.m.Held(ctxA)
	require.NoError(t, err)
	assert.Empty(t, held)

	// turning the setting off forgets them
	_, err = h.m.DeletePolicy(ctxA, "site")
	require.NoError(t, err)
	_, err = h.store.SetPolicy(ctxA, ar.Policy{GroupID: "site", MaxMinutes: 60, UpdatedBy: "admin"})
	require.NoError(t, err)
	_, err = h.m.Allow(ctxA, vendor, c1, after, device)
	assert.NoError(t, err, "a new setting starts with what matches")
}

// A device that flips between matching and not doesn't fill the audit log or the administrators' mailbox: one mail a
// day per device and group, HeldAuditsPerDay audit entries a day.
func TestFlippingDeviceIsQuiet(t *testing.T) {
	h := newHarness(t, true)
	// The count starts anew at midnight UTC: begin at noon, or the test fails late in the day.
	h.advance(h.now.UTC().Truncate(24 * time.Hour).Add(36 * time.Hour).Sub(h.now))
	before := fakeGroups{group("site", "c1", "c2")}
	after := fakeGroups{group("site", "c2")}
	all := []*clientdata.Client{h.clients["c1"], h.clients["c2"]}
	_, err := h.m.Reconcile(ctxA, all, before)
	require.NoError(t, err)
	day := func() (changes, audits, mails int) {
		for i := 0; i < 2*ar.HeldAuditsPerDay; i++ {
			left, err := h.m.Reconcile(ctxA, all, after)
			require.NoError(t, err)
			require.Len(t, left, 1, "each real change")
			changes++
			if left[0].Audit {
				audits++
			}
			if left[0].Mail {
				mails++
			}
			_, err = h.m.Reconcile(ctxA, all, before)
			require.NoError(t, err)
			h.advance(time.Minute)
		}
		return
	}
	changes, audits, mails := day()
	assert.Equal(t, 2*ar.HeldAuditsPerDay, changes)
	assert.Equal(t, ar.HeldAuditsPerDay, audits)
	assert.Equal(t, 1, mails)
	h.advance(24 * time.Hour)
	_, audits, mails = day()
	assert.Equal(t, ar.HeldAuditsPerDay, audits, "again the next day")
	assert.Equal(t, 1, mails)
}

// The process that holds a device records what it matches at its connect: one that enters a group and leaves again
// before any sweep is held too. The device's ID is what counts: it comes back with it.
func TestEnteredAndLeftBetweenSweeps(t *testing.T) {
	h := newHarness(t, true)
	guard := ar.NewPortGuard(h.store.Store, fakeGroups{group("site", "c3")}, nil)
	guard.NoteIn(ctxA, h.clients["c3"]) // it reported something that matched, at a connect
	_, err := h.m.Allow(ctxA, vendor, h.clients["c3"], fakeGroups{group("site", "c1", "c2")}, device)
	requireRefused(t, err)
	_, err = h.m.Allow(ctxB, vendor, h.clients["c3"], fakeGroups{group("site", "c1", "c2")}, device)
	assert.NoError(t, err, "not in another organization")
	requireRefused(t, h.m.PortGuard().RefuseIn(ctxA, h.clients["c3"]), "nor a public port")
}

// What an administrator changes takes effect without a release, where it can be told apart from the device's own.
func TestAdministratorsChanges(t *testing.T) {
	h := newHarness(t, true)
	tag := json.RawMessage(`{"or":["plant"]}`)
	tagged := &cgroups.ClientGroup{ID: "tagged", Params: &cgroups.ClientParams{Tag: &tag}}
	_, err := h.store.SetPolicy(ctxA, ar.Policy{GroupID: "tagged", MaxMinutes: 60, UpdatedBy: "admin"})
	require.NoError(t, err)
	groups := fakeGroups{tagged}
	c := h.clients["c3"]
	c.SetAttributes(models.Attributes{Tags: []string{"plant"}})
	require.NoError(t, h.m.NoteMatching(ctxA, []*clientdata.Client{c}, groups))

	// tags an administrator takes away
	after := c.WithAttributes(models.Attributes{})
	released, err := h.m.AttributesChanged(ctxA, c, after, groups)
	require.NoError(t, err)
	assert.Equal(t, []string{"tagged"}, released, "the groups it left, for the audit")
	_, err = h.m.Allow(ctxA, vendor, after, groups, device)
	assert.NoError(t, err, "released by the administrator's change")

	// the group's rules an administrator changes: those that matched the old rules leave; one held that didn't stays
	site := group("site", "c1", "c2")
	require.NoError(t, h.m.NoteMatching(ctxA, []*clientdata.Client{h.clients["c1"]}, fakeGroups{site}))
	require.NoError(t, h.m.NoteMatching(ctxA, []*clientdata.Client{h.clients["c3"]}, fakeGroups{group("site", "c3")}))
	changed := group("site", "c2")
	all := []*clientdata.Client{h.clients["c1"], h.clients["c2"], h.clients["c3"]}
	left, err := h.m.GroupChanged(ctxA, site, changed, all)
	require.NoError(t, err)
	assert.Equal(t, []string{"c1"}, left, "only c1: c3 left by itself and stays held")
	_, err = h.m.Allow(ctxA, vendor, h.clients["c1"], fakeGroups{changed}, device)
	assert.NoError(t, err, "c1 left with the administrator's change")
	_, err = h.m.Allow(ctxA, vendor, h.clients["c3"], fakeGroups{changed}, device)
	requireRefused(t, err, "c3 had left by itself before: still held")
}

// The sweep ends the approvals and requests of devices that no longer exist (deleted while a node was down, or by a
// process that couldn't end them): only when the store says so, on two sweeps at least a minute apart. A cache that
// doesn't have the device, or a store that can't be read, ends nothing.
func TestEndGone(t *testing.T) {
	h := newHarness(t, true)
	for _, id := range []string{"c1", "c2"} {
		h.store.addClient(ctxA, id, "auth-"+id)
	}
	running := h.ask(ctxA, t, vendor, "c1", nil, 30)
	h.approve(ctxA, t, admin, running.ID, 0)
	waiting := h.ask(ctxA, t, member, "c1", nil, 30)
	kept := h.ask(ctxA, t, vendor, "c2", nil, 30)
	sweep := func() int {
		n, err := h.m.EndGone(ctxA)
		require.NoError(t, err)
		return n
	}

	// a cache that doesn't have them (another node's, a tenant whose devices failed to load)
	delete(h.clients, "c1")
	delete(h.clients, "c2")
	assert.Zero(t, sweep())
	h.advance(2 * time.Minute)
	assert.Zero(t, sweep(), "the store has them")

	// the store can't be read
	h.store.deleteClient(ctxA, "c1")
	h.store.existsErr = errors.New("database away")
	for i := 0; i < 3; i++ {
		_, err := h.m.EndGone(ctxA)
		assert.Error(t, err)
		h.advance(2 * time.Minute)
	}
	h.store.existsErr = nil

	// gone: on the first sweep that sees it nothing yet, nor within a minute
	assert.Zero(t, sweep())
	h.advance(30 * time.Second)
	assert.Zero(t, sweep())
	h.advance(31 * time.Second)
	assert.Equal(t, 2, sweep())
	for id, want := range map[string]string{running.ID: ar.StateApproved, waiting.ID: ar.StateCancelled, kept.ID: ar.StatePending} {
		v, err := h.m.Get(ctxA, admin, id)
		require.NoError(t, err)
		assert.Equal(t, want, v.State, id)
		if id == running.ID {
			assert.False(t, v.Running)
			assert.Equal(t, ar.EndRemoved, v.EndReason)
		}
	}
	assert.Zero(t, sweep())

	// one that comes back in between starts over
	h.clients["c2"] = repotest.StoreClient("c2", nil)
	again := h.ask(ctxA, t, member, "c2", nil, 30)
	h.store.deleteClient(ctxA, "c2")
	assert.Zero(t, sweep())
	h.store.addClient(ctxA, "c2", "auth-c2")
	h.advance(2 * time.Minute)
	assert.Zero(t, sweep())
	h.store.deleteClient(ctxA, "c2")
	h.advance(2 * time.Minute)
	assert.Zero(t, sweep(), "seen gone once since it came back")
	v, err := h.m.Get(ctxA, admin, again.ID)
	require.NoError(t, err)
	assert.Equal(t, ar.StatePending, v.State)
}

// The administrators are emailed once of the devices the sweep found no longer matching.
func TestMailHeld(t *testing.T) {
	h := newHarness(t, true)
	h.m.MailHeld(ctxA, nil, nil)
	assert.Empty(t, h.mail.to(), "nothing to tell")
	h.m.MailHeld(ctxA, []ar.HeldChange{{Member: ar.Member{GroupID: "site", ClientID: "c1"}, Mail: true},
		{Member: ar.Member{GroupID: "site", ClientID: "gone"}, Mail: true}, {Member: ar.Member{GroupID: "site", ClientID: "c2"}}},
		map[string]string{"c1": "Printer"})
	assert.Equal(t, []string{admin.Username}, h.mail.to(), "administrators only")
	body := h.mail.sent[0].body
	assert.Contains(t, body, "- Printer, client group site")
	assert.Contains(t, body, "- gone, client group site", "a device without a name by its ID")
	assert.NotContains(t, body, "c2", "already mailed today")

	// several held through one credential in a sweep: one mail lists them
	h.mail.sent = nil
	h.m.MailHeld(ctxA, []ar.HeldChange{{Member: ar.Member{GroupID: "site", ClientID: "n1", ViaAuth: true}, Mail: true},
		{Member: ar.Member{GroupID: "site", ClientID: "n2", ViaAuth: true}, Mail: true}}, nil)
	require.Len(t, h.mail.sent, 1)
	assert.Contains(t, h.mail.sent[0].body, "- n1, client group site")
	assert.Contains(t, h.mail.sent[0].body, "- n2, client group site")
	assert.NotContains(t, h.mail.sent[0].subject, "\n")
}
