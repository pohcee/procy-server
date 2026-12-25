package copy

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

// peakHeap samples the heap while f runs.
func peakHeap(f func()) uint64 {
	defer debug.SetGCPercent(debug.SetGCPercent(10))
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var peak uint64
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		var ms runtime.MemStats
		for {
			runtime.ReadMemStats(&ms)
			peak = max(peak, ms.HeapInuse)
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	})
	f()
	close(done)
	wg.Wait()
	return peak - min(peak, base.HeapInuse)
}

// TestLargeTree: 200,000 files that the bucket already has. The first run records them without copying; the second
// makes no request at all.
func TestLargeTree(t *testing.T) {
	n := 200_000
	if testing.Short() {
		n = 5_000
	}
	v := newEnv(t, storage.Copy{})
	mt := v.now().Add(-time.Hour)
	for i := range n {
		p := fmt.Sprintf("d%03d/file-%06d.txt", i%1000, i)
		full := filepath.Join(v.dir, filepath.FromSlash(p))
		if i < 1000 {
			require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		}
		content := []byte(p)
		require.NoError(t, os.WriteFile(full, content, 0o644))
		require.NoError(t, os.Chtimes(full, mt, mt))
		v.fake.PutObject(testPrefix+p, content, mt)
	}
	start := time.Now()
	heap1 := peakHeap(v.mustRun)
	first := time.Since(start)
	assert.Zero(t, v.writes(), "the bucket had everything")
	assert.EqualValues(t, n, v.e.Status().Files)

	lists := v.fake.Calls(gcstest.OpList)
	v.advance(time.Minute)
	start = time.Now()
	heap2 := peakHeap(v.mustRun)
	second := time.Since(start)
	assert.Zero(t, v.writes())
	assert.Equal(t, lists, v.fake.Calls(gcstest.OpList), "no listing")
	fi, err := os.Stat(filepath.Join(v.data, "index.db"))
	require.NoError(t, err)
	t.Logf("%d files: first run %v (heap growth %d MiB), second run %v (heap growth %d MiB), index %d MiB",
		n, first.Round(time.Millisecond), heap1>>20, second.Round(time.Millisecond), heap2>>20, fi.Size()>>20)
}
