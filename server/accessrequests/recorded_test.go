package accessrequests_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
)

var (
	sam  = &users.User{Username: "sam@example.com", Groups: []string{"vendors"}}
	alex = &users.User{Username: "alex@example.com", Groups: []string{"site-approvers", "vendors"}}
)

// every way in that isn't a recorded terminal, for a device whose SSH server is 127.0.0.1:22
var notTerminal = []clients.Use{
	{Kind: clients.UseDevice},
	{Kind: clients.UseService, Host: "127.0.0.1", Port: 22},
	{Kind: clients.UseService, Host: "127.0.0.1", Port: 3389},
	{Kind: clients.UseSchedule},
	{Kind: clients.UsePublicPort},
	{Kind: clients.UseKind(99)},
}

var terminal = clients.Use{Kind: clients.UseRecordedTerminal, Host: "127.0.0.1", Port: 22}

func (h *harness) askKind(ctx context.Context, t *testing.T, u *users.User, clientID, kind string, service *ar.Service) *ar.Request {
	t.Helper()
	r, err := h.m.Ask(ctx, ar.Actor{User: u}, ar.Ask{ClientID: clientID, Kind: kind, Service: service, Reason: "look at the logs", Minutes: 60})
	require.NoError(t, err)
	return r
}

func TestRecordedTerminalAllowsTheTerminalOnly(t *testing.T) {
	h := newHarness(t, true)
	r := h.askKind(ctxA, t, sam, "c1", ar.KindRecordedTerminal, nil)
	assert.Equal(t, ar.KindRecordedTerminal, r.Kind)
	v := h.approve(ctxA, t, alex, r.ID, 0)
	assert.Equal(t, ar.KindRecordedTerminal, v.Kind)

	until, err := h.allow(ctxA, sam, "c1", terminal)
	require.NoError(t, err)
	assert.WithinDuration(t, h.now.Add(time.Hour), until, 5*time.Second)
	for _, use := range notTerminal {
		_, err := h.allow(ctxA, sam, "c1", use)
		requireRefused(t, err, use)
		if use.Kind == clients.UseDevice {
			assert.Contains(t, err.Error(), "recorded terminal in the browser only", "the refusal says why")
		}
	}

	refused, err := h.m.Refused(ctxA, sam, []*clientdata.Client{h.clients["c1"]}, fakeGroups{group("site", "c1", "c2")})
	require.NoError(t, err)
	assert.True(t, refused["c1"], "no vault values, no saving, no new host key")

	_, ok, err := h.m.ApprovedUntil(ctxA, ar.Target{Username: sam.Username, ClientID: "c1"})
	require.NoError(t, err)
	assert.False(t, ok, "never the device for agents and other features")
	_, ok, err = h.m.ApprovedUntil(ctxA, ar.Target{Username: sam.Username, ClientID: "c1", Service: &ar.Service{Host: "127.0.0.1", Port: 22}})
	require.NoError(t, err)
	assert.False(t, ok, "nor a service")

	_, err = h.allow(ctxA, sam, "c2", terminal)
	requireRefused(t, err, "another device")
	_, err = h.allow(ctxB, sam, "c1", terminal)
	requireRefused(t, err, "another organization")

	h.advance(61 * time.Minute)
	_, err = h.allow(ctxA, sam, "c1", terminal)
	requireRefused(t, err, "ends on time")
}

func TestRecordedTerminalOfOneSSHServer(t *testing.T) {
	h := newHarness(t, true)
	r := h.askKind(ctxA, t, sam, "c1", ar.KindRecordedTerminal, &ar.Service{Host: "10.0.0.7", Port: 22})
	h.approve(ctxA, t, alex, r.ID, 0)
	_, err := h.allow(ctxA, sam, "c1", clients.Use{Kind: clients.UseRecordedTerminal, Host: "10.0.0.7", Port: 22})
	assert.NoError(t, err)
	_, err = h.allow(ctxA, sam, "c1", terminal)
	requireRefused(t, err, "another SSH server")
	_, err = h.allow(ctxA, sam, "c1", clients.Use{Kind: clients.UseService, Host: "10.0.0.7", Port: 22})
	requireRefused(t, err, "not unrecorded")
}

func TestDeviceApprovalAllowsARecordedTerminalToo(t *testing.T) {
	h := newHarness(t, true)
	r := h.askKind(ctxA, t, sam, "c1", "", nil)
	assert.Equal(t, ar.KindDevice, r.Kind, "the default")
	h.approve(ctxA, t, alex, r.ID, 0)
	for _, use := range []clients.Use{device, terminal, {Kind: clients.UseService, Host: "127.0.0.1", Port: 22}} {
		_, err := h.allow(ctxA, sam, "c1", use)
		assert.NoError(t, err, use)
	}
}

func TestNarrowNeverWiden(t *testing.T) {
	h := newHarness(t, true)
	r := h.askKind(ctxA, t, sam, "c1", ar.KindDevice, &ar.Service{Host: "127.0.0.1", Port: 22})
	v, err := h.m.Decide(ctxA, signedIn(alex), r.ID, ar.Decision{Approve: true, Kind: ar.KindRecordedTerminal})
	require.NoError(t, err)
	assert.Equal(t, ar.KindRecordedTerminal, v.Kind, "narrowed")
	assert.Equal(t, &ar.Service{Host: "127.0.0.1", Port: 22}, v.Service, "the service is kept: never more")
	_, err = h.allow(ctxA, sam, "c1", clients.Use{Kind: clients.UseService, Host: "127.0.0.1", Port: 22})
	requireRefused(t, err)
	_, err = h.allow(ctxA, sam, "c1", terminal)
	assert.NoError(t, err)

	rec := h.askKind(ctxA, t, sam, "c2", ar.KindRecordedTerminal, nil)
	_, err = h.m.Decide(ctxA, signedIn(alex), rec.ID, ar.Decision{Approve: true, Kind: ar.KindDevice})
	assert.Equal(t, 400, status(err), "never wider")
	_, err = h.m.Decide(ctxA, signedIn(alex), rec.ID, ar.Decision{Approve: true, Kind: "screen_only"})
	assert.Equal(t, 400, status(err), "a kind this release doesn't know")
	got, err := h.m.Get(ctxA, alex, rec.ID)
	require.NoError(t, err)
	assert.Equal(t, ar.StatePending, got.State, "nothing was decided")

	_, err = h.m.Ask(ctxA, ar.Actor{User: sam}, ar.Ask{ClientID: "c2", Kind: "screen_only", Reason: "x", Minutes: 30})
	assert.Equal(t, 400, status(err), "nobody asks for a kind this release doesn't know")
}

func TestWiderApprovalWinsUnlessThePolicyRequiresRecorded(t *testing.T) {
	h := newHarness(t, true)
	rec := h.askKind(ctxA, t, sam, "c1", ar.KindRecordedTerminal, nil)
	h.approve(ctxA, t, alex, rec.ID, 0)
	dev := h.askKind(ctxA, t, sam, "c1", ar.KindDevice, nil)
	h.approve(ctxA, t, alex, dev.ID, 30)
	_, err := h.allow(ctxA, sam, "c1", device)
	assert.NoError(t, err, "the wider one")
	statuses, err := h.m.Devices(ctxA, sam, []*clientdata.Client{h.clients["c1"]})
	require.NoError(t, err)
	require.Len(t, statuses, 1)
	assert.Equal(t, "device", statuses[0].Scope)
	assert.Equal(t, dev.ID, statuses[0].RequestID)

	// the group now requires recorded terminals only: the device approval counts as one
	_, err = h.store.SetPolicy(ctxA, ar.Policy{GroupID: "site", ApproverGroup: "site-approvers", MaxMinutes: 120,
		RecordedTerminalOnly: true, UpdatedBy: "admin"})
	require.NoError(t, err)
	_, err = h.allow(ctxA, sam, "c1", device)
	requireRefused(t, err, "the policy requires recorded only")
	_, err = h.allow(ctxA, sam, "c1", terminal)
	assert.NoError(t, err)
	statuses, err = h.m.Devices(ctxA, sam, []*clientdata.Client{h.clients["c1"]})
	require.NoError(t, err)
	assert.Equal(t, ar.KindRecordedTerminal, statuses[0].Scope)
	assert.True(t, statuses[0].RecordedTerminalOnly)

	// ending the recorded one leaves the device one, which is still recorded only
	_, err = h.m.End(ctxA, ar.Actor{User: sam}, rec.ID)
	require.NoError(t, err)
	_, err = h.allow(ctxA, sam, "c1", terminal)
	assert.NoError(t, err)
	_, err = h.allow(ctxA, sam, "c1", device)
	requireRefused(t, err)
}

func TestPolicyRequiresRecordedTerminals(t *testing.T) {
	h := newHarness(t, true)
	dev := h.askKind(ctxA, t, sam, "c2", ar.KindDevice, nil) // asked before the policy
	_, err := h.store.SetPolicy(ctxA, ar.Policy{GroupID: "site", ApproverGroup: "site-approvers", MaxMinutes: 120,
		RecordedTerminalOnly: true, UpdatedBy: "admin"})
	require.NoError(t, err)

	r := h.askKind(ctxA, t, sam, "c1", "", nil)
	assert.Equal(t, ar.KindRecordedTerminal, r.Kind, "what the policy allows")
	_, err = h.m.Ask(ctxA, ar.Actor{User: sam}, ar.Ask{ClientID: "c1", Kind: ar.KindDevice, Reason: "x", Minutes: 30})
	assert.Equal(t, 400, status(err), "not the device")

	v := h.approve(ctxA, t, alex, dev.ID, 0)
	assert.Equal(t, ar.KindRecordedTerminal, v.Kind, "approved as the policy requires")
	_, err = h.allow(ctxA, sam, "c2", device)
	requireRefused(t, err)
	_, err = h.allow(ctxA, sam, "c2", terminal)
	assert.NoError(t, err)

	_, err = h.allow(ctxA, admin, "c1", device)
	assert.NoError(t, err, "administrators keep their access")
}

func TestUnknownKindAllowsNothing(t *testing.T) {
	h := newHarness(t, true)
	r := h.askKind(ctxA, t, sam, "c1", ar.KindDevice, nil)
	h.approve(ctxA, t, alex, r.ID, 0)
	// a newer server wrote a kind this one doesn't know (it keeps the marker for the older ones)
	h.store.db(`UPDATE access_requests SET kind = 'screen_only', service_host = '', service_port = -1 WHERE id = ?`, r.ID)
	for _, use := range append(notTerminal, terminal) {
		_, err := h.allow(ctxA, sam, "c1", use)
		requireRefused(t, err, use)
	}
	statuses, err := h.m.Devices(ctxA, sam, []*clientdata.Client{h.clients["c1"]})
	require.NoError(t, err)
	assert.Empty(t, statuses[0].Scope)
}
