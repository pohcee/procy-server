package procystorage

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/server/procystorage/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// TestMain runs the Postgres tests of the package against RPORT_TEST_POSTGRES_URL (or "embedded"); without it they
// are skipped.
func TestMain(m *testing.M) { pgtest.Main(m) }

func TestStore(t *testing.T) {
	storetest.Contract(t, func(t *testing.T) procystorage.Store {
		d := pgtest.New(t, repotest.TenantA)
		return NewStore(d.App)
	})
}

func TestGone(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	s := NewStore(d.App)
	gone, err := s.Gone(context.Background(), repotest.TenantA)
	require.NoError(t, err)
	assert.False(t, gone)
	_, err = d.Owner.Exec("INSERT INTO deleted_tenant_ids (id) VALUES ('gone-org')")
	require.NoError(t, err)
	gone, err = s.Gone(context.Background(), "gone-org")
	require.NoError(t, err)
	assert.True(t, gone)
}
