package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/storage"
)

const fakeCaps = `{"version":1,"procy":"1.15.0","features":["drive"]}`

// helperLog is what the fake procy got: lines of every start.
func helperLog(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func countLines(lines []string, prefix string) int {
	n := 0
	for _, l := range lines {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

func testDrive(t *testing.T) storage.Drive {
	return storage.Drive{ID: "drive1", LocationID: "loc1", Prefix: "shared/", Mount: filepath.Join(t.TempDir(), "mnt"),
		AllUsers: true, CacheMaxMB: 10240, CacheMinFreeMB: 1024, CacheAgeH: 168, SaveAfterS: 5, FreshS: 60}
}

func TestDriveHelperSupervised(t *testing.T) {
	procy := fakeHelper(t)
	logPath := filepath.Join(t.TempDir(), "helper.log")
	t.Setenv("FAKE_CAPS", fakeCaps)
	t.Setenv("FAKE_LOG", logPath)
	t.Setenv("FAKE_MODE", "")
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, []string{filepath.Join(t.TempDir(), "absent"), procy})
	tm.Connected(tm.conn, storage.Version)
	h := tm.helper()
	require.True(t, h.usable(), h.why())
	assert.Equal(t, procy, h.Path)

	d := testDrive(t)
	key := storage.TokenKey("loc1", true)
	put := sealedPut(t, tm, storage.Put{Locations: []storage.Location{testLocation()}, Drives: []storage.Drive{d}},
		storage.Secrets{Tokens: map[string]storage.Token{key: {AccessToken: "tok-1", Expires: tm.clock.Now().Add(time.Hour)}}})
	assert.True(t, accepts(tm.Put(put))["drive1"].OK)

	eventually(t, func() bool {
		r := tm.Report()
		return len(r.Drives) == 1 && r.Drives[0].State == storage.DriveMounted
	})
	rep := tm.Report()
	assert.Equal(t, []string{"copy", "drive"}, rep.Features)
	assert.Equal(t, "1.15.0", rep.Procy)
	assert.EqualValues(t, 7, rep.Drives[0].CacheBytes)
	assert.Equal(t, "drive1", rep.Drives[0].ID)

	eventually(t, func() bool { return countLines(helperLog(t, logPath), `{"type":"token"`) == 1 })
	lines := helperLog(t, logPath)
	assert.Equal(t, "start", lines[0])
	var cfg storage.HelperMessage
	require.NoError(t, json.Unmarshal([]byte(lines[1]), &cfg))
	assert.Equal(t, storage.HelperConfig, cfg.Type)
	assert.Equal(t, d, *cfg.Drive)
	assert.Equal(t, testLocation(), *cfg.Location)
	assert.Equal(t, filepath.Join(tm.dataDir, "storage", "drives", "drive1"), cfg.CacheDir)
	assert.DirExists(t, cfg.CacheDir)
	assert.Contains(t, lines[2], `"access_token":"tok-1"`)

	// a new token is passed on; the same settings aren't sent again
	put = sealedPut(t, tm, storage.Put{Locations: []storage.Location{testLocation()}, Drives: []storage.Drive{d}},
		storage.Secrets{Tokens: map[string]storage.Token{key: {AccessToken: "tok-2", Expires: tm.clock.Now().Add(2 * time.Hour)}}})
	tm.Put(put)
	eventually(t, func() bool { return countLines(helperLog(t, logPath), `{"type":"token"`) == 2 })
	assert.Equal(t, 1, countLines(helperLog(t, logPath), `{"type":"config"`))

	// changed settings are sent
	d.FreshS = 30
	put.Drives = []storage.Drive{d}
	tm.Put(put)
	eventually(t, func() bool { return countLines(helperLog(t, logPath), `{"type":"config"`) == 2 })

	// removed: stop with 600 s, the helper uploads and exits 0, and its cache goes
	tm.Put(storage.Put{})
	eventually(t, func() bool { return countLines(helperLog(t, logPath), "stopped") == 1 })
	assert.Contains(t, strings.Join(helperLog(t, logPath), "\n"), `{"type":"stop","deadline_s":600}`)
	eventually(t, func() bool { _, err := os.Stat(cfg.CacheDir); return os.IsNotExist(err) })
	assert.Empty(t, tm.Report().Drives)
}

func TestDriveHelperRestartBackoff(t *testing.T) {
	procy := fakeHelper(t)
	logPath := filepath.Join(t.TempDir(), "helper.log")
	t.Setenv("FAKE_CAPS", fakeCaps)
	t.Setenv("FAKE_LOG", logPath)
	t.Setenv("FAKE_MODE", "crash")
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, []string{procy})
	tm.Connected(tm.conn, storage.Version)
	d := testDrive(t)
	put := storage.Put{Locations: []storage.Location{testLocation()}, Drives: []storage.Drive{d}}
	put.Locations[0].Access = storage.AccessDevice
	tm.Put(put)

	starts := func() int { return countLines(helperLog(t, logPath), "start") }
	again := func(d string) bool { return strings.Contains(tm.log(), "starting it again in "+d) }
	eventually(t, func() bool { return starts() == 1 && again("1s") })
	st := tm.Report().Drives[0]
	assert.Equal(t, storage.DriveNotMounted, st.State)
	assert.Contains(t, st.Message, "procy stopped")

	tm.clock.Advance(time.Second)
	eventually(t, func() bool { return starts() == 2 && again("2s") })
	tm.clock.Advance(time.Second)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, 2, starts(), "the second wait is 2 s")
	tm.clock.Advance(time.Second)
	eventually(t, func() bool { return starts() == 3 && again("4s") })

	// the device access config has no token, and the credentials path
	var cfg storage.HelperMessage
	require.NoError(t, json.Unmarshal([]byte(helperLog(t, logPath)[1]), &cfg))
	assert.Equal(t, storage.AccessDevice, cfg.Location.Access)
	assert.Zero(t, countLines(helperLog(t, logPath), `{"type":"token"`))

	// removed while waiting: procy starts at once to upload what waits; this one crashes, so the cache stays
	tm.Put(storage.Put{})
	eventually(t, func() bool { return starts() == 4 })
	eventually(t, func() bool { return strings.Contains(tm.log(), "stays") })
	assert.DirExists(t, filepath.Join(tm.dataDir, "storage", "drives", "drive1"))
}

func TestHelperCapabilities(t *testing.T) {
	procy := fakeHelper(t)
	t.Setenv("FAKE_CAPS", `{"version":1,"procy":"1.15.0","features":[]}`)
	h := findHelper(t.Context(), []string{procy})
	require.NoError(t, h.Err)
	assert.False(t, h.usable())
	assert.Contains(t, h.why(), "can't make cloud drives on this computer")

	t.Setenv("FAKE_CAPS", `not json`)
	h = findHelper(t.Context(), []string{procy})
	assert.ErrorContains(t, h.Err, "too old")

	t.Setenv("FAKE_CAPS", `{"version":0,"procy":"1.0.0","features":["drive"]}`)
	h = findHelper(t.Context(), []string{procy})
	assert.False(t, h.usable())
	assert.Contains(t, h.why(), "too old")

	h = findHelper(t.Context(), []string{filepath.Join(t.TempDir(), "procy")})
	assert.ErrorContains(t, h.Err, "isn't next to rport")
}

// A client that stops sends stop, waits briefly, and leaves no helper behind.
func TestDriveHelperStoppedWithClient(t *testing.T) {
	procy := fakeHelper(t)
	logPath := filepath.Join(t.TempDir(), "helper.log")
	t.Setenv("FAKE_CAPS", fakeCaps)
	t.Setenv("FAKE_LOG", logPath)
	t.Setenv("FAKE_MODE", "")
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, []string{procy})
	tm.Connected(tm.conn, storage.Version)
	put := storage.Put{Locations: []storage.Location{testLocation()}, Drives: []storage.Drive{testDrive(t)}}
	put.Locations[0].Access = storage.AccessDevice
	tm.Put(put)
	eventually(t, func() bool { r := tm.Report(); return len(r.Drives) == 1 && r.Drives[0].State == storage.DriveMounted })
	done := make(chan struct{})
	go func() { tm.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Close didn't end")
	}
	assert.Contains(t, strings.Join(helperLog(t, logPath), "\n"), `{"type":"stop","deadline_s":1}`)
	assert.DirExists(t, filepath.Join(tm.dataDir, "storage", "drives", "drive1"), "the cache stays")
}

// A procy that doesn't read its input doesn't hold up the client's stop: it is killed.
func TestDriveHelperDeafKilledAtStop(t *testing.T) {
	procy := fakeHelper(t)
	logPath := filepath.Join(t.TempDir(), "helper.log")
	t.Setenv("FAKE_CAPS", fakeCaps)
	t.Setenv("FAKE_LOG", logPath)
	t.Setenv("FAKE_MODE", "deaf")
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, []string{procy})
	tm.Connected(tm.conn, storage.Version)
	put := storage.Put{Locations: []storage.Location{testLocation()}, Drives: []storage.Drive{testDrive(t)}}
	put.Locations[0].Access = storage.AccessDevice
	tm.Put(put)
	eventually(t, func() bool { return countLines(helperLog(t, logPath), "start") == 1 })
	// fill its input: the messages are dropped, never block
	d := put.Drives[0]
	for i := range 200 {
		d.FreshS = i + 1
		put.Drives = []storage.Drive{d}
		tm.Put(put)
	}
	done := make(chan struct{})
	go func() { tm.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("Close didn't end")
	}
}

// A server without storage stops cloud drives like a removal (they upload what waits), but their caches stay.
func TestDriveSuspendedKeepsCache(t *testing.T) {
	procy := fakeHelper(t)
	logPath := filepath.Join(t.TempDir(), "helper.log")
	t.Setenv("FAKE_CAPS", fakeCaps)
	t.Setenv("FAKE_LOG", logPath)
	t.Setenv("FAKE_MODE", "")
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, []string{procy})
	tm.Connected(tm.conn, storage.Version)
	put := storage.Put{Locations: []storage.Location{testLocation()}, Drives: []storage.Drive{testDrive(t)}}
	put.Locations[0].Access = storage.AccessDevice
	tm.Put(put)
	eventually(t, func() bool { r := tm.Report(); return len(r.Drives) == 1 && r.Drives[0].State == storage.DriveMounted })
	tm.Connected(tm.conn, 0)
	eventually(t, func() bool { return countLines(helperLog(t, logPath), "stopped") == 1 })
	assert.Contains(t, strings.Join(helperLog(t, logPath), "\n"), `{"type":"stop","deadline_s":600}`)
	cache := filepath.Join(tm.dataDir, "storage", "drives", "drive1")
	time.Sleep(50 * time.Millisecond)
	assert.DirExists(t, cache, "the cache stays")
	tm.Connected(tm.conn, storage.Version)
	tm.Put(put)
	eventually(t, func() bool { return countLines(helperLog(t, logPath), "start") == 2 })
	eventually(t, func() bool { r := tm.Report(); return len(r.Drives) == 1 && r.Drives[0].State == storage.DriveMounted })
}
