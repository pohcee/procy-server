package copy

import (
	"errors"
	"net"
	"os"
	"path/filepath"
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
