package accessrequests

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/accessrequests/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres"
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
	}, ReleaseOne: &storetest.ReleaseOne{
		// the statements of release 1's Postgres store (0.35.0), on the application role under row-level security
		Running: func(ctx context.Context, username string) (out []storetest.ReleaseOneScope, err error) {
			out = []storetest.ReleaseOneScope{}
			err = postgres.InTenant(ctx, d.App, func(tx *sqlx.Tx) error {
				return tx.SelectContext(ctx, &out, `SELECT service_host, service_port FROM access_requests
					WHERE requested_by = $2 AND ($3 = '' OR client_id = $3) AND state = 'approved'
					AND ended_at IS NULL AND ends_at > (now() + $1::bigint * interval '1 millisecond')`,
					s.ms(), username, "")
			})
			return out, err
		},
		Approve: func(ctx context.Context, id, by string) error {
			return postgres.InTenant(ctx, d.App, func(tx *sqlx.Tx) error {
				const now = `(now() + $1::bigint * interval '1 millisecond')`
				res, err := tx.ExecContext(ctx, `UPDATE access_requests SET state = 'approved', decided_by = $3,
					decided_at = `+now+`, comment = $4, starts_at = `+now+`, ends_at = `+now+` + make_interval(mins => $5::int),
					minutes = $5::int WHERE id = $2 AND state = 'pending' AND requested_by <> $3
					AND created_at + $6::bigint * interval '1 millisecond' > `+now,
					s.ms(), id, by, "", 60, ar.PendingFor.Milliseconds())
				if err == nil {
					if n, _ := res.RowsAffected(); n != 1 {
						err = ar.ErrConflict
					}
				}
				return err
			})
		},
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

// The database refuses a request of another kind than device whose service columns a node of release 1 would read as a
// scope (anything but the marker), and a device request with the marker.
func TestKindKeepsTheMarker(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	for _, c := range []struct {
		kind       string
		host       string
		port       int
		kindPort   int
		acceptable bool
	}{
		{ar.KindRecordedTerminal, "", -1, 22, true},
		{ar.KindRecordedTerminal, "", -1, 0, true},
		{"screen_only", "", -1, 0, true},
		{ar.KindRecordedTerminal, "", 0, 0, false},
		{ar.KindRecordedTerminal, "127.0.0.1", 22, 0, false},
		{ar.KindRecordedTerminal, "x", -1, 0, false},
		{ar.KindDevice, "", -1, 0, false},
		{ar.KindDevice, "127.0.0.1", 22, 22, false},
		{"", "", -1, 0, false},
	} {
		_, err := d.Owner.Exec(`INSERT INTO access_requests (tenant_id, id, client_id, requested_by, service_host, service_port,
			kind, kind_service_port, reason, minutes, state) VALUES ($1, gen_random_uuid()::text, 'c1', 'sam', $2, $3, $4, $5,
			'x', 30, 'pending')`, string(repotest.TenantA), c.host, c.port, c.kind, c.kindPort)
		if c.acceptable {
			assert.NoError(t, err, "%+v", c)
		} else {
			assert.Error(t, err, "%+v", c)
		}
	}
}
