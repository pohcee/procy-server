package accessrequests_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/tenant"
)

var (
	ctxA = repotest.Ctx(repotest.TenantA)
	ctxB = repotest.Ctx(repotest.TenantB)
)

type fakeClients map[string]*clientdata.Client

func (f fakeClients) GetByID(_ context.Context, id string) (*clientdata.Client, error) {
	return f[id], nil
}

type fakeGroups []*cgroups.ClientGroup

func (f fakeGroups) GetAll(context.Context) ([]*cgroups.ClientGroup, error) { return f, nil }

type fakeUsers []*users.User

func (f fakeUsers) GetAll(context.Context) ([]*users.User, error) { return f, nil }

type sent struct{ to, subject, body string }

type fakeMail struct {
	mu   sync.Mutex
	sent []sent
}

func (m *fakeMail) Mail(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, sent{to, subject, body})
	return nil
}

func (m *fakeMail) to() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []string{}
	for _, s := range m.sent {
		out = append(out, s.to)
	}
	return out
}

type fakeAudit struct {
	mu     sync.Mutex
	events []ar.Event
}

func (a *fakeAudit) Record(_ context.Context, e ar.Event) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, e)
}

func (a *fakeAudit) actions() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []string{}
	for _, e := range a.events {
		out = append(out, e.Action)
	}
	return out
}

var (
	admin    = &users.User{Username: "admin@example.com", Groups: []string{users.Administrators}}
	vendor   = &users.User{Username: "vendor@example.com", Groups: []string{"vendors"}}
	approver = &users.User{Username: "approver@example.com", Groups: []string{"site-approvers", "vendors"}}
	member   = &users.User{Username: "member", Groups: []string{"vendors"}, TwoFASendTo: "member@example.com"}
	noMail   = &users.User{Username: "noreply", Groups: []string{users.Administrators}}
)

type harness struct {
	m       *ar.Manager
	store   *storeRepos
	mail    *fakeMail
	audit   *fakeAudit
	now     time.Time // the manager's clock
	clients fakeClients
	// noDesktops is why recorded desktops can't be chosen now ("": they can)
	noDesktops string
}

type storeRepos struct {
	ar.Store
	advance   func(time.Duration)
	addClient func(ctx context.Context, id, clientAuthID string)
	db        func(q string, args ...any)
	existsErr error // DeviceExists fails with it
}

// DeviceExists is the store's, or existsErr.
func (s *storeRepos) DeviceExists(ctx context.Context, clientID string) (bool, error) {
	if s.existsErr != nil {
		return false, s.existsErr
	}
	return s.Store.DeviceExists(ctx, clientID)
}

func (s *storeRepos) deleteClient(ctx context.Context, id string) {
	tid, _ := tenant.FromContext(ctx)
	s.db("DELETE FROM clients WHERE tenant_id = ? AND id = ?", string(tid), id)
}

func group(id string, clientIDs ...string) *cgroups.ClientGroup {
	values := cgroups.ParamValues{}
	for _, c := range clientIDs {
		values = append(values, cgroups.Param(c))
	}
	return &cgroups.ClientGroup{ID: id, Params: &cgroups.ClientParams{ClientID: &values}, AllowedUserGroups: []string{"vendors"}}
}

// newHarness: c1 and c2 are in the group "site", c3 in "office"; the policy of "site" is on, with approvers
// site-approvers and at most 2 hours, unless off.
func newHarness(t *testing.T, on bool) *harness {
	t.Helper()
	repos := newSQLite(t)
	h := &harness{store: &storeRepos{Store: repos.Store, advance: repos.Advance, addClient: repos.AddClient, db: repos.Exec}, mail: &fakeMail{}, audit: &fakeAudit{},
		now: time.Now(), clients: fakeClients{}}
	for _, id := range []string{"c1", "c2", "c3"} {
		h.clients[id] = repotest.StoreClient(id, nil)
	}
	h.m = h.manager(func() time.Time { return h.now })
	if on {
		for _, ctx := range []context.Context{ctxA, ctxB} {
			_, err := repos.Store.SetPolicy(ctx, ar.Policy{GroupID: "site", ApproverGroup: "site-approvers", MaxMinutes: 120, UpdatedBy: "admin"})
			require.NoError(t, err)
		}
	}
	return h
}

func (h *harness) manager(now func() time.Time) *ar.Manager {
	return ar.New(ar.Options{Store: h.store, Clients: h.clients,
		Groups: fakeGroups{group("site", "c1", "c2"), group("office", "c3")},
		Users:  fakeUsers{admin, vendor, approver, member, noMail, sam}, Notify: h.mail, Audit: h.audit,
		LinkBase: func(context.Context) string { return "https://procy.example" }, Now: now,
		Desktops: func(context.Context) string { return h.noDesktops }})
}

// advance moves both clocks.
func (h *harness) advance(d time.Duration) {
	h.store.advance(d)
	h.now = h.now.Add(d)
}

func (h *harness) allow(ctx context.Context, u *users.User, clientID string, use clients.Use) (time.Time, error) {
	return h.m.Allow(ctx, u, h.clients[clientID], fakeGroups{group("site", "c1", "c2"), group("office", "c3")}, use)
}

func signedIn(u *users.User) ar.Actor { return ar.Actor{User: u, SignedIn: true} }

var device = clients.Use{Kind: clients.UseDevice}

func (h *harness) ask(ctx context.Context, t *testing.T, u *users.User, clientID string, service *ar.Service, minutes int) *ar.Request {
	t.Helper()
	r, err := h.m.Ask(ctx, ar.Actor{User: u}, ar.Ask{ClientID: clientID, Service: service, Reason: "fix the printer", Minutes: minutes})
	require.NoError(t, err)
	return r
}

func (h *harness) approve(ctx context.Context, t *testing.T, by *users.User, id string, minutes int) *ar.View {
	t.Helper()
	v, err := h.m.Decide(ctx, signedIn(by), id, ar.Decision{Approve: true, Minutes: minutes})
	require.NoError(t, err)
	return v
}

func requireRefused(t *testing.T, err error, msgAndArgs ...any) {
	t.Helper()
	require.Error(t, err, msgAndArgs...)
	assert.True(t, ar.IsRefusal(err), "a refusal with the code: %v", err)
}

func status(err error) int {
	if ae, ok := err.(apierrors.APIError); ok {
		return ae.HTTPStatus
	}
	return 0
}

func TestOffChangesNothing(t *testing.T) {
	h := newHarness(t, false)
	for _, use := range []clients.Use{device, {Kind: clients.UseSchedule}, {Kind: clients.UsePublicPort}, {Kind: clients.UseService, Port: 22}} {
		until, err := h.allow(ctxA, vendor, "c1", use)
		assert.NoError(t, err, "without a policy: as before")
		assert.True(t, until.IsZero())
	}
	_, err := h.m.Ask(ctxA, ar.Actor{User: vendor}, ar.Ask{ClientID: "c1", Reason: "x", Minutes: 30})
	assert.Equal(t, 400, status(err), "nothing to ask for")
}

func TestOnlyDevicesOfTheGroup(t *testing.T) {
	h := newHarness(t, true)
	_, err := h.allow(ctxA, vendor, "c3", device)
	assert.NoError(t, err, "a device in no group with the setting")
	_, err = h.allow(ctxA, vendor, "c1", device)
	requireRefused(t, err)
	_, err = h.allow(ctxA, admin, "c1", device)
	assert.NoError(t, err, "administrators keep their access")
	for _, use := range []clients.Use{{Kind: clients.UseSchedule}, {Kind: clients.UsePublicPort}, {Kind: clients.UseService, Host: "127.0.0.1", Port: 22}} {
		_, err = h.allow(ctxA, vendor, "c1", use)
		requireRefused(t, err, use)
	}
}

func TestAskApproveUseEnd(t *testing.T) {
	h := newHarness(t, true)
	r := h.ask(ctxA, t, vendor, "c1", nil, 90)
	assert.Equal(t, ar.StatePending, r.State)

	// the approvers are emailed: administrators and the approver group, with an address, not the requester
	assert.ElementsMatch(t, []string{"admin@example.com", "approver@example.com"}, h.mail.to())
	for _, m := range h.mail.sent {
		assert.Contains(t, m.body, "https://procy.example/access-requests/"+r.ID)
		assert.NotContains(t, m.body, "fix the printer", "the reason stays out of the email")
		assert.NotContains(t, m.subject, "fix the printer")
		assert.Contains(t, m.body, "sign in")
		assert.NotContains(t, strings.ToLower(m.body), "token")
	}
	_, err := h.allow(ctxA, vendor, "c1", device)
	requireRefused(t, err, "not before it is approved")

	_, err = h.m.Decide(ctxA, ar.Actor{User: approver}, r.ID, ar.Decision{Approve: true})
	assert.Equal(t, 403, status(err), "only with a signed-in session")
	_, err = h.m.Decide(ctxA, signedIn(member), r.ID, ar.Decision{Approve: true})
	assert.Equal(t, 404, status(err), "not an approver")
	_, err = h.m.Decide(ctxA, signedIn(approver), r.ID, ar.Decision{Approve: true, Minutes: 120})
	assert.Equal(t, 400, status(err), "not longer than asked")

	v := h.approve(ctxA, t, approver, r.ID, 60)
	assert.Equal(t, ar.StateApproved, v.State)
	assert.True(t, v.Running)
	assert.Equal(t, 60, v.Minutes, "a shorter time than asked")
	assert.Contains(t, h.mail.to(), "vendor@example.com", "the requester hears of it")

	until, err := h.allow(ctxA, vendor, "c1", device)
	require.NoError(t, err)
	assert.WithinDuration(t, h.now.Add(time.Hour), until, 5*time.Second)
	_, err = h.allow(ctxA, vendor, "c1", clients.Use{Kind: clients.UseService, Host: "10.0.0.5", Port: 443})
	assert.NoError(t, err, "the whole device covers its services")
	_, err = h.allow(ctxA, vendor, "c2", device)
	requireRefused(t, err, "another device")
	_, err = h.allow(ctxA, member, "c1", device)
	requireRefused(t, err, "another person")
	_, err = h.allow(ctxA, vendor, "c1", clients.Use{Kind: clients.UseSchedule})
	requireRefused(t, err, "never a schedule")
	_, err = h.allow(ctxA, vendor, "c1", clients.Use{Kind: clients.UsePublicPort})
	requireRefused(t, err, "never a public port")
	_, err = h.allow(ctxB, vendor, "c1", device)
	requireRefused(t, err, "not in another organization")
	_, err = h.allow(ctxA, vendor, "c1", device)
	require.NoError(t, err)

	assert.Equal(t, []string{ar.ActionCreate, ar.ActionApprove, ar.ActionUse}, h.audit.actions(), "the first use once")

	v, err = h.m.End(ctxA, ar.Actor{User: vendor}, r.ID)
	require.NoError(t, err)
	assert.Equal(t, ar.EndEnded, v.EndReason)
	_, err = h.allow(ctxA, vendor, "c1", device)
	requireRefused(t, err, "ended early by the requester")
	assert.Equal(t, ar.ActionEnd, h.audit.actions()[3])
}

func TestApproverRevokes(t *testing.T) {
	h := newHarness(t, true)
	r := h.ask(ctxA, t, vendor, "c1", nil, 60)
	h.approve(ctxA, t, admin, r.ID, 0)
	_, err := h.allow(ctxA, vendor, "c1", device)
	require.NoError(t, err)
	_, err = h.m.End(ctxA, ar.Actor{User: member}, r.ID)
	assert.Equal(t, 404, status(err), "not someone else")
	v, err := h.m.End(ctxA, ar.Actor{User: approver}, r.ID)
	require.NoError(t, err)
	assert.Equal(t, ar.EndRevoked, v.EndReason)
	_, err = h.allow(ctxA, vendor, "c1", device)
	requireRefused(t, err)
}

func TestNobodyApprovesTheirOwn(t *testing.T) {
	h := newHarness(t, true)
	// an approver who asks for access themselves
	r := h.ask(ctxA, t, approver, "c1", nil, 60)
	for _, d := range []ar.Decision{{Approve: true}, {}} {
		_, err := h.m.Decide(ctxA, signedIn(approver), r.ID, d)
		assert.Equal(t, 403, status(err))
	}
	assert.NotContains(t, h.mail.to(), "approver@example.com", "not asked to approve their own")
	_, err := h.m.Ask(ctxA, ar.Actor{User: admin}, ar.Ask{ClientID: "c1", Reason: "x", Minutes: 30})
	assert.Equal(t, 400, status(err), "administrators don't ask")
	h.approve(ctxA, t, admin, r.ID, 0)
}

func TestServiceOnly(t *testing.T) {
	h := newHarness(t, true)
	r := h.ask(ctxA, t, vendor, "c1", &ar.Service{Host: "", Port: 3389}, 60)
	assert.Equal(t, "127.0.0.1", r.Service.Host)
	h.approve(ctxA, t, admin, r.ID, 0)
	for _, host := range []string{"127.0.0.1", "localhost", "::1", ""} {
		_, err := h.allow(ctxA, vendor, "c1", clients.Use{Kind: clients.UseService, Host: host, Port: 3389})
		assert.NoError(t, err, host)
	}
	_, err := h.allow(ctxA, vendor, "c1", clients.Use{Kind: clients.UseService, Host: "127.0.0.1", Port: 22})
	requireRefused(t, err, "another port")
	_, err = h.allow(ctxA, vendor, "c1", clients.Use{Kind: clients.UseService, Host: "10.0.0.9", Port: 3389})
	requireRefused(t, err, "another host")
	_, err = h.allow(ctxA, vendor, "c1", device)
	requireRefused(t, err, "not the whole device: commands, files")
}

func TestEndsOnTimeAndIsRecordedOnce(t *testing.T) {
	h := newHarness(t, true)
	r := h.ask(ctxA, t, vendor, "c1", nil, 30)
	h.approve(ctxA, t, admin, r.ID, 0)
	h.advance(29 * time.Minute)
	until, err := h.allow(ctxA, vendor, "c1", device)
	require.NoError(t, err)
	assert.WithinDuration(t, h.now.Add(time.Minute), until, 2*time.Second)
	require.NoError(t, h.m.Sweep(ctxA))
	assert.NotContains(t, h.audit.actions(), ar.ActionEnd, "still running")

	h.advance(time.Minute + time.Second)
	_, err = h.allow(ctxA, vendor, "c1", device)
	requireRefused(t, err, "over at its end time")
	require.NoError(t, h.m.Sweep(ctxA))
	require.NoError(t, h.m.Sweep(ctxA))
	n := 0
	for _, a := range h.audit.actions() {
		if a == ar.ActionEnd {
			n++
		}
	}
	assert.Equal(t, 1, n, "the end once")
}

// A node whose clock is off arms its timer by what the store says is left, not by its own reading of the end time.
func TestClockOfTheNodeDiffers(t *testing.T) {
	h := newHarness(t, true)
	r := h.ask(ctxA, t, vendor, "c1", nil, 30)
	h.approve(ctxA, t, admin, r.ID, 0)
	for _, skew := range []time.Duration{-7 * time.Second, 7 * time.Second} {
		nodeNow := time.Now().Add(skew)
		other := h.manager(func() time.Time { return nodeNow })
		until, err := other.Allow(ctxA, vendor, h.clients["c1"], fakeGroups{group("site", "c1", "c2")}, device)
		require.NoError(t, err)
		assert.WithinDuration(t, nodeNow.Add(30*time.Minute), until, 2*time.Second, "30 minutes from now by the node's clock")
	}
}

// Approvals are in the store: a restarted node (a new manager on the same store) knows them.
func TestRestart(t *testing.T) {
	h := newHarness(t, true)
	r := h.ask(ctxA, t, vendor, "c1", nil, 30)
	h.approve(ctxA, t, admin, r.ID, 0)
	restarted := h.manager(time.Now)
	_, err := restarted.Allow(ctxA, vendor, h.clients["c1"], fakeGroups{group("site", "c1")}, device)
	assert.NoError(t, err)
}

// A requester who was removed, or lost the group that gave access, can't be approved; one who loses it while
// approved is refused by the groups check before the gate (TestGroupsBeforeGate in the server package).
func TestRemovedMember(t *testing.T) {
	h := newHarness(t, true)
	gone := &users.User{Username: "gone@example.com", Groups: []string{"vendors"}}
	r := h.ask(ctxA, t, gone, "c1", nil, 30)
	_, err := h.m.Decide(ctxA, signedIn(admin), r.ID, ar.Decision{Approve: true})
	assert.Equal(t, 409, status(err), "not a user of the organization")

	moved := &users.User{Username: "member", Groups: []string{"others"}}
	r = h.ask(ctxA, t, member, "c1", nil, 30)
	h.m = ar.New(ar.Options{Store: h.store.Store, Clients: h.clients, Groups: fakeGroups{group("site", "c1", "c2")},
		Users: fakeUsers{admin, moved}, Now: time.Now})
	_, err = h.m.Decide(ctxA, signedIn(admin), r.ID, ar.Decision{Approve: true})
	assert.Equal(t, 409, status(err), "no access through their groups any more")
	_, err = h.m.Decide(ctxA, signedIn(admin), r.ID, ar.Decision{})
	assert.NoError(t, err, "but it can be denied")
}

func TestAnotherOrganization(t *testing.T) {
	h := newHarness(t, true)
	r := h.ask(ctxA, t, vendor, "c1", nil, 30)
	_, err := h.m.Decide(ctxB, signedIn(admin), r.ID, ar.Decision{Approve: true})
	assert.Equal(t, 404, status(err))
	_, err = h.m.Get(ctxB, admin, r.ID)
	assert.Equal(t, 404, status(err))
	_, err = h.m.End(ctxB, ar.Actor{User: vendor}, r.ID)
	assert.Equal(t, 404, status(err))
	list, err := h.m.List(ctxB, admin, "")
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestListShowsWhatEachMaySee(t *testing.T) {
	h := newHarness(t, true)
	mine := h.ask(ctxA, t, vendor, "c1", nil, 30)
	h.ask(ctxA, t, member, "c2", nil, 30)

	list, err := h.m.List(ctxA, vendor, "")
	require.NoError(t, err)
	require.Len(t, list, 1, "only their own")
	assert.Equal(t, mine.ID, list[0].ID)
	assert.False(t, list[0].CanDecide)
	assert.True(t, list[0].CanEnd, "they may cancel it")
	assert.Equal(t, "name of c1", list[0].ClientName)

	list, err = h.m.List(ctxA, approver, ar.StatePending)
	require.NoError(t, err)
	assert.Len(t, list, 2)
	for _, v := range list {
		assert.True(t, v.CanDecide)
	}
	h.advance(ar.PendingFor + time.Minute)
	list, err = h.m.List(ctxA, approver, ar.StatePending)
	require.NoError(t, err)
	assert.Empty(t, list, "waited too long")
}

func TestOneRequestAtATime(t *testing.T) {
	h := newHarness(t, true)
	h.ask(ctxA, t, vendor, "c1", nil, 30)
	_, err := h.m.Ask(ctxA, ar.Actor{User: vendor}, ar.Ask{ClientID: "c1", Reason: "again", Minutes: 30})
	assert.Equal(t, 409, status(err))
	h.ask(ctxA, t, vendor, "c1", &ar.Service{Port: 22}, 30)
	_, err = h.m.Ask(ctxA, ar.Actor{User: vendor}, ar.Ask{ClientID: "c1", Reason: "long", Minutes: 121})
	assert.Equal(t, 400, status(err), "longer than the group allows")
}

func TestDevices(t *testing.T) {
	h := newHarness(t, true)
	visible := []*clientdata.Client{h.clients["c1"], h.clients["c2"], h.clients["c3"]}
	r := h.ask(ctxA, t, vendor, "c1", nil, 30)
	list, err := h.m.Devices(ctxA, vendor, visible)
	require.NoError(t, err)
	require.Len(t, list, 2, "c1 and c2 need approval, c3 doesn't")
	assert.Equal(t, r.ID, list[0].PendingRequestID)
	assert.Nil(t, list[0].ApprovedUntil)
	assert.Equal(t, 120, list[0].MaxMinutes)

	h.approve(ctxA, t, admin, r.ID, 0)
	list, err = h.m.Devices(ctxA, vendor, visible)
	require.NoError(t, err)
	require.NotNil(t, list[0].ApprovedUntil)
	assert.Equal(t, "device", list[0].Scope)
	assert.Empty(t, list[0].PendingRequestID)
}

// conflictingStore decides every request elsewhere first: its Approve and Deny find it decided.
type conflictingStore struct{ ar.Store }

func (conflictingStore) Approve(context.Context, string, string, int, string, time.Duration, string) (*ar.Request, error) {
	return nil, ar.ErrConflict
}

func (conflictingStore) Deny(context.Context, string, string, string) (*ar.Request, error) {
	return nil, ar.ErrConflict
}

// Two approvers deciding at once: the second is told, nothing else happens.
func TestDecidedMeanwhile(t *testing.T) {
	h := newHarness(t, true)
	r := h.ask(ctxA, t, vendor, "c1", nil, 30)
	h.store.Store = conflictingStore{h.store.Store}
	m := h.manager(func() time.Time { return h.now })
	for _, approve := range []bool{true, false} {
		_, err := m.Decide(ctxA, signedIn(approver), r.ID, ar.Decision{Approve: approve})
		assert.Equal(t, 409, status(err), "approve %v", approve)
	}
	assert.NotContains(t, h.audit.actions(), ar.ActionApprove)
}

// A device's name can't add a header to the emails.
func TestSubjectIsOneLine(t *testing.T) {
	h := newHarness(t, true)
	h.clients["c1"].Name = "pump\r\nBcc: someone@example.com"
	r := h.ask(ctxA, t, vendor, "c1", nil, 30)
	h.approve(ctxA, t, approver, r.ID, 30)
	h.mail.mu.Lock()
	defer h.mail.mu.Unlock()
	require.NotEmpty(t, h.mail.sent)
	for _, m := range h.mail.sent {
		assert.NotContains(t, m.subject, "\n")
		assert.NotContains(t, m.subject, "\r")
	}
}

// A device in several groups that need approval: an approver must be one of every group's approvers; a group
// without an approver group leaves the decision to administrators. Only those who can decide are emailed.
func TestEveryGroupsApprover(t *testing.T) {
	both := &users.User{Username: "both@example.com", Groups: []string{"site-approvers", "lab-approvers"}}
	run := func(t *testing.T, labApprovers string) (*harness, *ar.Manager, string) {
		h := newHarness(t, true)
		_, err := h.store.Store.SetPolicy(ctxA, ar.Policy{GroupID: "lab", ApproverGroup: labApprovers, MaxMinutes: 60, UpdatedBy: "admin"})
		require.NoError(t, err)
		lab := group("lab", "c1")
		m := ar.New(ar.Options{Store: h.store.Store, Clients: h.clients,
			Groups: fakeGroups{group("site", "c1", "c2"), group("office", "c3"), lab},
			Users:  fakeUsers{admin, vendor, approver, both}, Notify: h.mail, Audit: h.audit,
			Now: func() time.Time { return h.now }})
		r, err := m.Ask(ctxA, ar.Actor{User: vendor}, ar.Ask{ClientID: "c1", Reason: "fix", Minutes: 30})
		require.NoError(t, err)
		return h, m, r.ID
	}
	t.Run("two approver groups", func(t *testing.T) {
		h, m, id := run(t, "lab-approvers")
		assert.ElementsMatch(t, []string{"admin@example.com", "both@example.com"}, h.mail.to(), "only who can decide")
		_, err := m.Decide(ctxA, signedIn(approver), id, ar.Decision{Approve: true})
		assert.Equal(t, 404, status(err), "an approver of one group only")
		_, err = m.Decide(ctxA, signedIn(both), id, ar.Decision{Approve: true})
		assert.NoError(t, err)
	})
	t.Run("a group without approvers", func(t *testing.T) {
		h, m, id := run(t, "")
		assert.ElementsMatch(t, []string{"admin@example.com"}, h.mail.to())
		_, err := m.Decide(ctxA, signedIn(both), id, ar.Decision{Approve: true})
		assert.Equal(t, 404, status(err))
		_, err = m.Decide(ctxA, signedIn(admin), id, ar.Decision{Approve: true})
		assert.NoError(t, err, "administrators always")
	})
}

// One person can't flood the approvers.
func TestRequestLimits(t *testing.T) {
	h := newHarness(t, true)
	for i := 0; i < ar.MaxPending; i++ {
		h.ask(ctxA, t, vendor, "c1", &ar.Service{Host: "127.0.0.1", Port: 1000 + i}, 30)
	}
	_, err := h.m.Ask(ctxA, ar.Actor{User: vendor}, ar.Ask{ClientID: "c2", Reason: "x", Minutes: 30})
	assert.Equal(t, 429, status(err), "too many waiting")
	_, err = h.m.Ask(ctxA, ar.Actor{User: member}, ar.Ask{ClientID: "c2", Reason: "x", Minutes: 30})
	assert.NoError(t, err, "somebody else may")

	// a day's worth, even when taken back each time
	h2 := newHarness(t, true)
	for i := 0; i < ar.MaxPerDay; i++ {
		r := h2.ask(ctxA, t, vendor, "c1", nil, 30)
		_, err := h2.m.End(ctxA, ar.Actor{User: vendor}, r.ID)
		require.NoError(t, err)
	}
	_, err = h2.m.Ask(ctxA, ar.Actor{User: vendor}, ar.Ask{ClientID: "c1", Reason: "x", Minutes: 30})
	assert.Equal(t, 429, status(err))
	h2.advance(25 * time.Hour)
	_, err = h2.m.Ask(ctxA, ar.Actor{User: vendor}, ar.Ask{ClientID: "c1", Reason: "x", Minutes: 30})
	assert.NoError(t, err, "a day later")
}

// A group that matches on the connection state still requires approval while its device is offline.
func TestConnectionStateDoesntUngate(t *testing.T) {
	h := newHarness(t, true)
	gone := time.Now()
	offline := repotest.StoreClient("c1", &gone)
	connected := cgroups.ParamValues{"connected"}
	ids := cgroups.ParamValues{"c1"}
	byState := &cgroups.ClientGroup{ID: "site", Params: &cgroups.ClientParams{ClientID: &ids, ConnectionState: &connected}}
	onlyState := &cgroups.ClientGroup{ID: "site", Params: &cgroups.ClientParams{ConnectionState: &connected}}
	for _, g := range []*cgroups.ClientGroup{byState, onlyState} {
		_, err := h.m.Allow(ctxA, vendor, offline, []*cgroups.ClientGroup{g}, device)
		requireRefused(t, err)
	}
}

// A person who leaves the organization, and a device that is deleted or moves to another, take their requests and
// approvals with them: a new user of the same name, or a new device with the ID, starts with none.
func TestEndFor(t *testing.T) {
	h := newHarness(t, true)
	pending := h.ask(ctxA, t, vendor, "c1", nil, 30)
	_, err := h.m.Decide(ctxA, signedIn(admin), pending.ID, ar.Decision{})
	require.NoError(t, err)
	running := h.ask(ctxA, t, vendor, "c1", nil, 30)
	h.approve(ctxA, t, admin, running.ID, 0)
	waiting := h.ask(ctxA, t, vendor, "c2", nil, 30)
	other := h.ask(ctxA, t, member, "c1", nil, 30)
	inB := h.ask(ctxB, t, vendor, "c1", nil, 30)

	n, err := h.m.EndFor(ctxA, ar.Filter{RequestedBy: vendor.Username})
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	_, err = h.allow(ctxA, vendor, "c1", device)
	requireRefused(t, err)
	for id, want := range map[string]string{running.ID: ar.StateApproved, waiting.ID: ar.StateCancelled, other.ID: ar.StatePending} {
		v, err := h.m.Get(ctxA, admin, id)
		require.NoError(t, err)
		assert.Equal(t, want, v.State, id)
		if id == running.ID {
			assert.False(t, v.Running)
			assert.Equal(t, ar.EndRemoved, v.EndReason)
		}
	}
	v, err := h.m.Get(ctxB, admin, inB.ID)
	require.NoError(t, err)
	assert.Equal(t, ar.StatePending, v.State, "not in another organization")

	n, err = h.m.EndFor(ctxA, ar.Filter{ClientID: "c1"})
	require.NoError(t, err)
	assert.Equal(t, 1, n, "the other person's request")
	last := h.audit.events[len(h.audit.events)-1]
	assert.Equal(t, ar.ActionCancel, last.Action)
	assert.Empty(t, last.Username, "the server did it")
}
