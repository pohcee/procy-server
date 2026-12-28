package deviceprofiles_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/deviceprofiles/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/devicesettings"
)

type world struct {
	t   *testing.T
	ctx context.Context //nolint:containedctx // a test's
	storetest.Repos
	s *deviceprofiles.Service

	mu      sync.Mutex
	devices map[string]deviceprofiles.Device
	sent    map[string][]devicesettings.Put
	err     error
	onSend  func()
	onList  func()        // when all devices are read
	hold    chan struct{} // sends wait until it is closed
}

func (w *world) Device(_ context.Context, id string) (*deviceprofiles.Device, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	d, ok := w.devices[id]
	if !ok {
		return nil, nil
	}
	return &d, nil
}

func (w *world) Devices(context.Context) ([]deviceprofiles.Device, error) {
	if w.onList != nil {
		w.onList()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []deviceprofiles.Device{}
	for _, d := range w.devices {
		out = append(out, d)
	}
	return out, nil
}

func (w *world) GetAll(context.Context) ([]*cgroups.ClientGroup, error) {
	return []*cgroups.ClientGroup{{ID: "linux", Params: &cgroups.ClientParams{OSKernel: &cgroups.ParamValues{"linux"}}},
		{ID: "online", Params: &cgroups.ClientParams{ConnectionState: &cgroups.ParamValues{"connected"}}}}, nil
}

func (w *world) PutSettings(_ context.Context, id string, put devicesettings.Put) (*devicesettings.Reply, error) {
	w.mu.Lock()
	w.sent[id] = append(w.sent[id], put)
	err, onSend := w.err, w.onSend
	w.onSend = nil
	hold := w.hold
	w.mu.Unlock()
	if hold != nil {
		<-hold
	}
	if onSend != nil {
		onSend()
	}
	if err != nil {
		return nil, err
	}
	r := &devicesettings.Reply{OK: true, Monitoring: devicesettings.RunningMonitoring{Enabled: true, IntervalS: 60, LAN: &devicesettings.Card{Name: "eno1", MaxMbps: 1000}}}
	if put.Monitoring != nil && put.Monitoring.Network != nil && put.Monitoring.Network.Mode == devicesettings.NetworkCards {
		r.OK, r.Problems = false, []devicesettings.Problem{{Setting: devicesettings.MonitoringNetwork, Message: "no such card"}}
	}
	return r, nil
}

func (w *world) count(id string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.sent[id])
}

func (w *world) last(id string) devicesettings.Put {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.sent[id][len(w.sent[id])-1]
}

func (w *world) set(id string, change func(d *deviceprofiles.Device)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	d := w.devices[id]
	change(&d)
	w.devices[id] = d
}

func (w *world) state(id string) string {
	w.t.Helper()
	v, err := w.s.View(w.ctx, id)
	require.NoError(w.t, err)
	return v.State
}

// newWorld has c1 (linux, connected) and c2 (windows, connected with a client before settings).
func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, ctx: repotest.Ctx(repotest.TenantA), Repos: sqliteRepos(t), sent: map[string][]devicesettings.Put{}}
	at := time.Now().UTC()
	w.devices = map[string]deviceprofiles.Device{
		"c1": {ID: "c1", Name: "one", Connected: true, SettingsVersion: 1, ConnectedAt: at, Subject: cgroups.Subject{ClientID: "c1", OSKernel: "linux"}},
		"c2": {ID: "c2", Name: "two", Connected: true, ConnectedAt: at, Subject: cgroups.Subject{ClientID: "c2", OSKernel: "windows"}},
	}
	for id := range w.devices {
		require.NoError(t, w.Clients.Save(w.ctx, repotest.StoreClient(id, nil)))
	}
	life, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var err error
	w.s, err = deviceprofiles.NewService(life, deviceprofiles.Options{Store: w.Profiles, Devices: w, Groups: w, Pusher: w,
		Debounce: 10 * time.Millisecond, Log: quiet})
	require.NoError(t, err)
	return w
}

func TestSyncSendsOncePerConnectionAndSet(t *testing.T) {
	w := newWorld(t)
	require.NoError(t, w.s.Sync(w.ctx, "c1"))
	assert.Equal(t, []devicesettings.Put{{}}, w.sent["c1"], "also when nothing is set: the answer has its cards")
	require.NoError(t, w.s.Sync(w.ctx, "c1"))
	require.NoError(t, w.s.SyncAll(w.ctx))
	assert.Equal(t, 1, w.count("c1"))
	assert.Equal(t, deviceprofiles.StateApplied, w.state("c1"))

	p := storetest.NewProfile("Servers", []string{"linux"}, []string{"c2"})
	require.NoError(t, w.Profiles.Insert(w.ctx, p))
	assert.Equal(t, deviceprofiles.StatePending, w.state("c1"))
	require.NoError(t, w.s.SyncAll(w.ctx))
	assert.Equal(t, storetest.Interval(300), w.last("c1"))
	assert.Equal(t, deviceprofiles.StateApplied, w.state("c1"))
	assert.Zero(t, w.count("c2"), "never anything to a client before settings")
	assert.Equal(t, deviceprofiles.StateNeedsUpdate, w.state("c2"))

	// its own setting wins
	_, err := w.Profiles.SaveOwn(w.ctx, deviceprofiles.Own{ClientID: "c1", Settings: storetest.Interval(90), UpdatedAt: time.Now()})
	require.NoError(t, err)
	require.NoError(t, w.s.Sync(w.ctx, "c1"))
	assert.Equal(t, storetest.Interval(90), w.last("c1"))
	v, err := w.s.View(w.ctx, "c1")
	require.NoError(t, err)
	assert.Equal(t, []deviceprofiles.ProfileRef{{ID: p.ID, Name: "Servers"}}, v.Profiles)
	require.Len(t, v.Effective, 1)
	assert.Equal(t, deviceprofiles.SourceDevice, v.Effective[0].Source)
	assert.Equal(t, 60, v.Running.Monitoring.IntervalS)

	// connected again: once more
	n := w.count("c1")
	w.set("c1", func(d *deviceprofiles.Device) { d.ConnectedAt = d.ConnectedAt.Add(time.Second) })
	require.NoError(t, w.s.Sync(w.ctx, "c1"))
	assert.Equal(t, n+1, w.count("c1"))

	// offline: nothing
	w.set("c1", func(d *deviceprofiles.Device) { d.Connected = false })
	require.NoError(t, w.s.Sync(w.ctx, "c1"))
	assert.Equal(t, n+1, w.count("c1"))
	assert.Equal(t, deviceprofiles.StateOffline, w.state("c1"))

	_, devices, err := w.s.ProfileDevices(w.ctx)
	require.NoError(t, err)
	assert.ElementsMatch(t, []deviceprofiles.ProfileDevice{{ClientID: "c1", Name: "one", State: "offline"},
		{ClientID: "c2", Name: "two", State: "needs_update"}}, devices[p.ID])

	v, err = w.s.View(w.ctx, "nobody")
	require.NoError(t, err)
	assert.Nil(t, v)
}

func TestProblemRefusedAndRunningCards(t *testing.T) {
	w := newWorld(t)
	_, _, ok, err := w.s.RunningCards(w.ctx, "c1")
	require.NoError(t, err)
	assert.False(t, ok, "it never answered")
	_, err = w.Profiles.SaveOwn(w.ctx, deviceprofiles.Own{ClientID: "c1", UpdatedAt: time.Now(), Settings: deviceprofiles.Settings{
		Monitoring: &devicesettings.Monitoring{Network: &devicesettings.Network{Mode: devicesettings.NetworkCards, LAN: &devicesettings.Card{Name: "x"}}}}})
	require.NoError(t, err)
	require.NoError(t, w.s.Sync(w.ctx, "c1"))
	v, err := w.s.View(w.ctx, "c1")
	require.NoError(t, err)
	assert.Equal(t, deviceprofiles.StateProblem, v.State)
	assert.Equal(t, "no such card", v.Message)
	assert.Len(t, v.Problems, 1)
	lan, wan, ok, err := w.s.RunningCards(w.ctx, "c1")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "eno1", lan.Name)
	assert.Nil(t, wan)

	// then its configuration refuses them: what it answered before says nothing any more
	w.set("c1", func(d *deviceprofiles.Device) { d.SettingsVersion = devicesettings.Refused })
	assert.Equal(t, deviceprofiles.StateRefused, w.state("c1"))
	v, err = w.s.View(w.ctx, "c1")
	require.NoError(t, err)
	assert.Nil(t, v.Running)
	_, _, ok, err = w.s.RunningCards(w.ctx, "c1")
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestFailureIsKeptAndTriedAgain(t *testing.T) {
	w := newWorld(t)
	w.err = errors.New("no answer")
	require.ErrorContains(t, w.s.Sync(w.ctx, "c1"), "no answer")
	assert.Equal(t, deviceprofiles.StateProblem, w.state("c1"))
	w.err = nil
	require.NoError(t, w.s.Sync(w.ctx, "c1"))
	assert.Equal(t, 2, w.count("c1"))
	assert.Equal(t, deviceprofiles.StateApplied, w.state("c1"))
}

// Settings that changed while the device was being sent the ones before: it ends with the last.
func TestChangeWhileSending(t *testing.T) {
	w := newWorld(t)
	w.onSend = func() {
		_, err := w.Profiles.SaveOwn(w.ctx, deviceprofiles.Own{ClientID: "c1", Settings: storetest.Interval(90), UpdatedAt: time.Now()})
		assert.NoError(t, err)
		assert.NoError(t, w.s.Sync(w.ctx, "c1")) // overtakes
	}
	require.NoError(t, w.s.Sync(w.ctx, "c1"))
	assert.Equal(t, storetest.Interval(90), w.last("c1"))
	assert.Equal(t, 3, w.count("c1"), "the first, the one that overtook it, and once more")
	assert.Equal(t, deviceprofiles.StateApplied, w.state("c1"))
}

func TestChangeFeed(t *testing.T) {
	w := newWorld(t)
	change := func(entity, key string) {
		w.s.OnChanges(context.Background(), []cluster.Change{{Tenant: repotest.TenantA, Entity: entity, Key: key, Op: "update"}})
	}
	change(cluster.EntityClients, "c1")
	require.Eventually(t, func() bool { return w.count("c1") == 1 }, 5*time.Second, 5*time.Millisecond)
	change(cluster.EntityClients, "c1") // a heartbeat
	change(cluster.EntityClients, "c2")
	change("users", "x")
	require.NoError(t, w.Profiles.Insert(w.ctx, storetest.NewProfile("Servers", []string{"linux"}, nil)))
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, 1, w.count("c1"))
	change(deviceprofiles.EntityProfiles, "p")
	require.Eventually(t, func() bool { return w.count("c1") == 2 }, 5*time.Second, 5*time.Millisecond)
	// it leaves the group
	w.set("c1", func(d *deviceprofiles.Device) { d.Subject.OSKernel = "windows" })
	change(cluster.EntityClients, "c1")
	require.Eventually(t, func() bool { return w.count("c1") == 3 }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, devicesettings.Put{}, w.last("c1"))
}

// lists counts how often the profiles are read.
type lists struct {
	deviceprofiles.Store
	n atomic.Int32
}

func (l *lists) List(ctx context.Context) ([]deviceprofiles.Profile, error) {
	l.n.Add(1)
	return l.Store.List(ctx)
}

// Many devices that connect at once are planned together, and those that still wait when the settings change get only
// the new ones.
func TestManyDevicesAtOnce(t *testing.T) {
	w := newWorld(t)
	store := &lists{Store: w.Profiles}
	life, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var err error
	w.s, err = deviceprofiles.NewService(life, deviceprofiles.Options{Store: store, Devices: w, Groups: w, Pusher: w,
		Debounce: 50 * time.Millisecond, Log: quiet})
	require.NoError(t, err)
	const n = 100
	var ids []string
	for i := range n {
		id := fmt.Sprintf("d%03d", i)
		ids = append(ids, id)
		require.NoError(t, w.Clients.Save(w.ctx, repotest.StoreClient(id, nil)))
		w.set(id, func(d *deviceprofiles.Device) {
			*d = deviceprofiles.Device{ID: id, Connected: true, SettingsVersion: 1, ConnectedAt: time.Now(),
				Subject: cgroups.Subject{ClientID: id, OSKernel: "linux"}}
		})
	}
	hold := make(chan struct{})
	w.hold = hold
	for _, id := range ids {
		w.s.Connected(w.ctx, id)
	}
	sent := func() (total int) {
		for _, id := range ids {
			total += w.count(id)
		}
		return total
	}
	require.Eventually(t, func() bool { return sent() > 0 }, 5*time.Second, 5*time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	first := sent()
	assert.Less(t, first, n/2, "the others wait for a slot")
	require.NoError(t, w.Profiles.Insert(w.ctx, storetest.NewProfile("Servers", []string{"linux"}, nil)))
	w.s.Changed(repotest.TenantA, "")
	require.Eventually(t, func() bool { return store.n.Load() >= 2 }, 5*time.Second, 5*time.Millisecond)
	time.Sleep(300 * time.Millisecond) // the plan ends
	assert.LessOrEqual(t, store.n.Load(), int32(5), "read for all of them together")
	close(hold)
	require.Eventually(t, func() bool {
		for _, id := range ids {
			if w.count(id) == 0 || !assert.ObjectsAreEqual(storetest.Interval(300), w.last(id)) {
				return false
			}
		}
		return true
	}, 20*time.Second, 10*time.Millisecond)
	once := 0
	for _, id := range ids {
		if w.count(id) == 1 {
			once++
		}
	}
	assert.GreaterOrEqual(t, once, n-first, "those that waited were sent the new settings only")
	require.Eventually(t, func() bool { return w.state(ids[0]) == deviceprofiles.StateApplied }, 5*time.Second, 10*time.Millisecond)
}

// The device says that it measures, but the server takes no measurements.
func TestMonitoringOffInTheServer(t *testing.T) {
	w := newWorld(t)
	require.NoError(t, w.s.Sync(w.ctx, "c1"))
	v, err := w.s.View(w.ctx, "c1")
	require.NoError(t, err)
	assert.True(t, v.Running.Monitoring.Enabled)
	off, err := deviceprofiles.NewService(context.Background(), deviceprofiles.Options{Store: w.Profiles, Devices: w, Groups: w, Pusher: w,
		MonitoringOff: true, Log: quiet})
	require.NoError(t, err)
	v, err = off.View(w.ctx, "c1")
	require.NoError(t, err)
	assert.False(t, v.Running.Monitoring.Enabled)
}
