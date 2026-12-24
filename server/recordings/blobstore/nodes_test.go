package blobstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNodesNoticeTheyDontShareADirectory(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	shared := filepath.Join(t.TempDir(), "shared")
	open := func(dir string) *Dir {
		d, err := OpenDir(dir)
		require.NoError(t, err)
		t.Cleanup(func() { _ = d.Close() })
		return d
	}
	a, b := open(shared), open(shared)
	c := open(filepath.Join(t.TempDir(), "local")) // node-c mounted nothing: a local directory at the same path
	require.NoError(t, Announce(ctx, a, "node-a", now))
	require.NoError(t, Announce(ctx, b, "Node_B.1", now))
	require.NoError(t, Announce(ctx, c, "node-c", now))

	live := []string{"node-a", "Node_B.1", "node-c"}
	missing, err := Unshared(ctx, a, live)
	require.NoError(t, err)
	assert.Equal(t, []string{"node-c"}, missing)
	missing, err = Unshared(ctx, c, live)
	require.NoError(t, err)
	assert.Equal(t, []string{"node-a", "Node_B.1"}, missing)

	// a restart replaces the mark
	require.NoError(t, Announce(ctx, a, "node-a", now.Add(time.Hour)))
	n := 0
	require.NoError(t, a.List(ctx, nodePrefix("node-a"), func(Info) error {
		n++
		return nil
	}))
	assert.Equal(t, 1, n)
	assert.Error(t, Announce(ctx, a, "", now))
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
