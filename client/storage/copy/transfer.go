package copy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pohcee/procy-server/client/storage/copy/source"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
)

// run state shared by the transfers of one run
type transfers struct {
	e      *Engine
	cfg    Config
	fsys   source.FS
	prefix string
	meter  meter
}

// execute carries out a plan: MaxParallel workers, half of them preferring large files so that neither kind waits for
// the other; no file is started outside the window; folders are removed last, deepest first.
func (e *Engine) execute(ctx context.Context, cfg Config, fsys source.FS, p *plan, win window) error {
	e.pendingFiles.Store(p.files.Load() + p.waitingFiles.Load()) // the uploads that wait stay pending
	e.pendingBytes.Store(p.bytes.Load() + p.waitingBytes.Load())
	e.setStatus(func(st *storage.CopyStatus) { st.State = storage.StateCopying })
	e.moved.Store(0)

	t := &transfers{e: e, cfg: cfg, fsys: fsys, prefix: fullPrefix(cfg)}
	t.meter = meter{ctx: ctx, lim: newLimiter(cfg.Copy.RateKbps), count: func(n int64) { e.moved.Add(n) }, hook: e.readAtHook}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var closed sync.Once
	outside := false
	var outMu sync.Mutex
	isOpen := func() bool {
		if win.open(e.now()) {
			return true
		}
		outMu.Lock()
		outside = true
		outMu.Unlock()
		return false
	}
	small, large := make(chan action), make(chan action)
	var spoolErr error
	var feeders sync.WaitGroup
	feed := func(s *spool, ch chan<- action) {
		defer close(ch)
		err := s.each(func(a action) bool {
			if !isOpen() {
				return false
			}
			select {
			case ch <- a:
				return true
			case <-ctx.Done():
				return false
			}
		})
		if err != nil {
			closed.Do(func() { spoolErr = err })
			cancel()
		}
	}
	feeders.Go(func() { feed(p.small, small) })
	feeders.Go(func() { feed(p.large, large) })

	stopSpeed := e.measureSpeed()
	var workers sync.WaitGroup
	for i := range e.parallel(cfg) {
		preferLarge := i%2 == 1
		workers.Go(func() {
			s, l := (<-chan action)(small), (<-chan action)(large)
			for {
				a, ok, more := next(ctx, s, l, preferLarge)
				if !more {
					return
				}
				if !ok { // one queue ended
					if a.Op == 0 && a.Path == "small" {
						s = nil
					} else {
						l = nil
					}
					continue
				}
				t.do(ctx, a)
			}
		})
	}
	workers.Wait()
	feeders.Wait()
	stopSpeed()

	if ctx.Err() == nil && !outside && spoolErr == nil {
		slices.Reverse(p.rmdirs) // children sort after their folder
		for _, d := range p.rmdirs {
			name := strings.TrimSuffix(d, "/")
			// Only a folder is removed: a file (or link) made in its place since the plan is left for the next run.
			if _, err := fsys.Stat(ctx, name); errors.Is(err, fs.ErrNotExist) {
				e.ix.remove(d)
				continue
			}
			if entries, err := fsys.ReadDir(ctx, name); err != nil || len(entries) > 0 {
				continue // not a folder, or not empty: not renamed for the check below, which programs in it might see
			}
			if removeAsPlanned(ctx, fsys, name, func(st source.Entry) bool { return st.Kind == source.Dir }) == nil {
				e.ix.remove(d)
			}
		}
	}
	switch {
	case spoolErr != nil:
		return spoolErr
	case outside:
		return ErrOutsideWindow
	}
	return ctx.Err()
}

// next takes an action from one of the queues. ok false with Path "small" or "large" says that queue ended; more false
// says both ended or ctx did.
func next(ctx context.Context, small, large <-chan action, preferLarge bool) (a action, ok, more bool) {
	if small == nil && large == nil {
		return a, false, false
	}
	first := small
	if preferLarge {
		first = large
	}
	if first != nil {
		select {
		case a, ok = <-first:
			return tag(a, ok, first == small)
		default:
		}
	}
	select {
	case a, ok = <-small:
		return tag(a, ok, true)
	case a, ok = <-large:
		return tag(a, ok, false)
	case <-ctx.Done():
		return a, false, false
	}
}

func tag(a action, ok, small bool) (action, bool, bool) {
	if ok {
		return a, true, true
	}
	if small {
		return action{Path: "small"}, false, true
	}
	return action{Path: "large"}, false, true
}

// measureSpeed keeps Status.BytesPerSec as the average of the last 5 seconds.
func (e *Engine) measureSpeed() (stop func()) {
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		var samples []int64
		for {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			samples = append(samples, e.moved.Load())
			if len(samples) > 6 {
				samples = samples[1:]
			}
			rate := (samples[len(samples)-1] - samples[0]) / int64(max(len(samples)-1, 1))
			e.setStatus(func(st *storage.CopyStatus) { st.BytesPerSec = rate })
		}
	})
	return func() { close(done); wg.Wait() }
}

// do carries out one action. Errors are recorded per path; a changed file or bucket is left for the next run.
func (t *transfers) do(ctx context.Context, a action) {
	e := t.e
	if e.beforeAction != nil {
		e.beforeAction(a)
	}
	var err error
	defer func() {
		if p := recover(); p != nil { // bbolt, on a damaged index: the run ends and moves it aside
			e.ix.fail(fmt.Errorf("%w: %v", errRecord, p))
			e.pathError(a.Path, fmt.Errorf("%v", p))
		}
	}()
	transfer := true
	switch a.Op {
	case opRecord:
		transfer = false
		if strings.HasSuffix(a.Path, "/") {
			e.ix.put(a.Path, record{Dir: true, Gen: a.R.Gen})
		} else {
			e.ix.put(a.Path, record{Size: a.L.Size, MTime: a.L.MTime.UnixNano(), CRC: a.L.CRC, Gen: a.R.Gen})
		}
	case opDrop:
		transfer = false
		e.ix.remove(a.Path)
	case opUpload:
		var r record
		if r, err = t.upload(ctx, a.Path, a.L, a.R.Gen); err == nil {
			t.recorded(a, a.Path, r)
		}
	case opDownload:
		var r record
		if r, err = t.download(ctx, a.Path, a.R, a.L); err == nil {
			t.recorded(a, a.Path, r)
		}
	case opConflict:
		err = t.conflict(ctx, a)
	case opDeleteRemote, opDeletePlaceholder:
		transfer = a.Op == opDeleteRemote
		// Only the generation the plan saw: a newer object is left for the next run (gcs.ErrPrecondition, below).
		gen := a.R.Gen
		err = t.cfg.Bucket.Delete(ctx, t.prefix+a.Path, &gen)
		if err == nil || errors.Is(err, gcs.ErrNotFound) {
			err = nil
			e.ix.remove(a.Path)
		}
	case opDeleteLocal:
		// Only if the file is still as L at the moment it goes (as the object above goes only at R.Gen).
		if err = removeAsPlanned(ctx, t.fsys, a.Path, func(st source.Entry) bool {
			return st.Kind == source.File && st.Size == a.L.Size && st.MTime.Equal(a.L.MTime)
		}); err == nil {
			e.ix.remove(a.Path)
		}
	case opMkdir:
		transfer = false
		if err = t.fsys.MkdirAll(ctx, strings.TrimSuffix(a.Path, "/")); err == nil {
			e.ix.put(a.Path, record{Dir: true, Gen: a.R.Gen})
		}
	case opPlaceholder:
		transfer = false
		zero := int64(0)
		var o gcs.Object
		o, err = t.cfg.Bucket.Put(ctx, t.prefix+a.Path, bytes.NewReader(nil), 0, gcs.PutOptions{IfGenerationMatch: &zero})
		if err == nil {
			e.ix.put(a.Path, record{Dir: true, Gen: o.Generation})
		}
	}
	if transfer {
		e.pendingFiles.Add(-1)
		e.pendingBytes.Add(-max(plannedBytes(a), 0))
	}
	switch {
	case err == nil, ctx.Err() != nil:
	case errors.Is(err, errChanged):
		e.log.Debugf("copy %s: %s: %v", t.cfg.Copy.ID, a.Path, err)
	case errors.Is(err, gcs.ErrPrecondition):
		// The bucket changed since it was listed: the next run compares again, with a full listing.
		e.needFull.Store(true)
		e.log.Debugf("copy %s: %s changed in the bucket meanwhile", t.cfg.Copy.ID, a.Path)
	default:
		e.pathError(a.Path, err)
	}
}

func plannedBytes(a action) int64 {
	switch a.Op {
	case opUpload:
		return a.L.Size
	case opDownload:
		return a.R.Size
	case opConflict:
		return a.L.Size + a.R.Size
	}
	return 0
}

func (t *transfers) recorded(a action, p string, r record) {
	if t.e.afterTransfer != nil {
		t.e.afterTransfer(a)
	}
	t.e.ix.put(p, r)
}

// errExists is reported: it lasts if it is the same name in other capitals.
var errExists = errors.New("a file of this name is on the device (made meanwhile, or the same name in other capitals)")

// unchanged checks that a device path is still as the plan saw it (L.Exists false: still absent).
func (t *transfers) unchanged(ctx context.Context, p string, l side) error {
	st, err := t.fsys.Stat(ctx, p)
	switch {
	case !l.Exists && errors.Is(err, fs.ErrNotExist):
		return nil
	case !l.Exists && err == nil:
		return errExists
	case err != nil:
		if errors.Is(err, fs.ErrNotExist) {
			return errChanged
		}
		return err
	case st.Kind != source.File || st.Size != l.Size || !st.MTime.Equal(l.MTime):
		return errChanged
	}
	return nil
}

// upload sends a device file to the object p if the object is still at generation ifGen (0: absent).
func (t *transfers) upload(ctx context.Context, p string, l side, ifGen int64) (record, error) {
	e := t.e
	r, err := t.fsys.Open(ctx, p)
	if err != nil {
		return record{}, err
	}
	defer r.Close()
	st, err := r.Stat()
	if err != nil {
		return record{}, err
	}
	if st.Size != l.Size || !st.MTime.Equal(l.MTime) {
		return record{}, errChanged
	}
	name := t.prefix + p
	opts := gcs.PutOptions{IfGenerationMatch: &ifGen, MTime: l.MTime}
	// Only the speed counts bytes as they go: UploadedBytes (which the server meters as storage written) counts an
	// object once it is stored, below; a refused or broken upload adds nothing.
	m := t.meter
	var obj gcs.Object
	var crc uint32
	if l.Size <= e.small {
		buf := make([]byte, l.Size)
		if _, err := io.ReadFull(r, buf); err != nil {
			return record{}, err
		}
		crc = gcs.Checksum(buf)
		if l.HasCRC && crc != l.CRC {
			return record{}, errChanged
		}
		opts.CRC32C = &crc
		obj, err = t.cfg.Bucket.Put(ctx, name, meteredReader{m, bytes.NewReader(buf)}, l.Size, opts)
		if err != nil {
			return record{}, err
		}
	} else {
		if crc, err = t.largeCRC(ctx, r, l); err != nil {
			return record{}, err
		}
		opts.CRC32C = &crc
		if obj, err = t.resumable(ctx, p, name, r, l, crc, ifGen, opts, m); err != nil {
			return record{}, err
		}
	}
	e.uploaded.Add(l.Size)
	return record{Size: l.Size, MTime: l.MTime.UnixNano(), CRC: crc, Gen: obj.Generation}, nil
}

func (t *transfers) largeCRC(ctx context.Context, r io.ReaderAt, l side) (uint32, error) {
	if l.HasCRC {
		return l.CRC, nil
	}
	h := gcs.NewCRC32C()
	n, err := io.Copy(h, &ctxReader{ctx, io.NewSectionReader(r, 0, l.Size)})
	if err != nil {
		return 0, err
	}
	if n != l.Size {
		return 0, errChanged
	}
	return h.Sum32(), nil
}

// resumable sends a large file in a resumable upload whose session is saved before the first byte, so a restart
// continues where it stopped.
func (t *transfers) resumable(ctx context.Context, p, name string, r io.ReaderAt, l side, crc uint32, ifGen int64,
	opts gcs.PutOptions, m meter) (gcs.Object, error) {
	e := t.e
	var up *gcs.Upload
	if s, ok := e.ix.upload(p); ok {
		if s.Size == l.Size && s.MTime == l.MTime.UnixNano() && s.CRC == crc && s.IfGen == ifGen {
			var err error
			if up, err = t.cfg.Bucket.ResumeUpload(ctx, s.URI, l.Size); err != nil {
				if ctx.Err() != nil || !sessionGone(err) {
					return gcs.Object{}, err // keep the session for the next run
				}
				e.log.Debugf("copy %s: %s: the upload starts anew: %v", t.cfg.Copy.ID, p, err)
				up = nil
			}
		}
		if up == nil {
			if err := e.ix.dropUpload(p); err != nil {
				return gcs.Object{}, err
			}
		}
	}
	if up == nil {
		var err error
		if up, err = t.cfg.Bucket.StartUpload(ctx, name, l.Size, opts); err != nil {
			return gcs.Object{}, err
		}
		err = e.ix.setUpload(p, uploadSession{URI: up.URI(), Size: l.Size, MTime: l.MTime.UnixNano(), CRC: crc,
			IfGen: ifGen, Start: e.now().Unix()})
		if err != nil {
			return gcs.Object{}, err
		}
	}
	obj, err := up.Send(ctx, meteredReaderAt{m, r}, nil)
	if err == nil || errors.Is(err, gcs.ErrPrecondition) || errors.Is(err, gcs.ErrNotFound) {
		if derr := e.ix.dropUpload(p); derr != nil && err == nil {
			err = derr
		}
	}
	return obj, err
}

// download writes the object p at generation r.Gen to the device path dst, if dst is still as l. It goes to a hidden
// file next to it first, is checked, gets the object's time, and is renamed into place.
func (t *transfers) download(ctx context.Context, p string, r, l side) (rec record, err error) {
	return t.downloadTo(ctx, p, p, r, l)
}

func (t *transfers) downloadTo(ctx context.Context, object, dst string, r, l side) (rec record, err error) {
	e := t.e
	dir := path.Dir(dst)
	if dir == "." {
		dir = ""
	}
	if err := t.fsys.MkdirAll(ctx, dir); err != nil {
		return rec, err
	}
	w, err := t.fsys.CreateTemp(ctx, dir)
	if err != nil {
		return rec, err
	}
	tmp := w.Name()
	defer func() {
		if err != nil {
			_ = w.Close()
			_ = t.fsys.Remove(context.WithoutCancel(ctx), tmp)
		}
	}()
	rc, err := t.cfg.Bucket.Read(ctx, t.prefix+object, r.Gen, 0, -1)
	if err != nil {
		return rec, err
	}
	m := t.meter
	m.count = func(n int64) { e.moved.Add(n); e.downloaded.Add(n) }
	h := gcs.NewCRC32C()
	n, err := io.Copy(io.MultiWriter(w, h), meteredReader{m, rc})
	_ = rc.Close()
	if err != nil {
		return rec, err
	}
	if err = w.Close(); err != nil {
		return rec, err
	}
	if n != r.Size || r.HasCRC && h.Sum32() != r.CRC {
		return rec, fmt.Errorf("the download doesn't match the bucket's checksum (%d of %d bytes)", n, r.Size)
	}
	if !r.MTime.IsZero() {
		if err = t.fsys.Chtimes(ctx, tmp, r.MTime); err != nil {
			return rec, err
		}
	}
	if err = t.unchanged(ctx, dst, l); err != nil {
		return rec, err
	}
	if err = t.fsys.Rename(ctx, tmp, dst); err != nil {
		return rec, err
	}
	st, err := t.fsys.Stat(ctx, dst)
	if err != nil {
		return rec, err
	}
	return record{Size: st.Size, MTime: st.MTime.UnixNano(), CRC: h.Sum32(), Gen: r.Gen}, nil
}

// conflict keeps both versions: the bucket's is copied (in the bucket) to "name (conflict, bucket, <time>).ext", the
// device's is uploaded in its place, and the copy is downloaded next to it. The device's file is never renamed, so
// programs that have it open aren't disturbed.
func (t *transfers) conflict(ctx context.Context, a action) error {
	e := t.e
	stamp := e.now().Format("2006-01-02 15.04")
	var obj gcs.Object
	var cname string
	for i := 1; ; i++ {
		if i > 20 {
			return errors.New("no free name for the conflict copy")
		}
		cname = conflictName(a.Path, stamp, i)
		if err := t.unchanged(ctx, cname, side{}); err != nil {
			continue // taken on the device
		}
		zero := int64(0)
		var err error
		obj, err = t.cfg.Bucket.Copy(ctx, t.prefix+a.Path, a.R.Gen, t.prefix+cname, &zero)
		if errors.Is(err, gcs.ErrPrecondition) {
			continue // taken in the bucket
		}
		if errors.Is(err, gcs.ErrNotFound) {
			return errChanged // the bucket's version is gone: the next run decides
		}
		if err != nil {
			return err
		}
		break
	}
	e.conflicts.Add(1)
	rec, err := t.upload(ctx, a.Path, a.L, a.R.Gen)
	if err != nil {
		return err
	}
	t.recorded(a, a.Path, rec)
	r := side{Exists: true, Size: obj.Size, CRC: obj.CRC32C, HasCRC: obj.HasCRC32C, Gen: obj.Generation, MTime: a.R.MTime}
	crec, err := t.downloadTo(ctx, cname, cname, r, side{})
	if err != nil {
		return err
	}
	t.e.ix.put(cname, crec)
	return nil
}

// conflictName: "dir/name (conflict, bucket, 2026-12-25 14.03).ext", with ", 2" and up when taken.
func conflictName(p, stamp string, n int) string {
	return taggedName(p, "conflict, bucket, "+stamp, n)
}

// taggedName: "dir/name (tag).ext", with ", 2" and up when n > 1.
func taggedName(p, tag string, n int) string {
	dir, base := path.Split(p)
	ext := path.Ext(base)
	if ext == base || len(ext) > 10 || strings.ContainsAny(ext, " ") {
		ext = "" // ".profile", or a dot that isn't an extension
	}
	stem := strings.TrimSuffix(base, ext)
	if n > 1 {
		tag += fmt.Sprintf(", %d", n)
	}
	return dir + stem + " (" + tag + ")" + ext
}

// sessionGone tells an upload session that can't be continued from a failure to reach Google.
func sessionGone(err error) bool {
	if errors.Is(err, gcs.ErrNotFound) {
		return true
	}
	var ge *gcs.Error
	if errors.As(err, &ge) {
		return ge.Status >= 400 && ge.Status < 500 && ge.Status != 408 && ge.Status != 429
	}
	var ne net.Error
	return !errors.As(err, &ne) // not a network failure: e.g. a session URI that isn't Google's
}
