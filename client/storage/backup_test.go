package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	storagecopy "github.com/pohcee/procy-server/client/storage/copy"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

func testBackup(id, path string) storage.Copy {
	c := testCopy(id, path)
	c.IntervalS, c.MaxDeletePct, c.Skip = 0, 0, nil
	c.Backup = &storage.Backup{Pattern: "*", SettleS: 600}
	return c
}

func TestBackupChecks(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	dir := t.TempDir()
	cases := []struct {
		name string
		ok   bool
		f    func(c *storage.Copy)
	}{
		{"plain", true, func(*storage.Copy) {}},
		{"4 parts", true, func(c *storage.Copy) { c.Backup.Pattern = "a/*/[0-9]*/nightly_?" }},
		{"settle a day", true, func(c *storage.Copy) { c.Backup.SettleS = 86400 }},
		{"no deletions given", true, func(c *storage.Copy) { c.Deletions = "" }},
		{"an interval", true, func(c *storage.Copy) { c.IntervalS = 3600 }},
		{"5 parts", false, func(c *storage.Copy) { c.Backup.Pattern = "a/b/c/d/e" }},
		{"dot dot", false, func(c *storage.Copy) { c.Backup.Pattern = "../*" }},
		{"dot", false, func(c *storage.Copy) { c.Backup.Pattern = "./*" }},
		{"empty part", false, func(c *storage.Copy) { c.Backup.Pattern = "a//b" }},
		{"absolute", false, func(c *storage.Copy) { c.Backup.Pattern = "/a" }},
		{"empty", false, func(c *storage.Copy) { c.Backup.Pattern = "" }},
		{"bad glob", false, func(c *storage.Copy) { c.Backup.Pattern = "[a" }},
		{"settle short", false, func(c *storage.Copy) { c.Backup.SettleS = 59 }},
		{"settle long", false, func(c *storage.Copy) { c.Backup.SettleS = 86401 }},
		{"download", false, func(c *storage.Copy) { c.Direction = storage.Download }},
		{"mirror", false, func(c *storage.Copy) { c.Deletions = storage.DeletionsMirror }},
		{"share", false, func(c *storage.Copy) {
			c.SourceKind, c.SourcePath, c.Share = storage.SourceShare, "", &storage.Share{Share: "s", Username: "u"}
		}},
		{"relative folder", false, func(c *storage.Copy) { c.SourcePath = "exports" }},
	}
	put := devicePut()
	for i, tc := range cases {
		c := testBackup(fmt.Sprintf("b%d", i), dir)
		tc.f(&c)
		put.Copies = append(put.Copies, c)
	}
	got := accepts(tm.Put(put))
	for i, tc := range cases {
		a := got[fmt.Sprintf("b%d", i)]
		assert.Equal(t, tc.ok, a.OK, "%s: %+v", tc.name, a)
		if !tc.ok {
			assert.Equal(t, RefusedInvalid, a.Refused, tc.name)
		}
	}
}

// The folder rules of copies hold for backups.
func TestBackupAllowedPaths(t *testing.T) {
	allowed, other := t.TempDir(), t.TempDir()
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true, AllowedPaths: []string{allowed}}, nil)
	got := accepts(tm.Put(devicePut(testBackup("in", allowed), testBackup("out", other))))
	assert.True(t, got["in"].OK)
	assert.Equal(t, RefusedConfig, got["out"].Refused)
}

// A backup's engine runs only for a new RunRequested (it decides itself whether a run is to do or go on with, so it
// is also called at start and after a pause), never by an interval; when it says to wait, it is run again then.
func TestBackupSchedule(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	tm.Connected(tm.conn, storage.Version)
	c := testBackup("b1", t.TempDir())
	tm.Put(devicePut(c))
	e := waitEngine(t, tm)
	eventually(t, func() bool { return runs(e) == 1 })
	for range 3 {
		tm.clock.Advance(25 * time.Hour)
		time.Sleep(10 * time.Millisecond)
	}
	assert.Equal(t, 1, runs(e), "no interval")
	assert.True(t, copyStatus(tm, "b1").NextRun.IsZero())

	e.mu.Lock()
	e.err = &storagecopy.BackupWait{After: 2 * time.Minute, Reason: "waiting until set1 is finished"}
	e.mu.Unlock()
	c.RunRequested = tm.clock.Now()
	tm.Put(devicePut(c))
	eventually(t, func() bool { return runs(e) == 2 })
	eventually(t, func() bool { return tm.clock.waiting(2*time.Minute) == 1 })
	assert.Equal(t, tm.clock.Now().Add(2*time.Minute), copyStatus(tm, "b1").NextRun)
	assert.NotEqual(t, storage.StateError, copyStatus(tm, "b1").State)
	e.mu.Lock()
	e.err = nil
	e.mu.Unlock()
	tm.clock.Advance(2 * time.Minute)
	eventually(t, func() bool { return runs(e) == 3 })
	tm.clock.Advance(25 * time.Hour)
	time.Sleep(10 * time.Millisecond)
	assert.Equal(t, 3, runs(e))

	// the same put again: nothing
	tm.Put(devicePut(c))
	time.Sleep(10 * time.Millisecond)
	assert.Equal(t, 3, runs(e))

	// another failure: tried again after BackupRetry
	e.mu.Lock()
	e.err = errors.New("index can't be written")
	e.mu.Unlock()
	c.RunRequested = tm.clock.Now()
	tm.Put(devicePut(c))
	eventually(t, func() bool { return runs(e) == 4 })
	eventually(t, func() bool { return tm.clock.waiting(storagecopy.BackupRetry) == 1 })
	e.mu.Lock()
	e.err = nil
	e.mu.Unlock()

	// paused: the run under way stops; resumed: the engine is run again
	block := make(chan struct{})
	e.mu.Lock()
	e.block = block
	e.mu.Unlock()
	tm.clock.Advance(storagecopy.BackupRetry)
	eventually(t, func() bool { return runs(e) == 5 && tm.active() })
	c.Paused = true
	tm.Put(devicePut(c))
	eventually(t, func() bool { return !tm.active() && copyStatus(tm, "b1").State == storage.StatePaused })
	close(block)
	c.Paused = false
	tm.Put(devicePut(c))
	eventually(t, func() bool { return runs(e) == 6 })
	assert.Equal(t, 1, tm.engines.n())
}

// A copy without Backup, and its status, are encoded as before: servers that don't know backups see no change.
func TestBackupOldEncodingUnchanged(t *testing.T) {
	b, err := json.Marshal(testCopy("c1", "/srv/exports"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"c1","location_id":"loc1","prefix":"web-01/exports/","source_kind":"folder",
		"source_path":"/srv/exports","direction":"upload","deletions":"keep","interval_s":300,"skip":["~$*","*.tmp"],
		"max_delete_pct":25}`, string(b))
	assert.Equal(t, `{"id":"c1","location_id":"loc1","prefix":"web-01/exports/","source_kind":"folder",`+
		`"source_path":"/srv/exports","direction":"upload","deletions":"keep","interval_s":300,"skip":["~$*","*.tmp"],`+
		`"max_delete_pct":25}`, string(b))
	b, err = json.Marshal(storage.CopyStatus{ID: "c1", State: storage.StateUpToDate})
	require.NoError(t, err)
	assert.Equal(t, `{"id":"c1","state":"up_to_date","files":0,"bytes":0,"uploaded_bytes":0,"downloaded_bytes":0}`, string(b))
}

// The manager with the real engine and an add-only token, against a fake GCS: the newest set is uploaded once it is
// finished, the run is reported, and both survive a restart of the client.
func TestBackupWithFakeGCS(t *testing.T) {
	fake := gcstest.New(t)
	tok := fake.ScopedToken(gcs.Rule{Prefix: "procy/", Write: true, AddOnly: true})
	src := t.TempDir()
	dataDir := t.TempDir()
	k, err := LoadOrCreateKey(dataDir)
	require.NoError(t, err)
	l, _ := testLog(t)
	clock := newFakeClock()
	write := func(p, content string) {
		full := filepath.Join(src, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o600))
		mt := clock.Now().Add(-time.Hour)
		require.NoError(t, os.Chtimes(full, mt, mt))
	}
	write("2026-12-24/a", "old")
	clock.Advance(time.Minute)
	write("2026-12-25/a", "new a")
	write("2026-12-25/b", "new b")

	loc := storage.Location{ID: "loc1", Kind: "gcs", Bucket: fake.Bucket, Prefix: "procy/", Access: storage.AccessKey}
	c := testBackup("b1", src)
	c.Prefix = "web-01/nightly/"
	start := func() *Manager {
		m := NewManager(Options{Config: clientconfig.StorageConfig{Enabled: true}, DataDir: dataDir, Key: k, Logger: l,
			Clock: clock, HelperCandidates: []string{}, Endpoint: fake.URL})
		m.Start()
		conn := &fakeConn{}
		m.Connected(conn, storage.Version)
		sealed, err := Seal(k.Public(), storage.Secrets{Tokens: map[string]storage.Token{
			storage.TokenKey("loc1", true): {AccessToken: tok, Expires: clock.Now().Add(24 * time.Hour)}}})
		require.NoError(t, err)
		require.True(t, m.Put(storage.Put{Locations: []storage.Location{loc}, Copies: []storage.Copy{c}, Sealed: sealed}).Items[0].OK)
		return m
	}
	status := func(m *Manager) storage.CopyStatus {
		s := m.Report().Copies
		require.Len(t, s, 1)
		return s[0]
	}
	m := start()
	time.Sleep(20 * time.Millisecond)
	assert.Nil(t, status(m).Backup, "not asked")

	c.RunRequested = clock.Now()
	m.Close()
	m = start() // a put with the request, after a restart
	eventually(t, func() bool { b := status(m).Backup; return b != nil && b.Set == "2026-12-25" })
	assert.Equal(t, storage.BackupRunning, status(m).Backup.State)
	m.Close() // a restart while it waits for the set
	m = start()
	for range 12 {
		clock.Advance(time.Minute)
		time.Sleep(5 * time.Millisecond)
	}
	eventually(t, func() bool {
		clock.Advance(time.Minute)
		b := status(m).Backup
		return b != nil && b.State == storage.BackupUploaded
	})
	b := *status(m).Backup
	assert.EqualValues(t, 2, b.Files)
	assert.EqualValues(t, 10, b.Bytes)
	assert.True(t, b.Requested.Equal(c.RunRequested))
	eventually(t, func() bool { return status(m).State == storage.StateUpToDate })
	names := fake.Names()
	assert.Equal(t, []string{"procy/web-01/nightly/2026-12-25/a", "procy/web-01/nightly/2026-12-25/b"}, names)

	m.Close()
	m = start()
	eventually(t, func() bool { b := status(m).Backup; return b != nil && b.State == storage.BackupUploaded })
	assert.EqualValues(t, 2, status(m).Backup.Files)
	m.Close()
	assert.Equal(t, names, fake.Names())
}
