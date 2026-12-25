package copy

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
)

// A file that turns into a link (or a cloud placeholder Go can't read as a file) is left alone, not deleted.
func TestLinkIsLeftAlone(t *testing.T) {
	if !runtimeHasSymlinks() {
		t.Skip("symlinks")
	}
	for _, c := range []storage.Copy{
		{Direction: storage.BothWays},
		{Direction: storage.Upload, Deletions: storage.DeletionsMirror},
	} {
		v := newEnv(t, c)
		v.write("keep", "k")
		v.write("f", "file")
		v.write("d/x", "in a folder")
		v.mustRun()
		v.remove("f")
		v.remove("d")
		require.NoError(t, os.Symlink("keep", filepath.Join(v.dir, "f")))
		require.NoError(t, os.Symlink("keep", filepath.Join(v.dir, "d")))
		v.advance(25 * time.Hour)
		v.mustRun()
		assert.Equal(t, map[string]string{"keep": "k", "f": "file", "d/x": "in a folder"}, v.remote(), c.Direction)
	}
}

func TestTwoWayEmptiedFolderStays(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.BothWays})
	v.write("keep", "k")
	v.write("d/x", "1")
	v.mustRun()
	v.remove("d/x")
	v.mustRun()
	v.mustRun()
	assert.DirExists(t, filepath.Join(v.dir, "d"))
	assert.Contains(t, v.remote(), "d/")
	v.del("d/")
	v.mustRun()
	assert.NoDirExists(t, filepath.Join(v.dir, "d"), "removed in the bucket")
}

func TestContinueAcrossRestart(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.BothWays})
	v.write("a", "1")
	v.mustRun()
	v.remove("a")
	require.ErrorIs(t, v.run(), ErrHeld)
	v.reopen()
	st := v.e.Status()
	assert.Equal(t, storage.StateHeld, st.State)
	assert.Equal(t, HeldSourceEmpty, st.HeldReason)
	v.e.Continue()
	v.mustRun()
	assert.Empty(t, v.remote())
	v.reopen()
	assert.NotEqual(t, storage.StateHeld, v.e.Status().State)
}

func TestBucketEmptyHolds(t *testing.T) {
	for _, c := range []storage.Copy{
		{Direction: storage.BothWays, MaxDeletePct: 100},
		{Direction: storage.Download, Deletions: storage.DeletionsMirror},
	} {
		v := newEnv(t, c)
		v.put("a", "1")
		v.put("b", "2")
		v.mustRun()
		v.del("a")
		v.del("b")
		require.ErrorIs(t, v.run(), ErrHeld, c.Direction)
		assert.Equal(t, HeldBucketEmpty, v.e.Status().HeldReason)
		assert.Len(t, files(v.local()), 2)
		v.e.Continue()
		v.mustRun()
		assert.Empty(t, files(v.local()))
	}
}

func TestMissingFolderContinueOnce(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.BothWays})
	v.write("a", "1")
	v.mustRun()
	require.NoError(t, os.RemoveAll(v.dir))
	require.ErrorIs(t, v.run(), ErrHeld)
	v.e.Continue()
	v.mustRun() // the folder is made; finding it empty needs no second Continue
	assert.Empty(t, v.remote())
}

func TestUpdateWhileRunning(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.Download})
	for _, n := range []string{"a:", "b", "c"} {
		v.put(n, n)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 50 {
			_ = v.e.Update(v.cfg)
		}
	})
	_ = v.run()
	wg.Wait()
}

func TestSessionGone(t *testing.T) {
	assert.True(t, sessionGone(gcs.ErrNotFound))
	assert.True(t, sessionGone(&gcs.Error{Status: 410}))
	assert.False(t, sessionGone(&gcs.Error{Status: 503}))
	assert.False(t, sessionGone(&gcs.Error{Status: 429}))
	assert.False(t, sessionGone(&net.OpError{Op: "dial", Err: errors.New("refused")}))
}

func TestStaleTempRemoved(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	v.write("a", "1")
	old := filepath.Join(v.dir, ".procy-00ff.tmp")
	require.NoError(t, os.WriteFile(old, []byte("x"), 0o600))
	require.NoError(t, os.Chtimes(old, v.now().Add(-48*time.Hour), v.now().Add(-48*time.Hour)))
	v.mustRun()
	assert.NoFileExists(t, old)
}

func TestFutureTimeIsCopied(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	full := filepath.Join(v.dir, "future")
	require.NoError(t, os.WriteFile(full, []byte("x"), 0o600))
	require.NoError(t, os.Chtimes(full, v.now().Add(time.Hour), v.now().Add(time.Hour)))
	v.mustRun()
	assert.Contains(t, v.remote(), "future")
}

func TestHoldsWhateverTheIndexCounts(t *testing.T) {
	v := newEnv(t, storage.Copy{Deletions: storage.DeletionsMirror})
	p := &plan{localFiles: 0, deletes: 3}
	require.ErrorIs(t, v.e.check(v.cfg, true, true, false, 0, p), ErrHeld, "no files in the index")
	assert.Equal(t, HeldSourceEmpty, v.e.Status().HeldReason)

	p = &plan{localFiles: 5, remoteFiles: 0, deletes: 2, localDeletes: 2}
	require.ErrorIs(t, v.e.check(v.cfg, true, true, false, 0, p), ErrHeld)
	assert.Equal(t, HeldBucketEmpty, v.e.Status().HeldReason)

	p = &plan{localFiles: 5, remoteFiles: 5}
	require.NoError(t, v.e.check(v.cfg, true, true, false, 0, p), "nothing to delete: no hold")

	p = &plan{remoteFiles: 5}
	p.dirDeletes.Add(1)
	require.NoError(t, v.e.check(v.cfg, true, true, false, 0, p), "removing an empty device folder: no hold")
	p.placeholderDeletes.Add(1)
	p.dirDeletes.Add(1)
	require.ErrorIs(t, v.e.check(v.cfg, true, true, false, 0, p), ErrHeld, "an empty device folder that would delete a folder object")
	assert.Equal(t, HeldSourceEmpty, v.e.Status().HeldReason)
}

func TestFreshIndexDeletesNothingWithoutContinue(t *testing.T) {
	v := newEnv(t, storage.Copy{Deletions: storage.DeletionsMirror})
	p := &plan{localFiles: 5, remoteFiles: 5, deletes: 1}
	require.ErrorIs(t, v.e.check(v.cfg, true, true, true, 0, p), ErrHeld, "one delete on a new index")
	assert.Equal(t, HeldNewIndex, v.e.Status().HeldReason)
	assert.EqualValues(t, 1, v.e.Status().HeldDeletes)
	p = &plan{localFiles: 5, remoteFiles: 5}
	p.dirDeletes.Add(1)
	require.ErrorIs(t, v.e.check(v.cfg, true, true, true, 0, p), ErrHeld, "folders count too")
	v.e.Continue()
	require.NoError(t, v.e.check(v.cfg, true, true, true, 0, p))
	require.NoError(t, v.e.check(v.cfg, true, true, false, 0, &plan{localFiles: 5, remoteFiles: 5, deletes: 1}),
		"an index that isn't new: one delete is fine")
}

func TestMirrorAfterResetLeavesTheDestination(t *testing.T) {
	for _, c := range []storage.Copy{
		{Deletions: storage.DeletionsMirror},
		{Direction: storage.Download, Deletions: storage.DeletionsMirror},
		{Direction: storage.BothWays},
	} {
		v := newEnv(t, c)
		v.write("a", "1")
		v.put("a", "1")
		v.put("only-in-bucket", "b")
		v.write("only-on-device", "d")
		v.mustRun()
		require.NoError(t, v.e.Close())
		require.NoError(t, os.WriteFile(filepath.Join(v.data, "index.db"), []byte(strings.Repeat("garbage!", 4096)), 0o600))
		v.open()
		v.mustRun()
		assert.Contains(t, v.remote(), "only-in-bucket", c.Direction)
		assert.Contains(t, v.local(), "only-on-device", c.Direction)
	}
}

func TestMissingFolderWithOnlyFolderRecordsHolds(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.BothWays})
	require.NoError(t, os.MkdirAll(filepath.Join(v.dir, "d"), 0o755))
	v.mustRun()
	require.Contains(t, v.remote(), "d/")
	files, _, err := v.e.ix.totals()
	require.NoError(t, err)
	require.Zero(t, files)
	require.NoError(t, os.RemoveAll(v.dir))
	require.ErrorIs(t, v.run(), ErrHeld)
	assert.Equal(t, HeldSourceMissing, v.e.Status().HeldReason)
	assert.Contains(t, v.remote(), "d/")
}

func TestRemoveFolderNeverRemovesAFileInItsPlace(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.Download, Deletions: storage.DeletionsMirror})
	v.put("e/", "")
	v.mustRun()
	require.DirExists(t, filepath.Join(v.dir, "e"))
	v.del("e/")
	v.put("z", "zz")
	v.e.beforeAction = func(a action) {
		if a.Path == "z" { // after the plan, before the folders are removed: a file takes the folder's place
			_ = os.Remove(filepath.Join(v.dir, "e"))
			_ = os.WriteFile(filepath.Join(v.dir, "e"), []byte("mine"), 0o600)
		}
	}
	require.NoError(t, v.run())
	b, err := os.ReadFile(filepath.Join(v.dir, "e"))
	require.NoError(t, err)
	assert.Equal(t, "mine", string(b))
}

func TestContinueOnANewIndexCoversThePercentage(t *testing.T) {
	v := newEnv(t, storage.Copy{Deletions: storage.DeletionsMirror, MaxDeletePct: 10})
	p := &plan{localFiles: 40, remoteFiles: 60, deletes: 20}
	require.ErrorIs(t, v.e.check(v.cfg, true, true, true, 40, p), ErrHeld)
	assert.Equal(t, HeldNewIndex, v.e.Status().HeldReason)
	v.e.Continue()
	require.NoError(t, v.e.check(v.cfg, true, true, true, 40, p), "one Continue, not two")
}
