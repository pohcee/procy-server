package deviceprofiles

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/deviceprofiles/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/clientgroups"
	pgclients "github.com/pohcee/procy-server/server/storage/postgres/clients"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

func repos(t *testing.T) (storetest.Repos, *pgtest.DB) {
	t.Helper()
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	groups := clientgroups.New(d.App)
	for _, id := range []string{"g1", "g2"} {
		require.NoError(t, groups.Create(repotest.Ctx(repotest.TenantA), &cgroups.ClientGroup{ID: id, Params: &cgroups.ClientParams{}}))
	}
	return storetest.Repos{Clients: pgclients.New(d.App, nil), Profiles: NewStore(d.App), DeleteGroup: groups.Delete}, d
}

func TestStore(t *testing.T) {
	storetest.Contract(t, func(t *testing.T) storetest.Repos {
		r, _ := repos(t)
		return r
	})
}

func TestUnknownTargets(t *testing.T) {
	r, _ := repos(t)
	a := repotest.Ctx(repotest.TenantA)
	assert.ErrorContains(t, r.Profiles.Insert(a, storetest.NewProfile("x", []string{"gone"}, nil)), "a group doesn't exist")
	assert.ErrorContains(t, r.Profiles.Insert(a, storetest.NewProfile("x", nil, []string{"gone"})), "no device gone")
	list, err := r.Profiles.List(a)
	require.NoError(t, err)
	assert.Empty(t, list)
}

// Of many processes that see the same change, one sends.
func TestClaimOnce(t *testing.T) {
	r, _ := repos(t)
	a := repotest.Ctx(repotest.TenantA)
	require.NoError(t, r.Clients.Save(a, repotest.StoreClient("c1", nil)))
	var got atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := r.Profiles.Claim(a, "c1", "k", uuid.NewString(), time.Now().Add(-time.Minute), false)
			assert.NoError(t, err)
			if ok {
				got.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, int32(1), got.Load())
}

// A device that only a device process reported can have settings; everything of an organization goes with it.
func TestReportedDeviceAndTenant(t *testing.T) {
	r, d := repos(t)
	a := repotest.Ctx(repotest.TenantA)
	_, err := d.Owner.Exec(`INSERT INTO client_state (tenant_id, client_id, client_auth_id, details, reported_at)
		VALUES ($1, 'c9', 'x', '{"name":"nine"}', now())`, string(repotest.TenantA))
	require.NoError(t, err)
	ok, err := r.Profiles.Claim(a, "c9", "k", "1", time.Now(), false)
	require.NoError(t, err)
	assert.True(t, ok)
	require.NoError(t, r.Profiles.Insert(a, storetest.NewProfile("x", []string{"g1"}, []string{"c9"})))
	_, err = d.Owner.ExecContext(context.Background(), "DELETE FROM tenants WHERE id = $1", string(repotest.TenantA))
	require.NoError(t, err)
	var n int
	require.NoError(t, d.Owner.Get(&n, `SELECT (SELECT count(*) FROM device_profiles) + (SELECT count(*) FROM device_profile_groups) +
		(SELECT count(*) FROM device_profile_clients) + (SELECT count(*) FROM device_settings_status)`))
	assert.Zero(t, n)
}
