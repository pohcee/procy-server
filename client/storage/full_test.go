package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/storage"
)

// Shared storage reaches the device as an ordinary location with the id "shared".
func TestSharedLocationIDWorks(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	tm.Connected(tm.conn, MinServerVersion)
	loc := storage.Location{ID: "shared", Kind: "gcs", Bucket: "example-shared", Prefix: "orgs/example/", Access: storage.AccessDevice}
	c := testCopy("c1", t.TempDir())
	c.LocationID, c.Prefix = "shared", "devices/web-01/"
	assert.True(t, accepts(tm.Put(storage.Put{Locations: []storage.Location{loc}, Copies: []storage.Copy{c}}))["c1"].OK)
	e := waitEngine(t, tm)
	eventually(t, func() bool { return runs(e) == 1 })
	assert.Equal(t, loc, e.spec.Location)
	assert.Equal(t, c, e.spec.Copy)
}

func fullPut(full bool, c ...storage.Copy) storage.Put {
	p := devicePut(c...)
	p.Locations[0].Full = full
	return p
}

// A location that becomes full ends the run under way of a copy that writes to it, and its engine starts again with
// the new location (and holds); when it is no longer full the copy runs at once, not after its interval. A download
// copy's run isn't ended.
func TestFullChangeRestartsWritingCopies(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	block := make(chan struct{})
	tm.engines.make = func(e *fakeEngine) { e.block = block }
	tm.Connected(tm.conn, MinServerVersion)
	up := testCopy("up", t.TempDir())
	down := testCopy("down", t.TempDir())
	down.Direction = storage.Download
	tm.Put(fullPut(false, up, down))
	eventually(t, func() bool { return tm.engines.n() == 2 && tm.active() })
	byID := func(id string) []*fakeEngine {
		tm.engines.mu.Lock()
		defer tm.engines.mu.Unlock()
		var out []*fakeEngine
		for _, e := range tm.engines.all {
			if e.spec.Copy.ID == id {
				out = append(out, e)
			}
		}
		return out
	}
	eventually(t, func() bool { return len(byID("up")) == 1 && len(byID("down")) == 1 })
	firstDown := byID("down")[0]
	eventually(t, func() bool { return runs(firstDown) == 1 })

	tm.Put(fullPut(true, up, down))
	eventually(t, func() bool { return len(byID("up")) == 2 && runs(byID("up")[1]) == 1 }, "the upload copy starts again")
	assert.True(t, byID("up")[0].isClosed())
	assert.True(t, byID("up")[1].spec.Location.Full)
	time.Sleep(20 * time.Millisecond)
	assert.Len(t, byID("down"), 1, "the download copy keeps its engine")
	assert.False(t, firstDown.isClosed())
	assert.Equal(t, 1, runs(firstDown), "and its run")

	close(block)
	eventually(t, func() bool { return !tm.active() })
	tm.Put(fullPut(false, up, down))
	eventually(t, func() bool { return len(byID("up")) == 3 && runs(byID("up")[2]) == 1 }, "runs at once, not after 5 minutes")
	assert.False(t, byID("up")[2].spec.Location.Full)
	require.Len(t, byID("down"), 1)
}

// The client tells the server it understands Location.Full, and works with servers of 0.44 (StorageVersion 1).
func TestStorageVersions(t *testing.T) {
	assert.Equal(t, 2, ProtocolVersion)
	assert.Equal(t, 1, MinServerVersion)
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	tm.Connected(tm.conn, 1)
	tm.Put(devicePut(testCopy("c1", t.TempDir())))
	e := waitEngine(t, tm)
	eventually(t, func() bool { return runs(e) == 1 })
}
