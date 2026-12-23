package accessrequests_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/repotest"
)

// flakyStore fails to read the policies (and Gating, which reads them in the same statement) while fail is set, and
// counts the reads.
type flakyStore struct {
	ar.Store
	mu                    sync.Mutex
	fail                  bool
	policyReads, runReads int
}

func (f *flakyStore) Policies(ctx context.Context) ([]ar.Policy, error) {
	f.mu.Lock()
	f.policyReads++
	fail := f.fail
	f.mu.Unlock()
	if fail {
		return nil, errors.New("database away")
	}
	return f.Store.Policies(ctx)
}

func (f *flakyStore) Gating(ctx context.Context, clientIDs []string) (ar.Gating, error) {
	if _, err := f.Policies(ctx); err != nil {
		return ar.Gating{}, err
	}
	return f.Store.Gating(ctx, clientIDs)
}

func (f *flakyStore) DeviceGating(ctx context.Context, clientID string, matching []string) (ar.Gating, error) {
	if _, err := f.Policies(ctx); err != nil {
		return ar.Gating{}, err
	}
	return f.Store.DeviceGating(ctx, clientID, matching)
}

func (f *flakyStore) Running(ctx context.Context, username, clientID string) ([]ar.Grant, error) {
	f.mu.Lock()
	f.runReads++
	f.mu.Unlock()
	return f.Store.Running(ctx, username, clientID)
}

func (f *flakyStore) setFail(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = v
}

func (f *flakyStore) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.policyReads, f.runReads
}

func TestPortGuard(t *testing.T) {
	h := newHarness(t, true)
	guard := h.m.PortGuard()
	requireRefused(t, guard.RefuseIn(ctxA, h.clients["c1"]), "a device of the group: refused for everyone")
	assert.NoError(t, guard.RefuseIn(ctxA, h.clients["c3"]), "another group's device")
	assert.NoError(t, h.m.RefusePublicPort(ctxA, "unknown"), "no such device: the caller answers")
	requireRefused(t, h.m.RefusePublicPort(ctxA, "c2"))

	off := newHarness(t, false)
	assert.NoError(t, off.m.PortGuard().RefuseIn(ctxA, off.clients["c1"]), "off: as before")
}

func requireUnknown(t *testing.T, err error) {
	t.Helper()
	var ae apierrors.APIError
	require.ErrorAs(t, err, &ae)
	assert.Equal(t, clients.ErrCodeAccessRequestUnknown, ae.ErrCode)
}

// Policies that can't be read: the last known decide; with none known, only devices in some client group fail, as a
// failure to check (never as a refusal).
func TestPoliciesThatCantBeRead(t *testing.T) {
	groups := fakeGroups{group("site", "c1", "c2"), group("office", "c3")}
	loner := repotest.StoreClient("c9", nil) // in no group
	manager := func(t *testing.T, on bool) (*harness, *flakyStore, *ar.Manager) {
		h := newHarness(t, on)
		f := &flakyStore{Store: h.store.Store}
		h.store.Store = f
		return h, f, h.manager(func() time.Time { return h.now })
	}

	t.Run("nothing known since start", func(t *testing.T) {
		h, f, m := manager(t, true)
		f.setFail(true)
		_, err := m.Allow(ctxA, vendor, h.clients["c3"], groups, device)
		require.ErrorIs(t, err, ar.ErrPoliciesUnknown, "a device in a group might need approval")
		assert.False(t, ar.IsRefusal(err), "a failure to check, not a refusal")
		_, err = m.Allow(ctxA, vendor, loner, groups, device)
		assert.NoError(t, err, "a device in no group can't need approval")
		requireUnknown(t, m.PortGuard().RefuseIn(ctxA, h.clients["c3"]))
		assert.NoError(t, m.PortGuard().RefuseIn(ctxA, loner))
	})
	t.Run("known before", func(t *testing.T) {
		h, f, m := manager(t, true)
		_, err := m.Allow(ctxA, vendor, h.clients["c3"], groups, device)
		require.NoError(t, err)
		f.setFail(true)
		_, err = m.Allow(ctxA, vendor, h.clients["c3"], groups, device)
		assert.NoError(t, err, "another group's device, as known")
		_, err = m.Allow(ctxA, vendor, h.clients["c1"], groups, device)
		requireRefused(t, err, "a device known to need approval")
		requireRefused(t, m.PortGuard().RefuseIn(ctxA, h.clients["c1"]))
		assert.NoError(t, m.PortGuard().RefuseIn(ctxA, h.clients["c3"]))
		f.setFail(false)
		r := h.ask(ctxA, t, vendor, "c1", nil, 30)
		h.approve(ctxA, t, approver, r.ID, 30)
		f.setFail(true)
		_, err = m.Allow(ctxA, vendor, h.clients["c1"], groups, device)
		assert.NoError(t, err, "approved")
		_, err = m.Allow(ctxB, vendor, h.clients["c3"], groups, device)
		require.ErrorIs(t, err, ar.ErrPoliciesUnknown, "another organization's aren't known")
	})
	t.Run("an organization that never turned it on", func(t *testing.T) {
		h, f, m := manager(t, false)
		_, err := m.Allow(ctxA, vendor, h.clients["c1"], groups, device)
		require.NoError(t, err)
		f.setFail(true)
		for _, c := range []*clientdata.Client{h.clients["c1"], h.clients["c3"], loner} {
			_, err := m.Allow(ctxA, vendor, c, groups, device)
			assert.NoError(t, err)
			assert.NoError(t, m.PortGuard().RefuseIn(ctxA, c))
		}
	})
}

// A check of many devices reads the policies once and the running approvals at most once; nothing more without a
// policy.
func TestOneReadForManyDevices(t *testing.T) {
	const n = 1000
	ids := make([]string, 0, n)
	list := make([]*clientdata.Client, 0, n+1)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("d%04d", i)
		ids = append(ids, id)
		list = append(list, repotest.StoreClient(id, nil))
	}
	groups := fakeGroups{group("site", "c1", "c2"), group("office", ids...)}

	for _, on := range []bool{false, true} {
		h := newHarness(t, on)
		f := &flakyStore{Store: h.store.Store}
		h.store.Store = f
		m := h.manager(func() time.Time { return h.now })
		all := list
		if on {
			r := h.ask(ctxA, t, vendor, "c1", nil, 30)
			h.approve(ctxA, t, approver, r.ID, 30)
			all = append(append([]*clientdata.Client(nil), list...), h.clients["c1"])
		}
		p0, r0 := f.counts()
		_, err := m.AllowAll(ctxA, vendor, all, []*cgroups.ClientGroup(groups), device)
		require.NoError(t, err)
		p1, r1 := f.counts()
		assert.Equal(t, 1, p1-p0, "policies read once (on: %v)", on)
		if on {
			assert.Equal(t, 1, r1-r0, "running approvals read once")
		} else {
			assert.Equal(t, 0, r1-r0, "no policy: nothing else read")
		}
	}
}

// The device list reads a person's running approvals once, not once per device.
func TestDevicesReadsApprovalsOnce(t *testing.T) {
	h := newHarness(t, true)
	f := &flakyStore{Store: h.store.Store}
	h.store.Store = f
	m := h.manager(func() time.Time { return h.now })
	r := h.ask(ctxA, t, vendor, "c1", nil, 30)
	h.approve(ctxA, t, approver, r.ID, 30)
	_, r0 := f.counts()
	list, err := m.Devices(ctxA, vendor, []*clientdata.Client{h.clients["c1"], h.clients["c2"], h.clients["c3"]})
	require.NoError(t, err)
	_, r1 := f.counts()
	assert.Equal(t, 1, r1-r0)
	require.Len(t, list, 2)
	assert.Equal(t, "device", list[0].Scope)
	assert.Equal(t, "", list[1].Scope)
}
