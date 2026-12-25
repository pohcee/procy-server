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

	// a plain disconnect changes nothing
	tm.Disconnected(tm.conn)
	time.Sleep(20 * time.Millisecond)
	assert.False(t, tm.engines.last().isClosed())

	// a server without storage (an older node) stops the copy, but nothing is removed
	require.NoError(t, os.MkdirAll(tm.copyDir("c1"), 0o700)) // the fake engine makes no index
	tm.Connected(tm.conn, 0)
	eventually(t, func() bool { return tm.engines.last().isClosed() })
	assert.NoFileExists(t, tm.copyDir("c1")+"/"+removedMarker)
	assert.DirExists(t, tm.copyDir("c1"), "the index stays")
	// a server with storage again: the copy waits for its put
	tm.Connected(tm.conn, storage.Version)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, 1, tm.engines.n())
	assert.True(t, accepts(tm.Put(put))["c1"].OK)
	eventually(t, func() bool { return tm.engines.n() == 2 && runs(tm.engines.last()) == 1 })
}

// A put_storage that comes before put_capabilities keeps its secrets for when work starts.
func TestPutBeforeCapabilitiesKeepsSecrets(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	put := storage.Put{Locations: []storage.Location{testLocation()}, Copies: []storage.Copy{testCopy("c1", t.TempDir())}}
	key := storage.TokenKey("loc1", true)
	tm.Put(sealedPut(t, tm, put, storage.Secrets{Tokens: map[string]storage.Token{
		key: {AccessToken: "tok", Expires: tm.clock.Now().Add(time.Hour)}}}))
	tm.Connected(tm.conn, storage.Version)
	_, ok := tm.secrets.token(key)
	assert.True(t, ok)
	waitEngine(t, tm)
	assert.Empty(t, tm.conn.reasons())
}

func TestPutDataDirAndProtected(t *testing.T) {
	base := t.TempDir()
	dataDir := filepath.Join(base, "rport")
	require.NoError(t, os.MkdirAll(dataDir, 0o700))
	protected := filepath.Join(base, "system")
	require.NoError(t, os.MkdirAll(filepath.Join(protected, "sub"), 0o755))
	r := newRules(clientconfig.StorageConfig{}, dataDir, []string{protected, filepath.Join(base, "lib*")})
	assert.ErrorIs(t, r.folder(base, false), errNotAllowed, "a folder holding data_dir")
	assert.ErrorIs(t, r.folder(dataDir, false), errNotAllowed)
	assert.NoError(t, r.folder(protected, false), "reading a protected folder is allowed")
	assert.ErrorIs(t, r.folder(filepath.Join(protected, "sub"), true), errNotAllowed)
	assert.ErrorIs(t, r.folder(filepath.Join(base, "lib64", "x"), true), errNotAllowed)
	other := t.TempDir()
	assert.NoError(t, r.folder(other, true))
	sys := newRules(clientconfig.StorageConfig{}, dataDir, nil)
	assert.ErrorIs(t, sys.folder(filepath.VolumeName(base)+string(filepath.Separator), true), errNotAllowed, "a disk's root")
	holder := newRules(clientconfig.StorageConfig{}, filepath.Join(other, "dd"), []string{protected})
	assert.ErrorIs(t, holder.folder(base, true), errNotAllowed, "a folder holding a protected one")
}

// A folder that becomes a link after it was accepted is refused at the next run.
func TestSourceCheckedBeforeEveryRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges")
	}
	allowed := t.TempDir()
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true, AllowedPaths: []string{allowed}}, nil)
	tm.Connected(tm.conn, storage.Version)
	src := filepath.Join(allowed, "later")
	c := testCopy("c1", src)
	assert.True(t, accepts(tm.Put(devicePut(c)))["c1"].OK)
	e := waitEngine(t, tm)
	eventually(t, func() bool { return runs(e) == 1 })
	require.NoError(t, os.Symlink(t.TempDir(), src))
	eventually(t, func() bool { return tm.clock.waiting(5*time.Minute) == 1 })
	tm.clock.Advance(5 * time.Minute) // the next run, without a new put_storage
	eventually(t, func() bool { return copyStatus(tm, "c1").State == storage.StateError })
	assert.Contains(t, copyStatus(tm, "c1").Message, "allowed_paths")
	assert.Equal(t, 1, runs(e))
}

// A copy removed and added again at once doesn't open its index twice: the new one waits for the old one.
func TestCopyReAddedWaitsForOld(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	block := make(chan struct{})
	tm.engines.make = func(e *fakeEngine) { e.block = block }
	tm.Connected(tm.conn, storage.Version)
	c := testCopy("c1", t.TempDir())
	tm.Put(devicePut(c))
	first := waitEngine(t, tm)
	eventually(t, func() bool { return runs(first) == 1 })
	tm.Put(devicePut())
	tm.Put(devicePut(c))
	eventually(t, func() bool { return tm.engines.n() == 2 })
	assert.True(t, first.isClosed(), "the old engine is closed before the new one is made")
	close(block)
}

func runs(e *fakeEngine) int { r, _ := e.count(); return r }

func (e *fakeEngine) isClosed() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.closed
}

func TestSystemFoldersAreWriteProtected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix folders")
	}
	r := newRules(clientconfig.StorageConfig{}, t.TempDir(), nil)
	for _, p := range []string{"/etc", "/etc/rport", "/usr/local/data", "/boot", "/root/x", "/var/spool/cron", "/var",
		"/var/lib/rport/x", "/lib64"} {
		assert.ErrorIs(t, r.folder(p, true), errNotAllowed, p)
	}
	assert.NoError(t, r.folder("/etc", false), "reading is allowed")
	assert.NoError(t, r.folder(t.TempDir(), true))
}

func TestSystemProtectedList(t *testing.T) {
	env := map[string]string{"SystemRoot": `C:\Windows`, "ProgramFiles": `C:\Program Files`,
		"ProgramFiles(x86)": `C:\Program Files (x86)`, "ProgramData": `C:\ProgramData`}
	assert.Equal(t, []string{`C:\Windows`, `C:\Program Files`, `C:\Program Files (x86)`,
		`C:\ProgramData\Microsoft\Windows\Start Menu`, `D:\Tools\rport`},
		systemProtected("windows", func(k string) string { return env[k] }, `D:\Tools\rport\rport.exe`))
	assert.Contains(t, systemProtected("windows", func(string) string { return "" }, `C:\rport.exe`), `C:\`)
	assert.Contains(t, systemProtected("linux", os.Getenv, "/usr/bin/rport"), "/var/lib/rport")
	assert.NotContains(t, systemProtected("linux", os.Getenv, "/opt/rport/rport"), "/opt/rport")
}

func TestConfigFileIsProtected(t *testing.T) {
	base := t.TempDir()
	conf := filepath.Join(base, "conf", "rport.conf")
	require.NoError(t, os.MkdirAll(filepath.Dir(conf), 0o700))
	require.NoError(t, os.WriteFile(conf, []byte("#"), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(base, "conf", "sub"), 0o700))
	r := newRules(clientconfig.StorageConfig{}, filepath.Join(t.TempDir(), "data"), nil).withConfigFile(conf)
	assert.ErrorIs(t, r.folder(base, false), errNotAllowed, "a source that holds the configuration file")
	assert.ErrorIs(t, r.folder(filepath.Dir(conf), false), errNotAllowed)
	assert.NoError(t, r.folder(filepath.Join(base, "conf", "sub"), false), "a folder beside it may be read")
	assert.ErrorIs(t, r.folder(filepath.Join(base, "conf", "sub"), true), errNotAllowed, "but not written")
	assert.NoError(t, r.folder(filepath.Join(base, "other"), true))
}

func TestNoFileReception(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	tm.rules.noReceive = true
	up := testCopy("up", t.TempDir())
	down := testCopy("down", t.TempDir())
	down.Direction = storage.Download
	both := testCopy("both", t.TempDir())
	both.Direction, both.Deletions = storage.BothWays, ""
	put := storage.Put{Locations: []storage.Location{testLocation()}, Copies: []storage.Copy{up, down, both},
		Drives: []storage.Drive{
			{ID: "ro", LocationID: "loc1", Mount: filepath.Join(t.TempDir(), "ro"), ReadOnly: true},
			{ID: "rw", LocationID: "loc1", Mount: filepath.Join(t.TempDir(), "rw")},
		}}
	a := accepts(tm.Put(put))
	assert.True(t, a["up"].OK)
	for _, id := range []string{"down", "both", "rw"} {
		assert.Equal(t, RefusedConfig, a[id].Refused, id)
		assert.Contains(t, a[id].Message, "[file-reception] enabled = false", id)
	}
	assert.NotEqual(t, RefusedConfig, a["ro"].Refused, "a read-only drive isn't refused for this")
}

// A disk that doesn't answer doesn't hold up put_storage: the item is taken and marked, and puts keep their order.
func TestPutWithAFolderThatHangs(t *testing.T) {
	old := folderCheckTimeout
	folderCheckTimeout = 100 * time.Millisecond
	t.Cleanup(func() { folderCheckTimeout = old })
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	hung := filepath.Join(t.TempDir(), "hung")
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	tm.rules.checks.hook = func(p string) {
		if p == hung {
			<-release
		}
	}
	tm.Connected(tm.conn, storage.Version)
	c := testCopy("c1", hung)

	start := time.Now()
	seq1 := tm.NextPutSeq()
	seq2 := tm.NextPutSeq()
	reply2 := tm.PutSeq(seq2, tm.conn, devicePut(testCopy("c2", t.TempDir()))) // the newer put, checked first
	assert.True(t, accepts(reply2)["c2"].OK)
	reply1 := tm.PutSeq(seq1, tm.conn, devicePut(c)) // the older one, ending after it
	assert.Less(t, time.Since(start), 2*time.Second)
	a := accepts(reply1)["c1"]
	assert.True(t, a.OK, "taken: the folder is checked again before it runs")
	tm.mu.Lock()
	ids := []string{}
	for _, c := range tm.put.Copies {
		ids = append(ids, c.ID)
	}
	tm.mu.Unlock()
	assert.Equal(t, []string{"c2"}, ids, "the older put doesn't replace the newer one")

	reply3 := tm.Put(devicePut(c))
	assert.True(t, accepts(reply3)["c1"].OK)
	eventually(t, func() bool {
		s := copyStatus(tm, "c1")
		return s.State == storage.StateError && s.Message == "can't check the folder (the disk or share doesn't answer)"
	})
	tm.engines.mu.Lock()
	for _, e := range tm.engines.all {
		assert.NotEqual(t, "c1", e.spec.Copy.ID, "it doesn't run before its folder is checked")
	}
	tm.engines.mu.Unlock()
}

// A put from an older connection that ends after a server without storage stopped everything doesn't resume work;
// a put that comes on a new connection before its capabilities does, once they say storage.
func TestSuspendedResumesOnlyWithAPutOfTheConnection(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	a, b, c := &fakeConn{}, &fakeConn{}, &fakeConn{}
	tm.Connected(a, storage.Version)
	put := devicePut(testCopy("c1", t.TempDir()))
	tm.Put(put)
	eventually(t, func() bool { e := tm.engines.last(); return e != nil && runs(e) == 1 })

	seq := tm.NextPutSeq() // a put of a, still being checked
	tm.Connected(b, 0)
	eventually(t, func() bool { return tm.engines.last().isClosed() })
	tm.PutSeq(seq, a, put) // ends late
	tm.Connected(c, storage.Version)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, 1, tm.engines.n(), "nothing runs before c's own put")

	tm.Connected(b, 0)
	tm.PutSeq(tm.NextPutSeq(), c, put) // c's put, before c's capabilities
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, 1, tm.engines.n())
	tm.Connected(c, storage.Version)
	eventually(t, func() bool { return tm.engines.n() == 2 && runs(tm.engines.last()) == 1 })
}
