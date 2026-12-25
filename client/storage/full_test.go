package storage

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/client/storage/copy/source/smbsource"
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

// A location that becomes full ends the run under way of a copy that writes to it and runs it again at once (the
// engine, told of it, holds); when it is no longer full the copy runs at once, not after its interval. The engine is
// kept throughout (a Continue it was given stays). A download copy's run isn't ended.
func TestFullChangeRestartsWritingCopies(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	block := make(chan struct{})
	tm.engines.make = func(e *fakeEngine) { e.block = block }
	tm.Connected(tm.conn, MinServerVersion)
	up := testCopy("up", t.TempDir())
	down := testCopy("down", t.TempDir())
	down.Direction = storage.Download
	tm.Put(fullPut(false, up, down))
	byID := func(id string) *fakeEngine {
		tm.engines.mu.Lock()
		defer tm.engines.mu.Unlock()
		for _, e := range tm.engines.all {
			if e.spec.Copy.ID == id {
				return e
			}
		}
		return nil
	}
	eventually(t, func() bool { return byID("up") != nil && byID("down") != nil })
	ue, de := byID("up"), byID("down")
	eventually(t, func() bool { return runs(ue) == 1 && runs(de) == 1 })
	fulls := func(e *fakeEngine) []bool { e.mu.Lock(); defer e.mu.Unlock(); return append([]bool(nil), e.full...) }

	tm.Put(fullPut(true, up, down))
	eventually(t, func() bool { return runs(ue) == 2 }, "the upload copy's run is ended and it runs again")
	assert.Equal(t, []bool{true}, fulls(ue))
	assert.Equal(t, []bool{true}, fulls(de))
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, 1, runs(de), "the download copy's run goes on")
	assert.Equal(t, 2, tm.engines.n(), "no new engines")

	close(block)
	eventually(t, func() bool { return !tm.active() })
	tm.Put(fullPut(false, up, down))
	eventually(t, func() bool { return runs(ue) == 3 }, "runs at once, not after 5 minutes")
	assert.Equal(t, []bool{true, false}, fulls(ue))
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, 1, runs(de))
	assert.Equal(t, 2, tm.engines.n())
}

// A shared drive that refused the saved password isn't signed in to again because the location's Full changed.
func TestFullChangeKeepsRefusedPassword(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	tm.Connected(tm.conn, MinServerVersion)
	refused := &smbsource.Error{Kind: smbsource.ErrWrongPassword, Message: "Wrong username or password."}
	tm.engines.make = func(e *fakeEngine) { e.err = fmt.Errorf("opening: %w", refused) }
	c := testCopy("c1", "")
	c.SourceKind, c.SourcePath = storage.SourceShare, "daily"
	c.Share = &storage.Share{Host: "nas01", Share: "exports", Username: "backup"}
	secrets := storage.Secrets{Shares: map[string]string{"c1": "pw"}}
	tm.Put(sealedPut(t, tm, fullPut(false, c), secrets))
	e := waitEngine(t, tm)
	eventually(t, func() bool { return copyStatus(tm, "c1").State == storage.StateError })
	for _, full := range []bool{true, false, true, false} {
		tm.Put(sealedPut(t, tm, fullPut(full, c), secrets))
		tm.clock.Advance(time.Hour)
		time.Sleep(20 * time.Millisecond)
	}
	assert.Equal(t, 1, runs(e))
	assert.Equal(t, signInRefusedMessage, copyStatus(tm, "c1").Message)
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
