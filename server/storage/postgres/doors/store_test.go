package doors

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/doors/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres"
	pgclients "github.com/pohcee/procy-server/server/storage/postgres/clients"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/tenant"
)

// TestMain runs the Postgres tests of the package against RPORT_TEST_POSTGRES_URL (or "embedded"); without it they
// are skipped.
func TestMain(m *testing.M) { pgtest.Main(m) }

func TestStore(t *testing.T) {
	storetest.Contract(t, func(t *testing.T) storetest.Repos {
		d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
		return storetest.Repos{Clients: pgclients.New(d.App, nil), Doors: NewStore(d.App, storetest.MaxPerClient),
			// as DeleteObsolete: one statement of the application role, in the tenant's transaction
			DeleteClients: func(ctx context.Context, ids []string) error {
				tid, err := postgres.TenantOf(ctx)
				if err != nil {
					return err
				}
				return postgres.InTenantID(ctx, d.App, tid, func(tx *sqlx.Tx) error {
					_, err := tx.ExecContext(ctx, "DELETE FROM clients WHERE tenant_id = $1 AND id = ANY($2)", string(tid), ids)
					return err
				})
			},
			KeepClients: func(keep time.Duration) clients.ClientStore { return pgclients.New(d.App, &keep) },
			// as rport_signup_delete_tenant: everything of the tenant cascades from its row
			DeleteTenant: func(tid tenant.ID) error {
				_, err := d.Owner.Exec("DELETE FROM tenants WHERE id = $1", string(tid))
				return err
			},
		}
	})
}

var (
	ctxA = repotest.Ctx(repotest.TenantA)
	ctxB = repotest.Ctx(repotest.TenantB)
)

// newDB returns a database with the devices c1, c2 and c3 in both tenants, and the store of the application role.
func newDB(t *testing.T) (*pgtest.DB, doors.Store) {
	t.Helper()
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	c := pgclients.New(d.App, nil)
	for _, ctx := range []context.Context{ctxA, ctxB} {
		for _, id := range []string{"c1", "c2", "c3"} {
			require.NoError(t, c.Save(ctx, repotest.StoreClient(id, nil)))
		}
	}
	return d, NewStore(d.App, storetest.MaxPerClient)
}

func insert(t *testing.T, s doors.Store, tid tenant.ID, name, entry, exit string, port int) *doors.Door {
	t.Helper()
	d := storetest.NewDoor(name, entry, exit, port)
	require.NoError(t, s.Insert(repotest.Ctx(tid), d))
	return d
}

// Row-level security keeps the doors of a tenant apart, also for a query that names no tenant or another's.
func TestRowSecurity(t *testing.T) {
	d, s := newDB(t)
	ctx := context.Background()
	door := insert(t, s, repotest.TenantA, "of a", "c1", "c2", 104)

	var n int
	require.NoError(t, d.App.Get(&n, "SELECT count(*) FROM doors"))
	assert.Zero(t, n, "without a tenant")
	require.NoError(t, postgres.InTenantID(ctx, d.App, repotest.TenantB, func(tx *sqlx.Tx) error {
		if err := tx.Get(&n, "SELECT count(*) FROM doors"); err != nil {
			return err
		}
		assert.Zero(t, n, "B sees nothing of A")
		for _, q := range []string{"UPDATE doors SET enabled = false WHERE tenant_id = 'a'", "DELETE FROM doors WHERE tenant_id = 'a'"} {
			res, err := tx.Exec(q)
			if err != nil {
				return err
			}
			rows, err := res.RowsAffected()
			if err != nil {
				return err
			}
			assert.Zero(t, rows, q)
		}
		return nil
	}))
	err := postgres.InTenantID(ctx, d.App, repotest.TenantB, func(tx *sqlx.Tx) error {
		_, err := tx.Exec(`INSERT INTO doors (tenant_id, id, name, entry_client_id, listen, exit_client_id, target, created_at,
			created_by, updated_at, updated_by) VALUES ('a', 'x', 'x', 'c1', '192.0.2.1:1', 'c2', '192.0.2.2:1', now(), '', now(), '')`)
		return err
	})
	assert.ErrorContains(t, err, "row-level security")
	got, err := s.Get(ctxA, door.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.True(t, got.Enabled)
}

// A device that only a device process reported (client_state) has no clients row, which doors belong to: the store
// makes it, as the credentials' store does.
func TestDoorOfReportedDevices(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	s := NewStore(d.App, storetest.MaxPerClient)
	_, err := d.Owner.Exec("INSERT INTO clients_auth (tenant_id, id, password) VALUES ('a', 'auth-a', 'x')")
	require.NoError(t, err)
	_, err = d.Owner.Exec(`INSERT INTO client_state (tenant_id, client_id, client_auth_id, details, reported_at) VALUES
		('a', 'r1', 'auth-a', '{"name":"one"}', now()), ('a', 'r2', 'auth-a', '{"name":"two"}', now())`)
	require.NoError(t, err)
	door := insert(t, s, repotest.TenantA, "reported", "r2", "r1", 104)
	got, err := s.Get(ctxA, door.ID)
	require.NoError(t, err)
	require.NotNil(t, got)

	err = s.Insert(ctxA, storetest.NewDoor("no exit", "r1", "gone", 104))
	assert.ErrorContains(t, err, "exit_client_id: no device gone")
	err = s.Insert(ctxA, storetest.NewDoor("no entry", "gone", "r1", 104))
	assert.ErrorContains(t, err, "entry_client_id: no device gone")

	// deleting the device deletes its door
	require.NoError(t, pgclients.New(d.App, nil).Delete(ctxA, "r1", nil))
	list, err := s.List(ctxA)
	require.NoError(t, err)
	assert.Empty(t, list)
}

// Doors made at the same time stay within the limit, and one address is taken once; crossing doors don't deadlock.
func TestConcurrentInserts(t *testing.T) {
	d, _ := newDB(t)
	s := NewStore(d.App, 3)
	run := func(n int, door func(i int) *doors.Door) []error {
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() { errs[i] = s.Insert(ctxA, door(i)) })
		}
		wg.Wait()
		return errs
	}
	count := func(errs []error, want error) int {
		ok := 0
		for _, err := range errs {
			if err == nil {
				ok++
				continue
			}
			assert.ErrorIs(t, err, want)
		}
		return ok
	}
	assert.Equal(t, 3, count(run(8, func(i int) *doors.Door { return storetest.NewDoor("d", "c1", "c2", 1000+i) }), doors.ErrTooMany))
	assert.Equal(t, 1, count(run(8, func(int) *doors.Door { return storetest.NewDoor("d", "c2", "c1", 104) }), doors.ErrListenTaken))
	for i, err := range run(4, func(i int) *doors.Door {
		if i%2 == 0 {
			return storetest.NewDoor("x", "c2", "c3", 200+i)
		}
		return storetest.NewDoor("y", "c3", "c2", 200+i)
	}) {
		assert.NoError(t, err, i)
	}
}

func TestDeletedWithItsTenant(t *testing.T) {
	d, s := newDB(t)
	insert(t, s, repotest.TenantA, "of a", "c1", "c2", 104)
	insert(t, s, repotest.TenantB, "of b", "c1", "c2", 104)
	_, err := d.Owner.Exec("DELETE FROM tenants WHERE id = 'a'")
	require.NoError(t, err)
	var tenants []string
	require.NoError(t, d.Owner.Select(&tenants, "SELECT tenant_id FROM doors"))
	assert.Equal(t, []string{"b"}, tenants)
}

func TestTimesAreUTC(t *testing.T) {
	_, s := newDB(t)
	door := storetest.NewDoor("now", "c1", "c2", 104)
	door.CreatedAt = time.Now()
	door.UpdatedAt = door.CreatedAt
	require.NoError(t, s.Insert(ctxA, door))
	got, err := s.Get(ctxA, door.ID)
	require.NoError(t, err)
	assert.Equal(t, time.UTC, got.CreatedAt.Location())
	assert.WithinDuration(t, door.CreatedAt, got.CreatedAt, time.Millisecond)
	assert.Equal(t, time.UTC, got.UpdatedAt.Location())
}

// The first and a further exit of a door deleted at the same time, in either order: the second delete waits for the
// first transaction and may then fail on the foreign key (the first exit's delete made the further one first, or the
// further one went while it did); it is tried once more, which deletes the door with its last exit (#41 L-1).
func TestFirstAndFurtherMemberDeletedTogether(t *testing.T) {
	for _, held := range []string{"c2", "c3"} {
		t.Run("held "+held, func(t *testing.T) {
			d, s := newDB(t)
			door := storetest.NewDoor("d", "c1", "c2", 1000)
			door.ExitClientIDs = []string{"c2", "c3"}
			require.NoError(t, s.Insert(ctxA, door))
			other := map[string]string{"c2": "c3", "c3": "c2"}[held]

			first, err := d.Owner.Beginx()
			require.NoError(t, err)
			defer first.Rollback() //nolint:errcheck
			_, err = first.Exec("DELETE FROM clients WHERE tenant_id = 'a' AND id = $1", held)
			require.NoError(t, err)

			done := make(chan error, 1)
			go func() { done <- pgclients.New(d.App, nil).Delete(ctxA, other, nil) }()
			select {
			case err := <-done:
				t.Logf("the delete didn't wait for the other: %v", err)
			case <-time.After(500 * time.Millisecond):
			}
			require.NoError(t, first.Commit())
			select {
			case err := <-done:
				assert.NoError(t, err)
			case <-time.After(10 * time.Second):
				t.Fatal("the delete didn't end")
			}
			var n int
			require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM clients WHERE tenant_id = 'a' AND id IN ('c2', 'c3')"))
			assert.Zero(t, n, "both deleted")
			require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM doors WHERE tenant_id = 'a'"))
			assert.Zero(t, n, "and the door with its last exit")
			require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM door_members WHERE tenant_id = 'a'"))
			assert.Zero(t, n)
		})
	}
}
