// Package storetest is the contract every procystorage.Store meets (SQLite and Postgres).
package storetest

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/share/tenant"
)

// Contract runs the store contract on a new store from newStore for each test.
func Contract(t *testing.T, newStore func(t *testing.T) procystorage.Store) {
	ctx := context.Background()
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	t.Run("state", func(t *testing.T) {
		s := newStore(t)
		st, err := s.Get(ctx, "org-a")
		require.NoError(t, err)
		assert.Equal(t, procystorage.State{Org: "org-a"}, st, "nothing yet")

		st, err = s.AddReported(ctx, "org-a", 100)
		require.NoError(t, err)
		assert.Equal(t, int64(100), st.ReportedBytes)
		st, err = s.AddReported(ctx, "org-a", 50)
		require.NoError(t, err)
		assert.Equal(t, int64(150), st.Bytes())

		st, err = s.Measured(ctx, "org-a", 1000, at)
		require.NoError(t, err)
		assert.Equal(t, int64(1000), st.MeasuredBytes)
		assert.Equal(t, int64(0), st.ReportedBytes, "reported starts again")
		require.NotNil(t, st.MeasuredAt)
		assert.True(t, at.Equal(*st.MeasuredAt))
		assert.Equal(t, time.UTC, st.MeasuredAt.Location())

		ok, err := s.SetFull(ctx, "org-a", false, procystorage.Warned80, procystorage.WarnedNone)
		require.NoError(t, err)
		assert.True(t, ok)
		ok, err = s.SetFull(ctx, "org-a", true, procystorage.Warned100, procystorage.WarnedNone)
		require.NoError(t, err)
		assert.False(t, ok, "the level changed meanwhile")
		ok, err = s.SetFull(ctx, "org-a", true, procystorage.Warned100, procystorage.Warned80)
		require.NoError(t, err)
		assert.True(t, ok)
		st, err = s.Get(ctx, "org-a")
		require.NoError(t, err)
		assert.True(t, st.Full)
		assert.Equal(t, procystorage.Warned100, st.Warned)

		_, err = s.Measured(ctx, "org-b", 5, at)
		require.NoError(t, err)
		list, err := s.List(ctx)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, tenant.ID("org-a"), list[0].Org)
		assert.Equal(t, tenant.ID("org-b"), list[1].Org)
	})

	t.Run("deletion", func(t *testing.T) {
		s := newStore(t)
		after := at.Add(30 * 24 * time.Hour)
		require.NoError(t, s.SetDeletion(ctx, "org-a", &after, procystorage.ReasonTurnedOff))
		st, err := s.Get(ctx, "org-a")
		require.NoError(t, err)
		require.NotNil(t, st.DeleteAfter)
		assert.True(t, after.Equal(*st.DeleteAfter))
		assert.Equal(t, procystorage.ReasonTurnedOff, st.DeleteReason)

		due, err := s.Due(ctx, after.Add(-time.Second))
		require.NoError(t, err)
		assert.Empty(t, due)
		due, err = s.Due(ctx, after)
		require.NoError(t, err)
		require.Len(t, due, 1)
		assert.Equal(t, tenant.ID("org-a"), due[0].Org)

		_, err = s.Measured(ctx, "org-a", 77, at)
		require.NoError(t, err)
		_, err = s.SetFull(ctx, "org-a", true, procystorage.Warned100, procystorage.WarnedNone)
		require.NoError(t, err)
		require.NoError(t, s.Deleted(ctx, "org-a", after))
		st, err = s.Get(ctx, "org-a")
		require.NoError(t, err)
		assert.Nil(t, st.DeleteAfter)
		assert.Empty(t, st.DeleteReason)
		assert.Zero(t, st.Bytes())
		assert.False(t, st.Full)
		require.NotNil(t, st.DeletedAt)
		assert.True(t, after.Equal(*st.DeletedAt))

		require.NoError(t, s.SetDeletion(ctx, "org-b", &after, procystorage.ReasonFeatureOff))
		require.NoError(t, s.SetDeletion(ctx, "org-b", nil, "ignored"))
		st, err = s.Get(ctx, "org-b")
		require.NoError(t, err)
		assert.Nil(t, st.DeleteAfter)
		assert.Empty(t, st.DeleteReason)
	})

	t.Run("logs", func(t *testing.T) {
		s := newStore(t)
		done, err := s.LogDone(ctx, "b_usage_2026_12_25_10_00_00_x_v0")
		require.NoError(t, err)
		assert.False(t, done)
		require.NoError(t, s.MarkLog(ctx, "b_usage_2026_12_25_10_00_00_x_v0", at))
		require.NoError(t, s.MarkLog(ctx, "b_usage_2026_12_25_10_00_00_x_v0", at), "twice is fine")
		done, err = s.LogDone(ctx, "b_usage_2026_12_25_10_00_00_x_v0")
		require.NoError(t, err)
		assert.True(t, done)
		require.NoError(t, s.PruneLogs(ctx, at))
		done, _ = s.LogDone(ctx, "b_usage_2026_12_25_10_00_00_x_v0")
		assert.True(t, done, "not older than the cut")
		require.NoError(t, s.PruneLogs(ctx, at.Add(time.Second)))
		done, _ = s.LogDone(ctx, "b_usage_2026_12_25_10_00_00_x_v0")
		assert.False(t, done)
	})
}
