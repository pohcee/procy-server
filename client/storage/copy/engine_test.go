package copy

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/client/storage/copy/source"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

const testPrefix = "sites/web-01/"

// env is a copy between a temporary folder and a fake bucket.
type env struct {
	t     *testing.T
	fake  *gcstest.Fake
	dir   string // the device folder
	data  string
	cfg   Config
	e     *Engine
	mu    sync.Mutex
	clock time.Time
	tick  int         // file times go up by a second per write
	armed func() bool // see onDelete
}

func newEnv(t *testing.T, c storage.Copy) *env {
	t.Helper()
	v := &env{t: t, fake: gcstest.New(t), dir: filepath.Join(t.TempDir(), "folder"), data: t.TempDir(),
		clock: time.Date(2026, 12, 25, 12, 0, 0, 0, time.Local)}
	require.NoError(t, os.MkdirAll(v.dir, 0o755))
	if c.ID == "" {
		c.ID = "copy-1"
	}
	if c.Direction == "" {
		c.Direction = storage.Upload
	}
	c.SourceKind, c.SourcePath = storage.SourceFolder, v.dir
	v.cfg = Config{Copy: c, Location: storage.Location{ID: "loc", Kind: "gcs", Bucket: v.fake.Bucket, Prefix: "sites/"},
		DataDir: v.data, Bucket: v.fake.Client(t), Source: source.Local(v.dir), Now: v.now, MaxParallel: 4}
	v.cfg.Copy.Prefix = "web-01/"
	v.open()
	return v
}

func (v *env) open() {
	e, err := New(v.cfg)
	require.NoError(v.t, err)
	e.small = 64 << 10
	v.e = e
	v.t.Cleanup(func() { _ = e.Close() })
}

// reopen is a restart of the client.
func (v *env) reopen() {
	require.NoError(v.t, v.e.Close())
	v.open()
}

func (v *env) now() time.Time {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.clock
}

func (v *env) advance(d time.Duration) {
	v.mu.Lock()
	v.clock = v.clock.Add(d)
	v.mu.Unlock()
}

func (v *env) mtime() time.Time {
	v.tick++
	return v.now().Add(-time.Hour).Add(time.Duration(v.tick) * time.Second)
}

func (v *env) write(p, content string) {
	v.t.Helper()
	full := filepath.Join(v.dir, filepath.FromSlash(p))
	require.NoError(v.t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(v.t, os.WriteFile(full, []byte(content), 0o600))
	mt := v.mtime()
	require.NoError(v.t, os.Chtimes(full, mt, mt))
}

func (v *env) remove(p string) {
	require.NoError(v.t, os.RemoveAll(filepath.Join(v.dir, filepath.FromSlash(p))))
}

func (v *env) put(p, content string) {
	v.fake.PutObject(testPrefix+p, []byte(content), v.mtime())
}

func (v *env) del(p string) { require.True(v.t, v.fake.DeleteObject(testPrefix+p), p) }

func (v *env) run() error {
	v.t.Helper()
	return v.e.Run(v.t.Context())
}

func (v *env) mustRun() {
	v.t.Helper()
	require.NoError(v.t, v.run())
	st := v.e.Status()
	require.Equal(v.t, storage.StateUpToDate, st.State, "%+v", st)
}

// local returns the device files (folders with a trailing slash and "" content).
func (v *env) local() map[string]string {
	v.t.Helper()
	m := map[string]string{}
	require.NoError(v.t, filepath.Walk(v.dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || p == v.dir {
			return err
		}
		rel := filepath.ToSlash(strings.TrimPrefix(p, v.dir+string(filepath.Separator)))
		if fi.IsDir() {
			m[rel+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(p) //nolint:gosec // a test
		m[rel] = string(b)
		return err
	}))
	return m
}

// remote returns the objects under the copy's prefix.
func (v *env) remote() map[string]string {
	m := map[string]string{}
	for _, n := range v.fake.Names() {
		if rel, ok := strings.CutPrefix(n, testPrefix); ok {
			b, _, _ := v.fake.Object(n)
			m[rel] = string(b)
		}
	}
	return m
}

// files leaves out folders.
func files(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, c := range m {
		if !strings.HasSuffix(k, "/") {
			out[k] = c
		}
	}
	return out
}

func keys(m map[string]string) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func TestUploadFirstRunAndNothingAfter(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	v.write("a.txt", "alpha")
	v.write("sub/b.txt", "beta")
	v.write("sub/deeper/c.bin", strings.Repeat("c", 200<<10)) // resumable
	require.NoError(t, os.MkdirAll(filepath.Join(v.dir, "empty"), 0o755))
	v.mustRun()
	assert.Equal(t, map[string]string{"a.txt": "alpha", "sub/b.txt": "beta", "sub/deeper/c.bin": strings.Repeat("c", 200<<10),
		"empty/": ""}, v.remote())
	_, obj, _ := v.fake.Object(testPrefix + "a.txt")
	fi, err := os.Stat(filepath.Join(v.dir, "a.txt"))
	require.NoError(t, err)
	assert.Equal(t, fi.ModTime().Unix(), obj.MTime.Unix(), "the file's time is kept")
	st := v.e.Status()
	assert.EqualValues(t, 3, st.Files)
	assert.Positive(t, st.UploadedBytes)

	writes := func() int {
		return v.fake.Calls(gcstest.OpPut) + v.fake.Calls(gcstest.OpStart) + v.fake.Calls(gcstest.OpChunk) +
			v.fake.Calls(gcstest.OpDelete) + v.fake.Calls(gcstest.OpCopy)
	}
	w, lists := writes(), v.fake.Calls(gcstest.OpList)
	v.advance(time.Minute)
	v.mustRun()
	assert.Equal(t, w, writes(), "nothing written")
	assert.Equal(t, lists, v.fake.Calls(gcstest.OpList), "an upload copy trusts its index between full listings")

	v.write("a.txt", "alpha 2")
	v.advance(time.Minute)
	v.mustRun()
	assert.Equal(t, "alpha 2", v.remote()["a.txt"])
	assert.Equal(t, lists, v.fake.Calls(gcstest.OpList))

	v.advance(25 * time.Hour)
	v.mustRun()
	assert.Equal(t, lists+1, v.fake.Calls(gcstest.OpList), "once a day the bucket is listed")
}

func TestUploadKeepAndMirror(t *testing.T) {
	for _, mirror := range []bool{false, true} {
		c := storage.Copy{Deletions: storage.DeletionsKeep}
		if mirror {
			c.Deletions = storage.DeletionsMirror
		}
		v := newEnv(t, c)
		v.write("a", "1")
		v.write("b", "2")
		v.mustRun()
		v.remove("a")
		v.put("extra", "x")
		v.advance(25 * time.Hour) // a full listing
		v.mustRun()
		if mirror {
			// a is deleted (copied by this copy, gone on the device); extra was never copied by it: left alone
			assert.Equal(t, map[string]string{"b": "2", "extra": "x"}, v.remote())
		} else {
			assert.Equal(t, map[string]string{"a": "1", "b": "2", "extra": "x"}, v.remote())
		}
		assert.Equal(t, map[string]string{"b": "2"}, v.local())
	}
}

func TestDownloadKeepAndMirror(t *testing.T) {
	for _, mirror := range []bool{false, true} {
		c := storage.Copy{Direction: storage.Download, Deletions: storage.DeletionsKeep}
		if mirror {
			c.Deletions = storage.DeletionsMirror
		}
		v := newEnv(t, c)
		v.put("a", "1")
		v.put("d/b", "2")
		v.put("empty/", "")
		v.mustRun()
		assert.Equal(t, map[string]string{"a": "1", "d/": "", "d/b": "2", "empty/": ""}, v.local())
		fi, err := os.Stat(filepath.Join(v.dir, "a"))
		require.NoError(t, err)
		_, obj, _ := v.fake.Object(testPrefix + "a")
		assert.Equal(t, obj.MTime.Unix(), fi.ModTime().Unix())

		v.del("a")
		v.write("mine", "m")
		v.put("d/b", "2 changed")
		v.mustRun()
		if mirror {
			// a is deleted (downloaded by this copy, gone in the bucket); mine was never copied by it: left alone
			assert.Equal(t, map[string]string{"d/": "", "d/b": "2 changed", "empty/": "", "mine": "m"}, v.local())
		} else {
			assert.Equal(t, map[string]string{"a": "1", "d/": "", "d/b": "2 changed", "empty/": "", "mine": "m"}, v.local())
		}
		assert.NotContains(t, v.remote(), "mine")
	}
}

func TestDownloadIntoNewFolder(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.Download})
	require.NoError(t, os.RemoveAll(v.dir))
	v.put("a", "1")
	v.mustRun()
	assert.Equal(t, map[string]string{"a": "1"}, v.local())
}

func TestUploadMissingFolderIsAnError(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	require.NoError(t, os.RemoveAll(v.dir))
	require.Error(t, v.run())
	assert.Equal(t, storage.StateError, v.e.Status().State)
}

func TestSkipAndRecent(t *testing.T) {
	v := newEnv(t, storage.Copy{Skip: []string{"*.tmp", "~$*", "logs/old"}})
	v.write("a.tmp", "x")
	v.write("~$doc.docx", "x")
	v.write("doc.docx", "d")
	v.write("logs/old/1.log", "x")
	v.write("logs/new/1.log", "n")
	full := filepath.Join(v.dir, "fresh.txt")
	require.NoError(t, os.WriteFile(full, []byte("being written"), 0o600))
	require.NoError(t, os.Chtimes(full, v.now(), v.now().Add(-5*time.Second)))
	if runtimeHasSymlinks() {
		require.NoError(t, os.Symlink(filepath.Join(v.dir, "doc.docx"), filepath.Join(v.dir, "link.docx")))
	}
	v.mustRun()
	assert.Equal(t, []string{"doc.docx", "logs/new/1.log"}, keys(v.remote()))
	assert.EqualValues(t, 1, v.e.RecentFiles(), "fresh.txt waits to settle: the next run should come soon")
	v.advance(time.Minute)
	v.mustRun()
	assert.Equal(t, []string{"doc.docx", "fresh.txt", "logs/new/1.log"}, keys(v.remote()), "settled now")
	assert.Zero(t, v.e.RecentFiles())
}

func TestHeld(t *testing.T) {
	t.Run("too many deletes, then Continue", func(t *testing.T) {
		v := newEnv(t, storage.Copy{Deletions: storage.DeletionsMirror, MaxDeletePct: 25})
		for i := range 40 {
			v.write("f"+string(rune('a'+i%26))+string(rune('a'+i/26)), "x")
		}
		v.mustRun()
		for i := range 20 {
			v.remove("f" + string(rune('a'+i%26)) + string(rune('a'+i/26)))
		}
		v.advance(25 * time.Hour)
		require.ErrorIs(t, v.run(), ErrHeld)
		st := v.e.Status()
		assert.Equal(t, storage.StateHeld, st.State)
		assert.Equal(t, HeldTooManyDeletes, st.HeldReason)
		assert.EqualValues(t, 20, st.HeldDeletes)
		assert.Len(t, v.remote(), 40, "nothing deleted")
		require.ErrorIs(t, v.run(), ErrHeld, "still held")

		v.e.Continue()
		v.remove("fua") // one more: more than was shown
		require.ErrorIs(t, v.run(), ErrHeld)
		assert.EqualValues(t, 21, v.e.Status().HeldDeletes)
		v.e.Continue()
		v.mustRun()
		assert.Len(t, v.remote(), 19)
	})
	t.Run("ten or fewer never hold", func(t *testing.T) {
		v := newEnv(t, storage.Copy{Deletions: storage.DeletionsMirror, MaxDeletePct: 25})
		for _, n := range []string{"a", "b", "c", "d", "e"} {
			v.write(n, n)
		}
		v.mustRun()
		v.remove("a")
		v.remove("b")
		v.advance(25 * time.Hour)
		v.mustRun()
		assert.Len(t, v.remote(), 3)
	})
	t.Run("folder missing", func(t *testing.T) {
		v := newEnv(t, storage.Copy{Direction: storage.BothWays})
		v.write("a", "1")
		v.mustRun()
		require.NoError(t, os.RemoveAll(v.dir))
		require.ErrorIs(t, v.run(), ErrHeld)
		assert.Equal(t, HeldSourceMissing, v.e.Status().HeldReason)
		assert.Equal(t, map[string]string{"a": "1"}, v.remote())
	})
	t.Run("folder empty", func(t *testing.T) {
		v := newEnv(t, storage.Copy{Direction: storage.BothWays})
		v.write("a", "1")
		v.mustRun()
		v.remove("a")
		require.ErrorIs(t, v.run(), ErrHeld)
		assert.Equal(t, HeldSourceEmpty, v.e.Status().HeldReason)
		v.e.Continue()
		v.mustRun()
		assert.Empty(t, v.remote())
	})
}

func TestConflictKeepBoth(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.BothWays})
	v.write("doc.txt", "base")
	v.mustRun()
	v.write("doc.txt", "device")
	v.put("doc.txt", "bucket")
	v.mustRun()
	name := "doc (conflict, bucket, 2026-12-25 12.00).txt"
	assert.Equal(t, map[string]string{"doc.txt": "device", name: "bucket"}, v.local())
	assert.Equal(t, map[string]string{"doc.txt": "device", name: "bucket"}, v.remote())
	assert.EqualValues(t, 1, v.e.Status().Conflicts)
	v.mustRun()
	assert.Equal(t, v.local(), v.remote(), "stable")
}

func TestConflictName(t *testing.T) {
	assert.Equal(t, "a/b (conflict, bucket, 2026-12-25 14.03).txt", conflictName("a/b.txt", "2026-12-25 14.03", 1))
	assert.Equal(t, ".profile (conflict, bucket, s, 2)", conflictName(".profile", "s", 2))
	assert.Equal(t, "archive.tar (conflict, bucket, s).gz", conflictName("archive.tar.gz", "s", 1))
	assert.Equal(t, "noext (conflict, bucket, s)", conflictName("noext", "s", 1))
}

func TestWindow(t *testing.T) {
	v := newEnv(t, storage.Copy{WindowFrom: "20:00", WindowTo: "06:00"})
	v.write("a", "1")
	require.ErrorIs(t, v.run(), ErrOutsideWindow)
	assert.Empty(t, v.remote())
	st := v.e.Status()
	assert.Equal(t, storage.StateWaiting, st.State)
	assert.Equal(t, 20, st.NextRun.Hour())
	v.advance(9 * time.Hour) // 21:00
	v.mustRun()
	assert.Len(t, v.remote(), 1)
}

func TestWindowParse(t *testing.T) {
	w, err := parseWindow("20:00", "06:00")
	require.NoError(t, err)
	day := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.UTC) }
	assert.True(t, w.open(day(23, 0)))
	assert.True(t, w.open(day(5, 59)))
	assert.False(t, w.open(day(6, 0)))
	assert.False(t, w.open(day(12, 0)))
	assert.Equal(t, day(20, 0), w.next(day(12, 0)))
	w, err = parseWindow("08:30", "17:00")
	require.NoError(t, err)
	assert.True(t, w.open(day(8, 30)))
	assert.False(t, w.open(day(17, 0)))
	assert.Equal(t, day(8, 30).AddDate(0, 0, 1), w.next(day(18, 0)))
	for _, bad := range [][2]string{{"8:00", "09:00"}, {"24:00", "01:00"}, {"10:60", "11:00"}, {"10:00", ""}} {
		_, err := parseWindow(bad[0], bad[1])
		assert.Error(t, err, bad)
	}
	w, _ = parseWindow("10:00", "10:00")
	assert.True(t, w.open(day(3, 0)), "same start and end: always")
	_ = context.Background
}
