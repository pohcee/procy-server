package sessionfiles

import (
	"context"
	"errors"
	"os"
	"path"
	"sync"
	"sync/atomic"

	"github.com/pkg/sftp"

	"github.com/pohcee/procy-server/server/drives"
)

// driveWriter writes to a file next to the target, which then takes its name, like an upload. If the new file can't have
// the owner and permissions of the old one, that one is rewritten in place.
//
// Until everything is there, such a file has one byte too many. So whoever wrote it can tell by its size that it is
// incomplete, and by that byte, which is zero, that it is their own. Its time is only theirs if the writer could be aborted.
type driveWriter struct {
	*driveFile
	target string
	part   string // "" if it is written in place
	name   string
	size   int64
	mtime  int64
	old    *sftp.FileStat // nil: there is none
	expect *drives.Expect

	beginning sync.Mutex // held while the device answers, so not where that could take too long
	begun     bool
	failed    error

	damaged atomic.Bool
}

// Create begins a file.
func (d *drive) Create(ctx context.Context, name string, size, mtime int64, expect *drives.Expect) (drives.Writer, error) {
	at, err := d.at(name)
	if err != nil {
		return nil, err
	}
	w, err := ask(ctx, d, d.data, func(l *lane, c *channel) (*driveWriter, error) {
		w := &driveWriter{driveFile: &driveFile{d: d, l: l, c: c}, target: at, name: name, size: size, mtime: mtime, expect: expect}
		return w, w.open()
	}, func(w *driveWriter) { w.discard(w.c) })
	if err != nil {
		return nil, err
	}
	return w, nil
}

func (w *driveWriter) open() error {
	link, err := w.look()
	if err != nil {
		return err
	}
	if w.size >= spaceCheckFrom {
		// Including what is reserved for root, who this may be.
		if free, _ := w.c.space(path.Dir(w.target)); free >= 0 && free < w.size {
			return errDiskFull
		}
	}
	if !link {
		w.part = partName(w.target)
		w.file, err = createPart(w.c, w.part, w.old)
		if w.old == nil || !errors.Is(err, os.ErrPermission) {
			return w.full(err)
		}
		w.part = ""
	}
	w.file, err = w.c.OpenFile(w.target, os.O_WRONLY) // nothing is changed yet
	return err
}

// look finds out what is there. link is true if the target is a link even after following it, as some servers can't.
func (w *driveWriter) look() (link bool, err error) {
	fi, err := w.c.Lstat(w.target)
	if errors.Is(err, os.ErrNotExist) {
		if w.expect != nil && !w.expect.Absent {
			return false, errDriveChanged
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		to, err := w.c.Stat(w.target)
		if err != nil {
			return false, errTaken // it leads nowhere
		}
		if w.target, err = w.c.RealPath(w.target); err != nil {
			return false, err
		}
		itself, err := w.c.Lstat(w.target)
		if err != nil {
			return false, err
		}
		fi, link = to, itself.Mode()&os.ModeSymlink != 0
	}
	if w.expect == nil && fi.IsDir() {
		return false, errDriveIsDir
	}
	now := driveEntry(w.name, fi)
	switch {
	case !w.expect.Met(&now):
		return false, errDriveChanged
	case !fi.Mode().IsRegular():
		return false, errNotFile
	case now.ReadOnly: // it could be replaced all the same, but that isn't what this is meant to say
		return false, errDriveReadOnly
	}
	w.old, _ = fi.Sys().(*sftp.FileStat)
	return link, nil
}

// full finds out whether a failure is because the device is full. SFTP has no code for that.
func (w *driveWriter) full(err error) error {
	if err != nil && isFailure(err) {
		if _, available := w.c.space(path.Dir(w.target)); available >= 0 && available < stillFreeSpace {
			return errDiskFull
		}
	}
	return err
}

// begin prepares a file that is rewritten.
func (w *driveWriter) begin() error {
	w.beginning.Lock()
	defer w.beginning.Unlock()
	if w.begun || w.part != "" {
		return w.failed
	}
	w.begun = true
	w.damaged.Store(true)
	if w.failed = w.file.Truncate(w.size + 1); w.failed != nil && isStatus(w.failed) {
		w.damaged.Store(false)
	}
	return w.failed
}

// WriteAt writes a piece.
func (w *driveWriter) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 || off > w.size-int64(len(p)) {
		return 0, &drives.Error{Code: drives.CodeBadRequest, Message: "This is beyond the end of the file."}
	}
	err := w.lend(w.begin)
	n := 0
	if err == nil {
		n, err = w.move(len(p), func(from, to int) (int, error) { return w.file.WriteAt(p[from:to], off+int64(from)) })
	}
	if failure := err; err != nil && isFailure(err) {
		err = w.lend(func() error { return w.full(failure) })
	}
	return n, w.d.explain(w.d.ctx, err)
}

// lend lets do use the file's channel until the drive ends.
func (w *driveWriter) lend(do func() error) error {
	done, err := w.l.take(w.d.ctx, 1)
	if err != nil {
		return err
	}
	return run(w.d.ctx, w.d.f, func() error { defer done(); return do() })
}

// Commit gives the file its name and time, and asks what it is like then.
func (w *driveWriter) Commit(ctx context.Context) (drives.Entry, error) {
	var e drives.Entry
	err := w.lend(func() (err error) {
		finish := w.finishNew
		if w.part == "" {
			finish = w.finishOld
		}
		if err = w.full(finish(ctx)); err != nil {
			return err
		}
		e, err = w.c.driveEntry(w.target, w.name)
		return err
	})
	if err != nil {
		if aborted := w.Abort(); aborted != nil {
			return drives.Entry{}, aborted
		}
		return drives.Entry{}, w.d.explain(ctx, err)
	}
	return e, nil
}

func (w *driveWriter) finishOld(context.Context) error {
	if err := w.begin(); err != nil {
		return err
	}
	if err := w.file.Truncate(w.size); err != nil {
		return err
	}
	if err := w.sync(); err != nil {
		_ = w.file.Truncate(w.size + 1) // it isn't complete after all
		return err
	}
	if err := w.file.Close(); err != nil { // some file systems only notice now that they are full
		return err
	}
	if w.mtime != 0 {
		if err := w.c.setTime(w.target, w.mtime); err != nil && !isStatus(err) {
			return err // otherwise it is complete, and only has another time: who may write to it needn't own it
		}
	}
	w.damaged.Store(false)
	return nil
}

// sync waits until the file is on the device's disk, if its server can: the computer forgets its own copy after this.
func (w *driveWriter) sync() error {
	if _, ok := w.c.HasExtension("fsync@openssh.com"); !ok {
		return nil
	}
	return w.file.Sync()
}

func (w *driveWriter) finishNew(ctx context.Context) error {
	if err := w.sync(); err != nil {
		return err
	}
	if err := w.file.Close(); err != nil {
		return err
	}
	if w.mtime != 0 {
		if err := w.c.setTime(w.part, w.mtime); err != nil {
			return err
		}
	}
	if w.expect != nil && w.old != nil {
		fi, err := w.c.Stat(w.target)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err != nil {
			return errDriveChanged
		}
		if now := driveEntry(w.name, fi); !w.expect.Met(&now) {
			return errDriveChanged
		}
	}
	// From here it is brought to an end: in between, no file may have the name.
	end, stop := w.d.f.within(context.WithoutCancel(ctx), finishTimeout)
	defer stop()
	keep, err := finish(end, w.c, w.part, w.target, w.old != nil)
	if errors.Is(err, errExists) {
		if w.expect != nil {
			return errDriveChanged
		}
		keep, err = finish(end, w.c, w.part, w.target, true) // it came in the meantime, and anything may be replaced
	}
	if err == nil || keep {
		w.part = "" // it isn't there any more, or may be the only good file
	}
	return err
}

// Abort deletes a new file. One that was being rewritten is as it was if nothing was written yet, and damaged otherwise.
func (w *driveWriter) Abort() error {
	ctx, cancel := context.WithTimeout(w.d.ctx, requestTimeout)
	defer cancel()
	// If this fails, an unfinished file stays. Its name says what it is.
	_, _ = ask(ctx, w.d, []*lane{w.l}, func(_ *lane, c *channel) (struct{}, error) { w.discard(c); return struct{}{}, nil }, nil)
	if w.damaged.Load() {
		return errDriveIncomplete
	}
	return nil
}

// discard closes the file and cleans up, with a channel that may be another one if the first is gone.
func (w *driveWriter) discard(c *channel) {
	_ = w.file.Close()
	if w.part != "" {
		_ = c.Remove(w.part)
		return
	}
	if w.damaged.Load() {
		_ = c.setTime(w.target, w.mtime)
	}
}
