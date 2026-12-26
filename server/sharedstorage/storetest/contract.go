// Package storetest checks a sharedstorage.Store: the SQLite store and the Postgres store run the same checks.
package storetest

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/sharedstorage"
)

var t0 = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

// Contract checks store (made fresh by newStore for each part) with the organizations repotest.TenantA and TenantB.
func Contract(t *testing.T, newStore func(t *testing.T) sharedstorage.Store) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)

	t.Run("settings", func(t *testing.T) {
		s := newStore(t)
		got, err := s.GetSettings(a)
		require.NoError(t, err)
		assert.Nil(t, got)

		in := &sharedstorage.Settings{Enabled: true, Name: "Shared storage", Place: sharedstorage.PlaceLocation,
			LocationID: "loc-1", Folder: "shared/", CreatedAt: t0, CreatedBy: "root", UpdatedAt: t0, UpdatedBy: "root"}
		require.NoError(t, s.SaveSettings(a, in))
		later := t0.Add(time.Hour)
		upd := *in
		upd.Enabled, upd.Place, upd.LocationID, upd.Folder = false, sharedstorage.PlaceProcy, "", ""
		upd.OffSince, upd.UpdatedAt, upd.UpdatedBy, upd.CreatedBy = &later, later, "admin", "someone else"
		require.NoError(t, s.SaveSettings(a, &upd))

		got, err = s.GetSettings(a)
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.False(t, got.Enabled)
		assert.Equal(t, sharedstorage.PlaceProcy, got.Place)
		assert.Equal(t, "root", got.CreatedBy, "the first save's")
		assert.Equal(t, t0, got.CreatedAt)
		assert.Equal(t, "admin", got.UpdatedBy)
		require.NotNil(t, got.OffSince)
		assert.Equal(t, later, *got.OffSince)

		other, err := s.GetSettings(b)
		require.NoError(t, err)
		assert.Nil(t, other, "another organization's")
	})

	t.Run("rules", func(t *testing.T) {
		s := newStore(t)
		rules := []sharedstorage.Rule{{Group: "staff", Folder: "", Access: sharedstorage.Read},
			{Group: "reports", Folder: "reports/", Access: sharedstorage.Write}}
		require.NoError(t, s.ReplaceRules(a, rules))
		assert.NotEmpty(t, rules[0].ID)
		got, err := s.ListRules(a)
		require.NoError(t, err)
		assert.ElementsMatch(t, rules, got)

		require.NoError(t, s.ReplaceRules(a, rules[1:]))
		got, err = s.ListRules(a)
		require.NoError(t, err)
		assert.Equal(t, rules[1:], got)

		got, err = s.ListRules(b)
		require.NoError(t, err)
		assert.Empty(t, got)
		require.NoError(t, s.ReplaceRules(b, nil))
		got, err = s.ListRules(a)
		require.NoError(t, err)
		assert.Len(t, got, 1, "another organization's replace leaves these")
	})

	t.Run("sessions", func(t *testing.T) {
		s := newStore(t)
		in := &sharedstorage.Session{Username: "alice", Computer: "laptop", Mount: "S:", ReadOnly: true, AskedReadOnly: true, OpenedAt: t0, SeenAt: t0,
			Capabilities: sharedstorage.Capabilities{sharedstorage.CapStorageFull}}
		require.NoError(t, s.InsertSession(a, in))
		require.NotEmpty(t, in.ID)
		other := &sharedstorage.Session{Username: "bob", Computer: "desk", Mount: "/mnt/shared", OpenedAt: t0.Add(time.Minute),
			SeenAt: t0.Add(time.Minute)}
		require.NoError(t, s.InsertSession(a, other))

		got, err := s.GetSession(a, in.ID)
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, *in, *got)
		assert.True(t, got.Capabilities.Has(sharedstorage.CapStorageFull), "the capabilities are kept")
		got, err = s.GetSession(a, other.ID)
		require.NoError(t, err)
		assert.Empty(t, got.Capabilities, "an old client's session: none")
		none, err := s.GetSession(b, in.ID)
		require.NoError(t, err)
		assert.Nil(t, none, "another organization's")

		ok, err := s.TouchSession(a, in.ID, 100, 50, t0.Add(5*time.Minute))
		require.NoError(t, err)
		assert.True(t, ok)
		ok, err = s.TouchSession(a, in.ID, 10, 70, t0.Add(6*time.Minute)) // totals only ever go up
		require.NoError(t, err)
		assert.True(t, ok)
		got, _ = s.GetSession(a, in.ID)
		assert.Equal(t, int64(100), got.BytesWritten)

		assert.Equal(t, int64(70), got.BytesRead)
		assert.Equal(t, t0.Add(6*time.Minute), got.SeenAt)
		ok, err = s.TouchSession(b, in.ID, 1, 1, t0)
		require.NoError(t, err)
		assert.False(t, ok, "another organization's")

		list, err := s.ListSessions(a, "", t0)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, other.ID, list[0].ID, "newest first")
		list, err = s.ListSessions(a, "alice", t0)
		require.NoError(t, err)
		require.Len(t, list, 1)
		list, err = s.ListSessions(a, "", t0.Add(2*time.Minute))
		require.NoError(t, err)
		require.Len(t, list, 1, "bob's was seen before")
		list, err = s.ListSessions(b, "", t0)
		require.NoError(t, err)
		assert.Empty(t, list)

		ok, err = s.SetSessionReadOnly(a, other.ID, true)
		require.NoError(t, err)
		assert.True(t, ok)
		got, _ = s.GetSession(a, other.ID)
		assert.True(t, got.ReadOnly)
		assert.False(t, got.AskedReadOnly, "what was asked stays")
		ok, err = s.SetSessionReadOnly(b, other.ID, false)
		require.NoError(t, err)
		assert.False(t, ok, "another organization's")

		ok, err = s.EndSession(a, in.ID, "root", t0.Add(7*time.Minute))
		require.NoError(t, err)
		assert.True(t, ok)
		ok, err = s.EndSession(a, in.ID, "alice", t0.Add(8*time.Minute))
		require.NoError(t, err)
		assert.False(t, ok, "ended already")
		got, _ = s.GetSession(a, in.ID)
		require.NotNil(t, got.EndedAt)
		assert.Equal(t, "root", got.EndedBy)
		ok, err = s.TouchSession(a, in.ID, 200, 200, t0.Add(9*time.Minute))
		require.NoError(t, err)
		assert.False(t, ok, "an ended session isn't touched")

		n, err := s.PruneSessions(a, t0.Add(2*time.Minute))
		require.NoError(t, err)
		assert.Equal(t, int64(1), n, "bob's")
		gone, _ := s.GetSession(a, other.ID)
		assert.Nil(t, gone)

	})
}
