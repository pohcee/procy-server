package smb

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	smb2 "github.com/cloudsoda/go-smb2"

	"github.com/pohcee/procy-server/server/drives"
)

// largeFile is the size from which questions are worth their time: is there enough space, and delete a new file
// if the connection breaks.
const largeFile = 1 << 20

// writer writes to a file that nobody else can open meanwhile. A new file has a hidden name at first. One that replaces
// another is written in its place, as a new one would have neither its owner nor its permissions.
//
// Until everything is there, a file that is rewritten has the new time but one byte too many. So whoever wrote it can tell,
// also after the connection has broken, that this is their own file, and that it is incomplete.
type writer struct {
	s       *Storage
	f       *smb2.File
	at      string
	name    string
	size    int64
	mtime   int64
	expect  *drives.Expect
	isNew   bool
	removed bool // if the connection breaks

	mu      sync.Mutex // for what follows
	begun   bool
	failed  error
	damaged bool
}

// Create opens or adds the file.
func (s *Storage) Create(ctx context.Context, name string, size, mtime int64, expect *drives.Expect) (drives.Writer, error) {
	at, err := s.path(name)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, errIsDir
	}
	w, err := run(ctx, s, func() (*writer, error) {
		w := &writer{s: s, at: at, name: name, size: size, mtime: mtime, expect: expect}
		return w, w.open()
	}, func(w *writer) { _ = w.Abort() })
	if err != nil {
		return nil, err
	}
	return w, nil
}

func (w *writer) open() error {
	if w.expect != nil && w.expect.Absent {
		_, err := w.s.share.Lstat(w.at)
		if err == nil {
			return errChanged
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return w.openNew()
	}
	f, err := w.s.open(w.at, smb2.OpenOptions{
		Access: smb2.AccessWrite | smb2.AccessReadAttributes | smb2.AccessWriteAttributes, File: true})
	switch {
	case errors.Is(err, os.ErrNotExist):
		if w.expect != nil {
			return errChanged
		}
		return w.openNew()
	case errors.Is(err, os.ErrPermission):
		if e, serr := w.s.stat(w.at, w.name); serr == nil && e.ReadOnly {
			return errReadOnly
		}
		return err
	case err != nil:
		return err
	}
	w.f = f
	now := entry(w.name, f.Opened())
	if !w.expect.Met(&now) {
		_ = f.Close()
		return errChanged
	}
	return w.closeIf(w.checkSpace(w.size - now.Size))
}

func (w *writer) openNew() error {
	if _, err := w.s.newPath(w.name); err != nil {
		return err
	}
	dir, name := "", w.at
	if i := strings.LastIndexByte(w.at, '\\'); i >= 0 {
		dir, name = w.at[:i+1], w.at[i+1:]
	}
	f, err := w.s.share.OpenWith(dir+partName(name), smb2.OpenOptions{
		Access:     smb2.AccessWrite | smb2.AccessReadAttributes | smb2.AccessWriteAttributes | smb2.AccessDelete,
		Attributes: smb2.AttributeHidden, Create: true, File: true, NoFollow: true,
	})
	if err != nil {
		return err
	}
	w.f, w.isNew = f, true
	if w.size < largeFile {
		return nil
	}
	if err = w.checkSpace(w.size); err == nil {
		err = f.DeleteOnClose(true)
		w.removed = err == nil
	}
	return w.closeIf(err)
}

// partName returns a hidden name next to the file's. Most servers allow 255 bytes or characters.
func partName(name string) string {
	for len(name) > 200 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return "." + name + "." + strings.ToLower(rand.Text()[:8]) + ".part"
}

func (w *writer) closeIf(err error) error {
	if err != nil {
		w.discard()
	}
	return err
}

// checkSpace fails before anything is changed. It only counts what is free for this account.
func (w *writer) checkSpace(more int64) error {
	if more < largeFile {
		return nil
	}
	info, err := w.f.Statfs()
	if err != nil {
		return nil // some servers don't say; writing will tell
	}
	if _, free := space(info); more > free {
		return errNoSpace
	}
	return nil
}

// discard closes the file. If it is a new one, it is deleted.
func (w *writer) discard() {
	if w.isNew && !w.removed {
		_ = w.f.DeleteOnClose(true)
	}
	_ = w.f.Close()
}

// begin prepares a file that is rewritten. Windows and Samba keep a time that was set through the same handle, whatever
// is written afterwards.
func (w *writer) begin() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.begun || w.isNew {
		return w.failed
	}
	w.begun = true
	if w.failed = w.f.SetTime(clock(w.mtime), 0); w.failed != nil {
		return w.failed
	}
	// This also finds out whether there is enough space while the old contents are still there.
	if w.failed = w.f.Truncate(w.size + 1); w.failed != nil {
		var status *smb2.ResponseError
		if errors.As(w.failed, &status) || errors.Is(w.failed, os.ErrPermission) {
			_ = w.f.SetTime(w.f.Opened().LastWriteTime, 0)
			return w.failed
		}
	}
	w.damaged = true
	return w.failed
}

func (w *writer) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 || off > w.size-int64(len(p)) {
		return 0, &drives.Error{Code: drives.CodeBadRequest, Message: "This is beyond the end of the file."}
	}
	if err := w.begin(); err != nil {
		return 0, w.s.explain(err)
	}
	n, err := w.f.WriteAt(p, off)
	return n, w.s.explain(err)
}

// Commit gives the file its name and time, and asks what it is like then.
func (w *writer) Commit(ctx context.Context) (drives.Entry, error) {
	return run(ctx, w.s, func() (drives.Entry, error) {
		finish := w.finishOld
		if w.isNew {
			finish = w.finishNew
		}
		if err := finish(); err != nil {
			if aborted := w.Abort(); aborted != nil {
				return drives.Entry{}, aborted
			}
			return drives.Entry{}, err
		}
		if err := w.f.Close(); err != nil {
			return drives.Entry{}, err
		}
		return w.s.stat(w.at, base(w.name))
	}, nil)
}

func (w *writer) finishOld() error {
	if err := w.begin(); err != nil {
		return err
	}
	if w.mtime == 0 {
		if err := w.f.SetTime(clock(0), 0); err != nil {
			return err
		}
	}
	// Last, as it makes the file a complete one.
	if err := w.f.Truncate(w.size); err != nil {
		return err
	}
	if err := w.sync(); err != nil {
		_ = w.f.Truncate(w.size + 1) // it isn't complete after all
		return err
	}
	return nil
}

// sync waits until the file is on the server's disk: the computer forgets its own copy after this.
func (w *writer) sync() error {
	err := w.f.Sync()
	if hasStatus(err, statusNotSupported, statusNotImplemented, statusInvalidRequest) {
		return nil
	}
	return err
}

func (w *writer) finishNew() error {
	if w.removed {
		if err := w.f.DeleteOnClose(false); err != nil {
			return err
		}
		w.removed = false
	}
	if err := w.f.SetTime(clock(w.mtime), smb2.AttributeArchive); err != nil { // no longer hidden
		return err
	}
	if err := w.sync(); err != nil {
		return err
	}
	err := w.f.Rename(w.at, w.expect == nil)
	if errors.Is(err, os.ErrExist) {
		return errChanged
	}
	return err
}

// Abort deletes a new file. One that was being rewritten is as it was if nothing was written yet, and damaged otherwise.
func (w *writer) Abort() error {
	w.mu.Lock()
	damaged := w.damaged
	w.mu.Unlock()
	if damaged {
		_ = w.f.SetTime(clock(w.mtime), 0) // if a server changes it with each write after all
	}
	w.discard()
	if damaged {
		return errIncomplete
	}
	return nil
}
