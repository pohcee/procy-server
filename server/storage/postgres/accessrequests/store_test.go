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
	"github.com/pohcee/procy-server/share/tenant"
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
	}, AddClient: func(ctx context.Context, id, authID string) {
		tid, _ := tenant.FromContext(ctx)
		_, err := d.Owner.Exec(`INSERT INTO clients (tenant_id, id, client_auth_id, details) VALUES ($1, $2, $3, '{}')`, string(tid), id, authID)
		require.NoError(t, err)
	}, AddClientState: func(ctx context.Context, id, authID string) {
		tid, _ := tenant.FromContext(ctx)
		_, err := d.Owner.Exec(`INSERT INTO client_state (tenant_id, client_id, client_auth_id, details, reported_at)
			VALUES ($1, $2, $3, '{}', now())`, string(tid), id, authID)
		require.NoError(t, err)
	}, DeleteClient: func(ctx context.Context, id string) {
		tid, _ := tenant.FromContext(ctx)
		for _, q := range []string{`DELETE FROM clients WHERE tenant_id = $1 AND id = $2`,
			`DELETE FROM client_state WHERE tenant_id = $1 AND client_id = $2`} {
			_, err := d.Owner.Exec(q, string(tid), id)
			require.NoError(t, err)
		}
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
