package deviceprofiles_test

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/deviceprofiles/storetest"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/devicesettings"
)

// sites has the devices hub and hub2, and s1 to s3 (linux) that answered with an address each but s3.
type sites struct {
	*world
	store doors.Store
	mu    sync.Mutex
	done  []string // audit entries
	told  map[string]int
}

const perEntry = 5

func newSites(t *testing.T) *sites { return newSitesIn(t, nil) }

func newSitesIn(t *testing.T, c cluster.Coordinator) *sites {
	t.Helper()
	db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), migration.FS, sqlite.DataSourceOptions{WALEnabled: true, MaxOpenConnections: 10})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	profiles := deviceprofiles.NewSQLiteStore(db, quiet)
	w := &world{t: t, ctx: repotest.Ctx(repotest.TenantA), sent: map[string][]devicesettings.Put{}, devices: map[string]deviceprofiles.Device{},
		Repos: storetest.Repos{Clients: clients.NewSQLiteStore(db, nil), Profiles: profiles}}
	s := &sites{world: w, store: doors.NewSQLiteStore(db, perEntry, quiet), told: map[string]int{}}
	for _, id := range []string{"hub", "hub2", "s1", "s2", "s3"} {
		os := "windows"
		if strings.HasPrefix(id, "s") {
			os = "linux"
		}
		w.devices[id] = deviceprofiles.Device{ID: id, Name: "name of " + id, Connected: true, SettingsVersion: 1, ConnectedAt: time.Now().UTC(),
			Subject: cgroups.Subject{ClientID: id, OSKernel: os}}
		require.NoError(t, w.Clients.Save(w.ctx, repotest.StoreClient(id, nil)))
	}
	life, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w.s, err = deviceprofiles.NewService(life, deviceprofiles.Options{Store: profiles, Devices: w, Groups: w, Pusher: w, Log: quiet, Cluster: c,
		Tunnels: &deviceprofiles.Tunnels{Store: s.store, PerEntry: perEntry,
			Changed: func(_ context.Context, id string) {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.told[id]++
			},
			Audit: func(_ context.Context, before, after *doors.Door) {
				s.mu.Lock()
				defer s.mu.Unlock()
				switch {
				case before == nil:
					s.done = append(s.done, "create "+after.Name)
				case after == nil:
					s.done = append(s.done, "delete "+before.Name)
				default:
					s.done = append(s.done, "update "+after.Name)
				}
			}}})
	require.NoError(t, err)
	s.address("s1", "fe80::1", "2001:db8::11", "192.0.2.11")
	s.address("s2", "192.0.2.12")
	return s
}

func (s *sites) address(id string, addresses ...string) {
	s.t.Helper()
	_, err := s.Profiles.Claim(s.ctx, id, "k", "claim", time.Time{}, true)
	require.NoError(s.t, err)
	_, err = s.Profiles.Finish(s.ctx, id, "claim", &devicesettings.Reply{OK: true, NetworkCards: []devicesettings.NetworkCard{
		{Name: "docker0", Addresses: []string{"172.17.0.1"}, Up: true}, {Name: "eno1", Addresses: addresses, Up: true, DefaultRoute: true}}}, "")
	require.NoError(s.t, err)
}

func (s *sites) profile(name string, tunnels ...deviceprofiles.Tunnel) *deviceprofiles.Profile {
	s.t.Helper()
	p := storetest.NewProfile(name, []string{"linux"}, nil)
	p.Tunnels = tunnels
	require.NoError(s.t, s.Profiles.Insert(s.ctx, p))
	return p
}

func (s *sites) update(p *deviceprofiles.Profile) {
	s.t.Helper()
	_, err := s.Profiles.Update(s.ctx, p)
	require.NoError(s.t, err)
	s.sync()
}

// sync returns what was done, sorted.
func (s *sites) sync() []string {
	s.t.Helper()
	s.done = nil
	require.NoError(s.t, s.s.SyncTunnels(s.ctx))
	slices.Sort(s.done)
	return s.done
}

// doors are "entries>exits listen" by name.
func (s *sites) doors() map[string]string {
	s.t.Helper()
	list, err := s.store.List(s.ctx)
	require.NoError(s.t, err)
	out := map[string]string{}
	for _, d := range list {
		out[d.Name] = strings.Join(d.Entries(), ",") + ">" + strings.Join(d.Exits(), ",") + " " + d.Listen
	}
	return out
}

func (s *sites) problems(p *deviceprofiles.Profile) map[string]string {
	s.t.Helper()
	all, err := s.s.TunnelDevices(s.ctx)
	require.NoError(s.t, err)
	out := map[string]string{}
	for _, d := range all[p.ID] {
		out[d.ClientID] = d.Problem
	}
	return out
}

func outward() deviceprofiles.Tunnel {
	return deviceprofiles.Tunnel{Name: "ERP", Direction: deviceprofiles.FromDevice, ClientIDs: []string{"hub", "hub2"},
		ListenHost: deviceprofiles.ListenLAN, Port: 8080, Sources: []string{"192.0.2.0/24"}, Target: "127.0.0.1:80"}
}

func inward() deviceprofiles.Tunnel {
	return deviceprofiles.Tunnel{Name: "Printer", Direction: deviceprofiles.ToDevice, ClientIDs: []string{"hub"},
		ListenHost: "127.0.0.1", Port: 9100, PortTo: 9101, Sources: []string{"127.0.0.1"}, Target: "192.0.2.50:9100"}
}

func TestTunnelsFromDevices(t *testing.T) {
	s := newSites(t)
	p := s.profile("Sites", outward())
	assert.Equal(t, map[string]string{"s1": "pending", "s2": "pending", "s3": "no_address"}, s.problems(p))
	assert.Equal(t, []string{"create ERP (name of s1)", "create ERP (name of s2)"}, s.sync())
	assert.Equal(t, map[string]string{"ERP (name of s1)": "s1>hub,hub2 192.0.2.11:8080", "ERP (name of s2)": "s2>hub,hub2 192.0.2.12:8080"}, s.doors())
	assert.Len(t, s.told, 2)
	assert.Empty(t, s.sync(), "nothing to do")
	assert.Equal(t, map[string]string{"s1": "", "s2": "", "s3": "no_address"}, s.problems(p))
	first, err := s.store.List(s.ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"root", p.ID, p.Tunnels[0].ID, "s1"}, []string{first[0].CreatedBy, first[0].ProfileID, first[0].ProfileTunnelID, first[0].ProfileClientID})

	// an address comes, another changes, and one isn't known any more: that tunnel stays
	s.address("s3", "192.0.2.13")
	s.address("s1", "192.0.2.21")
	s.address("s2")
	assert.Equal(t, []string{"create ERP (name of s3)", "update ERP (name of s1)"}, s.sync())
	assert.Equal(t, "s1>hub,hub2 192.0.2.21:8080", s.doors()["ERP (name of s1)"])
	assert.Equal(t, "s2>hub,hub2 192.0.2.12:8080", s.doors()["ERP (name of s2)"])
	now, err := s.store.Get(s.ctx, first[0].ID)
	require.NoError(t, err)
	assert.Equal(t, "192.0.2.21:8080", now.Listen, "the same tunnel")

	// a change of the profile
	off := false
	p.Tunnels[0].Enabled, p.Tunnels[0].Name, p.Tunnels[0].ClientIDs = &off, "Orders", []string{"hub2"}
	s.update(p)
	assert.Len(t, s.done, 3)
	assert.Equal(t, "s1>hub2 192.0.2.21:8080", s.doors()["Orders (name of s1)"])

	// how the connections go
	p.Tunnels[0].Path = "direct_first"
	s.update(p)
	assert.Len(t, s.done, 3)
	now, err = s.store.Get(s.ctx, first[0].ID)
	require.NoError(t, err)
	assert.Equal(t, "direct_first", now.Path)
	assert.Empty(t, s.sync())

	// a device leaves the group, or isn't known for a moment
	s.set("s1", func(d *deviceprofiles.Device) { d.Subject.OSKernel = "windows" })
	s.world.mu.Lock()
	delete(s.devices, "s2")
	delete(s.devices, "hub2")
	s.world.mu.Unlock()
	assert.Equal(t, []string{"delete Orders (name of s1)"}, s.sync())
	assert.Len(t, s.doors(), 2)

	_, err = s.Profiles.Delete(s.ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"delete Orders (name of s2)", "delete Orders (name of s3)"}, s.sync())
	assert.Empty(t, s.doors())
}

func TestTunnelsToDevices(t *testing.T) {
	s := newSites(t)
	hand := &doors.Door{Name: "by hand", EntryClientID: "hub", ExitClientID: "s1", Listen: "127.0.0.1:9100", Sources: []string{"127.0.0.1"},
		Target: "127.0.0.1:1", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	require.NoError(t, s.store.Insert(s.ctx, hand))
	p := s.profile("Sites", inward())
	s.sync()
	assert.Equal(t, map[string]string{"s1": "", "s2": "no_port", "s3": "no_port"}, s.problems(p))
	assert.Equal(t, "hub>s1 127.0.0.1:9101", s.doors()["Printer (name of s1)"])

	_, err := s.store.Delete(s.ctx, hand.ID)
	require.NoError(t, err)
	p.Tunnels[0].PortTo = 9110
	s.update(p)
	assert.Equal(t, map[string]string{"Printer (name of s1)": "hub>s1 127.0.0.1:9101", "Printer (name of s2)": "hub>s2 127.0.0.1:9100",
		"Printer (name of s3)": "hub>s3 127.0.0.1:9102"}, s.doors(), "a device keeps its port")

	// one port for all is one too few
	p.Tunnels[0].Port, p.Tunnels[0].PortTo = 9200, 0
	s.update(p)
	assert.Equal(t, map[string]string{"s1": "", "s2": "listen_used", "s3": "listen_used"}, s.problems(p))
	assert.Equal(t, "hub>s2 127.0.0.1:9100", s.doors()["Printer (name of s2)"], "what it had stays")

	// the entry is full, and the other end itself gets none
	p.Tunnels = append(p.Tunnels, inward())
	p.Tunnels[1].Name = "Scanner"
	p.Tunnels[0].PortTo, p.Tunnels[1].Port, p.Tunnels[1].PortTo = 9210, 9300, 9400
	p.ClientIDs = []string{"hub"}
	s.update(p)
	assert.Len(t, s.doors(), perEntry)
	all, err := s.s.TunnelDevices(s.ctx)
	require.NoError(t, err)
	require.Len(t, all[p.ID], 6)
	n := 0
	for _, d := range all[p.ID] {
		if d.Problem != "" {
			assert.Equal(t, "too_many", d.Problem)
			n++
		}
	}
	assert.Equal(t, 1, n)

	// without a device at the other end
	require.NoError(t, s.Clients.Delete(s.ctx, "hub", quiet))
	s.world.mu.Lock()
	delete(s.devices, "hub")
	s.world.mu.Unlock()
	assert.Empty(t, s.sync())
	assert.Empty(t, s.doors())
	assert.Equal(t, "no_device", s.problems(p)["s1"])
}

// Several processes at once make each tunnel once.
func TestTunnelsConcurrently(t *testing.T) {
	s := newSites(t)
	s.address("s3", "192.0.2.13")
	s.profile("Sites", outward())
	s.done = nil
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { assert.NoError(t, s.s.SyncTunnels(s.ctx)) })
	}
	wg.Wait()
	assert.Len(t, s.doors(), 3)
	assert.Len(t, s.done, 3)
}

// What another process did between this one's plan and its writes stays, and this one looks again.
func TestTunnelsAfterAnotherProcess(t *testing.T) {
	s := newSites(t)
	p := s.profile("Sites", inward())
	other := func() {
		s.onList = nil
		list, err := s.store.List(s.ctx)
		require.NoError(t, err)
		for _, d := range list {
			d.Target, d.UpdatedAt = "127.0.0.1:9999", d.UpdatedAt.Add(time.Second)
			ok, err := s.store.Update(s.ctx, &d)
			require.NoError(t, err)
			require.True(t, ok)
		}
	}
	require.Len(t, s.sync(), 2)
	p.Tunnels[0].Name = "Label printer"
	s.onList = other
	s.update(p)
	assert.Empty(t, s.done)
	assert.Contains(t, s.doors(), "Printer (name of s1)")
	require.Eventually(t, func() bool { return s.doors()["Label printer (name of s1)"] != "" }, 10*time.Second, 50*time.Millisecond)

	// the same for a new one
	s = newSites(t)
	s.profile("Sites", inward())
	s.onList = func() {
		s.onList = nil
		require.NoError(t, s.s.SyncTunnels(s.ctx))
	}
	assert.Len(t, s.sync(), 2, "each once")
	assert.Len(t, s.doors(), 2)
}

type clustered struct{ cluster.Standalone }

func (clustered) Clustered() bool { return true }

// In a cluster a tunnel that was just made isn't taken away because of what this process knows of its device.
func TestTunnelsOfADeviceThatChangedElsewhere(t *testing.T) {
	s := newSitesIn(t, clustered{})
	p := s.profile("Sites", inward(), outward())
	require.Len(t, s.sync(), 4)
	s.set("s1", func(d *deviceprofiles.Device) { d.Subject.OSKernel = "windows" })
	assert.Empty(t, s.sync())
	assert.Len(t, s.doors(), 4)

	p.Tunnels = p.Tunnels[:1]
	s.update(p)
	assert.Equal(t, []string{"delete ERP (name of s1)", "delete ERP (name of s2)"}, s.done, "the profile doesn't have it any more")

	require.Eventually(t, func() bool { return s.doors()["Printer (name of s1)"] == "" }, 20*time.Second, 100*time.Millisecond)
	assert.Contains(t, s.doors(), "Printer (name of s2)")
}

// Whether a device is connected doesn't count, also when its group says so.
func TestTunnelsOfADeviceThatIsAway(t *testing.T) {
	s := newSites(t)
	p := storetest.NewProfile("Online", []string{"online"}, nil)
	p.Tunnels = []deviceprofiles.Tunnel{inward()}
	require.NoError(t, s.Profiles.Insert(s.ctx, p))
	n := len(s.sync())
	require.NotZero(t, n)
	s.set("s1", func(d *deviceprofiles.Device) { d.Connected, d.Subject.ConnectionState = false, "disconnected" })
	assert.Empty(t, s.sync())
	assert.Len(t, s.doors(), n)
}

func TestTunnelsSoonAfterAChange(t *testing.T) {
	s := newSites(t)
	s.profile("Sites", inward())
	s.s.Changed(repotest.TenantA, "")
	require.Eventually(t, func() bool { return len(s.doors()) == 2 }, 10*time.Second, 50*time.Millisecond)
}

func TestValidateTunnels(t *testing.T) {
	for want, change := range map[string]func(t *deviceprofiles.Tunnel){
		"name":          func(t *deviceprofiles.Tunnel) { t.Name = " " },
		"direction":     func(t *deviceprofiles.Tunnel) { t.Direction = "both" },
		"port_to: only": func(t *deviceprofiles.Tunnel) { t.PortTo = 9000 },
		"client_ids":    func(t *deviceprofiles.Tunnel) { t.ClientIDs = nil },
		"client_ids: ":  func(t *deviceprofiles.Tunnel) { t.ClientIDs = []string{"a", "a"} },
		"listen":        func(t *deviceprofiles.Tunnel) { t.Port = 0 },
		"listen: ":      func(t *deviceprofiles.Tunnel) { t.ListenHost = "example.com" },
		"target":        func(t *deviceprofiles.Tunnel) { t.Target = "x" },
		"sources":       func(t *deviceprofiles.Tunnel) { t.Sources = []string{"x"} },
		"id":            func(t *deviceprofiles.Tunnel) { t.ID = "x" },
		"path":          func(t *deviceprofiles.Tunnel) { t.Path = "fast" },
		"port_to: from": func(t *deviceprofiles.Tunnel) {
			t.Direction, t.ListenHost, t.PortTo = deviceprofiles.ToDevice, "::1", 80
		},
		"listen_host: an I": func(t *deviceprofiles.Tunnel) { t.Direction = deviceprofiles.ToDevice },
	} {
		tun := outward()
		change(&tun)
		p := storetest.NewProfile("x", nil, nil)
		p.Tunnels = []deviceprofiles.Tunnel{tun}
		err := p.Validate()
		if assert.Error(t, err, want) {
			assert.Contains(t, err.Error(), "tunnels[0]: "+want)
		}
	}
	p := storetest.NewProfile("x", nil, nil)
	for i := range deviceprofiles.MaxTunnels + 1 {
		tun := outward()
		tun.Name = fmt.Sprint(i)
		p.Tunnels = append(p.Tunnels, tun)
	}
	assert.ErrorContains(t, p.Validate(), "at most 20 tunnels")
}
