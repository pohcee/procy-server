package accessrequests

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/accessrequests/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

func newRepos(t *testing.T) storetest.Repos {
	t.Helper()
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	s := New(d.App)
	var mu sync.Mutex
	return storetest.Repos{Store: s, Advance: func(dur time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		s.shift += dur
	}}
}

func TestStore(t *testing.T) {
	storetest.Contract(t, newRepos)
}

// Row-level security keeps the rows of a tenant apart, also for a query that names no tenant or another's.
func TestRowSecurity(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	s := New(d.App)
	a := repotest.Ctx(repotest.TenantA)
	require.NoError(t, s.Create(a, &ar.Request{ID: "r1", ClientID: "c1", RequestedBy: "vendor", Reason: "x", Minutes: 30}))
	_, err := s.SetPolicy(a, ar.Policy{GroupID: "site", UpdatedBy: "admin"})
	require.NoError(t, err)

	for _, table := range []string{"access_requests", "access_request_policies"} {
		var n int
		require.NoError(t, d.App.GetContext(context.Background(), &n, "SELECT count(*) FROM "+table), table)
		assert.Zero(t, n, "%s: no rows without a tenant", table)
	}
	_, err = d.App.ExecContext(context.Background(), `INSERT INTO access_requests (tenant_id, id, client_id, requested_by,
		reason, minutes, state) VALUES ($1, 'r2', 'c1', 'vendor', 'x', 30, 'pending')`, string(repotest.TenantB))
	assert.Error(t, err, "no row for another tenant without being in it")
}
