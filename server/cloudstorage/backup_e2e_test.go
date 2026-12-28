package cloudstorage_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	storagecopy "github.com/pohcee/procy-server/client/storage/copy"
	"github.com/pohcee/procy-server/client/storage/copy/source"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
)

// The client's backup engine uploads a set with the device's add-only token, and the server's check counts it alike:
// an empty folder's 0-byte "folder/" object is recorded but not counted. The next run of an older set deletes nothing,
// and a seventh set removes only the oldest.
func TestBackupWithClientEngine(t *testing.T) {
	bh := newBackupHarness(t, 0, 6, 96)
	dir := filepath.Join(t.TempDir(), "Backups")
	write := func(p, content string, mt time.Time) {
		full := filepath.Join(dir, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o600))
		require.NoError(t, os.Chtimes(full, mt, mt))
	}
	b, err := bh.store.GetBackup(ctxA, bh.b.ID)
	require.NoError(t, err)
	b.SourcePath, b.SettleS = dir, 60
	ok, err := bh.store.UpdateBackup(ctxA, b)
	require.NoError(t, err)
	require.True(t, ok)
	l, err := bh.harness.store.GetLocation(ctxA, b.LocationID)
	require.NoError(t, err)

	o := bh.f.Options()
	o.Tokens = gcs.StaticToken(bh.f.ScopedToken(gcs.Rule{Prefix: l.Prefix, Write: true, AddOnly: true}))
	bucket, err := gcs.New(o)
	require.NoError(t, err)
	cfg := storagecopy.Config{Copy: b.Wire(), Location: l.Wire(), DataDir: t.TempDir(), Bucket: bucket, Source: source.Local(dir),
		Now: bh.clock.Now, MaxParallel: 2}
	e, err := storagecopy.New(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = e.Close() })

	// one run: the server asks, the engine runs until the set is up, the server checks the report
	run := func(set string) *cloudstorage.BackupRun {
		t.Helper()
		bh.clock.set(bh.clock.Now().Add(time.Minute))
		r := bh.request(t)
		e.SetRequested(r.RequestedAt)
		var st storage.BackupRun
		for range 50 {
			err := e.Run(t.Context())
			cs := e.Status()
			require.NotNil(t, cs.Backup)
			st = *cs.Backup
			var w *storagecopy.BackupWait
			if errors.As(err, &w) && st.State == storage.BackupRunning {
				bh.clock.set(bh.clock.Now().Add(w.After))
				continue
			}
			require.NoError(t, err)
			break
		}
		require.Contains(t, []string{storage.BackupUploaded, storage.BackupNothingNew}, st.State, "%+v", st)
		assert.Equal(t, set, st.Set)
		bh.svc.ProcessBackup(ctxA, "c1", b.ID, &st)
		got, err := bh.store.GetRun(ctxA, r.ID)
		require.NoError(t, err)
		return got
	}

	day := func(i int) time.Time { return time.Date(2026, 12, 28, 2, 0, 0, 0, time.UTC).AddDate(0, 0, 2*i) }
	name := func(i int) string { return day(i).Format("2006-01-02") }
	for i := range 7 {
		bh.clock.set(day(i).Add(3 * time.Hour))
		mt := day(i)
		write(name(i)+"/db.bak", "database "+name(i), mt)
		write(name(i)+"/logs/1.trn", "log", mt)
		require.NoError(t, os.MkdirAll(filepath.Join(dir, name(i), "empty"), 0o755))
		require.NoError(t, os.Chtimes(filepath.Join(dir, name(i), "empty"), mt, mt))
		r := run(name(i))
		require.Equal(t, cloudstorage.RunSucceeded, r.State, r.Message)
		assert.Equal(t, int64(2), r.Files, "the empty folder isn't counted")
		if i == 0 {
			sets, err := bh.store.ListSets(ctxA, b.ID)
			require.NoError(t, err)
			objs, err := bh.store.SetObjects(ctxA, sets[0].ID)
			require.NoError(t, err)
			names := []string{}
			for _, o := range objs {
				names = append(names, o.Name)
			}
			assert.Contains(t, names, "procy/web-01/nightly/"+name(0)+"/empty/", "recorded, to be deleted with the set")
			assert.Len(t, names, 3)

			// nothing new: the run ends so, nothing deleted
			r := run(name(0))
			assert.Equal(t, cloudstorage.RunNothingNew, r.State)
		}
	}
	want := []string{}
	for i := 1; i < 7; i++ {
		want = append(want, name(i))
	}
	assert.Equal(t, want, bh.inBucket(), "only the oldest is gone")
}
