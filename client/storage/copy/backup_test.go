package copy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

const testSettle = time.Minute

// newBackup is a backup of the env's folder with an add-only token.
func newBackup(t *testing.T, pattern string) *env {
	t.Helper()
	v := newEnv(t, storage.Copy{Deletions: storage.DeletionsKeep,
		Backup: &storage.Backup{Pattern: pattern, SettleS: int(testSettle.Seconds())}})
	o := v.fake.Options()
	o.Tokens = gcs.StaticToken(v.fake.ScopedToken(gcs.Rule{Prefix: testPrefix, Write: true, AddOnly: true}))
	c, err := gcs.New(o)
	require.NoError(t, err)
	v.cfg.Bucket = c
	v.reopen()
	return v
}

// request is Run now (or the schedule) on the server.
func (v *env) request() {
	v.advance(time.Second)
	v.cfg.Copy.RunRequested = v.now()
	v.e.SetRequested(v.cfg.Copy.RunRequested)
}

// backup runs once and returns the run's state.
func (v *env) backup() (storage.BackupRun, error) {
	v.t.Helper()
	err := v.run()
	st := v.e.Status()
	require.NotNil(v.t, st.Backup, "%+v", st)
	return *st.Backup, err
}

// settled runs until the run is no longer waiting for its set, moving the clock on.
func (v *env) settled() (storage.BackupRun, error) {
	v.t.Helper()
	for range 20 {
		b, err := v.backup()
		var w *BackupWait
		if !errors.As(err, &w) || b.State != storage.BackupRunning || !strings.HasPrefix(w.Reason, "waiting until") {
			return b, err
		}
		v.advance(w.After)
	}
	v.t.Fatal("never settled")
	return storage.BackupRun{}, nil
}

func (v *env) mustBackup(state string) storage.BackupRun {
	v.t.Helper()
	b, err := v.settled()
	require.NoError(v.t, err)
	require.Equal(v.t, state, b.State, "%+v", b)
	return b
}

func (v *env) writeAt(p, content string, mt time.Time) {
	v.t.Helper()
	full := filepath.Join(v.dir, filepath.FromSlash(p))
	require.NoError(v.t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(v.t, os.WriteFile(full, []byte(content), 0o600))
	require.NoError(v.t, os.Chtimes(full, mt, mt))
}

func TestBackupNewestSetOnly(t *testing.T) {
	v := newBackup(t, "*/nightly_*")
	v.write("db/nightly_0/a.dump", "older a")
	v.write("db/nightly_1/a.dump", "old a")
	v.write("db/nightly_2/a.dump", "new a")
	v.write("db/nightly_2/sub/b.dump", "new b")
	require.NoError(t, os.MkdirAll(filepath.Join(v.dir, "db", "nightly_2", "empty"), 0o755))
	v.write("db/other/x", "not a set")
	v.request()
	b, err := v.backup()
	var w *BackupWait
	require.ErrorAs(t, err, &w, "a set is never taken as finished at the first look")
	assert.Equal(t, storage.BackupRunning, b.State)
	assert.Equal(t, "db/nightly_2", b.Set)
	assert.Contains(t, b.Message, "waiting until db/nightly_2 is finished")
	assert.Empty(t, v.remote())

	b = v.mustBackup(storage.BackupUploaded)
	assert.EqualValues(t, 2, b.Files)
	assert.EqualValues(t, len("new a")+len("new b"), b.Bytes)
	assert.Equal(t, v.now(), b.Finished)
	assert.Equal(t, map[string]string{"db/nightly_2/a.dump": "new a", "db/nightly_2/sub/b.dump": "new b",
		"db/nightly_2/empty/": ""}, v.remote())
	st := v.e.Status()
	assert.Equal(t, storage.StateUpToDate, st.State)
	assert.EqualValues(t, 2, st.Files)

	// the last run survives a restart
	v.reopen()
	again := *v.e.Status().Backup
	assert.True(t, b.Requested.Equal(again.Requested) && b.MadeAt.Equal(again.MadeAt) && b.Finished.Equal(again.Finished))
	again.Requested, again.MadeAt, again.Finished = b.Requested, b.MadeAt, b.Finished
	assert.Equal(t, b, again)
}

func TestBackupOnlyWhenAsked(t *testing.T) {
	v := newBackup(t, "*")
	v.write("set1/a", "a")
	require.NoError(t, v.run())
	assert.Nil(t, v.e.Status().Backup, "nothing was asked")
	assert.Zero(t, v.fake.Calls(gcstest.OpList)+v.fake.Calls(gcstest.OpPut))

	v.request()
	v.mustBackup(storage.BackupUploaded)
	puts := v.fake.Calls(gcstest.OpPut)
	// the same request, also after a restart: nothing more
	require.NoError(t, v.run())
	v.reopen()
	require.NoError(t, v.run())
	assert.Equal(t, puts, v.fake.Calls(gcstest.OpPut))
	assert.Equal(t, storage.BackupUploaded, v.e.Status().Backup.State)
}

func TestBackupNothingNew(t *testing.T) {
	v := newBackup(t, "*")
	v.write("set1/a", "a")
	v.request()
	first := v.mustBackup(storage.BackupUploaded)
	v.request()
	b, err := v.backup()
	require.NoError(t, err, "no wait: the newest set is known")
	assert.Equal(t, storage.BackupNothingNew, b.State)
	assert.Equal(t, "set1", b.Set)
	assert.Equal(t, first.Files, b.Files)
	assert.Equal(t, v.cfg.Copy.RunRequested, b.Requested)
}

// the server deleted the set from the bucket and the site its newer one from the folder: the older set is never
// uploaded again.
func TestBackupDeletedSetNotUploadedAgain(t *testing.T) {
	v := newBackup(t, "*")
	v.write("set1/a", "a1")
	v.request()
	v.mustBackup(storage.BackupUploaded)
	v.write("set2/a", "a2")
	v.request()
	v.mustBackup(storage.BackupUploaded)
	v.fake.DeleteObject(testPrefix + "set1/a")
	v.request()
	assert.Equal(t, "set2", v.mustBackup(storage.BackupNothingNew).Set)
	v.remove("set2")
	v.request()
	b := v.mustBackup(storage.BackupNothingNew)
	assert.Equal(t, "set1", b.Set)
	assert.Contains(t, b.Message, "isn't newer than the last one uploaded, set2")
	assert.Equal(t, map[string]string{"set2/a": "a2"}, v.remote())
}

// a file on a network share may keep an old time while it grows: the size is watched over time.
func TestBackupSetGrowingWithOldTime(t *testing.T) {
	v := newBackup(t, "*.tar")
	old := v.now().Add(-48 * time.Hour)
	v.writeAt("site.tar", "part 1", old)
	v.request()
	_, err := v.backup()
	var w *BackupWait
	require.ErrorAs(t, err, &w)
	v.advance(testSettle - time.Second)
	v.writeAt("site.tar", "part 1, part 2", old)
	_, err = v.backup()
	require.ErrorAs(t, err, &w, "it changed: wait again")
	v.advance(testSettle - time.Second)
	_, err = v.backup()
	require.ErrorAs(t, err, &w, "not yet unchanged for the settle time")
	assert.Empty(t, v.remote())
	b := v.mustBackup(storage.BackupUploaded)
	assert.Equal(t, "site.tar", b.Set)
	assert.Equal(t, old, b.MadeAt.Local())
	assert.Equal(t, map[string]string{"site.tar": "part 1, part 2"}, v.remote())
}

// a set modified moments ago waits until its time is the settle time old, too.
func TestBackupRecentTimeWaits(t *testing.T) {
	v := newBackup(t, "*")
	v.writeAt("set1/a", "a", v.now().Add(30*time.Second))
	v.request()
	_, err := v.backup()
	var w *BackupWait
	require.ErrorAs(t, err, &w)
	v.advance(testSettle + time.Second)
	_, err = v.backup()
	require.ErrorAs(t, err, &w, "the time is in less than a minute ahead: a write, not a wrong clock")
	v.advance(time.Minute)
	b := v.mustBackup(storage.BackupUploaded)
	assert.False(t, b.MadeAt.After(b.Finished), "MadeAt is never later than the clock")
	v.request()
	assert.Equal(t, "set1", v.mustBackup(storage.BackupNothingNew).Set, "not taken as newer than itself")
}

var year2099 = time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)

// a set dated in the future (a wrong clock) is never taken, and never holds back the sets after it.
func TestBackupFutureSetIgnored(t *testing.T) {
	v := newBackup(t, "*")
	v.write("set1/a", "a1")
	v.write("set2/a", "a2")
	v.writeAt("set9/a", "from 2099", year2099)
	v.request()
	b := v.mustBackup(storage.BackupUploaded)
	assert.Equal(t, "set2", b.Set)
	assert.Equal(t, map[string]string{"set2/a": "a2"}, v.remote())

	v.advance(24 * time.Hour)
	v.write("set3/a", "a3")
	v.request()
	b = v.mustBackup(storage.BackupUploaded)
	assert.Equal(t, "set3", b.Set)
	assert.False(t, b.MadeAt.After(v.now()))

	// a last time in the future, as an older client may have kept: later sets still go
	var st backupState
	require.NoError(t, v.e.ix.metaJSON(keyBackup, &st))
	st.LastMade = year2099
	require.NoError(t, v.e.ix.setMetaJSON(keyBackup, st))
	v.advance(24 * time.Hour)
	v.write("set4/a", "a4")
	v.request()
	assert.Equal(t, "set4", v.mustBackup(storage.BackupUploaded).Set)
}

// one future file in a set of old ones: the set's time is that of the old ones.
func TestBackupFutureFileInSet(t *testing.T) {
	v := newBackup(t, "*")
	old := v.now().Add(-48 * time.Hour)
	v.writeAt("old/a", "old a", old)
	v.writeAt("old/b", "from 2099", year2099)
	v.write("new/a", "new a")
	v.request()
	assert.Equal(t, "new", v.mustBackup(storage.BackupUploaded).Set)

	v.remove("new")
	v.request()
	b := v.mustBackup(storage.BackupNothingNew)
	assert.Equal(t, "old", b.Set)
	assert.Equal(t, old, b.MadeAt.Local())

	// alone, it is uploaded whole, with its time from the old files
	w := newBackup(t, "*")
	w.writeAt("old/a", "old a", old)
	w.writeAt("old/b", "from 2099", year2099)
	w.request()
	b = w.mustBackup(storage.BackupUploaded)
	assert.Equal(t, old, b.MadeAt.Local())
	assert.Equal(t, map[string]string{"old/a": "old a", "old/b": "from 2099"}, w.remote())
}

func TestBackupOnlyFutureSets(t *testing.T) {
	v := newBackup(t, "*")
	v.writeAt("set1/a", "a", year2099)
	v.writeAt("set2.tar", "b", v.now().Add(time.Hour))
	v.request()
	b := v.mustBackup(storage.BackupFailed)
	assert.Contains(t, b.Message, "every set is dated in the future (set1 is dated 2099-01-01T00:00:00Z")
	assert.Contains(t, b.Message, "the device's clock or the files' times are wrong")
	assert.Empty(t, v.remote())
}

// the index is lost (a new data folder) and the sets keep old times (copied with their times): the newest set is
// still found, the one already in the bucket counts as uploaded and the older one isn't sent again.
func TestBackupLostIndexOldTimes(t *testing.T) {
	v := newBackup(t, "*")
	v.writeAt("set1/a", "a1", v.now().Add(-72*time.Hour))
	v.request()
	v.mustBackup(storage.BackupUploaded)
	lose := func() {
		require.NoError(t, v.e.Close())
		require.NoError(t, os.RemoveAll(v.data))
		v.open()
	}
	lose()
	v.request()
	puts := v.fake.Calls(gcstest.OpPut)
	b := v.mustBackup(storage.BackupUploaded)
	assert.Equal(t, "set1", b.Set)
	assert.Equal(t, puts, v.fake.Calls(gcstest.OpPut), "found in the bucket")

	lose()
	v.writeAt("set2/a", "a2", v.now().Add(-24*time.Hour))
	v.request()
	b = v.mustBackup(storage.BackupUploaded)
	assert.Equal(t, "set2", b.Set)
	assert.Equal(t, map[string]string{"set1/a": "a1", "set2/a": "a2"}, v.remote())
}

func TestBackupNoSet(t *testing.T) {
	v := newBackup(t, "nightly_*")
	v.write("other", "x")
	v.request()
	b := v.mustBackup(storage.BackupFailed)
	assert.Contains(t, b.Message, `matches "nightly_*"`)
	assert.Equal(t, storage.StateError, v.e.Status().State)
}

func TestBackupAlreadyInBucket(t *testing.T) {
	v := newBackup(t, "*")
	v.write("set1/a", "same")
	v.write("set1/b", "new")
	v.put("set1/a", "same")
	v.request()
	puts := v.fake.Calls(gcstest.OpPut)
	b := v.mustBackup(storage.BackupUploaded)
	assert.Equal(t, puts+1, v.fake.Calls(gcstest.OpPut), "only b is sent")
	assert.EqualValues(t, 2, b.Files)
}

func TestBackupOtherContentFails(t *testing.T) {
	v := newBackup(t, "*")
	v.write("set1/a", "mine")
	v.put("set1/a", "theirs")
	v.request()
	b := v.mustBackup(storage.BackupFailed)
	assert.Contains(t, b.Message, "set1/a is in the bucket with other content")
	assert.Equal(t, "theirs", v.remote()["set1/a"], "never replaced")
}

// an object put there after the listing: the precondition (or the add-only token) says so, and it is compared.
func TestBackupObjectAppearsMeanwhile(t *testing.T) {
	for _, content := range []string{"same", "other"} {
		t.Run(content, func(t *testing.T) {
			v := newBackup(t, "*")
			v.write("set1/a", "same")
			v.request()
			_, err := v.backup()
			require.Error(t, err)
			v.advance(testSettle)
			v.e.beforeAction = func(action) { v.put("set1/a", content) }
			b, err := v.backup()
			require.NoError(t, err)
			if content == "same" {
				assert.Equal(t, storage.BackupUploaded, b.State, "%+v", b)
			} else {
				assert.Equal(t, storage.BackupFailed, b.State)
				assert.Contains(t, b.Message, "other content")
			}
		})
	}
}

func TestBackupBrokenLineRetried(t *testing.T) {
	v := newBackup(t, "*")
	v.write("set1/a", "a")
	v.request()
	v.fake.Fail(gcstest.OpPut, 6, 503)
	b, err := v.settled()
	var w *BackupWait
	require.ErrorAs(t, err, &w)
	assert.Equal(t, BackupRetry, w.After)
	assert.Equal(t, storage.BackupRunning, b.State)
	assert.Contains(t, b.Message, "waiting to try again")
	v.advance(BackupRetry)
	b, err = v.backup()
	require.NoError(t, err)
	assert.Equal(t, storage.BackupUploaded, b.State)

	// an expired token: also tried again
	v.write("set2/a", "a")
	v.request()
	v.fake.Fail(gcstest.OpPut, 1, 401)
	_, err = v.settled()
	require.ErrorAs(t, err, &w)
	b, err = v.backup()
	require.NoError(t, err)
	assert.Equal(t, storage.BackupUploaded, b.State)
}

func TestBackupRestartMidUpload(t *testing.T) {
	v := newBackup(t, "*")
	size := 1 << 20
	content := strings.Repeat("0123456789abcdef", size/16)
	v.write("set1/big.bin", content)
	v.write("set1/small", "s")
	v.request()
	_, err := v.backup()
	require.Error(t, err)
	v.advance(testSettle)
	ctx, cancel := context.WithCancel(t.Context())
	v.e.readAtHook = func(off int64) {
		if off >= 512<<10 {
			cancel()
		}
	}
	require.ErrorIs(t, v.e.Run(ctx), context.Canceled)
	assert.Equal(t, storage.BackupRunning, v.e.Status().Backup.State)
	v.reopen() // the client restarts; the server asks nothing new
	starts := v.fake.Calls(gcstest.OpStart)
	first := int64(-1)
	v.e.readAtHook = func(off int64) {
		if first < 0 {
			first = off
		}
	}
	b, err := v.backup()
	require.NoError(t, err, "no new wait for the set")
	assert.Equal(t, storage.BackupUploaded, b.State)
	assert.Equal(t, starts, v.fake.Calls(gcstest.OpStart), "the upload goes on in its session")
	assert.EqualValues(t, 512<<10, first)
	assert.Equal(t, content, v.remote()["set1/big.bin"])
	assert.Zero(t, v.fake.OpenUploads())
}

func TestBackupSetChangedAfterFinished(t *testing.T) {
	v := newBackup(t, "*")
	v.write("set1/a", "a")
	v.write("set1/b", "b")
	v.request()
	_, err := v.backup()
	require.Error(t, err)
	v.advance(testSettle)
	v.e.afterTransfer = func(action) { v.write("set1/c", "late") }
	b, err := v.backup()
	require.NoError(t, err)
	assert.Equal(t, storage.BackupFailed, b.State)
	assert.Contains(t, b.Message, "changed after it was taken as finished")
	// the next run uploads it as it is now
	v.e.afterTransfer = nil
	v.request()
	assert.Equal(t, storage.BackupUploaded, v.mustBackup(storage.BackupUploaded).State)
	assert.Len(t, v.remote(), 3)
}

func TestBackupSkipAndRate(t *testing.T) {
	v := newBackup(t, "*")
	v.cfg.Copy.Skip = []string{"*.tmp"}
	v.cfg.Copy.RateKbps = 100_000
	v.reopen()
	v.write("set1/a", "a")
	v.write("set1/b.tmp", "skipped")
	v.request()
	b := v.mustBackup(storage.BackupUploaded)
	assert.EqualValues(t, 1, b.Files)
	assert.Equal(t, map[string]string{"set1/a": "a"}, v.remote())
}

// memory doesn't grow with the size of a file, comparing or uploading it.
func TestBackupLargeFileMemory(t *testing.T) {
	size := 64 << 20
	if testing.Short() {
		size = 8 << 20
	}
	v := newBackup(t, "*")
	full := filepath.Join(v.dir, "set1", "big.bin")
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
	f, err := os.Create(full)
	require.NoError(t, err)
	buf := make([]byte, 1<<20)
	for i := range size >> 20 {
		buf[0] = byte(i)
		_, err := f.Write(buf)
		require.NoError(t, err)
	}
	require.NoError(t, f.Close())
	mt := v.now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(full, mt, mt))
	v.request()
	grown := peakHeap(func() { v.mustBackup(storage.BackupUploaded) })
	_, o, ok := v.fake.Object(testPrefix + "set1/big.bin")
	require.True(t, ok)
	assert.EqualValues(t, size, o.Size)
	// the fake keeps the object, and grows its buffer by doubling: the client adds little to that
	assert.Less(t, grown, 2*uint64(size)+32<<20)

	// a second set of the same file, already in the bucket: compared by reading, nothing kept
	data, _, _ := v.fake.Object(testPrefix + "set1/big.bin")
	v.fake.PutObject(testPrefix+"set2/big.bin", data, mt)
	data = nil
	require.NoError(t, os.MkdirAll(filepath.Join(v.dir, "set2"), 0o755))
	require.NoError(t, os.Link(full, filepath.Join(v.dir, "set2", "big.bin")))
	mt2 := v.now().Add(-time.Minute)
	require.NoError(t, os.Chtimes(filepath.Join(v.dir, "set2", "big.bin"), mt2, mt2))
	v.request()
	grown = peakHeap(func() { v.mustBackup(storage.BackupUploaded) })
	assert.Less(t, grown, uint64(32<<20), "only the client works here")
	_ = data
}
