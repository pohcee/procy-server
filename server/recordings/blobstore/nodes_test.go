package blobstore

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Nodes that open the same directory read the same ID, also when they all make it at once on an empty store; a
// directory mounted elsewhere has another.
func TestStoreID(t *testing.T) {
	ctx := context.Background()
	shared := filepath.Join(t.TempDir(), "shared")
	open := func(dir string) *Dir {
		d, err := OpenDir(dir)
		require.NoError(t, err)
		t.Cleanup(func() { _ = d.Close() })
		return d
	}
	ids := make([]string, 8)
	var wg sync.WaitGroup
	for i := range ids {
		d := open(shared)
		wg.Go(func() {
			id, err := ID(ctx, d)
			assert.NoError(t, err)
			ids[i] = id
		})
	}
	wg.Wait()
	for _, id := range ids {
		assert.Equal(t, ids[0], id)
	}
	assert.Len(t, ids[0], 2*idBytes)
	again, err := ID(ctx, open(shared))
	require.NoError(t, err)
	assert.Equal(t, ids[0], again, "kept")

	other, err := ID(ctx, open(filepath.Join(t.TempDir(), "local")))
	require.NoError(t, err)
	assert.NotEqual(t, ids[0], other)

	bad := open(filepath.Join(t.TempDir(), "bad"))
	require.NoError(t, bad.Put(ctx, idName, []byte("junk")))
	_, err = ID(ctx, bad)
	assert.Error(t, err)
}

func TestOpen(t *testing.T) {
	s, err := Open("directory", filepath.Join(t.TempDir(), "x"), "")
	require.NoError(t, err)
	require.NoError(t, Check(context.Background(), s))
	_, err = Open("gcs", "", "a-bucket")
	assert.NoError(t, err)
	_, err = Open("s3", "", "")
	assert.Error(t, err)
}
