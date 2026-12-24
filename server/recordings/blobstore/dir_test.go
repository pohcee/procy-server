package blobstore

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newDir(t *testing.T) *Dir {
	d, err := OpenDir(filepath.Join(t.TempDir(), "blobs"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestDirContract(t *testing.T) {
	runContract(t, func(t *testing.T) Store { return newDir(t) })
}

func TestDirNeedsAbsolutePath(t *testing.T) {
	_, err := OpenDir("relative/blobs")
	assert.ErrorContains(t, err, "not an absolute path")
}

func TestDirPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes")
	}
	d := newDir(t)
	require.NoError(t, d.Put(context.Background(), "t/r/1", []byte("x")))
	for p, want := range map[string]os.FileMode{"t": dirMode, "t/r": dirMode, "t/r/1": fileMode} {
		st, err := os.Stat(filepath.Join(d.Path(), p))
		require.NoError(t, err)
		assert.Equal(t, want, st.Mode().Perm(), p)
	}
}

func TestDirDeleteRemovesEmptyDirectories(t *testing.T) {
	ctx := context.Background()
	d := newDir(t)
	require.NoError(t, d.Put(ctx, "t/r1/1", []byte("x")))
	require.NoError(t, d.Put(ctx, "t/r2/1", []byte("x")))
	require.NoError(t, d.Delete(ctx, "t/r1/1"))
	assert.NoDirExists(t, filepath.Join(d.Path(), "t/r1"))
	assert.DirExists(t, filepath.Join(d.Path(), "t/r2"))
	require.NoError(t, d.Delete(ctx, "t/r2/1"))
	assert.NoDirExists(t, filepath.Join(d.Path(), "t"))
	assert.DirExists(t, d.Path())
	// a directory is not a blob
	require.NoError(t, d.Put(ctx, "u/v/1", []byte("x")))
	require.NoError(t, d.Delete(ctx, "u/v"))
	_, err := d.Get(ctx, "u/v")
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = d.Get(ctx, "u/v/1")
	assert.NoError(t, err)
}

func TestDirSymlinksDontEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need rights there")
	}
	ctx := context.Background()
	d := newDir(t)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte("outside"), 0o600))
	// someone with access to the directory planted links out of it
	require.NoError(t, os.Symlink(outside, filepath.Join(d.Path(), "t")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(d.Path(), "s")))

	_, err := d.Get(ctx, "t/secret")
	assert.Error(t, err)
	_, err = d.Get(ctx, "s")
	assert.Error(t, err)
	assert.Error(t, d.Put(ctx, "t/new", []byte("x")))
	assert.NoFileExists(t, filepath.Join(outside, "new"))
	assert.ErrorContains(t, d.Delete(ctx, "t/secret"), "escapes")
	assert.FileExists(t, filepath.Join(outside, "secret"))
	var listed []string
	require.NoError(t, d.List(ctx, "", func(i Info) error {
		listed = append(listed, i.Name)
		return nil
	}))
	assert.Empty(t, listed)
}

func TestDirLeftoversOfInterruptedWrites(t *testing.T) {
	ctx := context.Background()
	d := newDir(t)
	require.NoError(t, d.Put(ctx, "t/r/1", []byte("kept")))
	// what a write that stopped before its link leaves: a temporary file, maybe partial
	old := filepath.Join(d.Path(), "t/r", tmpPrefix+"old")
	fresh := filepath.Join(d.Path(), "t/r", tmpPrefix+"fresh")
	require.NoError(t, os.WriteFile(old, []byte("par"), 0o600))
	require.NoError(t, os.WriteFile(fresh, []byte("being written"), 0o600))
	start := time.Now()
	require.NoError(t, os.Chtimes(old, start.Add(-2*time.Hour), start.Add(-2*time.Hour)))

	var listed []string
	require.NoError(t, d.List(ctx, "", func(i Info) error {
		listed = append(listed, i.Name)
		return nil
	}))
	assert.Equal(t, []string{"t/r/1"}, listed, "partial writes are never listed")

	n, err := d.RemoveLeftovers(ctx, start.Add(-time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.NoFileExists(t, old)
	assert.FileExists(t, fresh, "a write still going on is left alone")
	got, err := d.Get(ctx, "t/r/1")
	require.NoError(t, err)
	assert.Equal(t, "kept", string(got))
}

func TestDirPutLeavesNoTemporaryFile(t *testing.T) {
	ctx := context.Background()
	d := newDir(t)
	require.NoError(t, d.Put(ctx, "t/1", []byte("x")))
	require.ErrorIs(t, d.Put(ctx, "t/1", []byte("y")), ErrExists)
	entries, err := os.ReadDir(filepath.Join(d.Path(), "t"))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "1", entries[0].Name())
}

func TestDirTwoOpenersShareBlobs(t *testing.T) {
	// two nodes on one shared directory
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "shared")
	a, err := OpenDir(dir)
	require.NoError(t, err)
	defer a.Close()
	b, err := OpenDir(dir)
	require.NoError(t, err)
	defer b.Close()
	require.NoError(t, a.Put(ctx, "t/1", []byte("from a")))
	assert.ErrorIs(t, b.Put(ctx, "t/1", []byte("from b")), ErrExists)
	got, err := b.Get(ctx, "t/1")
	require.NoError(t, err)
	assert.Equal(t, "from a", string(got))
}
