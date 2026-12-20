package repotest

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/share/tenant"
)

// PublicPorts checks a publicports.Store. Neither tenant may have a row yet.
func PublicPorts(t *testing.T, newRepo Factory[publicports.Store]) {
	a, b := Ctx(TenantA), Ctx(TenantB)

	t.Run("requires tenant", func(t *testing.T) {
		s := newRepo(t)
		_, _, err := s.Get(context.Background())
		assert.ErrorIs(t, err, tenant.ErrMissing)
		_, err = s.Set(context.Background(), publicports.Off, "jason")
		assert.ErrorIs(t, err, tenant.ErrMissing)
		assert.ErrorIs(t, s.Init(context.Background(), "", publicports.Off), tenant.ErrMissing)
	})

	t.Run("round trip", func(t *testing.T) {
		s := newRepo(t)
		_, found, err := s.Get(a)
		require.NoError(t, err)
		assert.False(t, found, "no row")

		before := time.Now().Add(-time.Second)
		st, err := s.Set(a, publicports.List, "jason")
		require.NoError(t, err)
		assert.Equal(t, publicports.List, st.Mode)
		assert.Equal(t, "jason", st.UpdatedBy)
		assert.WithinRange(t, st.UpdatedAt, before, time.Now().Add(time.Second))

		got, found, err := s.Get(a)
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, publicports.List, got.Mode)
		assert.Equal(t, "jason", got.UpdatedBy)
		assert.WithinDuration(t, st.UpdatedAt, got.UpdatedAt, time.Millisecond)

		_, err = s.Set(a, publicports.Off, "ida")
		require.NoError(t, err)
		got, _, err = s.Get(a)
		require.NoError(t, err)
		assert.Equal(t, publicports.Setting{Mode: publicports.Off, UpdatedBy: "ida", UpdatedAt: got.UpdatedAt}, got)

		_, err = s.Set(a, publicports.Mode("closed"), "ida")
		assert.Error(t, err, "an unknown mode")
	})

	t.Run("tenants", func(t *testing.T) {
		s := newRepo(t)
		_, err := s.Set(a, publicports.Off, "jason")
		require.NoError(t, err)
		_, found, err := s.Get(b)
		require.NoError(t, err)
		assert.False(t, found, "A's row isn't B's")
	})

	t.Run("init", func(t *testing.T) {
		s := newRepo(t)
		_, err := s.Set(a, publicports.Off, "jason")
		require.NoError(t, err)
		require.NoError(t, s.Init(context.Background(), TenantA, publicports.Open))
		got, _, err := s.Get(a)
		require.NoError(t, err)
		assert.Equal(t, publicports.Off, got.Mode, "Init keeps the row")

		require.NoError(t, s.Init(context.Background(), TenantB, publicports.List))
		got, found, err := s.Get(b)
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, publicports.Setting{Mode: publicports.List, UpdatedAt: got.UpdatedAt}, got, "by nobody")
		assert.Error(t, s.Init(context.Background(), TenantA, publicports.Mode("wide")))
	})
}
