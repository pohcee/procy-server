package sessionfiles

import (
	"cmp"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"
	"golang.org/x/sync/semaphore"

	"github.com/pohcee/procy-server/server/drives"
)

const (
	// Channels by what they are for: a device answers the requests of a channel one after the other, so small ones
	// shouldn't wait behind large files. Together they are maxChannels.
	smallLanes = 2
	listLanes  = 2
	dataLanes  = 3

	laneRequests = 64 // at once in a channel, each a small one or a part of a file
	listPortion  = 1000
	// usualListBytes is what a list may take at first, so that several fit into maxListBytes. One that needs more starts
	// again, alone.
	usualListBytes = maxListBytes / 4
	// refusedFor is how long a device isn't asked again for a channel that it refused, if there are others.
	refusedFor = time.Minute
	// spaceCheckFrom is the size from which it is worth asking whether there is enough space.
	spaceCheckFrom = 1 << 20
)

// drive is a folder of the device and all that is in it, as a storage.
type drive struct {
	f      *Files
	ctx    context.Context // ends with Close too
	cancel context.CancelFunc
	root   string // absolute
	// On Windows, names can't have all characters. folds: "a" is also "A", there and on some others.
	windows, folds bool

	small, lists, data []*lane
	listMemory         *semaphore.Weighted
}

var _ drives.Storage = (*drive)(nil)

// lane is an SFTP channel that many use at once. It is opened when it is needed.
type lane struct {
	uses    *semaphore.Weighted // laneRequests, which a list takes all of: the budget counts everything in a channel
	waiting atomic.Int32        // and running
	c       atomic.Pointer[channel]
	opening chan struct{} // held while c is being opened
	refused time.Time     // when that last failed
}

// Storage returns a folder of the device as the storage of a drive. root is absolute, or "" for the home folder. The
// storage uses all channels that the connection may have, so nothing else should be done with f.
func (f *Files) Storage(ctx context.Context, root string) (drives.Storage, error) {
	if err := Path(root).checkText(); err != nil {
		return nil, err
	}
	if root != "" && !path.IsAbs(root) && !isWindows(root) {
		return nil, badRequest("The path must begin with a slash.")
	}
	d := &drive{f: f, listMemory: semaphore.NewWeighted(maxListBytes)}
	d.ctx, d.cancel = f.within(context.Background(), 0)
	for _, l := range []struct {
		lanes *[]*lane
		n     int
	}{{&d.small, smallLanes}, {&d.lists, listLanes}, {&d.data, dataLanes}} {
		for range l.n {
			*l.lanes = append(*l.lanes, &lane{uses: semaphore.NewWeighted(laneRequests), opening: make(chan struct{}, 1)})
		}
	}
	start, cancel := context.WithTimeout(ctx, openTimeout+requestTimeout)
	defer cancel()
	c, err := d.channelOf(start, d.small[0])
	if err == nil {
		err = run(start, f, func() error { return d.find(c, cmp.Or(root, ".")) })
	}
	if err != nil {
		_ = d.Close()
		return nil, f.explain(err)
	}
	return d, nil
}

func (d *drive) find(c *channel, root string) error {
	full, err := c.RealPath(root)
	if err != nil {
		return err
	}
	if len(full) > maxPath || !path.IsAbs(full) {
		return errBadAnswer
	}
	fi, err := c.Stat(full)
	switch {
	case err != nil:
		return err
	case !fi.IsDir():
		return errIsFile
	}
	d.root, d.windows = full, isWindows(full)
	d.folds = d.windows || folds(c, full, fi)
	return nil
}

// isWindows recognizes "/C:/Users" and "C:/Users".
func isWindows(p string) bool {
	p = strings.TrimPrefix(p, "/")
	return len(p) >= 2 && p[1] == ':' && (p[0]|0x20 >= 'a' && p[0]|0x20 <= 'z')
}

// folds looks for the folder under a name with other letters.
func folds(c *channel, root string, fi os.FileInfo) bool {
	other := strings.ToUpper(root)
	if other == root {
		other = strings.ToLower(root)
	}
	if other == root {
		return false
	}
	same, err := c.Stat(other)
	return err == nil && same.IsDir() && same.ModTime().Equal(fi.ModTime()) && same.Mode() == fi.Mode() && same.Size() == fi.Size()
}

// CaseSensitive reports whether "a" and "A" are two files.
func (d *drive) CaseSensitive() bool { return !d.folds }

// Encrypted returns true: it is SSH up to where the files are.
func (d *drive) Encrypted() bool { return true }

// Close ends everything that is under way. The SSH connection stays.
func (d *drive) Close() error {
	d.cancel()
	for _, l := range slices.Concat(d.small, d.lists, d.data) {
		go d.f.contained(func() { // a channel may just be opening
			l.opening <- struct{}{}
			defer func() { <-l.opening }()
			if c := l.c.Load(); c != nil {
				c.kill()
			}
		})
	}
	return nil
}

// channelOf returns the channel of a lane, and opens it if necessary.
func (d *drive) channelOf(ctx context.Context, l *lane) (*channel, error) {
	select {
	case l.opening <- struct{}{}:
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
	defer func() { <-l.opening }()
	if err := context.Cause(d.ctx); err != nil {
		return nil, err
	}
	if l.works() {
		return l.c.Load(), nil
	}
	if time.Since(l.refused) < refusedFor && d.shared(l) != nil {
		return nil, errBroken // so use the other
	}
	c, err := d.f.open(ctx)
	if err != nil {
		if ctx.Err() == nil {
			l.refused = time.Now()
		}
		return nil, err
	}
	l.c.Store(c)
	return c, nil
}

// use returns a lane of the given kind for n requests, and its channel. done must be called after them.
func (d *drive) use(ctx context.Context, lanes []*lane, n int64) (l *lane, c *channel, done func(), err error) {
	for _, other := range lanes { // the one with the least to do, and of two, the one that was opened first
		if l == nil || other.waiting.Load() < l.waiting.Load() {
			l = other
		}
	}
	l.waiting.Add(1) // while it is opened, so that others take another one
	defer l.waiting.Add(-1)
	c, err = d.channelOf(ctx, l)
	if err != nil && ctx.Err() == nil && d.ctx.Err() == nil {
		// Some servers allow fewer channels. Then they are shared, however slow that is.
		if other := d.shared(l); other != nil {
			l = other
			c, err = d.channelOf(ctx, l)
		}
	}
	if err != nil {
		return nil, nil, nil, err
	}
	done, err = l.take(ctx, n)
	return l, c, done, err
}

// shared returns another lane, with a channel that works.
func (d *drive) shared(except *lane) *lane {
	for _, l := range slices.Concat(d.small, d.data, d.lists) {
		if l != except && l.works() {
			return l
		}
	}
	return nil
}

func (l *lane) works() bool {
	c := l.c.Load()
	return c != nil && !c.isGone()
}

func (l *lane) take(ctx context.Context, n int64) (done func(), err error) {
	l.waiting.Add(1)
	if err := l.uses.Acquire(ctx, n); err != nil {
		l.waiting.Add(-1)
		return nil, context.Cause(ctx)
	}
	return func() { l.uses.Release(n); l.waiting.Add(-1) }, nil
}

// ask lets do work with a channel. If ctx ends first, ask returns, and undo gets what do still brought about.
func ask[T any](ctx context.Context, d *drive, lanes []*lane, do func(*lane, *channel) (T, error), undo func(T)) (T, error) {
	var none T
	outer := ctx
	ctx, stop := d.with(ctx)
	defer stop()
	l, c, done, err := d.use(ctx, lanes, 1)
	if err != nil {
		return none, d.explain(outer, err)
	}
	type result struct {
		v   T
		err error
	}
	results, left := make(chan result), make(chan struct{})
	go func() {
		defer done()
		var r result
		r.err = d.f.guard(func() (err error) { r.v, err = do(l, c); return err })
		if errors.Is(r.err, errBadAnswer) {
			c.kill()
		}
		select {
		case results <- r:
		case <-left:
			if r.err == nil && undo != nil {
				d.f.contained(func() { undo(r.v) })
			}
		}
	}()
	select {
	case r := <-results:
		return r.v, d.explain(outer, r.err)
	case <-ctx.Done():
		close(left)
		return none, d.explain(outer, context.Cause(ctx))
	}
}

func (d *drive) tell(ctx context.Context, do func(*channel) error) error {
	_, err := ask(ctx, d, d.small, func(_ *lane, c *channel) (struct{}, error) { return struct{}{}, do(c) }, nil)
	return err
}

// with returns ctx, which ends with the drive too.
func (d *drive) with(ctx context.Context) (context.Context, func()) {
	ctx, fail := context.WithCancelCause(ctx)
	unlink := context.AfterFunc(d.ctx, func() { fail(errEnded) })
	return ctx, func() { unlink(); fail(nil) }
}

func problem(code string, e *Error) *drives.Error {
	return &drives.Error{Code: code, Message: e.Message}
}

var (
	errDriveChanged    = &drives.Error{Code: drives.CodeChanged, Message: "The file was changed on the device."}
	errDriveReadOnly   = &drives.Error{Code: drives.CodeReadOnly, Message: "Nobody has the permission to write to this file on the device."}
	errDriveIncomplete = &drives.Error{Code: drives.CodeIncomplete,
		Message: "The file on the device is incomplete, because writing it has failed. Save it again."}
	errDriveBadName = &drives.Error{Code: drives.CodeBadName, Message: "The device can't have this name."}
	errDriveDenied  = &drives.Error{Code: drives.CodeDenied, Message: "This account doesn't have the permission for this on the device."}
	errDriveEnded   = &drives.Error{Code: drives.CodeFailed, Message: "The connection to the device has ended."}
	errDriveTooMany = &drives.Error{Code: drives.CodeUnsupported, Message: "This folder has too many entries."}
	errDriveIsDir   = &drives.Error{Code: drives.CodeIsDir, Message: "This is a folder, not a file."}

	// driveCodes are those of the errors that have one; the rest is CodeFailed.
	driveCodes = map[*Error]string{
		errNotFound: drives.CodeNotFound, errDiskFull: drives.CodeNoSpace,
		errNotFile: drives.CodeUnsupported, errIsFile: drives.CodeNotDir, errNotEmpty: drives.CodeNotEmpty, errExists: drives.CodeExists,
		errTaken: drives.CodeExists,
	}
)

// explain returns an error for the person. What the device says is only for the log.
func (d *drive) explain(ctx context.Context, err error) error {
	var ready *drives.Error
	var known *Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ready):
		return err
	case d.ctx.Err() != nil:
		return errDriveEnded
	case ctx.Err() != nil:
		return ctx.Err()
	}
	errors.As(explain(err), &known)
	switch known {
	case errDenied:
		return errDriveDenied
	case errEnded:
		return errDriveEnded
	case errTooMany:
		return errDriveTooMany
	}
	return problem(cmp.Or(driveCodes[known], drives.CodeFailed), known)
}

// isFailure is true if the device says that something failed, without a reason that SFTP has a code for.
func isFailure(err error) bool {
	return isStatus(err) && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrPermission)
}

// at returns where name is on the device.
func (d *drive) at(name string) (string, error) {
	if name == "" {
		return d.root, nil
	}
	p := join(d.root, name)
	if len(p) > maxPath || strings.Contains(p, "\x00") || d.windows && strings.ContainsAny(name, `\:*?"<>|`) {
		return "", errDriveBadName
	}
	return p, nil
}

// driveEntry describes a file or folder. The time is in seconds, like in all answers of a device.
func driveEntry(name string, fi os.FileInfo) drives.Entry {
	e := drives.Entry{Name: path.Base("/" + name), MTime: fi.ModTime().UnixNano(), Dir: fi.IsDir()}
	if !e.Dir {
		e.Size = max(0, fi.Size())
		e.ReadOnly = fi.Mode()&0o222 == 0
	}
	return e
}

func usable(fi os.FileInfo) bool { return fi.IsDir() || fi.Mode().IsRegular() }

// List returns what is in a folder. The sftp package reads all of it first.
func (d *drive) List(ctx context.Context, name string, emit func([]drives.Entry) error) error {
	dir, err := d.at(name)
	if err != nil {
		return err
	}
	for limit := int64(usualListBytes); ; limit = maxListBytes {
		tooMany, err := d.list(ctx, dir, limit, emit)
		if !tooMany || limit == maxListBytes {
			return err
		}
	}
}

// list keeps its memory until everything is sent.
func (d *drive) list(outer context.Context, dir string, limit int64, emit func([]drives.Entry) error) (tooMany bool, err error) {
	ctx, stop := d.with(outer)
	defer stop()
	if err = d.listMemory.Acquire(ctx, limit); err != nil {
		return false, d.explain(outer, context.Cause(ctx))
	}
	defer d.listMemory.Release(limit)
	l, c, done, err := d.use(ctx, d.lists, laneRequests)
	if err != nil {
		return false, d.explain(outer, err)
	}
	if limit < maxListBytes && !slices.Contains(d.lists, l) {
		done()
		return true, nil // too many entries would end a channel that others use too, so only if there is no other way
	}
	// The channel is free again only when the device has answered, also if nobody waits for that any more.
	infos, err := call(ctx, d.f, func() ([]os.FileInfo, error) {
		defer done()
		infos, err := c.readDir(dir, limit)
		if err != nil && isStatus(err) { // OpenSSH says that there is nothing
			if fi, statErr := c.Stat(dir); statErr == nil && !fi.IsDir() {
				err = errIsFile
			}
		}
		return infos, err
	})
	if err != nil {
		if tooMany = c.budget.spent(); tooMany {
			err = errTooMany
		}
		if tooMany || errors.Is(err, errBadAnswer) {
			c.kill()
		}
		return tooMany, d.explain(outer, err)
	}
	for len(infos) > 0 {
		n := min(listPortion, len(infos))
		portion := d.entries(ctx, dir, infos[:n])
		infos = infos[n:]
		if err := context.Cause(ctx); err != nil {
			return false, d.explain(outer, err)
		}
		if len(portion) == 0 {
			continue
		}
		if err := emit(portion); err != nil {
			return false, err
		}
	}
	return false, nil
}

// entries follows links, and leaves out what can't be opened. A name that isn't UTF-8 can't be told to the computer.
func (d *drive) entries(ctx context.Context, dir string, infos []os.FileInfo) []drives.Entry {
	all := make([]drives.Entry, len(infos))
	slots := make(chan struct{}, linksAtOnce)
	var links sync.WaitGroup
	for i, fi := range infos {
		name := fi.Name()
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") || !utf8.ValidString(name) {
			continue
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			if usable(fi) {
				all[i] = driveEntry(name, fi)
			}
			continue
		}
		slots <- struct{}{}
		links.Go(func() {
			defer func() { <-slots }()
			to, err := ask(ctx, d, d.small, func(_ *lane, c *channel) (os.FileInfo, error) { return c.Stat(join(dir, name)) }, nil)
			if err == nil && usable(to) {
				all[i] = driveEntry(name, to)
			}
		})
	}
	links.Wait()
	kept := all[:0]
	for _, e := range all {
		if e.Name != "" {
			kept = append(kept, e)
		}
	}
	return kept
}

// Stat describes a file or folder, or what a link leads to.
func (d *drive) Stat(ctx context.Context, name string) (drives.Entry, error) {
	at, err := d.at(name)
	if err != nil {
		return drives.Entry{}, err
	}
	return ask(ctx, d, d.small, func(_ *lane, c *channel) (drives.Entry, error) { return c.driveEntry(at, name) }, nil)
}

func (c *channel) driveEntry(at, name string) (drives.Entry, error) {
	fi, err := c.Stat(at)
	if err != nil {
		return drives.Entry{}, err
	}
	if !usable(fi) {
		return drives.Entry{}, errNotFile
	}
	return driveEntry(name, fi), nil
}

// Mkdir creates a folder.
func (d *drive) Mkdir(ctx context.Context, name string) error {
	at, err := d.at(name)
	if err != nil {
		return err
	}
	return d.tell(ctx, func(c *channel) error {
		err := c.Mkdir(at)
		if err != nil && isStatus(err) {
			if _, statErr := c.Lstat(at); statErr == nil {
				return errTaken
			}
		}
		return err
	})
}

// Remove deletes a file, a link or an empty folder. A link to a folder counts as that folder, but only the link goes.
func (d *drive) Remove(ctx context.Context, name string, dir bool) error {
	at, err := d.at(name)
	if err != nil {
		return err
	}
	if name == "" {
		return errDriveDenied
	}
	type found struct{ link, dir bool }
	what, err := ask(ctx, d, d.small, func(_ *lane, c *channel) (found, error) {
		fi, err := c.Lstat(at)
		if err != nil {
			return found{}, err
		}
		link := fi.Mode()&os.ModeSymlink != 0
		return found{link, c.leadsToDir(at, fi)}, nil
	}, nil)
	switch {
	case err != nil:
		return err
	case dir && !what.dir:
		return problem(drives.CodeNotDir, errIsFile)
	case !dir && what.dir:
		return errDriveIsDir
	case what.link && what.dir:
		// The person sees a folder, and the link would go whatever is in it.
		notEmpty := problem(drives.CodeNotEmpty, errNotEmpty)
		if err := d.List(ctx, name, func([]drives.Entry) error { return notEmpty }); err != nil {
			return err
		}
	}
	return d.tell(ctx, func(c *channel) error {
		if !what.dir || what.link {
			return c.Remove(at)
		}
		err := c.RemoveDirectory(at)
		if err != nil && isFailure(err) {
			err = errNotEmpty
		}
		return err
	})
}

func (c *channel) leadsToDir(at string, fi os.FileInfo) bool {
	if fi.Mode()&os.ModeSymlink != 0 {
		if to, err := c.Stat(at); err == nil {
			return to.IsDir()
		}
	}
	return fi.IsDir()
}

// Rename moves a file, link or folder.
func (d *drive) Rename(ctx context.Context, from, to string, replace bool) error {
	old, err := d.at(from)
	if err != nil {
		return err
	}
	target, err := d.at(to)
	if err != nil {
		return err
	}
	if from == "" || to == "" {
		return errDriveDenied
	}
	return d.tell(ctx, func(c *channel) error {
		fi, err := c.Lstat(old)
		if err != nil {
			return err
		}
		there, err := c.Lstat(target)
		switch {
		case errors.Is(err, os.ErrNotExist), err == nil && d.folds && strings.EqualFold(from, to):
			return c.Rename(old, target)
		case err != nil:
			return err
		case !replace || c.leadsToDir(target, there) || c.leadsToDir(old, fi):
			return errTaken
		}
		_, err = finish(d.ctx, c, old, target, true)
		return err
	})
}

// SetTime sets the time of the last change.
func (d *drive) SetTime(ctx context.Context, name string, mtime int64) error {
	at, err := d.at(name)
	if err != nil {
		return err
	}
	return d.tell(ctx, func(c *channel) error { return c.setTime(at, mtime) })
}

// setTime sets the time of the last change, in whole seconds from 1970 to 2106: SFTP has no others. 0 is now.
func (c *channel) setTime(at string, mtime int64) error {
	t := time.Now()
	if mtime != 0 {
		t = time.Unix(min(max(time.Unix(0, mtime).Unix(), 0), math.MaxUint32), 0)
	}
	return c.Chtimes(at, time.Now(), t)
}

// Space returns the size of the file system, and what this account may still use.
func (d *drive) Space(ctx context.Context) (total, free int64, err error) {
	type sizes struct{ total, free int64 }
	s, err := ask(ctx, d, d.small, func(_ *lane, c *channel) (sizes, error) {
		_, free := c.space(d.root)
		if free < 0 {
			return sizes{}, &drives.Error{Code: drives.CodeUnsupported, Message: "This device doesn't tell how much space it has."}
		}
		s, err := c.StatVFS(d.root)
		if err != nil || s.Frsize > 0 && s.Blocks > math.MaxInt64/s.Frsize {
			return sizes{}, cmp.Or(err, error(errBadAnswer))
		}
		return sizes{int64(s.Blocks * s.Frsize), free}, nil //nolint:gosec // checked above
	}, nil)
	return s.total, s.free, err
}

// driveFile is an open file in one of the channels for data.
type driveFile struct {
	d    *drive
	l    *lane
	c    *channel
	file *sftp.File
}

// Open opens a file for reading.
func (d *drive) Open(ctx context.Context, name string) (drives.File, drives.Entry, error) {
	at, err := d.at(name)
	if err != nil {
		return nil, drives.Entry{}, err
	}
	type opened struct {
		*driveFile
		drives.Entry
	}
	o, err := ask(ctx, d, d.data, func(l *lane, c *channel) (opened, error) {
		fi, err := c.Stat(at) // opening a pipe would wait for its other end
		switch {
		case err != nil:
			return opened{}, err
		case fi.IsDir():
			return opened{}, errDriveIsDir
		case !fi.Mode().IsRegular():
			return opened{}, errNotFile
		}
		file, err := c.Open(at)
		if err != nil {
			return opened{}, err
		}
		if fi, err = file.Stat(); err != nil {
			_ = file.Close()
			return opened{}, err
		}
		return opened{&driveFile{d, l, c, file}, driveEntry(name, fi)}, nil
	}, func(o opened) { _ = o.file.Close() })
	if err != nil {
		return nil, drives.Entry{}, err
	}
	return o.driveFile, o.Entry, nil
}

// move splits size bytes into requests that run at once, and returns how many bytes at the beginning were moved. Each
// request is in a goroutine of ours: the sftp package would use its own, where a bad answer makes it panic unguarded.
func (f *driveFile) move(size int, do func(from, to int) (int, error)) (int, error) {
	type result struct {
		n   int
		err error
	}
	results := make([]result, (size+chunkBytes-1)/chunkBytes)
	var parts sync.WaitGroup
	for i := range results {
		done, err := f.l.take(f.d.ctx, 1)
		if err != nil {
			results[i].err = err
			break
		}
		parts.Go(func() {
			r, err := call(f.d.ctx, f.d.f, func() (result, error) {
				defer done()
				from := i * chunkBytes
				n, err := do(from, min(from+chunkBytes, size))
				return result{n, err}, nil
			})
			results[i] = r
			if err != nil {
				results[i].err = err
			}
		})
	}
	parts.Wait()
	moved := 0
	for _, r := range results {
		moved += r.n
		if r.err != nil {
			if errors.Is(r.err, errBadAnswer) {
				f.c.kill()
			}
			return moved, r.err
		}
	}
	f.d.f.active()
	return moved, nil
}

func (f *driveFile) ReadAt(p []byte, off int64) (int, error) {
	n, err := f.move(len(p), func(from, to int) (int, error) { return f.file.ReadAt(p[from:to], off+int64(from)) })
	if err != nil && !errors.Is(err, io.EOF) {
		return n, f.d.explain(f.d.ctx, err)
	}
	return n, err
}

// Close doesn't wait for the device.
func (f *driveFile) Close() error {
	go f.close()
	return nil
}

func (f *driveFile) close() {
	done, err := f.l.take(f.d.ctx, 1)
	if err != nil {
		return // the channel is closed, and with it the file
	}
	defer done()
	f.d.f.contained(func() { _ = f.file.Close() })
}
