package cloudstorage

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres"
	pgclients "github.com/pohcee/procy-server/server/storage/postgres/clients"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// TestMain runs the Postgres tests of the package against RPORT_TEST_POSTGRES_URL (or "embedded"); without it they
// are skipped.
func TestMain(m *testing.M) { pgtest.Main(m) }

func TestStore(t *testing.T) {
	storetest.Contract(t, repos)
	storetest.Overlaps(t, repos)
	storetest.LocationOverlaps(t, repos)
	storetest.Shared(t, repos)
	storetest.Backups(t, repos)
}

func repos(t *testing.T) storetest.Repos {
	t.Helper()
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	st := NewStore(d.App)
	return storetest.Repos{Clients: pgclients.New(d.App, nil), Storage: st, Backups: st.Backups(),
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
		// as rport_signup_delete_tenant: everything of the tenant cascades from its row
		DeleteTenant: func(tid tenant.ID) error {
			_, err := d.Owner.Exec("DELETE FROM tenants WHERE id = $1", string(tid))
			return err
		},
	}
}

var (
	ctxA = repotest.Ctx(repotest.TenantA)
	ctxB = repotest.Ctx(repotest.TenantB)
)

// newDB returns a database with the devices c1, c2 and c3 in both tenants, and the store of the application role.
func newDB(t *testing.T) (*pgtest.DB, *Store) {
	t.Helper()
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	c := pgclients.New(d.App, nil)
	for _, ctx := range []context.Context{ctxA, ctxB} {
		for _, id := range []string{"c1", "c2", "c3"} {
			require.NoError(t, c.Save(ctx, repotest.StoreClient(id, nil)))
		}
	}
	return d, NewStore(d.App)
}

// addItems adds a location, a copy and a drive of c1 to the tenant of ctx.
func addItems(ctx context.Context, t *testing.T, s *Store) (*cloudstorage.Location, *cloudstorage.Copy, *cloudstorage.Drive) {
	t.Helper()
	l := storetest.NewLocation("Archive", "example-archive")
	require.NoError(t, s.InsertLocation(ctx, l))
	c := storetest.NewCopy("c1", l.ID)
	require.NoError(t, s.InsertCopy(ctx, c))
	d := storetest.NewDrive("c1", l.ID, "Z:")
	require.NoError(t, s.InsertDrive(ctx, d))
	return l, c, d
}

var storageTables = []string{"storage_locations", "storage_copies", "storage_drives", "storage_status", "storage_pushes"}

// Row-level security keeps the rows of a tenant apart, also for a query that names no tenant.
func TestRowSecurity(t *testing.T) {
	d, s := newDB(t)
	addItems(ctxA, t, s)
	require.NoError(t, NewDeviceStore(d.Device).RequestPush(ctxA, "c1", "connected"))
	_, err := s.SaveReport(ctxA, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindDevice, ID: "c1", Info: json.RawMessage(`{}`)}})
	require.NoError(t, err)
	for _, tbl := range storageTables {
		var n int
		require.NoError(t, postgres.InTenantID(context.Background(), d.App, repotest.TenantB, func(tx *sqlx.Tx) error {
			return tx.Get(&n, "SELECT count(*) FROM "+tbl)
		}), tbl)
		assert.Zero(t, n, "tenant B sees none of A's %s", tbl)
		require.NoError(t, postgres.InTenantID(context.Background(), d.App, repotest.TenantA, func(tx *sqlx.Tx) error {
			return tx.Get(&n, "SELECT count(*) FROM "+tbl)
		}), tbl)
		assert.Positive(t, n, "tenant A sees its %s", tbl)
	}
	pending, err := s.PendingPushes(ctxB)
	require.NoError(t, err)
	assert.Empty(t, pending)
	claimed, err := s.ClaimPushes(ctxB, "c1")
	require.NoError(t, err)
	assert.Empty(t, claimed, "another organization's request")
	pending, err = s.PendingPushes(ctxA)
	require.NoError(t, err)
	assert.Equal(t, []string{"c1"}, pending)
}

// A device known only from its state (client_state) gets its clients row with its first copy.
func TestCopyOfDeviceOnlyReported(t *testing.T) {
	d, s := newDB(t)
	_, err := d.Owner.Exec(`INSERT INTO clients_auth (tenant_id, id, password) VALUES ($1, 'auth-r', 'x')`, string(repotest.TenantA))
	require.NoError(t, err)
	_, err = d.Owner.Exec(`INSERT INTO client_state (tenant_id, client_id, client_auth_id, details, reported_at)
		VALUES ($1, 'reported', 'auth-r', '{}', now())`, string(repotest.TenantA))
	require.NoError(t, err)
	l := storetest.NewLocation("Archive", "example-archive")
	require.NoError(t, s.InsertLocation(ctxA, l))
	c := storetest.NewCopy("reported", l.ID)
	require.NoError(t, s.InsertCopy(ctxA, c))
	got, err := s.GetCopy(ctxA, "reported", c.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	lb := storetest.NewLocation("Of b", "example-archive")
	require.NoError(t, s.InsertLocation(ctxB, lb))
	assert.ErrorIs(t, s.InsertCopy(ctxB, storetest.NewCopy("reported", lb.ID)), cloudstorage.ErrNoDevice)
}

// The foreign key refuses the deletion of a location in use too (a copy added meanwhile), as ErrLocationInUse.
func TestDeleteLocationForeignKey(t *testing.T) {
	d, s := newDB(t)
	l, _, _ := addItems(ctxA, t, s)
	_, err := d.Owner.Exec("DELETE FROM storage_locations WHERE id = $1", l.ID)
	assert.True(t, locationInUse(err), "%v", err)
}

// Each push request is taken by one claimer only.
func TestClaimPushesOnce(t *testing.T) {
	d, s := newDB(t)
	dev := NewDeviceStore(d.Device)
	for round := range 20 {
		reason := fmt.Sprintf("connected %d", round)
		require.NoError(t, dev.RequestPush(ctxA, "c1", reason))
		pending, err := s.PendingPushes(ctxA)
		require.NoError(t, err)
		assert.Equal(t, []string{"c1"}, pending)

		var wg sync.WaitGroup
		got := make([][]string, 2)
		errs := make([]error, 2)
		for i := range got {
			wg.Go(func() { got[i], errs[i] = s.ClaimPushes(ctxA, "c1") })
		}
		wg.Wait()
		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		assert.Equal(t, []string{reason}, append(got[0], got[1]...), "round %d", round)
		pending, err = s.PendingPushes(ctxA)
		require.NoError(t, err)
		assert.Empty(t, pending)
	}
}

// Drive totals, and a stored info that isn't JSON counts as none.
func TestSaveReportTotals(t *testing.T) {
	_, s := newDB(t)
	_, c, dr := addItems(ctxA, t, s)
	info, err := json.Marshal(storage.DriveStatus{ID: dr.ID, UploadedB: 3, DownloadedB: 4})
	require.NoError(t, err)
	_, err = s.SaveReport(ctxA, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindDrive, ID: dr.ID, Info: info},
		{Kind: cloudstorage.KindCopy, ID: c.ID, Info: json.RawMessage(`not json`)}})
	require.NoError(t, err)
	prev, err := s.SaveReport(ctxA, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindDrive, ID: dr.ID, Info: info},
		{Kind: cloudstorage.KindCopy, ID: c.ID, Info: json.RawMessage(`{}`)}})
	require.NoError(t, err)
	assert.Equal(t, map[string]cloudstorage.Totals{
		cloudstorage.StatusKey(cloudstorage.KindDrive, dr.ID): {Up: 3, Down: 4},
		cloudstorage.StatusKey(cloudstorage.KindCopy, c.ID):   {},
	}, prev)
}

// The check of overlapping folders waits for whoever holds the location: an item written meanwhile counts.
func TestOverlapWaitsForTheLocation(t *testing.T) {
	d, s := newDB(t)
	l := storetest.NewLocation("Archive", "example-archive")
	require.NoError(t, s.InsertLocation(ctxA, l))
	first := storetest.InFolder(storetest.NewCopy("c1", l.ID), "site-1/")
	first.ID = "first"
	r, err := cloudstorage.ToCopyRow(first)
	require.NoError(t, err)
	r.TenantID = repotest.TenantA

	done := make(chan error, 1)
	require.NoError(t, postgres.InTenantID(ctxA, d.App, repotest.TenantA, func(tx *sqlx.Tx) error {
		if _, err := lockLocation(ctxA, tx, repotest.TenantA, l.ID); err != nil {
			return err
		}
		go func() { done <- s.InsertCopy(ctxA, storetest.InFolder(storetest.NewCopy("c2", l.ID), "site-1/sub/")) }()
		select {
		case err := <-done:
			return fmt.Errorf("the insert didn't wait for the location: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		_, err := tx.NamedExecContext(ctxA, `INSERT INTO storage_copies (tenant_id, `+cloudstorage.CopyColumns+`) VALUES (:tenant_id,
			:id, :client_id, :location_id, :source_kind, :source_path, :credential_id, :prefix, :direction, :deletions,
			:conflicts, :interval_s, :window_from, :window_to, :rate_kbps, :skip, :max_delete_pct, :paused,
			:run_requested_at, :continue_requested_at, :created_at, :created_by, :updated_at, :updated_by,
			:profile_id, :profile_item_id, :profile_folder)`, r)
		return err
	}))
	select {
	case err := <-done:
		require.ErrorIs(t, err, cloudstorage.ErrPrefixOverlap)
	case <-time.After(10 * time.Second):
		t.Fatal("the insert didn't finish")
	}

	// a change of the location's folder waits the same way for an item added meanwhile
	require.NoError(t, s.InsertLocation(ctxA, storetest.NewLocation("Second", "example-archive")))
	locs, err := s.ListLocations(ctxA)
	require.NoError(t, err)
	var second cloudstorage.Location
	for _, x := range locs {
		if x.Name == "Second" {
			second = x
		}
	}
	changed := make(chan error, 1)
	require.NoError(t, postgres.InTenantID(ctxA, d.App, repotest.TenantA, func(tx *sqlx.Tx) error {
		if _, err := lockLocation(ctxA, tx, repotest.TenantA, second.ID); err != nil {
			return err
		}
		go func() {
			moved := second
			moved.Prefix = "elsewhere/"
			_, err := s.UpdateLocation(ctxA, &moved)
			changed <- err
		}()
		select {
		case err := <-changed:
			return fmt.Errorf("the update didn't wait for the location: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		c := storetest.NewCopy("c1", second.ID)
		c.ID = "second"
		r, err := cloudstorage.ToCopyRow(c)
		if err != nil {
			return err
		}
		r.TenantID = repotest.TenantA
		_, err = tx.NamedExecContext(ctxA, `INSERT INTO storage_copies (tenant_id, `+cloudstorage.CopyColumns+`) VALUES (:tenant_id,
			:id, :client_id, :location_id, :source_kind, :source_path, :credential_id, :prefix, :direction, :deletions,
			:conflicts, :interval_s, :window_from, :window_to, :rate_kbps, :skip, :max_delete_pct, :paused,
			:run_requested_at, :continue_requested_at, :created_at, :created_by, :updated_at, :updated_by,
			:profile_id, :profile_item_id, :profile_folder)`, r)
		return err
	}))
	select {
	case err := <-changed:
		require.ErrorIs(t, err, cloudstorage.ErrLocationInUse)
	case <-time.After(10 * time.Second):
		t.Fatal("the update didn't finish")
	}
}
