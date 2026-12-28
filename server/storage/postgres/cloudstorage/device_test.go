package cloudstorage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

func copyInfo(id string, up, down int64) json.RawMessage {
	b, _ := json.Marshal(storage.CopyStatus{ID: id, State: storage.StateCopying, UploadedBytes: up, DownloadedBytes: down})
	return b
}

// The device role reads and writes none of the tables; it may execute both functions.
func TestDeviceRoleTouchesNoTable(t *testing.T) {
	d, _ := newDB(t)
	ctx := context.Background()
	for _, tbl := range storageTables {
		_, err := d.Device.ExecContext(ctx, "SELECT 1 FROM "+tbl+" LIMIT 1")
		var pe *pgconn.PgError
		assert.True(t, errors.As(err, &pe) && pe.Code == "42501", "SELECT %s: %v", tbl, err)
	}
	_, err := d.Device.ExecContext(ctx, "SELECT rport_storage_totals('{}')")
	assert.NoError(t, err, "not SECURITY DEFINER: harmless")
	may, err := postgres.DeviceMayStoreStorage(ctx, d.Device)
	require.NoError(t, err)
	assert.True(t, may)
	granted, err := NewDeviceStore(d.Device).Granted(ctx)
	require.NoError(t, err)
	assert.True(t, granted)
	require.NoError(t, postgres.CheckDeviceRole(ctx, d.Device))
}

// What the device role reports is what the application's store reads, and the totals before come back.
func TestDeviceSaveReport(t *testing.T) {
	d, s := newDB(t)
	dev := NewDeviceStore(d.Device)
	_, c, dr := addItems(ctxA, t, s)
	_, cb, _ := addItems(ctxB, t, s)

	prev, err := dev.SaveReport(ctxA, "c1", []cloudstorage.Status{
		{Kind: cloudstorage.KindCopy, ID: c.ID, Info: copyInfo(c.ID, 100, 5)},
		{Kind: cloudstorage.KindDrive, ID: dr.ID, Info: json.RawMessage(`{"id":"x","state":"mounted","uploaded_bytes":7,"downloaded_bytes":9}`)},
		{Kind: cloudstorage.KindDevice, ID: "c1", Info: json.RawMessage(`{"features":["copy"]}`)},
		{Kind: cloudstorage.KindCopy, ID: "unknown", Info: copyInfo("unknown", 1, 1)},
		{Kind: cloudstorage.KindCopy, ID: cb.ID, Info: copyInfo(cb.ID, 1, 1)}, // of another organization
		{Kind: cloudstorage.KindDevice, ID: "c2", Info: json.RawMessage(`{}`)},
		{Kind: "other", ID: "c1", Info: json.RawMessage(`{}`)},
		{Kind: cloudstorage.KindDrive, ID: dr.ID, Info: json.RawMessage(`not json`)},
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]cloudstorage.Totals{
		cloudstorage.StatusKey(cloudstorage.KindCopy, c.ID):   {},
		cloudstorage.StatusKey(cloudstorage.KindDrive, dr.ID): {},
		cloudstorage.StatusKey(cloudstorage.KindDevice, "c1"): {},
	}, prev, "unknown items skipped")

	prev, err = dev.SaveReport(ctxA, "c1", []cloudstorage.Status{
		{Kind: cloudstorage.KindCopy, ID: c.ID, Info: copyInfo(c.ID, 150, 5)},
		{Kind: cloudstorage.KindDrive, ID: dr.ID, Info: json.RawMessage(`{"id":"x","state":"mounted","uploaded_bytes":8,"downloaded_bytes":9}`)},
	})
	require.NoError(t, err)
	assert.Equal(t, cloudstorage.Totals{Up: 100, Down: 5}, prev[cloudstorage.StatusKey(cloudstorage.KindCopy, c.ID)])
	assert.Equal(t, cloudstorage.Totals{Up: 7, Down: 9}, prev[cloudstorage.StatusKey(cloudstorage.KindDrive, dr.ID)])

	list, err := s.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	require.Len(t, list, 3)
	for _, st := range list {
		require.NotNil(t, st.SeenAt)
		switch st.Kind {
		case cloudstorage.KindCopy:
			assert.Equal(t, cloudstorage.Totals{Up: 150, Down: 5}, cloudstorage.TotalsOf(st.Kind, st.Info))
		case cloudstorage.KindDevice:
			assert.JSONEq(t, `{"features":["copy"]}`, string(st.Info))
		}
	}
	none, err := s.ListStatus(ctxB, "")
	require.NoError(t, err)
	assert.Empty(t, none, "nothing of B's")

	_, err = dev.SaveReport(context.Background(), "c1", nil)
	assert.ErrorIs(t, err, tenant.ErrMissing)
}

// A device known only from its state (client_state) keeps its own status: its clients row is made.
func TestDeviceReportOfDeviceOnlyReported(t *testing.T) {
	d, s := newDB(t)
	_, err := d.Owner.Exec(`INSERT INTO clients_auth (tenant_id, id, password) VALUES ($1, 'auth-r', 'x')`, string(repotest.TenantA))
	require.NoError(t, err)
	_, err = d.Owner.Exec(`INSERT INTO client_state (tenant_id, client_id, client_auth_id, details, reported_at)
		VALUES ($1, 'reported', 'auth-r', '{}', now())`, string(repotest.TenantA))
	require.NoError(t, err)
	prev, err := NewDeviceStore(d.Device).SaveReport(ctxA, "reported", []cloudstorage.Status{
		{Kind: cloudstorage.KindDevice, ID: "reported", Info: json.RawMessage(`{"features":["drive"]}`)}})
	require.NoError(t, err)
	assert.Len(t, prev, 1)
	list, err := s.ListStatus(ctxA, "reported")
	require.NoError(t, err)
	require.Len(t, list, 1)
	prev, err = NewDeviceStore(d.Device).SaveReport(ctxB, "reported", []cloudstorage.Status{
		{Kind: cloudstorage.KindDevice, ID: "reported", Info: json.RawMessage(`{}`)}})
	require.NoError(t, err)
	assert.Empty(t, prev, "B has no such device")
}

// The function refuses too many items and skips one too large; the store sends many items in parts.
func TestDeviceReportLimits(t *testing.T) {
	d, s := newDB(t)
	_, c, _ := addItems(ctxA, t, s)
	items := make([]map[string]any, 1001)
	for i := range items {
		items[i] = map[string]any{"kind": "copy", "id": c.ID, "info": map[string]any{}}
	}
	b, err := json.Marshal(items)
	require.NoError(t, err)
	_, err = d.Device.Exec("SELECT * FROM device_storage_report($1, 'c1', $2::jsonb)", string(repotest.TenantA), string(b))
	assert.ErrorContains(t, err, "at most 1000 items")

	big := json.RawMessage(`{"error":"` + strings.Repeat("x", 70000) + `"}`)
	prev, err := NewDeviceStore(d.Device).SaveReport(ctxA, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindCopy, ID: c.ID, Info: big}})
	require.NoError(t, err)
	assert.Empty(t, prev, "larger than 64 KiB: skipped")

	many := make([]cloudstorage.Status, 2500)
	for i := range many {
		many[i] = cloudstorage.Status{Kind: cloudstorage.KindCopy, ID: c.ID, Info: copyInfo(c.ID, int64(i), 0)}
	}
	prev, err = NewDeviceStore(d.Device).SaveReport(ctxA, "c1", many)
	require.NoError(t, err)
	assert.Len(t, prev, 1)
	list, err := s.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, cloudstorage.Totals{Up: 2499}, cloudstorage.TotalsOf(cloudstorage.KindCopy, list[0].Info), "the last one")
}

// A push request reaches the change feed as entity storage_pushes, keyed by the client; its reason is cut to 32
// characters, and a request for an organization that doesn't exist is dropped.
func TestDeviceRequestPush(t *testing.T) {
	d, s := newDB(t)
	dev := NewDeviceStore(d.Device)
	require.NoError(t, dev.RequestPush(ctxA, "c1", strings.Repeat("r", 40)))
	require.NoError(t, dev.RequestPush(ctxA, "c1", "again"))
	var ops []string
	require.NoError(t, d.Owner.Select(&ops, "SELECT op FROM changes WHERE entity = 'storage_pushes' AND tenant_id = $1 AND key = 'c1' ORDER BY seq",
		string(repotest.TenantA)))
	assert.Equal(t, []string{"insert", "update"}, ops)
	var reason string
	require.NoError(t, d.Owner.Get(&reason, "SELECT reason FROM storage_pushes WHERE tenant_id = $1 AND client_id = 'c1'", string(repotest.TenantA)))
	assert.Equal(t, "again", reason)
	require.NoError(t, dev.RequestPush(ctxA, "c2", strings.Repeat("r", 40)))
	require.NoError(t, d.Owner.Get(&reason, "SELECT reason FROM storage_pushes WHERE tenant_id = $1 AND client_id = 'c2'", string(repotest.TenantA)))
	assert.Len(t, reason, 32)

	claimed, err := s.ClaimPushes(ctxA, "c1")
	require.NoError(t, err)
	assert.Equal(t, []string{"again"}, claimed)
	require.NoError(t, d.Owner.Select(&ops, "SELECT op FROM changes WHERE entity = 'storage_pushes' AND key = 'c1' ORDER BY seq"))
	assert.Len(t, ops, 2, "taking it is no change")

	require.NoError(t, dev.RequestPush(repotest.Ctx("nobody"), "c1", "connected"))
	var n int
	require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM storage_pushes WHERE tenant_id = 'nobody'"))
	assert.Zero(t, n)
	assert.ErrorIs(t, dev.RequestPush(context.Background(), "c1", "x"), tenant.ErrMissing)
}

// Without the grant, the device store says what to run.
func TestDeviceStoreNotGranted(t *testing.T) {
	d, _ := newDB(t)
	for _, f := range postgres.StorageDeviceFunctions {
		_, err := d.Owner.Exec("REVOKE EXECUTE ON FUNCTION " + f + " FROM " + pgtest.DeviceRole)
		require.NoError(t, err)
	}
	dev := NewDeviceStore(d.Device)
	granted, err := dev.Granted(context.Background())
	require.NoError(t, err)
	assert.False(t, granted)
	_, err = dev.SaveReport(ctxA, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindDevice, ID: "c1"}})
	assert.ErrorIs(t, err, ErrNotGranted)
	assert.ErrorIs(t, dev.RequestPush(ctxA, "c1", "connected"), ErrNotGranted)
	require.NoError(t, postgres.CheckDeviceRole(context.Background(), d.Device), "the role of the previous release still passes")
}

// A backup reports as a copy: its status is kept, and storage_backup_reports is marked when its run changed only.
func TestDeviceReportOfBackup(t *testing.T) {
	d, s := newDB(t)
	l := storetest.NewAddOnly("Backups", "example-backups")
	require.NoError(t, s.InsertLocation(ctxA, l))
	b := storetest.NewBackup("c1", l.ID, "c1/", 6)
	require.NoError(t, s.Backups().InsertBackup(ctxA, b))
	other := storetest.NewBackup("c2", l.ID, "c2/", 6)
	require.NoError(t, s.Backups().InsertBackup(ctxA, other))
	info := func(state string) json.RawMessage {
		v, _ := json.Marshal(storage.CopyStatus{ID: b.ID, State: storage.StateWaiting,
			Backup: &storage.BackupRun{Requested: time.Date(2026, 12, 29, 9, 30, 0, 0, time.UTC), State: state}})
		return v
	}
	marked := func() []string {
		var ids []string
		require.NoError(t, d.Owner.Select(&ids, "SELECT backup_id FROM storage_backup_reports WHERE tenant_id = $1 ORDER BY backup_id",
			string(repotest.TenantA)))
		return ids
	}
	reportedAt := func() (at string) {
		require.NoError(t, d.Owner.Get(&at, "SELECT reported_at::text FROM storage_backup_reports WHERE backup_id = $1", b.ID))
		return at
	}
	dev := NewDeviceStore(d.Device)
	_, err := dev.SaveReport(ctxA, "c1", []cloudstorage.Status{
		{Kind: cloudstorage.KindCopy, ID: b.ID, Info: info(storage.BackupRunning)},
		{Kind: cloudstorage.KindCopy, ID: other.ID, Info: info(storage.BackupRunning)}, // of another device
	})
	require.NoError(t, err)
	assert.Equal(t, []string{b.ID}, marked())
	list, err := s.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, []string{cloudstorage.KindCopy, b.ID}, []string{list[0].Kind, list[0].ID})

	first := reportedAt()
	_, err = d.Owner.Exec("SELECT pg_sleep(0.01)")
	require.NoError(t, err)
	_, err = dev.SaveReport(ctxA, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindCopy, ID: b.ID, Info: info(storage.BackupRunning)}})
	require.NoError(t, err)
	assert.Equal(t, first, reportedAt(), "the same run: not marked again")
	_, err = dev.SaveReport(ctxA, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindCopy, ID: b.ID, Info: info(storage.BackupUploaded)}})
	require.NoError(t, err)
	assert.NotEqual(t, first, reportedAt(), "the run changed")
}
