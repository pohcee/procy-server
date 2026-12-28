package copy

import (
	"context"
	"encoding/gob"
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

// action is one step of a plan, with what the plan saw of both sides (the step is skipped if that changed).
type action struct {
	Op   opKind
	Path string
	L, R side
}

// Run makes one run: compare, plan, check, transfer. It returns ErrHeld, ErrOutsideWindow, a context error, or the
// error that stopped the run; errors of single files don't stop it and are in Status.
func (e *Engine) Run(ctx context.Context) error {
	e.runMu.Lock()
	defer e.runMu.Unlock()
	cfg := e.config()
	if cfg.Copy.Backup != nil {
		return e.runBackup(ctx, cfg)
	}
	start := e.now()
	win, err := parseWindow(cfg.Copy.WindowFrom, cfg.Copy.WindowTo)
	if err != nil {
		return err
	}
	if !win.open(start) {
		e.setStatus(func(st *storage.CopyStatus) {
			st.State, st.Message, st.NextRun = storage.StateWaiting, "", win.next(start)
		})
		return ErrOutsideWindow
	}
	e.setStatus(func(st *storage.CopyStatus) {
		st.State, st.LastRunStarted, st.Errors, st.Message = storage.StateScanning, start, nil, ""
		st.HeldReason, st.HeldDeletes, st.BytesPerSec = "", 0, 0
		if fullLimited(cfg) {
			st.HeldReason = storage.HeldStorageFull // why uploads wait, also while the run goes
		}
		e.failed.Store(0)
		e.firstFailure = storage.PathError{}
		e.recent.Store(0)
	})
	e.pendingFiles.Store(0)
	e.pendingBytes.Store(0)
	err = e.runContained(ctx, cfg, start, win)
	if ferr := e.ix.flush(); ferr != nil && (err == nil || isDamage(ferr)) {
		err = ferr
		if isDamage(ferr) {
			err = e.damaged(ferr)
		}
	}
	files, bytes, terr := e.ix.totals()
	if terr != nil && err == nil {
		err = e.damaged(terr)
	}
	if n := e.failed.Load(); n > 0 && (err == nil || errors.Is(err, errStorageFull)) {
		// Files failed in a run that otherwise went through (also one held only because the location is full):
		// it is an error, not up to date.
		e.stMu.Lock()
		err = &FilesFailedError{N: n, First: e.firstFailure}
		e.stMu.Unlock()
	}
	e.setStatus(func(st *storage.CopyStatus) {
		st.Files, st.Bytes, st.BytesPerSec = files, bytes, 0
		st.PendingFiles, st.PendingBytes = e.pendingFiles.Load(), e.pendingBytes.Load()
		if fullLimited(cfg) && !errors.Is(err, ErrHeld) || errors.Is(err, errStorageFull) {
			// Uploads wait: said with StateError and the other states too. A safety hold keeps its own reason.
			st.HeldReason, st.HeldDeletes = storage.HeldStorageFull, 0
		}
		switch {
		case errors.Is(err, errStorageFull):
			// The run did all it may: deletions and downloads. Uploads wait (PendingFiles, PendingBytes).
			st.State, st.LastRunFinished = storage.StateHeld, e.now()
		case errors.Is(err, ErrHeld):
		case errors.Is(err, ErrOutsideWindow):
			st.State, st.NextRun = storage.StateWaiting, win.next(e.now())
			st.Message = "The time window closed; the rest is copied when it opens again."
		case errors.As(err, new(*FilesFailedError)):
			// The run went through: what could be done was done (LastRunFinished), but not all of it.
			st.State, st.Message, st.LastRunFinished = storage.StateError, err.Error(), e.now()
		case err != nil:
			st.State, st.Message = storage.StateError, err.Error()
		default:
			st.State, st.LastRunFinished = storage.StateUpToDate, e.now()
			st.PendingFiles, st.PendingBytes = 0, 0
		}
	})
	if err != nil && !errors.Is(err, ErrHeld) {
		e.log.Errorf("copy %s: %v", cfg.Copy.ID, err)
	}
	return err
}

// runContained turns a panic (bbolt panics on some damage of its file) into an error, so the client keeps running.
func (e *Engine) runContained(ctx context.Context, cfg Config, start time.Time, win window) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = e.damaged(fmt.Errorf("%w: %v", errRecord, p))
		}
	}()
	return e.run(ctx, cfg, start, win)
}

// damaged moves a damaged index aside: the next run rebuilds it.
func (e *Engine) damaged(err error) error {
	path := filepath.Join(e.dataDir, "index.db")
	if cerr := e.ix.close(); cerr == nil {
		_ = os.Rename(path, path+".damaged")
		if ix, _, oerr := openIndex(path); oerr == nil {
			e.ix, e.rebuilt = ix, true
		}
	}
	return fmt.Errorf("the index was damaged (%w); the next run rebuilds it", err)
}

// writesBucket: the copy may write to the bucket (upload and both ways).
func writesBucket(cfg Config) bool { return cfg.Copy.Direction != storage.Download }

// fullLimited: the copy writes to a location that is full (Location.Full, Procy storage over its limit). Its runs
// compare both sides and do everything but add to the bucket: deletions in the bucket (mirror, both ways) and on the
// device, and downloads, go on, so that people can free space; uploads of new and changed files, conflict copies and
// folder objects wait. Such a run ends Held with storage.HeldStorageFull (errStorageFull), the uploads that wait as
// PendingFiles and PendingBytes. The hold isn't kept in the index and Continue doesn't apply: it ends when a put says
// the location is no longer full. Its safety checks (too many deletions, ...) hold as at any time. A run whose files
// failed is StateError (FilesFailedError) and keeps HeldReason HeldStorageFull, so the reason uploads wait still shows.
func fullLimited(cfg Config) bool { return writesBucket(cfg) && cfg.Location.Full }

// errStorageFull: the run did what it may while the location is full; uploads wait (see fullLimited).
var errStorageFull = fmt.Errorf("%w: the location is full; uploads wait", ErrHeld)

func (e *Engine) hold(reason string, deletes int64) error {
	h := heldPlan{reason: reason, deletes: deletes}
	e.setStatus(func(st *storage.CopyStatus) {
		st.State, st.HeldReason, st.HeldDeletes = storage.StateHeld, reason, deletes
	})
	e.stMu.Lock()
	e.lastHeld = &h
	e.stMu.Unlock()
	if err := e.ix.setHeld(&h); err != nil {
		e.log.Errorf("copy %s: %v", e.id, err)
	}
	return ErrHeld
}

// allowed reports whether Continue was pressed for this. Continue for a missing folder also covers finding it empty
// (it was just made).
func (e *Engine) allowed(reason string, deletes int64) bool {
	e.stMu.Lock()
	defer e.stMu.Unlock()
	a := e.approved
	if a == nil {
		return false
	}
	if a.reason == HeldSourceMissing && reason == HeldSourceEmpty {
		return true
	}
	if a.reason == HeldNewIndex && reason == HeldTooManyDeletes && deletes <= a.deletes {
		return true // Continue on a new index covers the percentage check of the same run
	}
	return a.reason == reason && deletes <= a.deletes
}

// check is the safety check: ErrHeld (and the copy held) if the plan may not run. The holds don't depend on how many
// files the index has: a source with no files that would delete anything is held, and so is a run on an index that
// was just made, reset or rebuilt that would delete anything (with Mirror deleting only recorded paths this can't
// happen, but the rule stands on its own).
func (e *Engine) check(cfg Config, haveFS, full, fresh bool, indexFiles int64, p *plan) error {
	switch {
	case haveFS && p.localFiles == 0 && p.deletes+p.placeholderDeletes.Load() > 0 && !e.allowed(HeldSourceEmpty, p.deletes):
		return e.hold(HeldSourceEmpty, p.deletes)
	case full && p.remoteFiles == 0 && p.localDeletes > 0 && !e.allowed(HeldBucketEmpty, p.deletes):
		return e.hold(HeldBucketEmpty, p.deletes)
	case fresh && p.deletes+p.dirDeletes.Load() > 0 && !e.allowed(HeldNewIndex, p.deletes+p.dirDeletes.Load()):
		return e.hold(HeldNewIndex, p.deletes+p.dirDeletes.Load())
	case cfg.Copy.MaxDeletePct > 0 && cfg.Copy.MaxDeletePct < 100 && p.deletes > minHeldDeletes &&
		p.deletes*100 > int64(cfg.Copy.MaxDeletePct)*indexFiles && !e.allowed(HeldTooManyDeletes, p.deletes):
		return e.hold(HeldTooManyDeletes, p.deletes)
	}
	return nil
}

// passed: the safety check let the run go on; Continue is used up.
func (e *Engine) passed() error {
	e.stMu.Lock()
	e.approved, e.lastHeld = nil, nil
	e.stMu.Unlock()
	return e.ix.setHeld(nil)
}

func (e *Engine) run(ctx context.Context, cfg Config, start time.Time, win window) error {
	// A first run has an index without an identity: it is reset here too.
	if id := identity(cfg); e.ix.identity() != id {
		if err := e.ix.reset(id); err != nil {
			return err
		}
		e.rebuilt = true
	}
	if err := e.ix.dropStaleUploads(start, sessionMaxAge); err != nil {
		return e.damaged(err)
	}
	indexFiles, _, err := e.ix.totals()
	if err != nil {
		return e.damaged(err)
	}
	records, err := e.ix.hasRecords()
	if err != nil {
		return e.damaged(err)
	}
	fresh := e.rebuilt
	m := modeOf(cfg.Copy)

	fsys, err := cfg.Source(ctx, false)
	missing := errors.Is(err, source.ErrRootMissing)
	switch {
	// Held if the index has any record (of a file or a folder): going on would take the folder for empty.
	case missing && records && !e.allowed(HeldSourceMissing, 0):
		return e.hold(HeldSourceMissing, 0)
	case missing && m.direction != storage.Upload:
		fsys, err = cfg.Source(ctx, true)
	case missing && !records:
		return err
	case missing:
		fsys, err = nil, nil // Continue was pressed: the folder counts as empty
	}
	if err != nil {
		return err
	}
	if fsys != nil {
		// Closing the folder is what ends calls that hang (an SMB server that stopped answering).
		var once sync.Once
		closeFS := func() { once.Do(func() { _ = fsys.Close() }) }
		stop := context.AfterFunc(ctx, closeFS)
		defer func() { stop(); closeFS() }()
	}

	lastFull := e.ix.metaTime(keyFullList)
	full := m.direction != storage.Upload || e.rebuilt || !e.ix.metaTime(keyNeedFull).IsZero() || lastFull.IsZero() ||
		start.Sub(lastFull) >= verifyEvery

	p, err := e.plan(ctx, cfg, m, fsys, full, start)
	if p != nil {
		defer p.remove()
		e.recent.Store(p.recent.Load())
	}
	if errors.Is(err, errRecord) {
		return e.damaged(err)
	}
	if err != nil {
		return err
	}
	if err := e.check(cfg, fsys != nil, full, fresh, indexFiles, p); err != nil {
		return err
	}
	if err := e.passed(); err != nil {
		return err
	}
	// Until this run ends well, the next one lists the bucket: a crash may have lost index records of files that
	// were sent, and an upload copy that trusted its index would then send them again.
	dirty := p.small.n+p.large.n > 0
	if dirty {
		if err := e.ix.setMetaTime(keyNeedFull, start); err != nil {
			return err
		}
	}
	e.needFull.Store(false)
	err = e.execute(ctx, cfg, fsys, p, win)
	if ferr := e.ix.flush(); err == nil {
		err = ferr
	}
	if (dirty || full) && err == nil && !e.needFull.Load() {
		err = e.ix.setMetaTime(keyNeedFull, time.Time{})
	}
	if err == nil && full {
		e.rebuilt = false
		err = e.ix.setMetaTime(keyFullList, start)
	}
	if err == nil && fullLimited(cfg) {
		err = errStorageFull
	}
	return err
}

// --- the plan

// spool keeps a plan's actions in a file, so a plan of millions of files doesn't sit in memory.
type spool struct {
	mu   sync.Mutex
	f    *os.File
	enc  *gob.Encoder
	n    int
	path string
}

func newSpool(path string) (*spool, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	return &spool{f: f, enc: gob.NewEncoder(f), path: path}, nil
}

func (s *spool) add(a action) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	return s.enc.Encode(a)
}

// each reads the actions back in order.
func (s *spool) each(f func(a action) bool) error {
	if s.n == 0 {
		return nil
	}
	if _, err := s.f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	dec := gob.NewDecoder(s.f)
	for range s.n {
		var a action
		if err := dec.Decode(&a); err != nil {
			return err
		}
		if !f(a) {
			return nil
		}
	}
	return nil
}

type plan struct {
	small, large *spool // transfers of up to SmallFile bytes and the others
	rmdirs       []string
	localFiles   int64 // files seen on the device (including ones left for later)
	remoteFiles  int64 // objects seen in the bucket (not folders)
	deletes      int64 // files to delete on either side
	localDeletes int64 // ... on the device
	localDels    atomic.Int64
	dirDeletes   atomic.Int64 // folders to remove on the device or folder objects to delete
	// placeholderDeletes: folder objects to delete in the bucket
	placeholderDeletes atomic.Int64
	files, bytes       atomic.Int64
	dels               atomic.Int64
	recent             atomic.Int64 // device files left for the next run: changed in the last seconds (settle)
	// waiting: uploads left out because the location is full (fullLimited)
	waitingFiles, waitingBytes atomic.Int64
}

func (p *plan) remove() {
	for _, s := range []*spool{p.small, p.large} {
		if s != nil {
			_ = s.f.Close()
			_ = os.Remove(s.path)
		}
	}
}

// errChanged: the file changed since it was looked at; the next run decides.
var errChanged = errors.New("changed while it was copied; it is copied in the next run")

// remoteItem is an object, or a folder placeholder (Dir, Path ends with "/").
type remoteItem struct {
	Path    string
	Dir     bool
	S       side
	Invalid error
}

// remoteStream gives the bucket side in name order.
type remoteStream interface {
	peek() (remoteItem, bool)
	next() remoteItem
	err() error
	close()
}

// listing reads the bucket's listing in the background.
type listing struct {
	ch     chan remoteItem
	head   *remoteItem
	done   bool
	cancel context.CancelFunc
	errMu  sync.Mutex
	e      error
}

func (e *Engine) listRemote(ctx context.Context, b Bucket, prefix string, checkName func(p string) error) *listing {
	ctx, cancel := context.WithCancel(ctx)
	l := &listing{ch: make(chan remoteItem, 1000), cancel: cancel}
	go func() {
		defer close(l.ch)
		err := b.List(ctx, prefix, "", func(o gcs.Object) error {
			rel := strings.TrimPrefix(o.Name, prefix)
			if rel == "" || len(rel) == len(o.Name) && prefix != "" {
				return nil
			}
			it := remoteItem{Path: rel, Dir: strings.HasSuffix(rel, "/"), S: side{Exists: true, Size: o.Size,
				CRC: o.CRC32C, HasCRC: o.HasCRC32C, Gen: o.Generation, MTime: o.MTime}}
			it.Invalid = checkName(rel)
			select {
			case l.ch <- it:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}, nil)
		if err != nil {
			l.errMu.Lock()
			l.e = fmt.Errorf("listing the bucket: %w", err)
			l.errMu.Unlock()
		}
	}()
	return l
}

func (l *listing) peek() (remoteItem, bool) {
	if l.head == nil && !l.done {
		it, ok := <-l.ch
		if !ok {
			l.done = true
		} else {
			l.head = &it
		}
	}
	if l.head == nil {
		return remoteItem{}, false
	}
	return *l.head, true
}

func (l *listing) next() remoteItem {
	it, _ := l.peek()
	l.head = nil
	return it
}

func (l *listing) err() error {
	l.errMu.Lock()
	defer l.errMu.Unlock()
	return l.e
}

func (l *listing) close() {
	l.cancel()
	for range l.ch { //nolint:revive // drain so the lister ends
	}
}

// trusted gives the bucket side from the index (upload copies between full listings).
type trusted struct{ c *indexCursor }

func (t trusted) peek() (remoteItem, bool) {
	k, ok := t.c.peek()
	return remoteItem{Path: k}, ok
}

func (t trusted) next() remoteItem {
	k, r := t.c.next()
	return remoteItem{Path: k, Dir: r.Dir, S: side{Exists: true, Size: r.Size, CRC: r.CRC, HasCRC: !r.Dir, Gen: r.Gen}}
}

func (t trusted) err() error { return t.c.err }
func (t trusted) close()     { t.c.close() }

// planner merges the device walk, the index and the bucket in name order and writes what to do.
type planner struct {
	e         *Engine
	ctx       context.Context
	m         mode
	p         *plan
	fsys      source.FS
	sk        skipper
	downloads bool
	noUploads bool // the location is full: what would add to the bucket waits (fullLimited)
	w         *walker
	lhead     *localItem
	ic        *indexCursor
	rs        remoteStream
	jobs      chan func()
	unknown   string // a folder whose contents are left alone in this run
	emitErr   atomic.Value
}

func (e *Engine) plan(ctx context.Context, cfg Config, m mode, fsys source.FS, full bool, start time.Time) (*plan, error) {
	p := &plan{}
	var err error
	if p.small, err = newSpool(filepath.Join(cfg.DataDir, "plan-small")); err != nil {
		return p, err
	}
	if p.large, err = newSpool(filepath.Join(cfg.DataDir, "plan-large")); err != nil {
		return p, err
	}
	prefix := fullPrefix(cfg)
	pl := &planner{e: e, ctx: ctx, m: m, p: p, fsys: fsys, sk: skipper{patterns: cfg.Copy.Skip},
		downloads: m.direction != storage.Upload, noUploads: fullLimited(cfg)}
	windows := fsys != nil && fsys.WindowsNames()

	if pl.ic, err = e.ix.cursor(); err != nil {
		return p, err
	}
	defer pl.ic.close()
	if full {
		pl.rs = e.listRemote(ctx, cfg.Bucket, prefix, func(rel string) error {
			if err := checkObjectPath(rel, 0); err != nil {
				return err
			}
			if pl.downloads {
				return checkLocalPath(rel, windows)
			}
			return nil
		})
	} else {
		c, err := e.ix.cursor()
		if err != nil {
			return p, err
		}
		pl.rs = trusted{c}
	}
	defer pl.rs.close()
	if fsys != nil {
		pl.w = &walker{ctx: ctx, fsys: fsys, skip: pl.sk, since: start.Add(-settle), prefixN: len(prefix)}
	}

	pl.jobs = make(chan func())
	var wg sync.WaitGroup
	for range e.parallel(cfg) {
		wg.Go(func() {
			for j := range pl.jobs {
				j()
			}
		})
	}
	stopJobs := sync.OnceFunc(func() { close(pl.jobs); wg.Wait() })
	defer stopJobs() // also when a panic unwinds
	for more := true; more && ctx.Err() == nil; {
		more = pl.step()
	}
	stopJobs()
	p.deletes, p.localDeletes = p.dels.Load(), p.localDels.Load()
	switch {
	case ctx.Err() != nil:
		return p, ctx.Err()
	case pl.w != nil && pl.w.err != nil:
		return p, fmt.Errorf("reading the folder: %w", pl.w.err)
	case pl.rs.err() != nil:
		return p, pl.rs.err()
	case pl.ic.err != nil:
		return p, pl.ic.err // wraps errRecord; run moves the index aside once the cursors are closed
	}
	if err, _ := pl.emitErr.Load().(error); err != nil {
		return p, err
	}
	return p, nil
}

func (pl *planner) peekLocal() (*localItem, bool) {
	if pl.lhead == nil && pl.w != nil {
		if it, ok := pl.w.next(); ok {
			pl.lhead = &it
		}
	}
	return pl.lhead, pl.lhead != nil
}

// step takes the next path from the three sides; false at the end.
func (pl *planner) step() bool {
	var k string
	found := false
	consider := func(key string, ok bool) {
		if ok && (!found || key < k) {
			k, found = key, true
		}
	}
	lh, lok := pl.peekLocal()
	if lok {
		consider(lh.Path, true)
	}
	consider(pl.ic.peek())
	rh, rok := pl.rs.peek()
	consider(rh.Path, rok)
	if !found {
		return false
	}
	var L *localItem
	if lok && lh.Path == k {
		L, pl.lhead = lh, nil
	}
	var I *record
	if ik, ok := pl.ic.peek(); ok && ik == k {
		_, r := pl.ic.next()
		I = &r
	}
	var R *remoteItem
	if rok && rh.Path == k {
		it := pl.rs.next()
		R = &it
	}
	if L != nil && !L.Dir {
		pl.p.localFiles++
	}
	if R != nil && !R.Dir {
		pl.p.remoteFiles++
	}
	pl.decide(k, L, I, R)
	return true
}

func (pl *planner) decide(k string, L *localItem, I *record, R *remoteItem) {
	if pl.unknown != "" && strings.HasPrefix(k, pl.unknown) {
		return
	}
	pl.unknown = ""
	switch {
	case pl.sk.skipped(k):
		return
	case L != nil && L.Unknown:
		if L.Recent {
			pl.p.recent.Add(1)
		}
		if L.Err != nil {
			pl.e.pathError(k, L.Err)
		}
		if L.Dir {
			pl.unknown = k
		}
		return
	case R != nil && R.Invalid != nil:
		if pl.downloads && L == nil {
			pl.e.pathError(k, R.Invalid)
		}
		return
	}
	if strings.HasSuffix(k, "/") {
		dv := dirView{D: L != nil, Empty: L != nil && L.Empty, HasI: I != nil && I.Dir}
		if dv.HasI {
			dv.IGen = I.Gen
		}
		var r side
		if R != nil {
			dv.R, dv.P, r = true, R.S.Gen, R.S
		} else if nk, ok := pl.rs.peek(); ok && strings.HasPrefix(nk.Path, k) {
			dv.R = true
		}
		pl.emit(decideDir(pl.m, dv), k, side{Exists: dv.D}, r)
		return
	}
	v := &fileView{}
	if L != nil {
		v.L = side{Exists: true, Size: L.Size, MTime: L.MTime}
		ctx, fsys, size := pl.ctx, pl.fsys, L.Size
		v.crc = func() (uint32, error) { return fileCRC(ctx, fsys, k, size, v.L.MTime) }
	}
	if I != nil && !I.Dir {
		v.I, v.HasI = *I, true
	}
	if R != nil {
		v.R = R.S
	}
	if v.needsCRC() {
		pl.jobs <- func() { pl.finish(k, v) }
	} else {
		pl.finish(k, v)
	}
}

func (pl *planner) finish(path string, v *fileView) {
	op, err := decideFile(pl.m, v)
	switch {
	case errors.Is(err, errChanged) || errors.Is(err, os.ErrNotExist):
	case err != nil:
		pl.e.pathError(path, err)
	default:
		pl.emit(op, path, v.L, v.R)
	}
}

func (pl *planner) emit(op opKind, path string, l, r side) {
	p, small := pl.p, pl.e.small
	if op == opNone {
		return
	}
	s := p.small
	if pl.noUploads {
		switch op {
		case opUpload, opConflict, opPlaceholder:
			if op != opPlaceholder {
				p.waitingFiles.Add(1)
				p.waitingBytes.Add(l.Size)
			}
			return
		}
	}
	switch op {
	case opRmdir:
		p.rmdirs = append(p.rmdirs, path) // only from the merge goroutine
		p.dirDeletes.Add(1)
		return
	case opDeletePlaceholder:
		p.dirDeletes.Add(1)
		p.placeholderDeletes.Add(1)
	case opUpload:
		p.files.Add(1)
		p.bytes.Add(l.Size)
		if l.Size > small {
			s = p.large
		}
	case opDownload:
		p.files.Add(1)
		p.bytes.Add(r.Size)
		if r.Size > small {
			s = p.large
		}
	case opConflict:
		p.files.Add(1)
		p.bytes.Add(l.Size + r.Size)
		if l.Size > small || r.Size > small {
			s = p.large
		}
	case opDeleteLocal, opDeleteRemote:
		p.files.Add(1)
		p.dels.Add(1)
		if op == opDeleteLocal {
			p.localDels.Add(1)
		}
	}
	if err := s.add(action{Op: op, Path: path, L: l, R: r}); err != nil {
		pl.emitErr.CompareAndSwap(nil, err)
	}
}

// fileCRC reads a device file and returns its CRC32C; errChanged if it isn't as it was seen.
func fileCRC(ctx context.Context, fsys source.FS, path string, size int64, mtime time.Time) (uint32, error) {
	r, err := fsys.Open(ctx, path)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	h := gcs.NewCRC32C()
	n, err := io.Copy(h, &ctxReader{ctx, io.NewSectionReader(r, 0, size+1)})
	if err != nil {
		return 0, err
	}
	st, err := r.Stat()
	if err != nil {
		return 0, err
	}
	if n != size || st.Size != size || !st.MTime.Equal(mtime) {
		return 0, errChanged
	}
	return h.Sum32(), nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (r *ctxReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func (e *Engine) parallel(cfg Config) int {
	if cfg.MaxParallel > 0 {
		return cfg.MaxParallel
	}
	return defaultParallel
}
