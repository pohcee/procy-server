package repotest

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/tenant"
)

// DirectConnections checks a directconn.Store.
func DirectConnections(t *testing.T, newRepo Factory[directconn.Store]) {
	a, b := Ctx(TenantA), Ctx(TenantB)
	s := newRepo(t)
	_, err := s.Get(context.Background())
	require.ErrorIs(t, err, tenant.ErrMissing)
	_, err = s.Set(context.Background(), directconn.Setting{}, "jason")
	require.ErrorIs(t, err, tenant.ErrMissing)

	got, err := s.Get(a)
	require.NoError(t, err)
	assert.Equal(t, directconn.Setting{}, got)

	want := directconn.Setting{Keys: []directconn.Key{{ID: "2026-a", Key: "x"}}, Origins: []string{"https://app.example.com"}}
	set, err := s.Set(a, want, "jason")
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), set.UpdatedAt, time.Minute)
	got, err = s.Get(a)
	require.NoError(t, err)
	assert.WithinDuration(t, set.UpdatedAt, got.UpdatedAt, time.Millisecond)
	assert.Equal(t, "jason", got.UpdatedBy)
	assert.Equal(t, want.Keys, got.Keys)
	assert.Equal(t, want.Origins, got.Origins)

	got, err = s.Get(b)
	require.NoError(t, err)
	assert.Empty(t, got.Keys, "another organization's")

	_, err = s.Set(a, directconn.Setting{Keys: []directconn.Key{}, Origins: []string{}}, "ida")
	require.NoError(t, err)
	got, err = s.Get(a)
	require.NoError(t, err)
	assert.Empty(t, got.Keys)
	assert.Equal(t, "ida", got.UpdatedBy)
}

// DirectDevices checks the directconn.DeviceStore of a storage with its client store.
func DirectDevices(t *testing.T, newRepos func(t *testing.T) (clients.ClientStore, directconn.Store)) {
	a, b := Ctx(TenantA), Ctx(TenantB)
	cs, s := newRepos(t)
	for _, ctx := range []context.Context{a, b} {
		require.NoError(t, cs.Save(ctx, StoreClient("c1", nil)))
	}
	_, err := s.Devices(context.Background())
	require.ErrorIs(t, err, tenant.ErrMissing)
	_, err = s.Reports(context.Background())
	require.ErrorIs(t, err, tenant.ErrMissing)

	d, err := s.Device(a, "c1")
	require.NoError(t, err)
	assert.True(t, d.Empty())
	assert.Equal(t, "c1", d.ClientID)

	d.Web = &directconn.Web{Name: "Uploads", Target: "127.0.0.1:8090", Enabled: true, ProgramGroup: "staff", Path: "direct"}
	d.Forwarded = introduce.Forwarded{UDPPort: 7650, OutsidePort: 7651, OutsideAddresses: []string{"203.0.113.7"}}
	want := d
	got, err := s.SetDevice(a, d, "jason")
	require.NoError(t, err)
	assert.Equal(t, "jason", got.UpdatedBy)
	assert.WithinDuration(t, time.Now(), got.UpdatedAt, time.Minute)
	got, err = s.Device(a, "c1")
	require.NoError(t, err)
	assert.Equal(t, want.Web, got.Web)
	assert.Equal(t, want.Forwarded, got.Forwarded)
	list, err := s.Devices(a)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, got, list[0])
	list, err = s.Devices(b)
	require.NoError(t, err)
	assert.Empty(t, list, "another organization's")

	_, err = s.SetDevice(a, directconn.Device{ClientID: "gone", Web: d.Web}, "jason")
	require.ErrorIs(t, err, directconn.ErrNoDevice)

	at := time.Now().UTC().Truncate(time.Second)
	yes := true
	require.NoError(t, s.SaveState(a, "c1", introduce.State{State: introduce.StateReady, Fingerprint: "AB"}))
	require.NoError(t, s.SaveCheck(a, "c1", directconn.Check{Result: directconn.ResultReady, STUN: &yes, At: at}))
	require.NoError(t, s.SaveState(a, "c1", introduce.State{State: introduce.StateOff}))
	require.NoError(t, s.SaveState(a, "gone", introduce.State{State: introduce.StateOff}))
	reports, err := s.Reports(a)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	r := reports["c1"]
	assert.Equal(t, introduce.StateOff, r.State.State)
	assert.Equal(t, directconn.ResultReady, r.Checked.Result)
	assert.Equal(t, at, r.CheckedAt)
	reports, err = s.Reports(a, "c2")
	require.NoError(t, err)
	assert.Empty(t, reports)
	reports, err = s.Reports(a, "c1", "c2")
	require.NoError(t, err)
	assert.Len(t, reports, 1)

	got.Web, got.Forwarded = nil, introduce.Forwarded{}
	_, err = s.SetDevice(a, got, "ida")
	require.NoError(t, err)
	list, err = s.Devices(a)
	require.NoError(t, err)
	assert.Empty(t, list)

	_, err = s.SetDevice(a, want, "jason")
	require.NoError(t, err)
	require.NoError(t, cs.Delete(a, "c1", nil))
	list, err = s.Devices(a)
	require.NoError(t, err)
	assert.Empty(t, list, "it goes with the device")
	reports, err = s.Reports(a)
	require.NoError(t, err)
	assert.Empty(t, reports)
}
