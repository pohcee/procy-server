package copy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/pohcee/procy-server/client/storage/copy/source"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
)

// A backup (storage.Copy.Backup) is a copy that uploads only the newest set of its folder, once per new RunRequested.
// Its state is in the index (keyBackup), so a run goes on after a restart and each RunRequested is acted on once. It
// only adds objects: nothing is ever replaced or deleted, so add-only tokens are enough.
//
// A run looks for the entries that match the pattern and takes the newest set (by the newest modified time of its
// files). Times later than the clock + futureSlack are a wrong clock (here or where the files were made), not a write:
// they are left out, and a set with only such times is never taken, so one such set can't hide later ones. A set that
// isn't newer than the last one uploaded is never uploaded (nothing_new). The set is finished when the fingerprint of
// its paths, sizes and times stayed the same for SettleS, seen over time (a file written on a network share may keep
// an old time while it grows), and its newest time is SettleS old by the clock. Then each file
// goes to prefix + its path in the folder, unless an object with the same size and CRC32C is there; an object with
// other content fails the run. Empty folders get a "folder/" object, as with copies; those aren't counted.

const (
	// BackupRetry is how long a backup waits to try again after a failure that may pass (a broken line, an expired
	// token, an error of Google's).
	BackupRetry = 5 * time.Minute
	// backup phases of a running run
	phaseLook   = "look"   // finding the newest set and waiting for it to be finished
	phaseUpload = "upload" // uploading the set
	// futureSlack: a file time later than the clock by more than this isn't trusted.
	futureSlack = 5 * time.Minute
)

// BackupWait is returned by Run of a backup that waits: for its set to be finished, or to try again. The run goes on
// when Run is called again, after After.
type BackupWait struct {
	After  time.Duration
	Reason string
}

func (w *BackupWait) Error() string { return w.Reason }

// backupState is a backup's record in the index.
type backupState struct {
	Run   storage.BackupRun `json:"run"`
	Phase string            `json:"phase,omitempty"`
	// Print is the set's fingerprint when it was last looked at, the same since Since.
	Print string    `json:"print,omitempty"`
	Since time.Time `json:"since,omitzero"`
	// Made is the run's set's newest time; Run.MadeAt shows it, but never later than the clock.
	Made time.Time `json:"made,omitzero"`
	// The set last uploaded (or found uploaded). A set not newer than LastMade is never uploaded.
	LastSet   string    `json:"last_set,omitempty"`
	LastMade  time.Time `json:"last_made,omitzero"`
	LastFiles int64     `json:"last_files,omitempty"`
	LastBytes int64     `json:"last_bytes,omitempty"`
}

// errOtherContent: an object of the set's name is in the bucket with other content. It is never replaced.
var errOtherContent = errors.New("is in the bucket with other content; it isn't replaced")

// errSetChanged: the set changed after it was taken as finished.
var errSetChanged = errors.New("the set changed after it was taken as finished")

// backupFailed ends a run as failed with its message.
type backupFailed struct{ msg string }

func (f backupFailed) Error() string { return f.msg }

func failf(format string, a ...any) error { return backupFailed{fmt.Sprintf(format, a...)} }

// SetRequested gives the copy's current RunRequested to an engine kept across a change of the schedule.
func (e *Engine) SetRequested(t time.Time) {
	e.cfgMu.Lock()
	e.cfg.Copy.RunRequested = t
	e.cfgMu.Unlock()
}

// loadBackup shows the last run, kept in the index, in Status.
func (e *Engine) loadBackup() error {
	var st backupState
	if err := e.ix.metaJSON(keyBackup, &st); err != nil {
		return err
	}
	e.showBackup(st)
	return nil
}

// showBackup puts a backup's state in Status.
func (e *Engine) showBackup(st backupState) {
	e.setStatus(func(s *storage.CopyStatus) {
		s.Files, s.Bytes = st.LastFiles, st.LastBytes
		s.Message = ""
		if st.Run.Requested.IsZero() {
			s.Backup = nil
			s.State = storage.StateWaiting
			return
		}
		r := st.Run
		s.Backup = &r
		switch r.State {
		case storage.BackupUploaded, storage.BackupNothingNew:
			s.State, s.LastRunFinished = storage.StateUpToDate, r.Finished
		case storage.BackupFailed:
			s.State, s.Message = storage.StateError, r.Message
		default:
			s.State = storage.StateWaiting
			if st.Phase == phaseUpload {
				s.State = storage.StateCopying
			}
			s.Message = r.Message
		}
	})
}

func (e *Engine) saveBackup(st backupState) error {
	e.showBackup(st)
	return e.ix.setMetaJSON(keyBackup, st)
}

// pollEvery is how often a set that isn't finished is looked at again.
func pollEvery(settle time.Duration) time.Duration {
	return min(max(settle/4, 15*time.Second), 2*time.Minute)
}

// runBackup is Run of a backup.
func (e *Engine) runBackup(ctx context.Context, cfg Config) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = e.damaged(fmt.Errorf("%w: %v", errRecord, p))
		}
	}()
	var st backupState
	if err := e.ix.metaJSON(keyBackup, &st); err != nil {
		return e.damaged(err)
	}
	req := cfg.Copy.RunRequested
	fresh := !req.IsZero() && req.After(e.ix.metaTime(keySeenRun))
	running := st.Run.State == storage.BackupRunning
	switch {
	case fresh && running:
		// A new request while a run goes: the run goes on and answers it.
		st.Run.Requested = req
	case fresh:
		st.Run = storage.BackupRun{Requested: req, State: storage.BackupRunning}
		st.Phase, st.Print, st.Since, st.Made = phaseLook, "", time.Time{}, time.Time{}
	case !running:
		e.showBackup(st)
		return nil
	}
	if fresh {
		if err := e.ix.setMetaTime(keySeenRun, req); err != nil {
			return err
		}
		if err := e.saveBackup(st); err != nil {
			return err
		}
	}
	e.setStatus(func(s *storage.CopyStatus) { s.LastRunStarted, s.Errors = e.now(), nil })
	err = e.backupStep(ctx, cfg, &st)
	var failed backupFailed
	var wait *BackupWait
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err == nil:
	case errors.As(err, &failed):
		st.Run.State, st.Run.Message, st.Run.Finished, st.Phase = storage.BackupFailed, failed.msg, e.now(), ""
		e.log.Errorf("backup %s: %s", cfg.Copy.ID, failed.msg)
		err = nil
	case errors.As(err, &wait):
		st.Run.Message = wait.Reason
	default:
		// may pass: try again later, the run stays running
		st.Run.Message = "waiting to try again: " + err.Error()
		e.log.Errorf("backup %s: %v; trying again in %s", cfg.Copy.ID, err, BackupRetry)
		err = &BackupWait{After: BackupRetry, Reason: st.Run.Message}
	}
	if serr := e.saveBackup(st); serr != nil {
		return serr
	}
	return err
}

// backupStep goes on with a running run: nil when it ended (st says how), backupFailed, *BackupWait, or an error that
// may pass.
func (e *Engine) backupStep(ctx context.Context, cfg Config, st *backupState) error {
	fsys, err := cfg.Source(ctx, false)
	if errors.Is(err, source.ErrRootMissing) {
		return failf("the folder %s doesn't exist", cfg.Copy.SourcePath)
	}
	if err != nil {
		return err
	}
	var once sync.Once
	closeFS := func() { once.Do(func() { _ = fsys.Close() }) }
	stop := context.AfterFunc(ctx, closeFS)
	defer func() { stop(); closeFS() }()

	if st.Phase != phaseUpload {
		if err := e.lookForSet(ctx, cfg, fsys, st); err != nil || st.Run.State != storage.BackupRunning {
			return err
		}
		if err := e.saveBackup(*st); err != nil {
			return err
		}
	}
	return e.uploadSet(ctx, cfg, fsys, st)
}

// lookForSet finds the newest set and waits until it is finished; then st.Phase is phaseUpload. It ends the run as
// nothing_new if the newest set isn't newer than the last one uploaded.
func (e *Engine) lookForSet(ctx context.Context, cfg Config, fsys source.FS, st *backupState) error {
	b := cfg.Copy.Backup
	settle := time.Duration(b.SettleS) * time.Second
	now := e.now()
	limit := now.Add(futureSlack)
	sets, err := findSets(ctx, fsys, b.Pattern, skipper{patterns: cfg.Copy.Skip}, len(fullPrefix(cfg)), limit)
	if err != nil {
		return fmt.Errorf("reading the folder: %w", err)
	}
	if len(sets) == 0 {
		return failf("nothing in %s matches %q", cfg.Copy.SourcePath, b.Pattern)
	}
	var n, future *candidate
	for i := range sets {
		s := &sets[i]
		switch {
		case s.made.IsZero():
			if future == nil || s.future.After(future.future) {
				future = s
			}
		case n == nil || s.made.After(n.made) || s.made.Equal(n.made) && s.path > n.path:
			n = s
		}
	}
	if n == nil {
		return failf("every set is dated in the future (%s is dated %s, the device's clock says %s): "+
			"the device's clock or the files' times are wrong", future.path, future.future.UTC().Format(time.RFC3339),
			now.UTC().Format(time.RFC3339))
	}
	madeAt := n.made
	if madeAt.After(now) {
		madeAt = now
	}
	// A last time in the future came from a wrong clock: it mustn't hold back every later set.
	if !st.LastMade.IsZero() && !st.LastMade.After(limit) && !n.made.After(st.LastMade) {
		st.Run = storage.BackupRun{Requested: st.Run.Requested, State: storage.BackupNothingNew, Set: n.path,
			MadeAt: madeAt, Finished: now}
		if n.path == st.LastSet {
			st.Run.Files, st.Run.Bytes = st.LastFiles, st.LastBytes
		} else {
			st.Run.Message = fmt.Sprintf("the newest set, %s, isn't newer than the last one uploaded, %s", n.path, st.LastSet)
		}
		st.Phase = ""
		return nil
	}
	if st.Run.Set != n.path || st.Print != n.print {
		st.Print, st.Since = n.print, now
	}
	st.Run.Set, st.Run.MadeAt, st.Run.Files, st.Run.Bytes, st.Made = n.path, madeAt, n.files, n.bytes, n.made
	// n.made is at most futureSlack ahead, so this wait is bounded
	left := max(settle-now.Sub(st.Since), n.made.Add(settle).Sub(now))
	if left > 0 {
		return &BackupWait{After: min(left, pollEvery(settle)),
			Reason: fmt.Sprintf("waiting until %s is finished (unchanged for %s)", n.path, settle)}
	}
	if n.err != nil {
		return failf("%s can't be read: %v", n.path, n.err)
	}
	if n.files == 0 {
		return failf("the newest set, %s, has no files", n.path)
	}
	st.Phase, st.Run.Message = phaseUpload, ""
	return nil
}

// candidate is an entry that matches the pattern, as it is now.
type candidate struct {
	path         string // slash path in the folder
	dir          bool
	made         time.Time // the newest modified time of its files (its own when it has none) up to the limit; zero: none
	future       time.Time // the newest time later than the limit, left out of made
	print        string
	files, bytes int64
	err          error // a path in it that can't be read or be an object name
}

// findSets lists the entries of fsys that match pattern, part by part. Links are never followed, and skipped paths and
// temporary files of ours are left out. Times later than limit aren't taken as the sets' times.
func findSets(ctx context.Context, fsys source.FS, pattern string, sk skipper, prefixN int, limit time.Time) ([]candidate, error) {
	parts := strings.Split(pattern, "/")
	var out []candidate
	var walk func(dir string, i int) error
	walk = func(dir string, i int) error {
		entries, err := fsys.ReadDir(ctx, dir)
		if err != nil {
			if i > 0 && errors.Is(err, fs.ErrNotExist) {
				return nil // gone meanwhile
			}
			return err
		}
		for _, en := range entries {
			p := source.Join(dir, en.Name)
			if ok, _ := path.Match(parts[i], en.Name); !ok || sk.skipped(p) {
				continue
			}
			switch {
			case en.Kind != source.Dir && en.Kind != source.File:
			case i < len(parts)-1:
				if en.Kind == source.Dir {
					if err := walk(p, i+1); err != nil {
						return err
					}
				}
			default:
				c := setPrint(ctx, fsys, p, en, sk, prefixN, limit)
				out = append(out, c)
			}
		}
		return ctx.Err()
	}
	return out, walk("", 0)
}

// setPrint walks a set: its files, bytes, newest time up to limit and fingerprint (of every path, size and time).
func setPrint(ctx context.Context, fsys source.FS, p string, en source.Entry, sk skipper, prefixN int, limit time.Time) candidate {
	c := candidate{path: p, dir: en.Kind == source.Dir}
	h := sha256.New()
	addTime := func(t time.Time) {
		switch {
		case t.After(limit):
			if t.After(c.future) {
				c.future = t
			}
		case t.After(c.made):
			c.made = t
		}
	}
	add := func(it localItem) {
		switch {
		case it.Unknown && it.Err != nil:
			fmt.Fprintf(h, "e %s\n", it.Path)
			if c.err == nil {
				c.err = fmt.Errorf("%s: %w", it.Path, it.Err)
			}
		case it.Unknown:
			fmt.Fprintf(h, "l %s\n", it.Path) // a link: never copied
		case it.Dir:
			fmt.Fprintf(h, "d %s %t\n", it.Path, it.Empty)
		default:
			fmt.Fprintf(h, "f %s %d %d\n", it.Path, it.Size, it.MTime.UnixNano())
			c.files++
			c.bytes += it.Size
			addTime(it.MTime)
		}
	}
	items, werr := setItems(ctx, fsys, p, en, sk, prefixN)
	for it, ok := items(); ok; it, ok = items() {
		add(it)
	}
	if err := werr(); err != nil {
		fmt.Fprintf(h, "! %v\n", err)
		if c.err == nil {
			c.err = err
		}
	}
	if c.files == 0 {
		addTime(en.MTime)
	}
	c.print = hex.EncodeToString(h.Sum(nil))
	return c
}

// setItems gives the items of a set in name order: the file itself, or what is in the folder (paths relative to the
// copy's folder). The second function is the walk's error, after the end.
func setItems(ctx context.Context, fsys source.FS, p string, en source.Entry, sk skipper, prefixN int) (func() (localItem, bool), func() error) {
	if en.Kind == source.Dir {
		w := &walker{ctx: ctx, fsys: fsys, skip: sk, prefixN: prefixN, start: p + "/"}
		return w.next, func() error { return w.err }
	}
	done := false
	return func() (localItem, bool) {
		if done {
			return localItem{}, false
		}
		done = true
		it := localItem{Path: p, Size: en.Size, MTime: en.MTime}
		if err := checkObjectPath(p, prefixN); err != nil {
			it.Unknown, it.Err = true, err
		}
		return it, true
	}, func() error { return nil }
}

// setEntry looks at the set itself again.
func setEntry(ctx context.Context, fsys source.FS, p string) (source.Entry, error) {
	en, err := fsys.Stat(ctx, p)
	if err != nil {
		return en, err
	}
	if en.Kind != source.Dir && en.Kind != source.File {
		return en, fmt.Errorf("%s isn't a file or folder any more", p)
	}
	return en, nil
}

// uploadSet uploads the set that lookForSet found finished. Each file is uploaded only if it isn't in the bucket
// already; it ends the run as uploaded once every file is there and the set is still as it was.
func (e *Engine) uploadSet(ctx context.Context, cfg Config, fsys source.FS, st *backupState) error {
	set := st.Run.Set
	prefix := fullPrefix(cfg)
	sk := skipper{patterns: cfg.Copy.Skip}
	// The records and upload sessions are of the set being uploaded only.
	if id := identity(cfg) + "\x00set\x00" + set; e.ix.identity() != id {
		if err := e.ix.reset(id); err != nil {
			return err
		}
	}
	if err := e.ix.dropStaleUploads(e.now(), sessionMaxAge); err != nil {
		return err
	}
	check := func() error {
		en, err := setEntry(ctx, fsys, set)
		if errors.Is(err, fs.ErrNotExist) {
			return failf("%s: %v", set, errSetChanged)
		}
		if err != nil {
			return err
		}
		if c := setPrint(ctx, fsys, set, en, sk, len(prefix), e.now().Add(futureSlack)); c.print != st.Print {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return failf("%s: %v", set, errSetChanged)
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	en, err := setEntry(ctx, fsys, set)
	if err != nil {
		return err
	}

	e.setStatus(func(s *storage.CopyStatus) { s.State = storage.StateCopying })
	e.pendingFiles.Store(st.Run.Files)
	e.pendingBytes.Store(st.Run.Bytes)
	e.moved.Store(0)
	stopSpeed := e.measureSpeed()
	defer stopSpeed()
	t := &transfers{e: e, cfg: cfg, fsys: fsys, prefix: prefix}
	t.meter = meter{ctx: ctx, lim: newLimiter(cfg.Copy.RateKbps), count: func(n int64) { e.moved.Add(n) }, hook: e.readAtHook}
	u := &setUpload{t: t}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	u.cancel = cancel

	jobs := make(chan func())
	var wg sync.WaitGroup
	for range e.parallel(cfg) {
		wg.Go(func() {
			for j := range jobs {
				j()
			}
		})
	}
	items, werr := setItems(ctx, fsys, set, en, sk, len(prefix))
	var rs remoteStream = emptyStream{}
	if en.Kind == source.Dir {
		rs = e.listRemote(ctx, cfg.Bucket, prefix+set+"/", func(string) error { return nil })
	}
	remoteKey := func(it remoteItem) string { return set + "/" + it.Path }
	for it, ok := items(); ok && ctx.Err() == nil; it, ok = items() {
		var r *side
		for {
			rh, rok := rs.peek()
			if !rok || remoteKey(rh) > it.Path {
				break
			}
			rs.next()
			if remoteKey(rh) == it.Path && rh.Invalid == nil {
				r = &rh.S
			}
		}
		switch {
		case it.Unknown && it.Err != nil:
			u.fail(failf("%s can't be uploaded: %v", it.Path, it.Err))
		case it.Unknown:
		case it.Dir && it.Empty:
			jobs <- func() { u.placeholder(ctx, it.Path, r) }
		case !it.Dir:
			l := side{Exists: true, Size: it.Size, MTime: it.MTime}
			jobs <- func() { u.file(ctx, it.Path, l, r) }
		}
	}
	close(jobs)
	wg.Wait()
	rs.close()
	if ferr := e.ix.flush(); ferr != nil {
		return ferr
	}
	if err := u.result(); err != nil {
		return err
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case werr() != nil:
		return failf("%s: %v (%v)", set, errSetChanged, werr())
	case rs.err() != nil:
		return rs.err()
	}
	if err := check(); err != nil {
		return err
	}
	now := e.now()
	st.Run.State, st.Run.Finished, st.Run.Message, st.Phase = storage.BackupUploaded, now, "", ""
	made := st.Made
	if made.IsZero() { // a run started by a client before Made
		made = st.Run.MadeAt
	}
	st.LastSet, st.LastMade, st.LastFiles, st.LastBytes = set, made, st.Run.Files, st.Run.Bytes
	e.pendingFiles.Store(0)
	e.pendingBytes.Store(0)
	e.log.Infof("backup %s: %s uploaded (%d files, %d bytes)", cfg.Copy.ID, set, st.Run.Files, st.Run.Bytes)
	return nil
}

// emptyStream is a bucket side with nothing (a set that is one file is looked up by its name).
type emptyStream struct{}

func (emptyStream) peek() (remoteItem, bool) { return remoteItem{}, false }
func (emptyStream) next() remoteItem         { return remoteItem{} }
func (emptyStream) err() error               { return nil }
func (emptyStream) close()                   {}

// setUpload is the state of one upload of a set.
type setUpload struct {
	t      *transfers
	cancel context.CancelFunc

	mu      sync.Mutex
	failed  error // ends the run
	retry   error // the first failure that may pass
	retries int
}

func (u *setUpload) fail(err error) {
	u.mu.Lock()
	if u.failed == nil {
		u.failed = err
	}
	u.mu.Unlock()
	u.cancel()
}

func (u *setUpload) result() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case u.failed != nil:
		return u.failed
	case u.retry != nil:
		files := "files"
		if u.retries == 1 {
			files = "file"
		}
		return fmt.Errorf("%d %s not uploaded yet: %w", u.retries, files, u.retry)
	}
	return nil
}

// done counts a file as in the bucket.
func (u *setUpload) done(l side) {
	u.t.e.pendingFiles.Add(-1)
	u.t.e.pendingBytes.Add(-l.Size)
}

func (u *setUpload) failure(p string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	switch {
	case errors.Is(err, errOtherContent):
		u.fail(failf("%s %v", p, err))
		return
	case errors.Is(err, errChanged), errors.Is(err, fs.ErrNotExist):
		u.fail(failf("%s: %v", p, errSetChanged))
		return
	}
	u.t.e.pathError(p, err)
	u.mu.Lock()
	if u.retry == nil {
		u.retry = fmt.Errorf("%s: %w", p, err)
	}
	u.retries++
	u.mu.Unlock()
}

// file makes sure the device file p (as l) is in the bucket; r is the object the listing saw (nil: none).
func (u *setUpload) file(ctx context.Context, p string, l side, r *side) {
	t, e := u.t, u.t.e
	if rec, ok := e.ix.get(p); ok && r != nil && rec.Size == l.Size && rec.MTime == l.MTime.UnixNano() && rec.Gen == r.Gen {
		u.done(l)
		return
	}
	if r == nil {
		if e.beforeAction != nil {
			e.beforeAction(action{Op: opUpload, Path: p, L: l})
		}
		rec, err := t.upload(ctx, p, l, 0)
		if err == nil {
			t.recorded(action{Op: opUpload, Path: p, L: l}, p, rec)
			u.done(l)
			return
		}
		// There meanwhile (an earlier attempt whose answer was lost): compare. An add-only token may say 403.
		if !errors.Is(err, gcs.ErrPrecondition) && !forbidden(err) {
			u.failure(p, err)
			return
		}
		o, found, lerr := lookup(ctx, t.cfg.Bucket, t.prefix+p)
		switch {
		case lerr != nil:
			u.failure(p, lerr)
			return
		case !found:
			u.failure(p, err)
			return
		}
		r = &side{Exists: true, Size: o.Size, CRC: o.CRC32C, HasCRC: o.HasCRC32C, Gen: o.Generation}
	}
	u.failure(p, u.same(ctx, p, l, *r))
}

// same records p if the object r has the device file's content, else errOtherContent.
func (u *setUpload) same(ctx context.Context, p string, l side, r side) error {
	t := u.t
	if r.Size != l.Size || !r.HasCRC {
		return errOtherContent
	}
	crc, err := fileCRC(ctx, t.fsys, p, l.Size, l.MTime)
	if err != nil {
		return err
	}
	if crc != r.CRC {
		return errOtherContent
	}
	t.e.ix.put(p, record{Size: l.Size, MTime: l.MTime.UnixNano(), CRC: crc, Gen: r.Gen})
	u.done(l)
	return nil
}

// placeholder makes the "folder/" object of an empty folder if there is none.
func (u *setUpload) placeholder(ctx context.Context, p string, r *side) {
	if r != nil {
		return
	}
	t := u.t
	zero := int64(0)
	_, err := t.cfg.Bucket.Put(ctx, t.prefix+p, bytes.NewReader(nil), 0, gcs.PutOptions{IfGenerationMatch: &zero})
	if errors.Is(err, gcs.ErrPrecondition) || forbidden(err) {
		if _, found, lerr := lookup(ctx, t.cfg.Bucket, t.prefix+p); lerr == nil && found {
			err = nil
		}
	}
	u.failure(p, err)
}

// forbidden: Google refused the request (403), as it may refuse an add-only token to write over an object.
func forbidden(err error) bool {
	var ge *gcs.Error
	return errors.As(err, &ge) && ge.Status == 403
}

// lookup finds the object name.
func lookup(ctx context.Context, b Bucket, name string) (gcs.Object, bool, error) {
	var found gcs.Object
	ok := false
	err := b.List(ctx, name, "", func(o gcs.Object) error {
		if o.Name == name {
			found, ok = o, true
		}
		return nil
	}, nil)
	return found, ok, err
}
