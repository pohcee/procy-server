package copy

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	bolt "go.etcd.io/bbolt"

	"github.com/pohcee/procy-server/client/storage/copy/source"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

func (v *env) writes() int {
	return v.fake.Calls(gcstest.OpPut) + v.fake.Calls(gcstest.OpStart) + v.fake.Calls(gcstest.OpChunk) +
		v.fake.Calls(gcstest.OpDelete) + v.fake.Calls(gcstest.OpCopy)
}

// crash makes the run stop as if the process died after the n-th transfer: its index record and every record not
// committed yet are lost.
func (v *env) crashAfter(n int) {
	ctx, cancel := context.WithCancel(v.t.Context())
	count := 0
	v.e.afterTransfer = func(action) {
		count++
		if count == n {
			v.e.ix.mu.Lock()
			v.e.ix.staged = nil
			v.e.ix.lost = true
			v.e.ix.mu.Unlock()
			cancel()
		}
	}
	_ = v.e.Run(ctx)
	v.e.ix.mu.Lock()
	v.e.ix.lost = false
	v.e.ix.mu.Unlock()
	v.e.afterTransfer = nil
	v.reopen()
}

func TestCrashBetweenUploadAndIndex(t *testing.T) {
	for _, n := range []int{1, 2, 5} {
		v := newEnv(t, storage.Copy{})
		v.write("seed", "s")
		v.mustRun() // the bucket is listed; later runs trust the index
		for _, p := range []string{"a", "b", "c", "d", "e"} {
			v.write(p, strings.Repeat(p, 100))
		}
		v.advance(time.Minute)
		v.e.cfg.MaxParallel = 1
		v.crashAfter(n)
		uploaded := len(v.remote()) - 1
		require.GreaterOrEqual(t, uploaded, n)
		w := v.writes()
		v.advance(time.Minute)
		v.mustRun()
		assert.Equal(t, w+5-uploaded, v.writes(), "files that were sent aren't sent again (n=%d)", n)
		assert.Len(t, v.remote(), 6)
		v.advance(time.Minute)
		lists := v.fake.Calls(gcstest.OpList)
		v.mustRun()
		assert.Equal(t, lists, v.fake.Calls(gcstest.OpList), "back to trusting the index")
	}
}

func TestCrashTwoWayDownload(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.BothWays})
	v.write("keep", "k")
	v.mustRun()
	v.put("x", "1")
	v.put("y", "2")
	v.e.cfg.MaxParallel = 1
	v.crashAfter(1)
	w, reads := v.writes(), v.fake.Calls(gcstest.OpRead)
	v.mustRun()
	assert.Equal(t, w, v.writes(), "nothing uploaded back")
	assert.Equal(t, reads+1, v.fake.Calls(gcstest.OpRead), "only the file not downloaded yet")
	assert.Equal(t, map[string]string{"keep": "k", "x": "1", "y": "2"}, files(v.local()))
}

func TestResumableUploadResumes(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	size := 1 << 20 // 4 chunks of 256 KiB in the fake
	v.write("big.bin", strings.Repeat("0123456789abcdef", size/16))
	ctx, cancel := context.WithCancel(t.Context())
	v.e.readAtHook = func(off int64) {
		if off >= 512<<10 {
			cancel()
		}
	}
	require.Error(t, v.e.Run(ctx))
	assert.Empty(t, v.remote())
	_, ok := v.e.ix.upload("big.bin")
	require.True(t, ok, "the session is saved")
	v.reopen()
	starts := v.fake.Calls(gcstest.OpStart)
	first := int64(-1)
	v.e.readAtHook = func(off int64) {
		if first < 0 {
			first = off
		}
	}
	v.mustRun()
	assert.Equal(t, starts, v.fake.Calls(gcstest.OpStart), "no new session")
	assert.EqualValues(t, 512<<10, first, "only the rest is sent")
	assert.EqualValues(t, size, v.e.Status().UploadedBytes, "the object is counted once, when it is stored")
	assert.Equal(t, strings.Repeat("0123456789abcdef", size/16), v.remote()["big.bin"])
	_, ok = v.e.ix.upload("big.bin")
	assert.False(t, ok)
}

func TestResumableUploadExpired(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	v.write("big.bin", strings.Repeat("x", 600<<10))
	ctx, cancel := context.WithCancel(t.Context())
	v.e.readAtHook = func(off int64) {
		if off >= 256<<10 {
			cancel()
		}
	}
	require.Error(t, v.e.Run(ctx))
	v.fake.ExpireUploads()
	v.reopen()
	v.mustRun()
	assert.Len(t, v.remote()["big.bin"], 600<<10)
}

func TestDamagedIndex(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.BothWays})
	v.write("a", "1")
	v.write("b", "2")
	v.mustRun()
	require.NoError(t, v.e.Close())
	path := filepath.Join(v.data, "index.db")
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("garbage!", 4096)), 0o600))
	v.open()
	w := v.writes()
	v.mustRun()
	assert.Equal(t, w, v.writes(), "equal content is recorded, not copied")
	assert.FileExists(t, path+".damaged")
	v.remove("a")
	v.mustRun()
	assert.Equal(t, map[string]string{"b": "2"}, v.remote(), "the rebuilt index works for deletions")
}

func TestSeededBucketCopiesNothing(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	v.write("a", "same")
	v.write("b", "same size") // nine bytes
	v.put("a", "same")
	v.put("b", "different")
	v.mustRun()
	assert.Equal(t, 1, v.fake.Calls(gcstest.OpPut), "only b")
	assert.Equal(t, "same size", v.remote()["b"])
}

func TestIdentityChangeStartsOver(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	v.write("a", "1")
	v.mustRun()
	cfg := v.cfg
	cfg.Copy.Prefix = "elsewhere/"
	require.NoError(t, v.e.Update(cfg))
	v.mustRun()
	_, _, ok := v.fake.Object("sites/elsewhere/a")
	assert.True(t, ok)
}

func TestBucketChangedMeanwhile(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.BothWays})
	v.write("f", "base")
	v.mustRun()
	v.write("f", "device")
	v.e.beforeAction = func(a action) {
		if a.Op == opUpload {
			v.put("f", "bucket, meanwhile")
		}
	}
	require.NoError(t, v.run())
	v.e.beforeAction = nil
	assert.Equal(t, "bucket, meanwhile", v.remote()["f"], "not overwritten")
	assert.Empty(t, v.e.Status().Errors)
	v.mustRun()
	assert.Equal(t, "device", v.remote()["f"])
	assert.Contains(t, v.remote(), "f (conflict, bucket, 2026-12-25 12.00)")
}

func TestDeviceChangedMeanwhile(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.Download})
	v.write("f", "device")
	v.put("f", "bucket")
	v.e.beforeAction = func(a action) {
		if a.Op == opDownload {
			v.write("f", "device, meanwhile")
		}
	}
	require.NoError(t, v.run())
	assert.Equal(t, "device, meanwhile", v.local()["f"], "not overwritten")
	entries, err := os.ReadDir(v.dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file left")
}

// windowsFS makes a local folder follow Windows name rules.
type windowsFS struct{ source.FS }

func (windowsFS) WindowsNames() bool { return true }

func TestWindowsNames(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.Download, Deletions: storage.DeletionsMirror})
	local := v.cfg.Source
	v.cfg.Source = func(ctx context.Context, create bool) (source.FS, error) {
		f, err := local(ctx, create)
		if err != nil {
			return nil, err
		}
		return windowsFS{f}, nil
	}
	require.NoError(t, v.e.Update(v.cfg))
	for _, n := range []string{"ok.txt", "a:b.txt", "con.txt", "dot.", "x//y", "./z", "sub/aux/q"} {
		v.fake.PutObject(testPrefix+n, []byte("x"), time.Time{})
	}
	// The names the device can't have are files that weren't copied: the copy is in error until they are renamed.
	var ff *FilesFailedError
	require.ErrorAs(t, v.run(), &ff)
	assert.EqualValues(t, 6, ff.N)
	assert.Equal(t, storage.StateError, v.e.Status().State)
	assert.Equal(t, map[string]string{"ok.txt": "x"}, v.local())
	var bad []string
	for _, e := range v.e.Status().Errors {
		bad = append(bad, e.Path)
	}
	assert.ElementsMatch(t, []string{"a:b.txt", "con.txt", "dot.", "x//y", "./z", "sub/aux/q"}, bad)
}

func TestRateLimit(t *testing.T) {
	v := newEnv(t, storage.Copy{RateKbps: 1600}) // 200 kB/s
	v.write("a", strings.Repeat("a", 300_000))
	v.write("b", strings.Repeat("b", 300_000))
	start := time.Now()
	v.mustRun()
	assert.GreaterOrEqual(t, time.Since(start), 2*time.Second, "600 kB at 200 kB/s, less the burst")
}

func TestOwnTempFilesSkipped(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.BothWays})
	v.write(".procy-0123abcd.tmp", "half a download")
	v.write("a", "1")
	v.mustRun()
	assert.Equal(t, []string{"a"}, keys(v.remote()))
	_, err := os.Stat(filepath.Join(v.dir, ".procy-0123abcd.tmp"))
	assert.NotErrorIs(t, err, fs.ErrNotExist, "left alone")
}

func TestDamagedRecord(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.BothWays})
	for _, p := range []string{"a", "b", "c"} {
		v.write(p, p)
	}
	v.mustRun()
	require.NoError(t, v.e.ix.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(bucketFiles).Put([]byte("b"), []byte{9}) }))
	err := v.run()
	require.ErrorIs(t, err, errRecord)
	assert.Equal(t, storage.StateError, v.e.Status().State)
	w := v.writes()
	v.mustRun()
	assert.Equal(t, w, v.writes())
	assert.Len(t, v.remote(), 3)
}
