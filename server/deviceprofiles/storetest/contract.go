// Package storetest checks a deviceprofiles.Store: the SQLite store and the Postgres store run the same checks.
package storetest

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/logger"
)

// Repos is a device profile store with the client store and the client groups (g1 and g2 of TenantA) of its storage.
type Repos struct {
	Clients  clients.ClientStore
	Profiles deviceprofiles.Store
	// DeleteGroup deletes a client group as the API does.
	DeleteGroup func(ctx context.Context, id string) error
}

var t0 = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

var quiet = logger.NewLogger("storetest", logger.LogOutput{}, logger.LogLevelError)

// Interval returns settings that set the monitoring interval to s.
func Interval(s int) deviceprofiles.Settings {
	return deviceprofiles.Settings{Monitoring: &devicesettings.Monitoring{IntervalS: &s}}
}

// NewProfile returns a valid profile.
func NewProfile(name string, groups, clientIDs []string) *deviceprofiles.Profile {
	return &deviceprofiles.Profile{Name: name, Description: "about " + name, ClientGroupIDs: groups, ClientIDs: clientIDs,
		Settings: Interval(300), CreatedAt: t0, CreatedBy: "root", UpdatedAt: t0, UpdatedBy: "root"}
}

func names(list []deviceprofiles.Profile) []string {
	out := []string{}
	for _, p := range list {
		out = append(out, p.Name)
	}
	return out
}

// Contract checks the store of newRepos. The devices c1 and c2 exist in TenantA and TenantB of each.
func Contract(t *testing.T, newRepos func(t *testing.T) Repos) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	setup := func(t *testing.T) (Repos, deviceprofiles.Store) {
		t.Helper()
		r := newRepos(t)
		for _, ctx := range []context.Context{a, b} {
			for _, id := range []string{"c1", "c2"} {
				require.NoError(t, r.Clients.Save(ctx, repotest.StoreClient(id, nil)))
			}
		}
		return r, r.Profiles
	}

	t.Run("requires tenant", func(t *testing.T) {
		_, s := setup(t)
		_, err := s.List(context.Background())
		assert.Error(t, err)
		_, err = s.ListStatus(context.Background())
		assert.Error(t, err)
	})

	t.Run("profiles", func(t *testing.T) {
		_, s := setup(t)
		p := NewProfile(" Servers ", []string{"g2", "g1", "g1"}, []string{"c2", "c1"})
		require.NoError(t, s.Insert(a, p))
		assert.NotEmpty(t, p.ID)
		assert.Equal(t, "Servers", p.Name)
		assert.Equal(t, 1, p.Position)
		assert.Equal(t, []string{"g1", "g2"}, p.ClientGroupIDs)
		got, err := s.Get(a, p.ID)
		require.NoError(t, err)
		assert.Equal(t, p, got)

		assert.Equal(t, deviceprofiles.ErrNameTaken, s.Insert(a, NewProfile("servers", nil, nil)))
		require.NoError(t, s.Insert(b, NewProfile("Servers", nil, nil)), "of another organization")
		got, err = s.Get(b, p.ID)
		require.NoError(t, err)
		assert.Nil(t, got, "another organization's")

		q := NewProfile("Laptops", nil, nil)
		require.NoError(t, s.Insert(a, q))
		assert.Equal(t, 2, q.Position)
		q.Name = "SERVERS"
		_, err = s.Update(a, q)
		assert.Equal(t, deviceprofiles.ErrNameTaken, err)
		q.Name, q.ClientIDs, q.Settings, q.UpdatedAt, q.UpdatedBy = "Notebooks", []string{"c1"}, Interval(600), t0.Add(time.Hour), "jane"
		found, err := s.Update(a, q)
		require.NoError(t, err)
		assert.True(t, found)
		got, err = s.Get(a, q.ID)
		require.NoError(t, err)
		assert.Equal(t, q, got)
		found, err = s.Update(b, q)
		require.NoError(t, err)
		assert.False(t, found)

		bad := NewProfile("Bad", nil, nil)
		bad.Settings = Interval(5)
		assert.ErrorContains(t, s.Insert(a, bad), "monitoring.interval_s")

		assert.Equal(t, deviceprofiles.ErrOrder, s.SetOrder(a, []string{q.ID}))
		assert.Equal(t, deviceprofiles.ErrOrder, s.SetOrder(a, []string{q.ID, q.ID}))
		require.NoError(t, s.SetOrder(a, []string{q.ID, p.ID}))
		list, err := s.List(a)
		require.NoError(t, err)
		assert.Equal(t, []string{"Notebooks", "Servers"}, names(list))

		found, err = s.Delete(b, p.ID)
		require.NoError(t, err)
		assert.False(t, found)
		found, err = s.Delete(a, p.ID)
		require.NoError(t, err)
		assert.True(t, found)
		list, err = s.List(a)
		require.NoError(t, err)
		assert.Equal(t, []string{"Notebooks"}, names(list))
	})

	t.Run("tunnels", func(t *testing.T) {
		_, s := setup(t)
		p := NewProfile("Sites", nil, []string{"c1"})
		p.Tunnels = []deviceprofiles.Tunnel{{Name: " ERP ", Direction: deviceprofiles.FromDevice, ClientIDs: []string{"c2"},
			ListenHost: deviceprofiles.ListenLAN, Port: 8080, Sources: []string{"192.0.2.31"}, Target: "127.0.0.1:80"}}
		require.NoError(t, s.Insert(a, p))
		require.NotEmpty(t, p.Tunnels[0].ID)
		assert.Equal(t, "ERP", p.Tunnels[0].Name)
		assert.True(t, *p.Tunnels[0].Enabled)
		assert.Equal(t, []string{"192.0.2.31/32"}, p.Tunnels[0].Sources)
		got, err := s.Get(a, p.ID)
		require.NoError(t, err)
		assert.Equal(t, p, got)
		p.Tunnels[0].Port = 8081
		_, err = s.Update(a, p)
		require.NoError(t, err)
		list, err := s.List(a)
		require.NoError(t, err)
		assert.Equal(t, p.Tunnels, list[0].Tunnels)
		p.Tunnels[0].Target = "nowhere"
		_, err = s.Update(a, p)
		assert.ErrorContains(t, err, "tunnels[0]: target")
	})

	t.Run("storage", func(t *testing.T) {
		_, s := setup(t)
		p := NewProfile("Sites", nil, []string{"c1"})
		p.Storage = deviceprofiles.Storage{Copies: []deviceprofiles.StorageCopy{{LocationID: "l", SourcePath: `D:\Exports`, Prefix: "/{device}/exports"}},
			Drives: []deviceprofiles.StorageDrive{{LocationID: "l", Prefix: "forms", ReadOnly: true}}}
		require.NoError(t, s.Insert(a, p))
		c, d := p.Storage.Copies[0], p.Storage.Drives[0]
		require.NotEmpty(t, c.ID)
		assert.Equal(t, []any{"{device}/exports/", "upload", "keep", 300, 25}, []any{c.Prefix, c.Direction, c.Deletions, c.IntervalS, *c.MaxDeletePct})
		assert.Equal(t, []any{"", "forms/", 10240, true}, []any{d.Mount, d.Prefix, d.CacheMaxMB, *d.AllUsers})
		got, err := s.Get(a, p.ID)
		require.NoError(t, err)
		assert.Equal(t, p, got)
		p.Storage.Copies[0].IntervalS, p.Storage.Drives = 600, nil
		_, err = s.Update(a, p)
		require.NoError(t, err)
		list, err := s.List(a)
		require.NoError(t, err)
		assert.Equal(t, 600, list[0].Storage.Copies[0].IntervalS)
		assert.Equal(t, []deviceprofiles.StorageDrive{}, list[0].Storage.Drives)
		p.Storage.Copies[0].Prefix = "all"
		_, err = s.Update(a, p)
		assert.ErrorContains(t, err, "storage.copies[0]: prefix")
	})

	t.Run("limit", func(t *testing.T) {
		_, s := setup(t)
		for i := range deviceprofiles.MaxProfiles {
			require.NoError(t, s.Insert(a, NewProfile(fmt.Sprintf("p%d", i), nil, nil)))
		}
		assert.Equal(t, deviceprofiles.ErrTooMany, s.Insert(a, NewProfile("one more", nil, nil)))
	})

	t.Run("groups and devices leave", func(t *testing.T) {
		r, s := setup(t)
		p := NewProfile("Servers", []string{"g1", "g2"}, []string{"c1", "c2"})
		require.NoError(t, s.Insert(a, p))
		_, err := s.SaveOwn(a, deviceprofiles.Own{ClientID: "c1", Settings: Interval(90), UpdatedAt: t0, UpdatedBy: "root"})
		require.NoError(t, err)
		_, err = s.Claim(a, "c1", "k", "1", t0, false)
		require.NoError(t, err)
		require.NoError(t, r.DeleteGroup(a, "g1"))
		require.NoError(t, r.Clients.Delete(a, "c1", quiet))
		got, err := s.Get(a, p.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"g2"}, got.ClientGroupIDs)
		assert.Equal(t, []string{"c2"}, got.ClientIDs)
		own, err := s.GetOwn(a, "c1")
		require.NoError(t, err)
		assert.Nil(t, own)
		st, err := s.GetStatus(a, "c1")
		require.NoError(t, err)
		assert.Nil(t, st)
	})

	t.Run("own settings", func(t *testing.T) {
		_, s := setup(t)
		o := deviceprofiles.Own{ClientID: "c1", Settings: Interval(90), UpdatedAt: t0, UpdatedBy: "root"}
		found, err := s.SaveOwn(a, o)
		require.NoError(t, err)
		assert.True(t, found)
		o.Settings = Interval(120)
		_, err = s.SaveOwn(a, o)
		require.NoError(t, err)
		got, err := s.GetOwn(a, "c1")
		require.NoError(t, err)
		assert.Equal(t, &o, got)
		list, err := s.ListOwn(b)
		require.NoError(t, err)
		assert.Empty(t, list)
		found, err = s.SaveOwn(a, deviceprofiles.Own{ClientID: "nobody", Settings: Interval(90), UpdatedAt: t0, UpdatedBy: "root"})
		require.NoError(t, err)
		assert.False(t, found)
		// nothing set: no settings of its own
		o.Settings = deviceprofiles.Settings{Monitoring: &devicesettings.Monitoring{}}
		_, err = s.SaveOwn(a, o)
		require.NoError(t, err)
		got, err = s.GetOwn(a, "c1")
		require.NoError(t, err)
		assert.Nil(t, got)
	})

	t.Run("sends", func(t *testing.T) {
		_, s := setup(t)
		claim := func(key, id string, stale time.Time, force bool) bool {
			t.Helper()
			ok, err := s.Claim(a, "c1", key, id, stale, force)
			require.NoError(t, err)
			return ok
		}
		past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
		assert.True(t, claim("k1", "1", past, false))
		assert.False(t, claim("k1", "2", past, false), "being sent")
		assert.True(t, claim("k1", "3", future, false), "the send before is lost")
		latest, err := s.Finish(a, "c1", "1", &devicesettings.Reply{}, "")
		require.NoError(t, err)
		assert.False(t, latest, "3 took over")
		reply := &devicesettings.Reply{OK: true, Monitoring: devicesettings.RunningMonitoring{Enabled: true, IntervalS: 60,
			FSTypeInclude: []string{"ext4"}, FSPathExclude: []string{}, LAN: &devicesettings.Card{Name: "eth0", MaxMbps: 1000}},
			NetworkCards: []devicesettings.NetworkCard{{Name: "eth0", Up: true}}}
		latest, err = s.Finish(a, "c1", "3", reply, "")
		require.NoError(t, err)
		assert.True(t, latest)
		st, err := s.GetStatus(a, "c1")
		require.NoError(t, err)
		assert.Equal(t, reply, st.Reply)
		assert.False(t, st.Pending)
		assert.NotNil(t, st.RepliedAt)
		assert.False(t, claim("k1", "4", future, false), "it has them")
		assert.True(t, claim("k1", "5", past, true), "forced")
		latest, err = s.Finish(a, "c1", "5", nil, "no answer")
		require.NoError(t, err)
		assert.True(t, latest)
		st, err = s.GetStatus(a, "c1")
		require.NoError(t, err)
		assert.Equal(t, "no answer", st.Error)
		assert.Equal(t, reply, st.Reply, "its last answer stays")
		assert.True(t, claim("k1", "6", past, false), "the last failed")
		assert.True(t, claim("k2", "7", past, false), "other settings, or another connection")
		ok, err := s.Claim(a, "nobody", "k", "8", past, false)
		require.NoError(t, err)
		assert.False(t, ok)
		list, err := s.ListStatus(a)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "7", list[0].Claim)
		assert.Empty(t, list[0].Error)
		list, err = s.ListStatus(b)
		require.NoError(t, err)
		assert.Empty(t, list)
	})
}
