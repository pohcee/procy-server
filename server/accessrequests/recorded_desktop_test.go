package accessrequests_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
)

// the desktop of a device whose RDP server is 127.0.0.1:3389, recorded
var desktop = clients.Use{Kind: clients.UseRecordedDesktop, Host: "127.0.0.1", Port: 3389}

// every way in that isn't a recorded terminal or a recorded desktop
var notRecorded = []clients.Use{
	{Kind: clients.UseDevice},
	{Kind: clients.UseService, Host: "127.0.0.1", Port: 22},
	{Kind: clients.UseService, Host: "127.0.0.1", Port: 3389},
	{Kind: clients.UseService, Host: "127.0.0.1", Port: 5900},
	{Kind: clients.UseSchedule},
	{Kind: clients.UsePublicPort},
	{Kind: clients.UseKind(99)},
}

func (h *harness) setRecorded(t *testing.T, kind string) {
	t.Helper()
	_, err := h.store.SetPolicy(ctxA, ar.Policy{GroupID: "site", ApproverGroup: "site-approvers", MaxMinutes: 120,
		RecordedTerminalOnly: kind != "", RecordedKind: kind, UpdatedBy: "admin"})
	require.NoError(t, err)
}

func TestRecordedDesktopAllowsTheDesktopOnly(t *testing.T) {
	h := newHarness(t, true)
	r := h.askKind(ctxA, t, sam, "c1", ar.KindRecordedDesktop, nil)
	assert.Equal(t, ar.KindRecordedDesktop, r.Kind)
	h.approve(ctxA, t, alex, r.ID, 0)

	_, err := h.allow(ctxA, sam, "c1", desktop)
	require.NoError(t, err)
	_, err = h.allow(ctxA, sam, "c1", terminal)
	requireRefused(t, err, "not a terminal")
	assert.Contains(t, err.Error(), "doesn't allow a terminal")
	for _, use := range notRecorded {
		_, err := h.allow(ctxA, sam, "c1", use)
		requireRefused(t, err, use)
	}
	_, err = h.allow(ctxA, sam, "c1", clients.Use{Kind: clients.UseService, Host: "127.0.0.1", Port: 3389})
	assert.Contains(t, err.Error(), "recorded remote desktop on the website only", "the refusal says why")

	_, ok, err := h.m.ApprovedUntil(ctxA, ar.Target{Username: sam.Username, ClientID: "c1"})
	require.NoError(t, err)
	assert.False(t, ok, "never the device for agents and other features")
	g, ok, err := h.m.RecordedDesktop(ctxA, sam.Username, "c1", ar.Service{Host: "127.0.0.1", Port: 3389})
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, r.ID, g.ID, "the recording names the approval")
	_, ok, err = h.m.RecordedTerminal(ctxA, sam.Username, "c1", ar.Service{Host: "127.0.0.1", Port: 22})
	require.NoError(t, err)
	assert.False(t, ok)

	_, err = h.allow(ctxA, sam, "c2", desktop)
	requireRefused(t, err, "another device")
	_, err = h.allow(ctxB, sam, "c1", desktop)
	requireRefused(t, err, "another organization")
	_, err = h.allow(ctxA, vendor, "c1", desktop)
	requireRefused(t, err, "another person")

	h.advance(61 * time.Minute)
	_, err = h.allow(ctxA, sam, "c1", desktop)
	requireRefused(t, err, "ends on time")
}

func TestRecordedTerminalRefusesADesktop(t *testing.T) {
	h := newHarness(t, true)
	r := h.askKind(ctxA, t, sam, "c1", ar.KindRecordedTerminal, nil)
	h.approve(ctxA, t, alex, r.ID, 0)
	_, err := h.allow(ctxA, sam, "c1", desktop)
	requireRefused(t, err)
	assert.Contains(t, err.Error(), "doesn't allow a remote desktop")
	_, err = h.allow(ctxA, sam, "c1", terminal)
	assert.NoError(t, err)
}

func TestRecordedSessionAllowsBothAndNothingElse(t *testing.T) {
	h := newHarness(t, true)
	r := h.askKind(ctxA, t, sam, "c1", ar.KindRecordedSession, nil)
	h.approve(ctxA, t, alex, r.ID, 0)
	for _, use := range []clients.Use{terminal, desktop} {
		_, err := h.allow(ctxA, sam, "c1", use)
		assert.NoError(t, err, use)
	}
	for _, use := range notRecorded {
		_, err := h.allow(ctxA, sam, "c1", use)
		requireRefused(t, err, use)
	}
}

// Two approvals of different kinds for the same device are each what they are: together they allow a recorded
// terminal and a recorded desktop, never the device, a service or anything unrecorded.
func TestTwoKindsDontAddUp(t *testing.T) {
	h := newHarness(t, true)
	term := h.askKind(ctxA, t, sam, "c1", ar.KindRecordedTerminal, &ar.Service{Host: "127.0.0.1", Port: 22})
	h.approve(ctxA, t, alex, term.ID, 0)
	desk := h.askKind(ctxA, t, sam, "c1", ar.KindRecordedDesktop, nil)
	h.approve(ctxA, t, alex, desk.ID, 30)
	for _, use := range notRecorded {
		_, err := h.allow(ctxA, sam, "c1", use)
		requireRefused(t, err, use)
	}
	_, err := h.allow(ctxA, sam, "c1", clients.Use{Kind: clients.UseRecordedTerminal, Host: "10.0.0.9", Port: 22})
	requireRefused(t, err, "the terminal approval is of one SSH server, and the desktop one isn't a terminal")
	until, err := h.allow(ctxA, sam, "c1", desktop)
	require.NoError(t, err)
	assert.WithinDuration(t, h.now.Add(30*time.Minute), until, 5*time.Second, "the desktop's own end")
	_, err = h.allow(ctxA, sam, "c1", terminal)
	assert.NoError(t, err)
	statuses, err := h.m.Devices(ctxA, sam, []*clientdata.Client{h.clients["c1"]})
	require.NoError(t, err)
	assert.Equal(t, ar.KindRecordedDesktop, statuses[0].Scope, "the wider of the two shown")

	_, err = h.m.End(ctxA, ar.Actor{User: sam}, desk.ID)
	require.NoError(t, err)
	_, err = h.allow(ctxA, sam, "c1", desktop)
	requireRefused(t, err, "ended")
}

func TestPolicyOfRecordedDesktops(t *testing.T) {
	h := newHarness(t, true)
	dev := h.askKind(ctxA, t, sam, "c2", ar.KindDevice, nil) // asked before the policy
	both := h.askKind(ctxA, t, sam, "c2", ar.KindRecordedSession, nil)
	h.setRecorded(t, ar.KindRecordedDesktop)

	r := h.askKind(ctxA, t, sam, "c1", "", nil)
	assert.Equal(t, ar.KindRecordedDesktop, r.Kind, "what the policy allows")
	for _, kind := range []string{ar.KindDevice, ar.KindRecordedTerminal, ar.KindRecordedSession} {
		_, err := h.m.Ask(ctxA, ar.Actor{User: sam}, ar.Ask{ClientID: "c1", Kind: kind, Reason: "x", Minutes: 30})
		assert.Equal(t, 400, status(err), kind)
	}

	v := h.approve(ctxA, t, alex, dev.ID, 0)
	assert.Equal(t, ar.KindRecordedDesktop, v.Kind, "approved as the policy requires")
	v = h.approve(ctxA, t, alex, both.ID, 0)
	assert.Equal(t, ar.KindRecordedDesktop, v.Kind, "recorded sessions narrowed to what the policy allows")
	_, err := h.allow(ctxA, sam, "c2", desktop)
	assert.NoError(t, err)
	for _, use := range append(notRecorded, terminal) {
		_, err := h.allow(ctxA, sam, "c2", use)
		requireRefused(t, err, use)
	}
	statuses, err := h.m.Devices(ctxA, sam, []*clientdata.Client{h.clients["c2"]})
	require.NoError(t, err)
	assert.True(t, statuses[0].RecordedTerminalOnly, "release 2's field: recorded only")
	assert.Equal(t, ar.KindRecordedDesktop, statuses[0].RecordedKind)
	assert.Equal(t, ar.KindRecordedDesktop, statuses[0].Scope)
}

// A recorded terminal approved before its group was set to recorded desktops only allows nothing there any more.
func TestPolicyOfDesktopsNarrowsATerminalToNothing(t *testing.T) {
	h := newHarness(t, true)
	r := h.askKind(ctxA, t, sam, "c1", ar.KindRecordedTerminal, nil)
	h.approve(ctxA, t, alex, r.ID, 0)
	h.setRecorded(t, ar.KindRecordedDesktop)
	for _, use := range append(notRecorded, terminal, desktop) {
		_, err := h.allow(ctxA, sam, "c1", use)
		requireRefused(t, err, use)
	}
	statuses, err := h.m.Devices(ctxA, sam, []*clientdata.Client{h.clients["c1"]})
	require.NoError(t, err)
	assert.Empty(t, statuses[0].Scope, "no approval that allows anything")
	// both again: the terminal is allowed
	h.setRecorded(t, ar.KindRecordedSession)
	_, err = h.allow(ctxA, sam, "c1", terminal)
	assert.NoError(t, err)
	_, err = h.allow(ctxA, sam, "c1", desktop)
	requireRefused(t, err)
}

func TestPolicyOfBoth(t *testing.T) {
	h := newHarness(t, true)
	h.setRecorded(t, ar.KindRecordedSession)
	r := h.askKind(ctxA, t, sam, "c1", "", nil)
	assert.Equal(t, ar.KindRecordedSession, r.Kind)
	term := h.askKind(ctxA, t, sam, "c2", ar.KindRecordedTerminal, nil)
	assert.Equal(t, ar.KindRecordedTerminal, term.Kind, "a part is fine")
	_, err := h.m.Ask(ctxA, ar.Actor{User: sam}, ar.Ask{ClientID: "c2", Kind: ar.KindDevice, Reason: "x", Minutes: 30})
	assert.Equal(t, 400, status(err))

	v, err := h.m.Decide(ctxA, signedIn(alex), r.ID, ar.Decision{Approve: true, Kind: ar.KindRecordedTerminal})
	require.NoError(t, err)
	assert.Equal(t, ar.KindRecordedTerminal, v.Kind, "narrowed by the approver")
	_, err = h.allow(ctxA, sam, "c1", desktop)
	requireRefused(t, err)
}

// Two groups of a device, one of recorded terminals only and one of recorded desktops only, allow nothing together.
func TestGroupsThatAllowNothingTogether(t *testing.T) {
	h := newHarness(t, true)
	r := h.askKind(ctxA, t, sam, "c1", ar.KindRecordedSession, nil)
	h.approve(ctxA, t, alex, r.ID, 0)
	h.setRecorded(t, ar.KindRecordedTerminal)
	_, err := h.store.SetPolicy(ctxA, ar.Policy{GroupID: "all", MaxMinutes: 120, RecordedTerminalOnly: true,
		RecordedKind: ar.KindRecordedDesktop, UpdatedBy: "admin"})
	require.NoError(t, err)
	h.m = ar.New(ar.Options{Store: h.store, Clients: h.clients,
		Groups: fakeGroups{group("site", "c1", "c2"), group("all", "c1", "c2", "c3")}, Now: func() time.Time { return h.now },
		Desktops: func(context.Context) string { return "" }})
	for _, use := range append(notRecorded, terminal, desktop) {
		_, err := h.m.Allow(ctxA, sam, h.clients["c1"], fakeGroups{group("site", "c1", "c2"), group("all", "c1", "c2", "c3")}, use)
		requireRefused(t, err, use)
	}
	_, err = h.m.Ask(ctxA, ar.Actor{User: sam}, ar.Ask{ClientID: "c2", Reason: "x", Minutes: 30})
	assert.Equal(t, 400, status(err))
	statuses, err := h.m.Devices(ctxA, sam, []*clientdata.Client{h.clients["c1"]})
	require.NoError(t, err)
	assert.Equal(t, ar.KindNone, statuses[0].RecordedKind)
}

// Nobody chooses a recorded desktop while the server can't record one: asked, or narrowed to by an approver.
func TestRecordedDesktopsUnavailable(t *testing.T) {
	h := newHarness(t, true)
	dev := h.askKind(ctxA, t, sam, "c2", ar.KindDevice, nil)
	h.noDesktops = "The server has no place to keep desktop recordings."
	for _, kind := range []string{ar.KindRecordedDesktop, ar.KindRecordedSession} {
		_, err := h.m.Ask(ctxA, ar.Actor{User: sam}, ar.Ask{ClientID: "c1", Kind: kind, Reason: "x", Minutes: 30})
		assert.Equal(t, 409, status(err), kind)
		assert.Contains(t, err.Error(), "no place to keep desktop recordings")
	}
	h.askKind(ctxA, t, sam, "c1", ar.KindRecordedTerminal, nil)
	_, err := h.m.Decide(ctxA, signedIn(alex), dev.ID, ar.Decision{Approve: true, Kind: ar.KindRecordedDesktop})
	assert.Equal(t, 409, status(err))
	_, err = h.m.Decide(ctxA, signedIn(alex), dev.ID, ar.Decision{Approve: true, Kind: ar.KindRecordedTerminal})
	assert.NoError(t, err, "a terminal still can")
}

func TestNarrowRequiredToDesktops(t *testing.T) {
	h := newHarness(t, true)
	dev := h.askKind(ctxA, t, sam, "c1", ar.KindDevice, &ar.Service{Host: "127.0.0.1", Port: 3389})
	other := h.askKind(ctxB, t, sam, "c1", ar.KindDevice, nil)
	h.setRecorded(t, ar.KindRecordedDesktop)
	require.NoError(t, h.m.NoteMatching(ctxA, []*clientdata.Client{h.clients["c1"], h.clients["c2"]},
		fakeGroups{group("site", "c1", "c2")}))
	narrowed, err := h.m.NarrowRequired(ctxA)
	require.NoError(t, err)
	require.Len(t, narrowed, 1)
	assert.Equal(t, dev.ID, narrowed[0].ID)
	assert.Equal(t, ar.KindRecordedDesktop, narrowed[0].Kind)
	assert.Equal(t, &ar.Service{Host: "127.0.0.1", Port: 3389}, narrowed[0].Service)
	got, err := h.store.Get(ctxB, other.ID)
	require.NoError(t, err)
	assert.Equal(t, ar.KindDevice, got.Kind, "another organization's")
}

// olderNodeTerminal is a recorded terminal asked for by username on clientID as a node of an earlier release does
// (which reads a group of recorded desktops only as one of recorded terminals only), approved unless pending.
func (h *harness) olderNodeTerminal(t *testing.T, id, username, clientID string, pending bool) {
	t.Helper()
	require.NoError(t, h.store.Create(ctxA, &ar.Request{ID: id, ClientID: clientID, RequestedBy: username,
		Kind: ar.KindRecordedTerminal, Reason: "x", Minutes: 60}))
	if !pending {
		_, err := h.store.Approve(ctxA, id, "alex", 60, "", time.Hour, "")
		require.NoError(t, err)
	}
}

func (h *harness) requireState(t *testing.T, id, state, endReason string, running bool) {
	t.Helper()
	r, err := h.store.Get(ctxA, id)
	require.NoError(t, err)
	assert.Equal(t, state, r.State, id)
	assert.Equal(t, running, r.Running(h.now), id)
	if endReason != "" {
		assert.Equal(t, endReason, r.EndReason, id)
		assert.Equal(t, ar.SystemName, r.EndedBy, id)
	}
}

// Where the groups of a device allow no recorded terminal (recorded desktops only, or nothing together), the recorded
// terminals that run end and those that wait are called off, in the data: a node of an earlier release reads such a
// group as one of recorded terminals only, and would let them through. Those it makes later end at the next sweep.
func TestNarrowRequiredEndsTerminalsWhereDesktopsOnly(t *testing.T) {
	h := newHarness(t, true)
	h.olderNodeTerminal(t, "run", "sam", "c1", false)
	h.olderNodeTerminal(t, "wait", "vendor", "c2", true)
	h.olderNodeTerminal(t, "office", "sam", "c3", false)
	h.setRecorded(t, ar.KindRecordedDesktop)
	_, err := h.store.SetPolicy(ctxA, ar.Policy{GroupID: "office", MaxMinutes: 120, RecordedTerminalOnly: true, UpdatedBy: "admin"})
	require.NoError(t, err)
	all := []*clientdata.Client{h.clients["c1"], h.clients["c2"], h.clients["c3"]}
	require.NoError(t, h.m.NoteMatching(ctxA, all, fakeGroups{group("site", "c1", "c2"), group("office", "c3")}))
	got, err := h.m.NarrowRequired(ctxA)
	require.NoError(t, err)
	assert.Len(t, got, 2)
	h.requireState(t, "run", ar.StateApproved, ar.EndRevoked, false)
	h.requireState(t, "wait", ar.StateCancelled, "", false)
	h.requireState(t, "office", ar.StateApproved, "", true)
	assert.Subset(t, h.audit.actions(), []string{ar.ActionEnd, ar.ActionCancel})

	// an older node makes another one later: the next sweep ends it
	h.olderNodeTerminal(t, "later", "sam", "c1", false)
	got, err = h.m.NarrowRequired(ctxA)
	require.NoError(t, err)
	assert.Len(t, got, 1)
	h.requireState(t, "later", ar.StateApproved, ar.EndRevoked, false)
	got, err = h.m.NarrowRequired(ctxA)
	require.NoError(t, err)
	assert.Empty(t, got, "once")

	// recorded desktops and sessions stay
	r := h.askKind(ctxA, t, sam, "c1", ar.KindRecordedDesktop, nil)
	h.approve(ctxA, t, alex, r.ID, 0)
	got, err = h.m.NarrowRequired(ctxA)
	require.NoError(t, err)
	assert.Empty(t, got)
	h.requireState(t, r.ID, ar.StateApproved, "", true)
}

// The same where the groups of a device allow nothing together.
func TestNarrowRequiredEndsTerminalsWhereGroupsAllowNothing(t *testing.T) {
	h := newHarness(t, true)
	h.olderNodeTerminal(t, "run", "sam", "c1", false)
	h.olderNodeTerminal(t, "wait", "vendor", "c3", true)
	h.setRecorded(t, ar.KindRecordedTerminal)
	_, err := h.store.SetPolicy(ctxA, ar.Policy{GroupID: "all", MaxMinutes: 120, RecordedTerminalOnly: true,
		RecordedKind: ar.KindRecordedDesktop, UpdatedBy: "admin"})
	require.NoError(t, err)
	groups := fakeGroups{group("site", "c1", "c2"), group("all", "c1", "c2", "c3")}
	require.NoError(t, h.m.NoteMatching(ctxA, []*clientdata.Client{h.clients["c1"], h.clients["c2"], h.clients["c3"]}, groups))
	_, err = h.m.NarrowRequired(ctxA)
	require.NoError(t, err)
	h.requireState(t, "run", ar.StateApproved, ar.EndRevoked, false)
	h.requireState(t, "wait", ar.StateCancelled, "", false)
}

// More requests than a list returns, on devices that allow terminals, don't hide an older one that has to end.
func TestNarrowRequiredFindsAnOldTerminalAmongMany(t *testing.T) {
	h := newHarness(t, true)
	h.olderNodeTerminal(t, "old", "sam", "c1", false)
	h.olderNodeTerminal(t, "old-wait", "vendor", "c1", true)
	h.now = h.now.Add(time.Second)
	for i := range ar.DefaultListLimit {
		h.olderNodeTerminal(t, fmt.Sprintf("run-%d", i), fmt.Sprintf("u%d", i), "c3", false)
		h.olderNodeTerminal(t, fmt.Sprintf("wait-%d", i), fmt.Sprintf("w%d", i), "c3", true)
	}
	h.setRecorded(t, ar.KindRecordedDesktop)
	_, err := h.store.SetPolicy(ctxA, ar.Policy{GroupID: "office", MaxMinutes: 120, RecordedTerminalOnly: true, UpdatedBy: "admin"})
	require.NoError(t, err)
	require.NoError(t, h.m.NoteMatching(ctxA, []*clientdata.Client{h.clients["c1"], h.clients["c3"]},
		fakeGroups{group("site", "c1"), group("office", "c3")}))
	got, err := h.m.NarrowRequired(ctxA)
	require.NoError(t, err)
	assert.Len(t, got, 2)
	h.requireState(t, "old", ar.StateApproved, ar.EndRevoked, false)
	h.requireState(t, "old-wait", ar.StateCancelled, "", false)
	h.requireState(t, "run-0", ar.StateApproved, "", true)
}
