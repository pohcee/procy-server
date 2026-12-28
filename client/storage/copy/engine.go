// Package copy runs a copy between a folder on the device (or a shared drive it reads) and a Google Cloud Storage
// bucket: one way, or both ways with deletions. See docs/superpowers/specs/2026-12-25-cloud-storage-design.md of the
// umbrella repository ("Copies: the engine").
//
// A run walks the device folder and the bucket listing in name order, merges them with the index of the last agreed
// state (bbolt, <DataDir>/index.db), writes the plan to disk, checks it (Held), and carries it out with a few transfers
// at once. Memory doesn't grow with the number of files.
//
// Importers may want to name it storagecopy, since copy is also a builtin.
package copy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pohcee/procy-server/client/storage/copy/source"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
)

// Bucket is what the engine uses of a bucket. *gcs.Client implements it.
type Bucket interface {
	List(ctx context.Context, prefix, delim string, obj func(gcs.Object) error, dir func(prefix string) error) error
	Read(ctx context.Context, name string, gen, off, n int64) (io.ReadCloser, error)
	Put(ctx context.Context, name string, r io.Reader, size int64, o gcs.PutOptions) (gcs.Object, error)
	StartUpload(ctx context.Context, name string, size int64, o gcs.PutOptions) (*gcs.Upload, error)
	ResumeUpload(ctx context.Context, uri string, size int64) (*gcs.Upload, error)
	Delete(ctx context.Context, name string, ifGenerationMatch *int64) error
	Copy(ctx context.Context, src string, srcGen int64, dst string, ifDstGeneration *int64) (gcs.Object, error)
}

var _ Bucket = (*gcs.Client)(nil)

// Logger is what the engine logs with. *logger.Logger of share/logger implements it.
type Logger interface {
	Infof(f string, args ...any)
	Errorf(f string, args ...any)
	Debugf(f string, args ...any)
}

type nopLogger struct{}

func (nopLogger) Infof(string, ...any)  {}
func (nopLogger) Errorf(string, ...any) {}
func (nopLogger) Debugf(string, ...any) {}

// Config is one copy.
type Config struct {
	Copy     storage.Copy
	Location storage.Location
	// DataDir holds the index and the plan of this copy, e.g. <data_dir>/storage/<copy id>. It is made if missing.
	DataDir string
	Bucket  Bucket
	Source  source.Opener
	// Now is the clock (tests); nil: time.Now. Windows are in Now's location (time.Local by default).
	Now func() time.Time
	Log Logger
	// MaxParallel is how many files are transferred at once; 0: 8.
	MaxParallel int
}

const (
	defaultParallel = 8
	// SmallFile: files up to this size go in one request; larger ones in a resumable upload.
	SmallFile = 8 << 20
	// settle: files modified this recently are left for the next run (they may still be written).
	settle = 10 * time.Second
	// SettleTime is settle, for callers of RecentFiles.
	SettleTime = settle
	// verifyEvery: an upload copy lists the whole bucket this often; between, it trusts its index.
	verifyEvery = 24 * time.Hour
	// minHeldDeletes: deleting this many files or fewer never holds a run.
	minHeldDeletes = 10
	maxErrors      = 20
	sessionMaxAge  = 6 * 24 * time.Hour // Google keeps a resumable session for a week
)

// Held reasons.
const (
	HeldSourceMissing  = "source_missing"
	HeldSourceEmpty    = "source_empty"
	HeldTooManyDeletes = "too_many_deletes"
	// HeldBucketEmpty: the bucket folder has no objects while the index has files, and the run would delete files
	// on the device (download mirror or both ways). Held whatever MaxDeletePct says.
	HeldBucketEmpty = "bucket_empty"
	// HeldNewIndex: the index was just made, reset or rebuilt, and the run would delete files or folders.
	HeldNewIndex = "new_index"
)

// FilesFailedError is returned by Run when the run went through but files failed (they are in Status.Errors): the
// run didn't do all its work, so the copy is in StateError with this as its message, not up to date. The message
// holds only what the device saw (the path and the error of the first file).
type FilesFailedError struct {
	N     int64
	First storage.PathError
}

func (e *FilesFailedError) Error() string {
	files := "files"
	if e.N == 1 {
		files = "file"
	}
	return fmt.Sprintf("%d %s failed: %s: %s", e.N, files, e.First.Path, e.First.Message)
}

// ErrHeld is returned by Run when the safety check stopped it; Status says why.
var ErrHeld = errors.New("held by the safety check")

// ErrOutsideWindow is returned by Run when the copy's daily window is closed (also when it closed during the run:
// files under way were finished, no new ones started).
var ErrOutsideWindow = errors.New("outside the copy's time window")

// Engine runs one copy. Run may be called again and again; Status and Continue at any time.
type Engine struct {
	log Logger
	now func() time.Time

	cfgMu sync.Mutex
	cfg   Config

	runMu sync.Mutex // one run at a time
	ix    *index
	// rebuilt: the index is new (first run, or it was damaged): compare everything.
	rebuilt bool

	stMu     sync.Mutex
	st       storage.CopyStatus
	approved *heldPlan // Continue was pressed for this
	lastHeld *heldPlan // the last run was held for this (kept in the index across restarts)

	id, dataDir string // don't change

	uploaded, downloaded atomic.Int64 // totals since start
	failed               atomic.Int64 // files that failed in the current run (pathError)
	recent               atomic.Int64 // RecentFiles
	firstFailure         storage.PathError
	conflicts            atomic.Int64
	moved                atomic.Int64 // bytes moved in the current run, for the speed
	pendingFiles         atomic.Int64
	pendingBytes         atomic.Int64

	// hooks for tests
	afterTransfer func(a action) // after a transfer, before its index record
	beforeAction  func(a action)
	readAtHook    func(off int64)
	needFull      atomic.Bool
	small         int64 // SmallFile, smaller in tests
}

type heldPlan struct {
	reason  string
	deletes int64
}

// New opens (or makes) the copy's index.
func New(cfg Config) (*Engine, error) {
	if cfg.Bucket == nil || cfg.Source == nil || cfg.DataDir == "" {
		return nil, errors.New("copy: Bucket, Source and DataDir are needed")
	}
	if cfg.Copy.Backup != nil {
		cfg.Copy.WindowFrom, cfg.Copy.WindowTo = "", "" // a backup runs when asked
	}
	if _, err := parseWindow(cfg.Copy.WindowFrom, cfg.Copy.WindowTo); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	e := &Engine{cfg: cfg, log: cfg.Log, now: cfg.Now, small: SmallFile, id: cfg.Copy.ID, dataDir: cfg.DataDir}
	if e.log == nil {
		e.log = nopLogger{}
	}
	if e.now == nil {
		e.now = time.Now
	}
	ix, rebuilt, err := openIndex(filepath.Join(cfg.DataDir, "index.db"))
	if err != nil {
		return nil, err
	}
	e.ix, e.rebuilt = ix, rebuilt
	if rebuilt {
		e.log.Errorf("copy %s: the index was damaged; it is rebuilt by comparing both sides", cfg.Copy.ID)
	}
	e.st = storage.CopyStatus{ID: cfg.Copy.ID, State: storage.StateWaiting}
	if cfg.Copy.Paused {
		e.st.State = storage.StatePaused
	}
	e.st.Files, e.st.Bytes, _ = ix.totals()
	if h, ok := ix.held(); ok {
		e.lastHeld = &h
		if !cfg.Copy.Paused {
			e.st.State, e.st.HeldReason, e.st.HeldDeletes = storage.StateHeld, h.reason, h.deletes
		}
	}
	if cfg.Copy.Backup != nil {
		if err := e.loadBackup(); err != nil {
			e.log.Errorf("copy %s: %v; the next run starts over", cfg.Copy.ID, err) // and moves the index aside
		}
	}
	return e, nil
}

// Update replaces the copy's settings; a run in progress keeps the old ones. If the bucket, prefix or device folder
// changed, the next run starts from a new index. DataDir can't change.
func (e *Engine) Update(cfg Config) error {
	if _, err := parseWindow(cfg.Copy.WindowFrom, cfg.Copy.WindowTo); err != nil {
		return err
	}
	if cfg.Bucket == nil || cfg.Source == nil {
		return errors.New("copy: Bucket and Source are needed")
	}
	e.cfgMu.Lock()
	defer e.cfgMu.Unlock()
	cfg.DataDir = e.cfg.DataDir
	if cfg.Log == nil {
		cfg.Log = e.cfg.Log
	}
	e.cfg = cfg
	return nil
}

// SetFull says whether the location is full (Location.Full), keeping the engine and what it holds in memory (an
// approved Continue). A run in progress keeps the old value: end it to have it take effect.
func (e *Engine) SetFull(full bool) {
	e.cfgMu.Lock()
	e.cfg.Location.Full = full
	e.cfgMu.Unlock()
}

func (e *Engine) config() Config {
	e.cfgMu.Lock()
	defer e.cfgMu.Unlock()
	return e.cfg
}

// Status returns the copy's state.
func (e *Engine) Status() storage.CopyStatus {
	e.stMu.Lock()
	st := e.st
	st.Errors = append([]storage.PathError(nil), e.st.Errors...)
	if st.Backup != nil {
		b := *st.Backup
		st.Backup = &b
	}
	e.stMu.Unlock()
	st.UploadedBytes = e.uploaded.Load()
	st.DownloadedBytes = e.downloaded.Load()
	st.Conflicts = e.conflicts.Load()
	if st.State == storage.StateCopying {
		st.PendingFiles, st.PendingBytes = e.pendingFiles.Load(), e.pendingBytes.Load()
	}
	return st
}

func (e *Engine) setStatus(f func(st *storage.CopyStatus)) {
	e.stMu.Lock()
	f(&e.st)
	e.stMu.Unlock()
}

// RecentFiles is how many device files the last run left because they changed in its last seconds (they may still
// be written). They are copied by the next run once they are SettleTime old: a caller should run again soon rather
// than after the copy's interval (a file saved just before a new copy or Run now).
func (e *Engine) RecentFiles() int64 { return e.recent.Load() }

// Continue lets the held plan run once: the next run goes ahead if it is held for the same reason with no more
// deletions than were shown. It does nothing if the last run wasn't held (also across restarts).
func (e *Engine) Continue() {
	e.stMu.Lock()
	defer e.stMu.Unlock()
	if e.lastHeld != nil {
		h := *e.lastHeld
		e.approved = &h
	}
}

// Close closes the index. It waits for a run to end; cancel its context first.
func (e *Engine) Close() error {
	e.runMu.Lock()
	defer e.runMu.Unlock()
	return e.ix.close()
}

func (e *Engine) pathError(p string, err error) {
	e.log.Debugf("copy %s: %s: %v", e.id, p, err)
	e.failed.Add(1)
	e.setStatus(func(st *storage.CopyStatus) {
		if e.firstFailure.Path == "" {
			e.firstFailure = storage.PathError{Path: p, Message: err.Error()}
		}
		st.Errors = append(st.Errors, storage.PathError{Path: p, Message: err.Error()})
		if len(st.Errors) > maxErrors {
			st.Errors = st.Errors[len(st.Errors)-maxErrors:]
		}
	})
}

// identity names what the index is about; when it changes, the index is started anew.
func identity(cfg Config) string {
	src := cfg.Copy.SourceKind + "\x00" + cfg.Copy.SourcePath
	if sh := cfg.Copy.Share; sh != nil {
		src += fmt.Sprintf("\x00%s:%d/%s", strings.ToLower(sh.Host), sh.Port, strings.ToLower(sh.Share))
	}
	return cfg.Location.Bucket + "\x00" + fullPrefix(cfg) + "\x00" + src
}

func fullPrefix(cfg Config) string { return cfg.Location.Prefix + cfg.Copy.Prefix }
