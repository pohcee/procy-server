package source_test

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/client/storage/copy/source"
)

func TestLocal(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a", "f.txt"), []byte("hello"), 0o600))
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0o600))
	if runtime.GOOS != "windows" {
		require.NoError(t, os.Symlink(outside, filepath.Join(dir, "out")))
		require.NoError(t, os.Symlink("a/f.txt", filepath.Join(dir, "in")))
	}

	fsys, err := source.Local(dir)(t.Context(), false)
	require.NoError(t, err)
	defer fsys.Close()

	top, err := fsys.ReadDir(t.Context(), "")
	require.NoError(t, err)
	kinds := map[string]source.Kind{}
	for _, e := range top {
		kinds[e.Name] = e.Kind
	}
	assert.Equal(t, source.Dir, kinds["a"])
	if runtime.GOOS != "windows" {
		assert.Equal(t, source.Link, kinds["out"])
		assert.Equal(t, source.Link, kinds["in"])
		_, err = fsys.Open(t.Context(), "out/secret")
		assert.Error(t, err)
		_, err = fsys.Open(t.Context(), "in")
		assert.Error(t, err, "a link is not read")
	}
	_, err = fsys.Open(t.Context(), "../"+filepath.Base(outside)+"/secret")
	assert.Error(t, err)

	r, err := fsys.Open(t.Context(), "a/f.txt")
	require.NoError(t, err)
	b, err := io.ReadAll(r)
	require.NoError(t, err)
	assert.Equal(t, "hello", string(b))
	e, err := r.Stat()
	require.NoError(t, err)
	assert.EqualValues(t, 5, e.Size)
	require.NoError(t, r.Close())

	w, err := fsys.CreateTemp(t.Context(), "a")
	require.NoError(t, err)
	assert.True(t, source.IsTemp(filepath.Base(w.Name())))
	_, err = w.Write([]byte("new"))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	mtime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	require.NoError(t, fsys.Chtimes(t.Context(), w.Name(), mtime))
	require.NoError(t, fsys.Rename(t.Context(), w.Name(), "a/f.txt"))
	got, err := os.ReadFile(filepath.Join(dir, "a", "f.txt"))
	require.NoError(t, err)
	assert.Equal(t, "new", string(got))
	e, err = fsys.Stat(t.Context(), "a/f.txt")
	require.NoError(t, err)
	assert.True(t, e.MTime.Equal(mtime))
	names, err := fsys.ReadDir(t.Context(), "a")
	require.NoError(t, err)
	assert.Len(t, names, 2)

	require.NoError(t, fsys.MkdirAll(t.Context(), "x/y"))
	require.NoError(t, fsys.Remove(t.Context(), "x/y"))
	assert.Error(t, fsys.Remove(t.Context(), "a"), "not empty")
	_, err = fsys.Stat(t.Context(), "x/y")
	assert.ErrorIs(t, err, os.ErrNotExist)
	assert.True(t, slices.ContainsFunc(names, func(e source.Entry) bool { return e.Name == "b" && e.Kind == source.Dir }))
}

func TestLocalRootMissing(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone", "deeper")
	_, err := source.Local(gone)(t.Context(), false)
	assert.ErrorIs(t, err, source.ErrRootMissing)
	fsys, err := source.Local(gone)(t.Context(), true)
	require.NoError(t, err)
	require.NoError(t, fsys.Close())
	assert.DirExists(t, gone)
	_, err = source.Local("relative")(t.Context(), false)
	assert.Error(t, err)
}
