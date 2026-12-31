package repotest

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/directconn"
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
