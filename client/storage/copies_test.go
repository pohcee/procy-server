package storage

import (
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/client/storage/copy/source/smbsource"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/storage"
)

func devicePut(c ...storage.Copy) storage.Put {
	l := testLocation()
	l.Access = storage.AccessDevice
	return storage.Put{Locations: []storage.Location{l}, Copies: c}
}

func eventually(t *testing.T, f func() bool, msg ...any) {
	t.Helper()
	require.Eventually(t, f, 5*time.Second, 2*time.Millisecond, msg...)
}

func copyStatus(tm *testManager, id string) storage.CopyStatus {
	for _, c := range tm.Report().Copies {
		if c.ID == id {
			return c
		}
	}
	return storage.CopyStatus{}
}

func TestCopySchedule(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true, MaxParallel: 3}, nil)
	tm.Connected(tm.conn, storage.Version)
	c := testCopy("c1", t.TempDir())
	tm.Put(devicePut(c))

	// first run at once
	e := waitEngine(t, tm)
	eventually(t, func() bool { return runs(e) == 1 })
	assert.Equal(t, 3, e.spec.MaxParallel)
	assert.Nil(t, e.spec.Tokens, "device access: no Procy tokens")
	assert.Equal(t, c, e.spec.Copy)
	eventually(t, func() bool { return tm.clock.waiting(5*time.Minute) == 1 })
	s := copyStatus(tm, "c1")
	assert.Equal(t, storage.StateUpToDate, s.State)
	assert.Equal(t, tm.clock.Now().Add(5*time.Minute), s.NextRun)

	// then every interval after the run ended
	tm.clock.Advance(4 * time.Minute)
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, 1, runs(e))
	tm.clock.Advance(time.Minute)
	eventually(t, func() bool { return runs(e) == 2 })

	// Run now: once per new value
	c.RunRequested = tm.clock.Now()
	tm.Put(devicePut(c))
	eventually(t, func() bool { return runs(e) == 3 })
	tm.Put(devicePut(c))
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, 3, runs(e))

	// a schedule change keeps the engine; another change makes a new one
	c.IntervalS = 600
	tm.Put(devicePut(c))
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, 1, tm.engines.n())
	c.Direction, c.Deletions, c.Conflicts = storage.BothWays, "", storage.ConflictKeepBoth
	tm.Put(devicePut(c))
	eventually(t, func() bool { return tm.engines.n() == 2 && runs(tm.engines.last()) == 1 })
	assert.True(t, e.isClosed())
	e = tm.engines.last()

	// Continue: passed to the engine once, and a run follows
	c.ContinueRequested = tm.clock.Now()
	tm.Put(devicePut(c))
	eventually(t, func() bool { r, k := e.count(); return r == 2 && k == 1 })

	// paused: no runs, even when asked
	c.Paused = true
	c.RunRequested = tm.clock.Now().Add(time.Second)
	tm.Put(devicePut(c))
	eventually(t, func() bool { return copyStatus(tm, "c1").State == storage.StatePaused })
	tm.clock.Advance(time.Hour)
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, 2, runs(e))
	c.Paused = false
	tm.Put(devicePut(c))
	eventually(t, func() bool { return runs(e) == 3 }, "the Run now pressed while paused")

	// removed: stopped, its index folder kept with a mark
	require.NoError(t, osMkdir(tm.copyDir("c1")))
	tm.Put(devicePut())
	eventually(t, func() bool { return e.isClosed() })
	assert.FileExists(t, tm.copyDir("c1")+"/"+removedMarker)
	assert.Empty(t, tm.Report().Copies)
	tm.clock.Advance(KeepRemovedIndex + time.Hour)
	tm.cleanup() // the daily cleanup may run at the same time
	eventually(t, func() bool { _, err := os.Stat(tm.copyDir("c1")); return os.IsNotExist(err) })
}

func TestCopyErrorAndRunEndedByChange(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	block := make(chan struct{})
	tm.engines.make = func(e *fakeEngine) { e.block = block }
	tm.Connected(tm.conn, storage.Version)
	c := testCopy("c1", t.TempDir())
	tm.Put(devicePut(c))
	e := waitEngine(t, tm)
	eventually(t, func() bool { return tm.active() })
	assert.Equal(t, storage.StateCopying, copyStatus(tm, "c1").State)

	// a change of the source ends the run under way
	tm.engines.make = func(e *fakeEngine) { e.err = errors.New("bucket unreachable") }
	c.SourcePath = t.TempDir()
	tm.Put(devicePut(c))
	eventually(t, func() bool { return tm.engines.n() == 2 && runs(tm.engines.last()) == 1 })
	assert.True(t, e.isClosed())
	eventually(t, func() bool { return copyStatus(tm, "c1").State == storage.StateError })
	assert.Equal(t, "bucket unreachable", copyStatus(tm, "c1").Message)
	assert.Contains(t, tm.log(), "bucket unreachable")
	close(block)
}

func TestCopyWindow(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	tm.Connected(tm.conn, storage.Version)
	// the clock is at 12:00 local: a window of 20:00–06:00 is closed
	c := testCopy("c1", t.TempDir())
	c.WindowFrom, c.WindowTo = "20:00", "06:00"
	tm.Put(devicePut(c))
	eventually(t, func() bool { return tm.clock.waiting(8*time.Hour) == 1 })
	assert.Equal(t, 0, tm.engines.n())
	s := copyStatus(tm, "c1")
	assert.Equal(t, storage.StateWaiting, s.State)
	assert.Equal(t, 20, s.NextRun.Hour())
	tm.clock.Advance(8 * time.Hour)
	e := waitEngine(t, tm)
	eventually(t, func() bool { return runs(e) == 1 })
}

func TestInWindow(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 25, h, m, 0, 0, time.Local) }
	c := storage.Copy{WindowFrom: "08:00", WindowTo: "18:00"}
	open, next := inWindow(c, at(7, 59))
	assert.False(t, open)
	assert.Equal(t, at(8, 0), next)
	open, closes := inWindow(c, at(12, 0))
	assert.True(t, open)
	assert.Equal(t, at(18, 0), closes)
	open, next = inWindow(c, at(18, 0))
	assert.False(t, open)
	assert.Equal(t, at(8, 0).AddDate(0, 0, 1), next)

	c = storage.Copy{WindowFrom: "20:00", WindowTo: "06:00"}
	open, closes = inWindow(c, at(23, 0))
	assert.True(t, open)
	assert.Equal(t, at(6, 0).AddDate(0, 0, 1), closes)
	open, closes = inWindow(c, at(2, 0))
	assert.True(t, open)
	assert.Equal(t, at(6, 0), closes)
	open, next = inWindow(c, at(6, 0))
	assert.False(t, open)
	assert.Equal(t, at(20, 0), next)

	open, _ = inWindow(storage.Copy{}, at(3, 0))
	assert.True(t, open)
}

func TestShareCopyWaitsForPassword(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	tm.Connected(tm.conn, storage.Version)
	c := testCopy("c1", "")
	c.SourceKind, c.SourcePath = storage.SourceShare, "daily"
	c.Share = &storage.Share{Host: "nas01", Share: "exports", Username: "backup"}
	put := devicePut(c)
	assert.True(t, accepts(tm.Put(put))["c1"].OK)
	eventually(t, func() bool { return len(tm.conn.reasons()) == 1 })
	assert.Equal(t, []string{ReasonStart}, tm.conn.reasons())
	assert.Equal(t, 0, tm.engines.n())
	assert.Contains(t, copyStatus(tm, "c1").Message, "password")

	tm.Put(sealedPut(t, tm, put, storage.Secrets{Shares: map[string]string{"c1": "pw"}}))
	e := waitEngine(t, tm)
	assert.Equal(t, "pw", e.spec.SharePassword)
	// removed: the password is forgotten
	tm.Put(devicePut())
	_, ok := tm.secrets.share("c1")
	assert.False(t, ok)
}

func TestStatusCadence(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	eventually(t, func() bool { return tm.clock.waiting(StatusIdle) == 2 }) // status and token check
	tm.clock.Advance(StatusIdle)
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, 0, tm.conn.count(storage.StatusRequest), "not connected: nothing sent")

	tm.Connected(tm.conn, storage.Version)
	eventually(t, func() bool { return tm.clock.waiting(StatusDebounce) == 1 })
	tm.clock.Advance(StatusDebounce)
	eventually(t, func() bool { return tm.conn.count(storage.StatusRequest) == 1 })
	rep := tm.conn.lastReport(t)
	assert.Equal(t, []string{"copy"}, rep.Features)
	assert.Empty(t, rep.Copies)

	// idle: every minute
	eventually(t, func() bool { return tm.clock.waiting(StatusIdle) >= 1 })
	tm.clock.Advance(StatusIdle - time.Second)
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, 1, tm.conn.count(storage.StatusRequest))
	tm.clock.Advance(time.Second)
	eventually(t, func() bool { return tm.conn.count(storage.StatusRequest) == 2 })

	// a copy runs: a change report, then every 30 s
	block := make(chan struct{})
	defer close(block)
	tm.engines.make = func(e *fakeEngine) { e.block = block }
	tm.Put(devicePut(testCopy("c1", t.TempDir())))
	eventually(t, func() bool { return tm.active() && tm.clock.waiting(StatusDebounce) == 1 })
	tm.clock.Advance(StatusDebounce)
	eventually(t, func() bool { return tm.conn.count(storage.StatusRequest) == 3 })
	assert.Equal(t, storage.StateCopying, tm.conn.lastReport(t).Copies[0].State)
	eventually(t, func() bool { return tm.clock.waiting(StatusActive) == 1 })
	tm.clock.Advance(StatusActive)
	eventually(t, func() bool { return tm.conn.count(storage.StatusRequest) == 4 })

	// disconnected: the copy goes on, nothing is sent
	tm.Disconnected(tm.conn)
	eventually(t, func() bool { return tm.clock.waiting(StatusActive) == 1 })
	tm.clock.Advance(StatusActive)
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, 4, tm.conn.count(storage.StatusRequest))
	assert.True(t, tm.active())
}

func TestShareCopyWrongPasswordIsNotTriedAgain(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	tm.Connected(tm.conn, storage.Version)
	refused := &smbsource.Error{Kind: smbsource.ErrWrongPassword, Message: "Wrong username or password."}
	tm.engines.make = func(e *fakeEngine) { e.err = fmt.Errorf("opening: %w", refused) }
	c := testCopy("c1", "")
	c.SourceKind, c.SourcePath = storage.SourceShare, "daily"
	c.Share = &storage.Share{Host: "nas01", Share: "exports", Username: "backup"}
	put := devicePut(c)
	tm.Put(sealedPut(t, tm, put, storage.Secrets{Shares: map[string]string{"c1": "pw"}}))
	e := waitEngine(t, tm)
	eventually(t, func() bool { return copyStatus(tm, "c1").State == storage.StateError })
	assert.Equal(t, "The shared drive refused the sign-in; check the saved password", copyStatus(tm, "c1").Message)
	assert.Equal(t, 1, runs(e))

	// hours later: no more sign-ins with the same password, also when the same put comes again
	for range 5 {
		tm.clock.Advance(time.Hour)
		time.Sleep(5 * time.Millisecond)
	}
	tm.Put(sealedPut(t, tm, put, storage.Secrets{Shares: map[string]string{"c1": "pw"}}))
	time.Sleep(30 * time.Millisecond)
	assert.Equal(t, 1, runs(e))
	assert.Equal(t, storage.StateError, copyStatus(tm, "c1").State)

	// Run now tries once
	c.RunRequested = tm.clock.Now()
	put = devicePut(c)
	tm.Put(sealedPut(t, tm, put, storage.Secrets{Shares: map[string]string{"c1": "pw"}}))
	eventually(t, func() bool { return runs(e) == 2 })
	tm.clock.Advance(time.Hour)
	time.Sleep(30 * time.Millisecond)
	assert.Equal(t, 2, runs(e))

	// a new password: tried (with a new engine)
	tm.engines.make = nil
	tm.Put(sealedPut(t, tm, put, storage.Secrets{Shares: map[string]string{"c1": "new"}}))
	eventually(t, func() bool { e2 := tm.engines.last(); return e2 != e && runs(e2) == 1 })
	eventually(t, func() bool { return copyStatus(tm, "c1").State == storage.StateUpToDate })
}

// A run that left files because they were written in the last seconds (the copy's settle time) is followed by
// another soon, not after the interval: a file saved just before a put or Run now is copied seconds later.
func TestCopyRunsAgainSoonForRecentFiles(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	var recent atomic.Int64
	recent.Store(1)
	tm.engines.make = func(e *fakeEngine) { e.recent = &recent }
	tm.Connected(tm.conn, storage.Version)
	tm.Put(devicePut(testCopy("c1", t.TempDir())))
	e := waitEngine(t, tm)
	eventually(t, func() bool { return runs(e) == 1 })
	eventually(t, func() bool { return tm.clock.waiting(recentRetry) == 1 })
	assert.Equal(t, tm.clock.Now().Add(recentRetry), copyStatus(tm, "c1").NextRun)
	recent.Store(0)
	tm.clock.Advance(recentRetry)
	eventually(t, func() bool { return runs(e) == 2 })
	eventually(t, func() bool { return tm.clock.waiting(5*time.Minute) == 1 }, "then the interval again")
}

// A file that changes all the time (a log, a database) is recent at every run: the copy runs again soon once, then
// at its interval, not every few seconds.
func TestCopyRunsAgainSoonOncePerStreak(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	var recent atomic.Int64
	recent.Store(1)
	tm.engines.make = func(e *fakeEngine) { e.recent = &recent }
	tm.Connected(tm.conn, storage.Version)
	tm.Put(devicePut(testCopy("c1", t.TempDir())))
	e := waitEngine(t, tm)
	eventually(t, func() bool { return runs(e) == 1 })
	eventually(t, func() bool { return tm.clock.waiting(recentRetry) == 1 })
	tm.clock.Advance(recentRetry)
	eventually(t, func() bool { return runs(e) == 2 })
	eventually(t, func() bool { return tm.clock.waiting(5*time.Minute) == 1 }, "still recent: the interval")
	tm.clock.Advance(5 * time.Minute)
	eventually(t, func() bool { return runs(e) == 3 })
	eventually(t, func() bool { return tm.clock.waiting(5*time.Minute) == 1 }, "and again the interval")
}
