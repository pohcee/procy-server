package storage

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/storage"
)

func testLocation() storage.Location {
	return storage.Location{ID: "loc1", Kind: "gcs", Bucket: "example-archive", Prefix: "procy/", Access: storage.AccessKey}
}

func testCopy(id, path string) storage.Copy {
	return storage.Copy{
		ID: id, LocationID: "loc1", Prefix: "web-01/exports/", SourceKind: storage.SourceFolder, SourcePath: path,
		Direction: storage.Upload, Deletions: storage.DeletionsKeep, IntervalS: 300, MaxDeletePct: 25,
		Skip: []string{"~$*", "*.tmp"},
	}
}

func accepts(reply storage.PutReply) map[string]storage.ItemAccept {
	out := map[string]storage.ItemAccept{}
	for _, a := range reply.Items {
		out[a.ID] = a
	}
	return out
}

func TestPutAllowedPaths(t *testing.T) {
	allowed := t.TempDir()
	other := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(allowed, "exports"), 0o755))
	if runtime.GOOS != "windows" {
		require.NoError(t, os.Symlink(other, filepath.Join(allowed, "link")))
	}
	tm := newTestManager(t, clientconfig.StorageConfig{
		Enabled: true, AllowedPaths: []string{allowed, `\\nas01\exports`}, AllowedBuckets: []string{"example-archive"},
	}, nil)

	share := testCopy("share-ok", "daily")
	share.SourceKind = storage.SourceShare
	share.Share = &storage.Share{Host: "NAS01", Share: "Exports", Username: "backup"}
	shareOut := share
	shareOut.ID = "share-other"
	shareOut.Share = &storage.Share{Host: "nas01", Share: "private", Username: "backup"}
	shareUp := share
	shareUp.ID = "share-dotdot"
	shareUp.SourcePath = "../private"
	otherBucket := testCopy("bucket", filepath.Join(allowed, "exports"))
	otherBucket.LocationID = "loc2"

	put := storage.Put{
		Locations: []storage.Location{testLocation(),
			{ID: "loc2", Kind: "gcs", Bucket: "example-other", Access: storage.AccessDevice}},
		Copies: []storage.Copy{
			testCopy("inside", filepath.Join(allowed, "exports")),
			testCopy("not-yet", filepath.Join(allowed, "exports", "new", "folder")),
			testCopy("root", allowed),
			testCopy("dotdot", filepath.Join(allowed, "..", filepath.Base(other))),
			testCopy("raw-dotdot", allowed+string(filepath.Separator)+".."+string(filepath.Separator)+filepath.Base(other)),
			testCopy("outside", other),
			testCopy("datadir", filepath.Join(tm.dataDir, "x")),
			testCopy("relative", "exports"),
			share, shareOut, shareUp, otherBucket,
		},
	}
	if runtime.GOOS != "windows" {
		put.Copies = append(put.Copies, testCopy("symlink", filepath.Join(allowed, "link")),
			testCopy("symlink-below", filepath.Join(allowed, "link", "below")))
	}
	got := accepts(tm.Put(put))
	for _, id := range []string{"inside", "not-yet", "root", "share-ok"} {
		assert.True(t, got[id].OK, "%s: %+v", id, got[id])
	}
	for _, id := range []string{"dotdot", "raw-dotdot", "outside", "datadir", "share-other", "share-dotdot", "bucket", "symlink", "symlink-below"} {
		if runtime.GOOS == "windows" && (id == "symlink" || id == "symlink-below") {
			continue
		}
		a := got[id]
		assert.False(t, a.OK, id)
		if id == "share-dotdot" {
			assert.Equal(t, RefusedInvalid, a.Refused, id)
			continue
		}
		assert.Equal(t, RefusedConfig, a.Refused, "%s: %+v", id, a)
		assert.Contains(t, a.Message, "not allowed by this device's configuration", id)
	}
	assert.Equal(t, RefusedInvalid, got["relative"].Refused)
}

func TestPutInvalidItems(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	dir := t.TempDir()
	mod := func(id string, f func(*storage.Copy)) storage.Copy {
		c := testCopy(id, dir)
		f(&c)
		return c
	}
	put := storage.Put{
		Locations: []storage.Location{testLocation(), {ID: "bad", Kind: "s3", Bucket: "example-archive", Access: storage.AccessKey}},
		Copies: []storage.Copy{
			mod("ok", func(*storage.Copy) {}),
			mod("both", func(c *storage.Copy) {
				c.Direction, c.Deletions, c.Conflicts = storage.BothWays, "", storage.ConflictNewer
			}),
			mod("direction", func(c *storage.Copy) { c.Direction = "sideways" }),
			mod("interval", func(c *storage.Copy) { c.IntervalS = 5 }),
			mod("window", func(c *storage.Copy) { c.WindowFrom = "20:00" }),
			mod("window-bad", func(c *storage.Copy) { c.WindowFrom, c.WindowTo = "25:00", "06:00" }),
			mod("location", func(c *storage.Copy) { c.LocationID = "nope" }),
			mod("kind", func(c *storage.Copy) { c.LocationID = "bad" }),
			mod("prefix", func(c *storage.Copy) { c.Prefix = "../x/" }),
			mod("skip", func(c *storage.Copy) { c.Skip = []string{"[x"} }),
			mod("pct", func(c *storage.Copy) { c.MaxDeletePct = 101 }),
			mod("../id", func(*storage.Copy) {}),
			mod("ok", func(*storage.Copy) {}), // twice
		},
		Drives: []storage.Drive{{ID: "drive1", LocationID: "loc1", Mount: filepath.Join(dir, "mnt")}},
	}
	reply := tm.Put(put)
	require.Len(t, reply.Items, len(put.Copies)+1)
	assert.True(t, reply.Items[0].OK)
	assert.True(t, reply.Items[1].OK)
	for _, a := range reply.Items[2:len(put.Copies)] {
		assert.False(t, a.OK, a.ID)
		assert.Equal(t, RefusedInvalid, a.Refused, a.ID)
	}
	d := reply.Items[len(reply.Items)-1]
	assert.Equal(t, RefusedUnsupported, d.Refused, "no procy: no cloud drives")
	assert.Contains(t, d.Message, "procy")

	// refused items are reported with their reason
	tm.Connected(tm.conn, storage.Version)
	rep := tm.Report()
	assert.Equal(t, []string{"copy"}, rep.Features)
	refused := 0
	for _, c := range rep.Copies {
		if c.State == storage.StateRefused {
			refused++
			assert.NotEmpty(t, c.Message)
		}
	}
	assert.Equal(t, len(put.Copies)-2, refused)
	require.Len(t, rep.Drives, 1)
	assert.Equal(t, storage.DriveNotMounted, rep.Drives[0].State)
}

// Nothing runs before the server says it has storage, and everything stops with a server without it.
func TestWorkOnlyWithStorageServer(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	put := storage.Put{Locations: []storage.Location{testLocation()}, Copies: []storage.Copy{testCopy("c1", t.TempDir())}}
	put.Locations[0].Access = storage.AccessDevice
	assert.True(t, accepts(tm.Put(put))["c1"].OK)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, 0, tm.engines.n())
	assert.Equal(t, 0, tm.conn.count(storage.StatusRequest), "no status to a server without storage")

	tm.Connected(tm.conn, storage.Version)
	require.Eventually(t, func() bool { e := tm.engines.last(); return e != nil && runs(e) == 1 }, 5*time.Second, 5*time.Millisecond)

	tm.Connected(tm.conn, 0)
	require.Eventually(t, func() bool { return tm.engines.last().isClosed() }, 5*time.Second, 5*time.Millisecond)
}

func runs(e *fakeEngine) int { r, _ := e.count(); return r }

func (e *fakeEngine) isClosed() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.closed
}
