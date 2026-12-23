package accessrequests_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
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
	require.NoError(t, h.m.AttributesChanged(ctxA, c, after, groups))
	_, err = h.m.Allow(ctxA, vendor, after, groups, device)
	assert.NoError(t, err, "released by the administrator's change")

	// the group's rules an administrator changes: those that matched the old rules leave; one held that didn't stays
	site := group("site", "c1", "c2")
	require.NoError(t, h.m.NoteMatching(ctxA, []*clientdata.Client{h.clients["c1"]}, fakeGroups{site}))
	require.NoError(t, h.m.NoteMatching(ctxA, []*clientdata.Client{h.clients["c3"]}, fakeGroups{group("site", "c3")}))
	changed := group("site", "c2")
	all := []*clientdata.Client{h.clients["c1"], h.clients["c2"], h.clients["c3"]}
	require.NoError(t, h.m.GroupChanged(ctxA, site, changed, all))
	_, err = h.m.Allow(ctxA, vendor, h.clients["c1"], fakeGroups{changed}, device)
	assert.NoError(t, err, "c1 left with the administrator's change")
	_, err = h.m.Allow(ctxA, vendor, h.clients["c3"], fakeGroups{changed}, device)
	requireRefused(t, err, "c3 had left by itself before: still held")
}

// The sweep ends the approvals and requests of devices that no longer exist (deleted while a node was down, or by a
// process that couldn't end them).
func TestEndGone(t *testing.T) {
	h := newHarness(t, true)
	running := h.ask(ctxA, t, vendor, "c1", nil, 30)
	h.approve(ctxA, t, admin, running.ID, 0)
	waiting := h.ask(ctxA, t, member, "c1", nil, 30)
	kept := h.ask(ctxA, t, vendor, "c2", nil, 30)
	delete(h.clients, "c1")

	n, err := h.m.EndGone(ctxA)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	for id, want := range map[string]string{running.ID: ar.StateApproved, waiting.ID: ar.StateCancelled, kept.ID: ar.StatePending} {
		v, err := h.m.Get(ctxA, admin, id)
		require.NoError(t, err)
		assert.Equal(t, want, v.State, id)
		if id == running.ID {
			assert.False(t, v.Running)
			assert.Equal(t, ar.EndRemoved, v.EndReason)
		}
	}
	n, err = h.m.EndGone(ctxA)
	require.NoError(t, err)
	assert.Zero(t, n)
}

// The administrators are emailed once of the devices the sweep found no longer matching.
func TestMailHeld(t *testing.T) {
	h := newHarness(t, true)
	h.m.MailHeld(ctxA, nil, nil)
	assert.Empty(t, h.mail.to(), "nothing to tell")
	h.m.MailHeld(ctxA, []ar.Member{{GroupID: "site", ClientID: "c1"}, {GroupID: "site", ClientID: "gone"}},
		map[string]string{"c1": "Printer"})
	assert.Equal(t, []string{admin.Username}, h.mail.to(), "administrators only")
	body := h.mail.sent[0].body
	assert.Contains(t, body, "- Printer, client group site")
	assert.Contains(t, body, "- gone, client group site", "a device without a name by its ID")
	assert.NotContains(t, h.mail.sent[0].subject, "\n")
}
