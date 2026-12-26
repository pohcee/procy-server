package storage

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/storage"
)

// fakeClock moves only when the test says.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []fakeWaiter
}

type fakeWaiter struct {
	at time.Time
	ch chan time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 25, 12, 0, 0, 0, time.Local)}
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeClock) After(d time.Duration) <-chan time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- f.now
		return ch
	}
	f.waiters = append(f.waiters, fakeWaiter{at: f.now.Add(d), ch: ch})
	return ch
}

func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	kept := f.waiters[:0]
	for _, w := range f.waiters {
		if !w.at.After(f.now) {
			w.ch <- f.now
		} else {
			kept = append(kept, w)
		}
	}
	f.waiters = kept
}

// waiting is the number of pending Afters of exactly d from now or later.
func (f *fakeClock) waiting(d time.Duration) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, w := range f.waiters {
		if w.at.Sub(f.now) == d {
			n++
		}
	}
	return n
}

// fakeConn records the requests the manager sends.
type fakeConn struct {
	mu   sync.Mutex
	reqs []sentRequest
}

type sentRequest struct {
	Name    string
	Payload []byte
}

func (c *fakeConn) SendRequest(name string, _ bool, payload []byte) (bool, []byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reqs = append(c.reqs, sentRequest{name, append([]byte(nil), payload...)})
	return true, nil, nil
}

func (c *fakeConn) count(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, r := range c.reqs {
		if r.Name == name {
			n++
		}
	}
	return n
}

func (c *fakeConn) reasons() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, r := range c.reqs {
		if r.Name == storage.SecretsRequest {
			var n storage.NeedSecrets
			_ = json.Unmarshal(r.Payload, &n)
			out = append(out, n.Reason)
		}
	}
	return out
}

func (c *fakeConn) lastReport(t *testing.T) storage.Report {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.reqs) - 1; i >= 0; i-- {
		if c.reqs[i].Name == storage.StatusRequest {
			var r storage.Report
			require.NoError(t, json.Unmarshal(c.reqs[i].Payload, &r))
			return r
		}
	}
	t.Fatal("no storage_status sent")
	return storage.Report{}
}

func testLog(t *testing.T) (*logger.Logger, func() string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "client.log")
	f, err := os.Create(path)
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	return logger.NewLogger("storage", logger.LogOutput{File: f}, logger.LogLevelDebug), func() string {
		b, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(b)
	}
}

// fakeEngine is a copy engine whose runs the test controls.
type fakeEngine struct {
	mu        sync.Mutex
	spec      EngineSpec
	runs      int
	continues int
	closed    bool
	block     chan struct{} // when set, Run waits for it to close (or ctx)
	state     string
	err       error
	started   chan struct{}
	full      []bool        // SetFull calls
	recent    *atomic.Int64 // RecentFiles; nil: 0
}

func (e *fakeEngine) RecentFiles() int64 {
	if e.recent == nil {
		return 0
	}
	return e.recent.Load()
}

func (e *fakeEngine) Run(ctx context.Context) error {
	e.mu.Lock()
	e.runs++
	block, err := e.block, e.err
	e.state = storage.StateCopying
	e.mu.Unlock()
	if e.started != nil {
		e.started <- struct{}{}
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			e.mu.Lock()
			e.state = storage.StateWaiting
			e.mu.Unlock()
			return ctx.Err()
		}
	}
	e.mu.Lock()
	e.state = storage.StateUpToDate
	e.mu.Unlock()
	return err
}

func (e *fakeEngine) Status() storage.CopyStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return storage.CopyStatus{State: e.state, Files: int64(e.runs)}
}

func (e *fakeEngine) Continue() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.continues++
}

func (e *fakeEngine) SetFull(full bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.full = append(e.full, full)
}

func (e *fakeEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	return nil
}

func (e *fakeEngine) count() (runs, continues int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.runs, e.continues
}

// engines makes fakeEngines and keeps them.
type engines struct {
	mu   sync.Mutex
	all  []*fakeEngine
	make func(*fakeEngine)
}

func (es *engines) factory(spec EngineSpec) (Engine, error) {
	es.mu.Lock()
	defer es.mu.Unlock()
	e := &fakeEngine{spec: spec, state: storage.StateWaiting}
	if es.make != nil {
		es.make(e)
	}
	es.all = append(es.all, e)
	return e, nil
}

func (es *engines) last() *fakeEngine {
	es.mu.Lock()
	defer es.mu.Unlock()
	if len(es.all) == 0 {
		return nil
	}
	return es.all[len(es.all)-1]
}

func (es *engines) n() int {
	es.mu.Lock()
	defer es.mu.Unlock()
	return len(es.all)
}

type testManager struct {
	*Manager
	clock   *fakeClock
	conn    *fakeConn
	engines *engines
	log     func() string
	dataDir string
}

func newTestManager(t *testing.T, cfg clientconfig.StorageConfig, helpers []string) *testManager {
	t.Helper()
	dataDir := t.TempDir()
	k, err := LoadOrCreateKey(dataDir)
	require.NoError(t, err)
	l, log := testLog(t)
	tm := &testManager{clock: newFakeClock(), conn: &fakeConn{}, engines: &engines{}, log: log, dataDir: dataDir}
	if helpers == nil {
		helpers = []string{}
	}
	tm.Manager = NewManager(Options{
		Config: cfg, DataDir: dataDir, Key: k, Logger: l, NewEngine: tm.engines.factory, Clock: tm.clock,
		HelperCandidates: helpers,
	})
	tm.Start()
	t.Cleanup(tm.Close)
	<-tm.helperReady
	return tm
}

var (
	fakeHelperOnce sync.Once
	fakeHelperPath string
	fakeHelperErr  error
)

// fakeHelperSource is a procy that speaks the helper protocol: it answers capabilities, logs every message it gets to
// $FAKE_LOG, reports mounted after a config, and exits 0 on stop. FAKE_MODE=crash exits 3 after the config.
const fakeHelperSource = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

func main() {
	if len(os.Args) == 3 && os.Args[2] == "capabilities" {
		fmt.Println(os.Getenv("FAKE_CAPS"))
		return
	}
	logf, _ := os.OpenFile(os.Getenv("FAKE_LOG"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	fmt.Fprintln(logf, "start")
	if os.Getenv("FAKE_MODE") == "deaf" {
		time.Sleep(time.Hour) // reads nothing
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var m map[string]any
		_ = json.Unmarshal(sc.Bytes(), &m)
		fmt.Fprintln(logf, sc.Text())
		switch m["type"] {
		case "config":
			if os.Getenv("FAKE_MODE") == "crash" {
				os.Exit(3)
			}
			fmt.Println(` + "`" + `{"type":"status","status":{"state":"mounted","cache_bytes":7,"unsaved_files":0}}` + "`" + `)
		case "stop":
			fmt.Fprintln(logf, "stopped")
			os.Exit(0)
		}
	}
	fmt.Fprintln(logf, "eof")
}
`

// fakeHelper builds the fake procy once and returns a copy named procy in a new folder.
func fakeHelper(t *testing.T) string {
	t.Helper()
	fakeHelperOnce.Do(func() {
		dir, err := os.MkdirTemp("", "fake-procy-")
		if err != nil {
			fakeHelperErr = err
			return
		}
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(fakeHelperSource), 0o600); err != nil {
			fakeHelperErr = err
			return
		}
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module fakeprocy\n\ngo 1.22\n"), 0o600); err != nil {
			fakeHelperErr = err
			return
		}
		name := "procy"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		fakeHelperPath = filepath.Join(dir, name)
		cmd := exec.Command("go", "build", "-o", fakeHelperPath, ".")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=")
		if out, err := cmd.CombinedOutput(); err != nil {
			fakeHelperErr = err
			fakeHelperPath = string(out)
		}
	})
	require.NoError(t, fakeHelperErr, fakeHelperPath)
	return fakeHelperPath
}

func osMkdir(dir string) error { return os.MkdirAll(dir, 0o700) }
