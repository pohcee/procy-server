package sessionfiles

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"github.com/pkg/sftp"
)

// States of an upload.
const (
	StateWaiting = "waiting"
	StateRunning = "running"
	StateDone    = "done"
	StateFailed  = "failed"
)

// upload is one file on its way to the device.
type upload struct {
	path      Path // as the person wrote it
	target    string
	size      int64
	old       *sftp.FileStat // of the file to replace; nil: there is none
	link      bool           // target is a link, so it must be written to as it is
	state     string
	err       error
	expiresAt time.Time
}

// UploadState tells how an upload went.
type UploadState struct {
	State string
	Err   error // of StateFailed
}

// Upload is what Files.Upload has done, for the audit log.
type Upload struct {
	Path     Path
	Size     int64
	Replaced bool
	Written  int64
}

type download struct {
	path      Path
	expiresAt time.Time
}

// Download is a file that is being read. Close must be called.
type Download struct {
	Path Path
	Size int64 // -1 if it is only known at the end
	f    *Files
	c    *channel
	file *sftp.File
}

func secret() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// forget removes what has expired, and the oldest results if there are too many. It refuses to remember too much that
// was prepared and not done. f.mu is held.
func (f *Files) forget() error {
	now := time.Now()
	for id, u := range f.uploads {
		if u.state != StateRunning && now.After(u.expiresAt) {
			delete(f.uploads, id)
		}
	}
	for id, d := range f.downloads {
		if now.After(d.expiresAt) {
			delete(f.downloads, id)
		}
	}
	for len(f.uploads)+len(f.downloads) >= maxRemembered {
		oldest := ""
		for id, u := range f.uploads {
			if (u.state == StateDone || u.state == StateFailed) && (oldest == "" || u.expiresAt.Before(f.uploads[oldest].expiresAt)) {
				oldest = id
			}
		}
		if oldest == "" {
			return errBusy
		}
		delete(f.uploads, oldest)
	}
	return nil
}

// begin takes a place for a transfer.
func (f *Files) begin() error {
	if f.ctx.Err() != nil {
		return errEnded
	}
	if f.running >= MaxTransfers {
		return errBusy
	}
	f.running++
	return nil
}

func (f *Files) finish() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running--
}

func (f *Files) isBusy() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running >= MaxTransfers
}

// PrepareUpload checks whether a file can be uploaded, and returns an id to do it with. With overwrite it replaces the
// file that is there; otherwise that is CodeExists.
func (f *Files) PrepareUpload(ctx context.Context, p Path, size int64, overwrite bool) (string, error) {
	if err := p.check(); err != nil {
		return "", err
	}
	if size < 0 {
		return "", badRequest("The size is missing.")
	}
	if f.isBusy() {
		return "", errBusy
	}
	u, err := request(ctx, f, requestTimeout, func(c *channel) (*upload, error) {
		u := &upload{path: p, target: string(p), size: size}
		switch fi, err := c.Stat(u.target); {
		case errors.Is(err, os.ErrNotExist):
			if _, err := c.Lstat(u.target); err == nil {
				return nil, errTaken // a link that leads nowhere
			}
		case err != nil:
			return nil, err
		case fi.IsDir():
			return nil, errIsFolder
		case !fi.Mode().IsRegular():
			return nil, errTaken
		case !overwrite:
			return nil, errExists
		default:
			// A link stays a link. Not every server resolves them.
			if u.target, err = c.RealPath(u.target); err != nil {
				return nil, err
			}
			itself, err := c.Lstat(u.target)
			if err != nil {
				return nil, err
			}
			u.link = itself.Mode()&os.ModeSymlink != 0
			u.old, _ = fi.Sys().(*sftp.FileStat)
		}
		dir, err := c.Stat(path.Dir(u.target))
		if err != nil {
			return nil, err
		}
		if !dir.IsDir() {
			return nil, errNotFound
		}
		// Including what is reserved for root, who this may be.
		if free, _ := c.space(path.Dir(u.target)); free >= 0 && free < size {
			return nil, errDiskFull
		}
		return u, nil
	})
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.forget(); err != nil {
		return "", err
	}
	id := secret()
	u.state, u.expiresAt = StateWaiting, time.Now().Add(preparedFor)
	f.uploads[id] = u
	return id, nil
}

// UploadResult tells how an upload went. The answer to the upload itself may not reach the browser, which is still
// sending when the device refuses.
func (f *Files) UploadResult(id string) (UploadState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.uploads[id]
	if u == nil {
		return UploadState{}, errExpired
	}
	return UploadState{u.state, u.err}, nil
}

// Upload writes a prepared upload. unblock is called if the transfer is to end while body waits for the browser, and
// must make it return; not after Upload has returned. The result isn't nil if the upload was started.
func (f *Files) Upload(ctx context.Context, id string, body io.Reader, unblock func()) (*Upload, error) {
	f.mu.Lock()
	u := f.uploads[id]
	if u == nil || u.state != StateWaiting || time.Now().After(u.expiresAt) {
		f.mu.Unlock()
		return nil, errExpired
	}
	if err := f.begin(); err != nil {
		f.mu.Unlock()
		return nil, err
	}
	u.state = StateRunning
	f.mu.Unlock()
	defer f.finish()

	done := &Upload{Path: u.path, Size: u.size, Replaced: u.old != nil}
	written, err := f.receive(ctx, u, body, unblock)
	done.Written, err = written, f.explain(err)
	f.mu.Lock()
	defer f.mu.Unlock()
	u.state, u.err, u.expiresAt = StateDone, err, time.Now().Add(resultFor)
	if err != nil {
		u.state = StateFailed
	}
	return done, err
}

// receive writes to a file next to the target, which then takes its name: a transfer that breaks leaves the old file
// as it was, and never half a file under the name. If that isn't possible, because the folder can't be written to or the new
// file would have another owner, it overwrites the old one in place.
func (f *Files) receive(ctx context.Context, u *upload, body io.Reader, unblock func()) (written int64, err error) {
	ctx, cancel := f.within(ctx, 0)
	defer cancel()
	ctx, fail := context.WithCancelCause(ctx)
	defer fail(nil)
	unblocked := make(chan struct{})
	watch := context.AfterFunc(ctx, func() {
		defer close(unblocked)
		unblock()
	})
	defer func() { // before ctx is canceled above
		if !watch() {
			<-unblocked
		}
	}()

	c, err := f.open(ctx)
	if err != nil {
		return 0, err
	}
	defer c.kill()

	part := partName(u.target)
	file, err := call(ctx, func() (*sftp.File, error) {
		if u.link {
			return nil, os.ErrPermission
		}
		return createPart(c, part, u.old)
	})
	inPlace := u.old != nil && errors.Is(err, os.ErrPermission)
	if inPlace {
		file, err = call(ctx, func() (*sftp.File, error) { return c.OpenFile(u.target, os.O_WRONLY|os.O_TRUNC) })
	}
	opened := err == nil
	if err == nil {
		written, err = f.write(ctx, fail, file, body, u.size)
	}
	if err == nil {
		end, stop := f.within(ctx, finishTimeout)
		err = run(end, file.Close) // some file systems only notice now that they are full
		stop()
	}
	keep := false
	if err == nil && !inPlace {
		// From here it is brought to an end, also if the browser has gone: in between, no file may have the name.
		end, stop := f.within(context.WithoutCancel(ctx), finishTimeout)
		keep, err = finish(end, c, part, u.target, u.old != nil)
		stop()
	}
	if err == nil {
		return written, nil
	}
	c.kill()
	if f.ctx.Err() == nil {
		select { // some systems don't delete what is still open
		case <-c.gone:
		case <-f.ctx.Done():
		case <-time.After(closeTimeout):
		}
	}
	if isStatus(err) && f.isFull(path.Dir(u.target)) { // before the unfinished file is gone
		err = errDiskFull
	}
	if !inPlace && !keep && (opened || !isStatus(err)) {
		f.remove(part)
	}
	if inPlace && opened {
		var known *Error
		errors.As(f.explain(err), &known)
		err = &Error{known.Status, CodeIncomplete, known.Message + " The file on the device is incomplete now."}
	}
	return written, err
}

// partName is the name of an unfinished file: hidden, recognizable, and not longer than a name may be.
func partName(target string) string {
	dir, name := path.Split(target)
	return dir + "." + cut(name, 200) + "." + secret()[:8] + ".part"
}

// createPart creates the new file. One that replaces another gets its owner and permissions before there is anything
// in it; os.ErrPermission means that this isn't possible, and there is no new file then.
func createPart(c *channel, part string, old *sftp.FileStat) (*sftp.File, error) {
	file, err := c.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil || old == nil {
		return file, err
	}
	fi, err := file.Stat()
	if err == nil {
		if now, ok := fi.Sys().(*sftp.FileStat); ok {
			if now.UID != old.UID || now.GID != old.GID {
				err = c.Chown(part, int(old.UID), int(old.GID))
			}
			if err == nil && now.Mode&0o7777 != old.Mode&0o7777 {
				err = c.Chmod(part, os.FileMode(old.Mode&0o7777))
			}
		}
	}
	if err != nil {
		_ = file.Close()
		_ = c.Remove(part)
		if isStatus(err) {
			err = os.ErrPermission
		}
		return nil, err
	}
	return file, nil
}

// finish gives part the name target. keep is true if part must stay, as it may be the only good file.
func finish(ctx context.Context, c *channel, part, target string, replace bool) (keep bool, err error) {
	if _, ok := c.HasExtension("posix-rename@openssh.com"); ok && replace {
		return false, run(ctx, func() error { return c.PosixRename(part, target) })
	}
	if !replace {
		return false, run(ctx, func() error {
			// Most servers refuse to rename over something. The others only notice what was there before.
			taken := func() bool { _, err := c.Lstat(target); return err == nil }
			if taken() {
				return errExists
			}
			err := c.Rename(part, target)
			if err != nil && isStatus(err) && taken() {
				return errExists
			}
			return err
		})
	}
	old := strings.TrimSuffix(part, ".part") + ".old"
	if err := run(ctx, func() error { return c.Rename(target, old) }); err != nil {
		return !isStatus(err), err
	}
	if err := run(ctx, func() error { return c.Rename(part, target) }); err != nil {
		if isStatus(err) && run(ctx, func() error { return c.Rename(old, target) }) == nil {
			return false, err
		}
		return true, errNotRestored
	}
	_ = run(ctx, func() error { return c.Remove(old) })
	return false, nil
}

// remove deletes an unfinished file, if the connection is still there.
func (f *Files) remove(part string) {
	_ = requestOnly(f.ctx, f, func(c *channel) error { return c.Remove(part) })
}

func (f *Files) isFull(dir string) bool {
	available, err := request(f.ctx, f, requestTimeout, func(c *channel) (int64, error) {
		_, available := c.space(dir)
		return available, nil
	})
	return err == nil && available >= 0 && available < stillFreeSpace
}

type chunk struct {
	buf  []byte
	n    int
	err  error
	sent sent
	took time.Duration
	done chan struct{} // of a download
}

// write copies body to file, with as many chunks under way as the window allows.
func (f *Files) write(ctx context.Context, fail context.CancelCauseFunc, file *sftp.File, body io.Reader, size int64) (int64, error) {
	w := newWindow()
	results := make(chan *chunk, maxWindow)
	var spare [][]byte
	var off, written int64
	underWay := 0
	take := func(c *chunk) error {
		underWay--
		if c.err != nil {
			return c.err
		}
		w.done(c.sent, c.sent.at.Add(c.took))
		written += int64(c.n)
		spare = append(spare, c.buf)
		f.active()
		return nil
	}
	body = io.LimitReader(body, size+1)
	silent := time.NewTimer(f.silence)
	defer silent.Stop()
	for more := true; more || underWay > 0; {
		for underWay > 0 && (!more || underWay >= w.limit(time.Now())) {
			silent.Reset(f.silence)
			select {
			case c := <-results:
				if err := take(c); err != nil {
					return written, err
				}
			case <-silent.C:
				// Without this, the place would be taken until the session ends: while nothing reads the body, the HTTP
				// server doesn't notice either that the browser has gone.
				return written, errTimeout
			case <-ctx.Done():
				return written, context.Cause(ctx)
			}
		}
		if !more {
			break
		}
		var buf []byte
		if n := len(spare); n > 0 {
			buf, spare = spare[n-1], spare[:n-1]
		} else {
			buf = make([]byte, chunkBytes)
		}
		n, err := io.ReadFull(body, buf)
		switch {
		case ctx.Err() != nil:
			return written, context.Cause(ctx)
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
			if more = false; off+int64(n) != size {
				return written, errStopped
			}
		case err != nil:
			return written, errStopped // the browser is gone
		}
		if off+int64(n) > size {
			return written, errStopped
		}
		if n == 0 {
			continue
		}
		c := &chunk{buf: buf, n: n, sent: w.send(time.Now(), underWay)}
		at := off
		off += int64(n)
		underWay++
		go func() {
			c.err = guard(func() error {
				_, err := file.WriteAt(c.buf[:c.n], at)
				return err
			})
			c.took = time.Since(c.sent.at)
			if c.err != nil {
				fail(c.err) // the loop may be waiting for the browser
			}
			results <- c
		}()
	}
	return written, nil
}

// guard turns the panic of the sftp package for a bad answer into an error.
func guard(do func() error) (err error) {
	defer func() {
		if recover() != nil {
			err = errBadAnswer
		}
	}()
	return do()
}

// PrepareDownload checks whether a file can be read, and returns a ticket to read it with, once and soon. The ticket is
// all that is needed, so that it can be in an address without a sign-in.
func (f *Files) PrepareDownload(ctx context.Context, p Path) (ticket string, size int64, err error) {
	if err := p.check(); err != nil {
		return "", 0, err
	}
	if f.isBusy() {
		return "", 0, errBusy
	}
	size, err = request(ctx, f, requestTimeout, func(c *channel) (int64, error) {
		fi, err := c.Stat(string(p))
		if err != nil {
			return 0, err
		}
		if !fi.Mode().IsRegular() { // opening a pipe would wait for its other end
			return 0, errNotFile
		}
		file, err := c.Open(string(p))
		if err != nil {
			return 0, err
		}
		return max(0, fi.Size()), file.Close()
	})
	if err != nil {
		return "", 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.forget(); err != nil {
		return "", 0, err
	}
	ticket = secret()
	f.downloads[ticket] = &download{path: p, expiresAt: time.Now().Add(preparedFor)}
	return ticket, size, nil
}

// Download opens the file of a ticket, which can't be used again.
func (f *Files) Download(ctx context.Context, ticket string) (*Download, error) {
	f.mu.Lock()
	d := f.downloads[ticket]
	delete(f.downloads, ticket)
	if d == nil || time.Now().After(d.expiresAt) {
		f.mu.Unlock()
		return nil, errExpired
	}
	err := f.begin()
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	res := &Download{Path: d.path, f: f}
	if err := res.open(ctx); err != nil {
		res.Close()
		return nil, f.explain(err)
	}
	return res, nil
}

func (d *Download) open(ctx context.Context) (err error) {
	ctx, cancel := d.f.within(ctx, requestTimeout)
	defer cancel()
	if d.c, err = d.f.open(ctx); err != nil {
		return err
	}
	type opened struct {
		file *sftp.File
		size int64
	}
	o, err := call(ctx, func() (opened, error) {
		fi, err := d.c.Stat(string(d.Path))
		if err != nil {
			return opened{}, err
		}
		if !fi.Mode().IsRegular() {
			return opened{}, errNotFile
		}
		file, err := d.c.Open(string(d.Path))
		if err != nil {
			return opened{}, err
		}
		fi, err = file.Stat()
		if err != nil {
			return opened{}, err
		}
		return opened{file, fi.Size()}, nil
	})
	if err != nil {
		return err
	}
	d.file, d.Size = o.file, o.size
	if d.Size <= 0 {
		d.Size = -1 // files in /proc say 0, and aren't empty
	}
	return nil
}

// Name is the name to save the file under.
func (d *Download) Name() string { return d.Path.DownloadName() }

// Close ends the transfer.
func (d *Download) Close() {
	if d.c != nil {
		d.c.kill()
	}
	d.f.finish()
}

// Copy writes the file to w and returns how much. unblock is as in Files.Upload, for w.
func (d *Download) Copy(ctx context.Context, w io.Writer, unblock func()) (int64, error) {
	ctx, cancel := d.f.within(ctx, 0)
	defer cancel()
	unblocked := make(chan struct{})
	watch := context.AfterFunc(ctx, func() {
		defer close(unblocked)
		unblock()
	})
	defer func() {
		if !watch() {
			<-unblocked
		}
	}()
	written, err := d.copy(ctx, w)
	if ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	return written, d.f.explain(err)
}

func (d *Download) copy(ctx context.Context, to io.Writer) (written int64, err error) {
	w := newWindow()
	var queue []*chunk // in the order of the file
	var spare [][]byte
	var off int64
	silent := time.NewTimer(d.f.silence)
	defer silent.Stop()
	for {
		// Without a size, the end is only known when it is reached.
		for (d.Size < 0 && len(queue) == 0) || (off < d.Size && len(queue) < w.limit(time.Now())) {
			var buf []byte
			if n := len(spare); n > 0 {
				buf, spare = spare[n-1], spare[:n-1]
			} else {
				buf = make([]byte, chunkBytes)
			}
			if d.Size >= 0 {
				buf = buf[:min(int64(chunkBytes), d.Size-off)]
			}
			c := &chunk{buf: buf, sent: w.send(time.Now(), len(queue)), done: make(chan struct{})}
			at := off
			off += int64(len(buf))
			queue = append(queue, c)
			go func() {
				defer close(c.done)
				c.err = guard(func() (err error) {
					c.n, err = d.file.ReadAt(c.buf, at)
					return err
				})
				c.took = time.Since(c.sent.at)
			}()
		}
		if len(queue) == 0 {
			return written, nil
		}
		c := queue[0]
		queue = queue[1:]
		silent.Reset(d.f.silence)
		select {
		case <-c.done:
		case <-silent.C:
			return written, errTimeout
		case <-ctx.Done():
			return written, context.Cause(ctx)
		}
		end := errors.Is(c.err, io.EOF)
		if c.err != nil && !end {
			return written, c.err
		}
		if end && d.Size >= 0 {
			return written, errChanged
		}
		if !end && c.n < len(c.buf) {
			return written, errBadAnswer
		}
		w.done(c.sent, c.sent.at.Add(c.took))
		n, err := to.Write(c.buf[:c.n])
		written += int64(n)
		if err != nil {
			return written, errStopped
		}
		d.f.active()
		if end {
			return written, nil
		}
		spare = append(spare, c.buf[:chunkBytes])
	}
}
