package smb

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	smb2 "github.com/cloudsoda/go-smb2"

	"github.com/pohcee/procy-server/server/contain"
	"github.com/pohcee/procy-server/server/drives"
)

const (
	listPortion = 1000
	listMax     = 1_000_000
	linkChecks  = 8 // at once
	// inUseFor is how long something that is open elsewhere is tried again. Virus scanners and the like are done by then.
	inUseFor = 2 * time.Second

	tagDFS = 0x8000000A // a link to another server

	attributeDirectory    = 0x10
	attributeReparsePoint = 0x400
)

// Storage is a share, or a folder in it.
type Storage struct {
	conn    net.Conn
	session *smb2.Session
	share   *smb2.Share
	root    string
	slots   chan struct{}
}

var _ drives.Storage = (*Storage)(nil)

// Done is closed when the connection to the server has ended, for whatever reason. Nothing works after that.
func (s *Storage) Done() <-chan struct{} { return s.session.Done() }

// Close ends the connection, and with it everything that is under way. The server then closes all files itself.
func (s *Storage) Close() error {
	_ = s.conn.Close() // also if the server has closed it before
	return nil
}

// CaseSensitive returns false: servers find "a" as "A" unless somebody has gone out of their way to change that.
func (s *Storage) CaseSensitive() bool { return false }

// Encrypted reports whether the device can't read what passes through it. It can't change anything in any case.
func (s *Storage) Encrypted() bool { return s.share.Encrypted() }

// run lets do work without ctx, since the library can't stop in the middle of something. If ctx ends first, run returns,
// and undo gets what do still brought about. do may not call run.
func run[T any](ctx context.Context, s *Storage, do func() (T, error), undo func(T)) (T, error) {
	var zero T
	select {
	case s.slots <- struct{}{}:
	case <-s.Done():
		return zero, errEnded
	case <-ctx.Done():
		return zero, ctx.Err()
	}
	type result struct {
		v   T
		err error
	}
	done, left := make(chan result), make(chan struct{})
	go func() {
		defer func() { <-s.slots }()
		var r result
		if p := contain.Do(func() { r.v, r.err = do() }); p != nil {
			_ = s.Close()
			r.err = &drives.CrashError{Panic: p}
		}
		select {
		case done <- r:
		case <-left:
			if r.err == nil && undo != nil && contain.Do(func() { undo(r.v) }) != nil {
				_ = s.Close()
			}
		}
	}()
	select {
	case r := <-done:
		return r.v, s.explain(r.err)
	case <-ctx.Done():
		close(left)
		return zero, ctx.Err()
	}
}

// background is run for something whose result nobody waits for.
func (s *Storage) background(do func()) {
	go func() {
		if contain.Do(do) != nil {
			_ = s.Close()
		}
	}()
}

func validName(name string) bool {
	return !strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || strings.ContainsRune(`\/:*?"<>|`, r) })
}

// path returns where name is in the share.
func (s *Storage) path(name string) (string, error) {
	var parts []string
	if s.root != "" {
		parts = append(parts, s.root)
	}
	if name != "" {
		for part := range strings.SplitSeq(name, "/") {
			if !validName(part) {
				return "", errBadName
			}
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, `\`), nil
}

// newPath is path for something that is added. Windows would silently leave out a dot or space at the end of its name.
func (s *Storage) newPath(name string) (string, error) {
	if name == "" {
		return "", errExists
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return "", errBadName
	}
	return s.path(name)
}

func entry(name string, fi *smb2.FileStat) drives.Entry {
	e := drives.Entry{Name: name, MTime: fi.LastWriteTime.UnixNano(), Dir: fi.IsDir()}
	if !e.Dir { // a folder that is "read-only" for Windows is one with its own icon
		e.Size = max(fi.EndOfFile, 0)
		e.ReadOnly = fi.FileAttributes&smb2.AttributeReadOnly != 0
	}
	return e
}

// List sends the entries in portions as they come.
func (s *Storage) List(ctx context.Context, name string, emit func([]drives.Entry) error) error {
	at, err := s.path(name)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	portions := make(chan []drives.Entry)
	over := make(chan error, 1)
	go func() {
		_, err := run(context.WithoutCancel(ctx), s, func() (struct{}, error) {
			return struct{}{}, s.list(ctx, at, portions)
		}, nil)
		over <- err
	}()
	for {
		select {
		case portion := <-portions:
			if err := emit(portion); err != nil {
				return err
			}
		case err := <-over:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *Storage) list(ctx context.Context, at string, portions chan<- []drives.Entry) error {
	dir, err := s.share.OpenWith(at, smb2.OpenOptions{
		Access: smb2.AccessRead | smb2.AccessReadAttributes, Share: smb2.ShareAll, Folder: true})
	if err != nil {
		return err
	}
	defer dir.Close()
	for n := 0; ctx.Err() == nil; {
		infos, err := dir.Readdir(listPortion)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if n += len(infos); n > listMax {
			return errTooMany
		}
		portion := s.entries(ctx, at, infos)
		if len(portion) == 0 {
			continue
		}
		select {
		case portions <- portion:
		case <-ctx.Done():
		}
	}
	return ctx.Err()
}

// entries leaves out what can't be opened: links to nowhere or to other servers, and what is neither file nor folder.
func (s *Storage) entries(ctx context.Context, at string, infos []os.FileInfo) []drives.Entry {
	all := make([]drives.Entry, len(infos))
	var links sync.WaitGroup
	slots := make(chan struct{}, linkChecks)
	for i, info := range infos {
		fi, ok := info.(*smb2.FileStat)
		if !ok || !listable(fi.FileName) || fi.ReparsePointTag == tagDFS {
			continue
		}
		switch t := fi.Mode().Type(); {
		case t == 0 || t == os.ModeDir:
			all[i] = entry(fi.FileName, fi)
		case t&(os.ModeSymlink|os.ModeIrregular) != 0 && ctx.Err() == nil:
			slots <- struct{}{}
			links.Go(func() {
				defer func() { <-slots }()
				if contain.Do(func() {
					if e, err := s.stat(strings.TrimPrefix(at+`\`+fi.FileName, `\`), fi.FileName); err == nil {
						all[i] = e
					}
				}) != nil {
					_ = s.Close()
				}
			})
		}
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

// listable reports whether a name is one, and not a path. A server could send anything.
func listable(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00")
}

// stat follows links.
func (s *Storage) stat(at, name string) (drives.Entry, error) {
	info, err := s.share.Stat(at)
	if err != nil {
		return drives.Entry{}, err
	}
	fi, ok := info.(*smb2.FileStat)
	if t := info.Mode().Type(); !ok || t != 0 && t != os.ModeDir {
		return drives.Entry{}, errElsewhere
	}
	return entry(name, fi), nil
}

func base(name string) string { return path.Base("/" + name) }

// Stat describes a file or folder.
func (s *Storage) Stat(ctx context.Context, name string) (drives.Entry, error) {
	at, err := s.path(name)
	if err != nil {
		return drives.Entry{}, err
	}
	return run(ctx, s, func() (drives.Entry, error) { return s.stat(at, base(name)) }, nil)
}

// open waits a little for a file that is open elsewhere.
func (s *Storage) open(at string, o smb2.OpenOptions) (*smb2.File, error) {
	for end := time.Now().Add(inUseFor); ; {
		f, err := s.share.OpenWith(at, o)
		if !hasStatus(err, statusSharingViolation) || time.Now().After(end) {
			return f, err
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-s.Done():
			return nil, err
		}
	}
}

type file struct {
	s *Storage
	f *smb2.File
}

// Open opens a file for reading. Others may go on writing to it; nothing better is possible without keeping them out.
func (s *Storage) Open(ctx context.Context, name string) (drives.File, drives.Entry, error) {
	at, err := s.path(name)
	if err != nil {
		return nil, drives.Entry{}, err
	}
	f, err := run(ctx, s, func() (*smb2.File, error) {
		return s.open(at, smb2.OpenOptions{Access: smb2.AccessRead | smb2.AccessReadAttributes, Share: smb2.ShareAll, File: true})
	}, func(f *smb2.File) { _ = f.Close() })
	if err != nil {
		return nil, drives.Entry{}, err
	}
	return &file{s, f}, entry(base(name), f.Opened()), nil
}

func (f *file) ReadAt(p []byte, off int64) (n int, err error) {
	for n < len(p) { // the library may return less than there is
		m, err := f.f.ReadAt(p[n:], off+int64(n))
		n += m
		switch {
		case errors.Is(err, io.EOF) || err == nil && m == 0:
			return n, io.EOF
		case err != nil:
			return n, f.s.explain(err)
		}
	}
	return n, nil
}

// Close doesn't wait for the server. That makes reading a small file a third faster.
func (f *file) Close() error {
	f.s.background(func() { _ = f.f.Close() })
	return nil
}

// Mkdir adds a folder.
func (s *Storage) Mkdir(ctx context.Context, name string) error {
	at, err := s.newPath(name)
	if err != nil {
		return err
	}
	_, err = run(ctx, s, func() (struct{}, error) { return struct{}{}, s.share.Mkdir(at, 0o777) }, nil)
	return err
}

// Remove deletes a file, a link or an empty folder. A link to a folder counts as that folder, but only the link goes.
func (s *Storage) Remove(ctx context.Context, name string, dir bool) error {
	at, err := s.path(name)
	if err != nil {
		return err
	}
	if name == "" {
		return errDenied
	}
	_, err = run(ctx, s, func() (struct{}, error) { return struct{}{}, s.remove(at, dir) }, nil)
	return err
}

func (s *Storage) remove(at string, dir bool) error {
	f, err := s.open(at, smb2.OpenOptions{Access: smb2.AccessDelete | smb2.AccessReadAttributes, Share: smb2.ShareAll, NoFollow: true})
	if err != nil {
		return err
	}
	defer f.Close()
	fi := f.Opened()
	isDir := s.leadsToDir(at, fi)
	switch {
	case dir && !isDir:
		return errNotDir
	case !dir && isDir:
		return errIsDir
	case dir && fi.FileAttributes&attributeReparsePoint != 0:
		// The server would remove the link whatever is in the folder, and the person sees a folder.
		if err := s.empty(at); err != nil {
			return err
		}
	}
	err = f.DeleteOnClose(true)
	if errors.Is(err, os.ErrPermission) && !isDir && fi.FileAttributes&smb2.AttributeReadOnly != 0 {
		return errReadOnly
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// leadsToDir reports whether the person sees a folder at this place. Not every server says so about a link itself.
func (s *Storage) leadsToDir(at string, fi *smb2.FileStat) bool {
	if fi.FileAttributes&attributeReparsePoint != 0 {
		if e, err := s.stat(at, ""); err == nil {
			return e.Dir
		}
	}
	return fi.FileAttributes&attributeDirectory != 0
}

// empty returns an error if there is something in the folder that a link leads to. A broken link is as good as empty.
func (s *Storage) empty(at string) error {
	dir, err := s.share.OpenWith(at, smb2.OpenOptions{
		Access: smb2.AccessRead | smb2.AccessReadAttributes, Share: smb2.ShareAll, Folder: true})
	if err != nil {
		return nil
	}
	defer dir.Close()
	infos, err := dir.Readdir(1)
	switch {
	case len(infos) > 0:
		return errNotEmpty
	case errors.Is(err, io.EOF):
		return nil
	}
	return err
}

// Rename moves a file, link or folder.
func (s *Storage) Rename(ctx context.Context, from, to string, replace bool) error {
	old, err := s.path(from)
	if err != nil {
		return err
	}
	target, err := s.newPath(to)
	if err != nil {
		return err
	}
	if from == "" {
		return errDenied
	}
	_, err = run(ctx, s, func() (struct{}, error) { return struct{}{}, s.rename(old, target, replace) }, nil)
	return err
}

func (s *Storage) rename(from, to string, replace bool) error {
	f, err := s.open(from, smb2.OpenOptions{Access: smb2.AccessDelete | smb2.AccessReadAttributes, Share: smb2.ShareAll, NoFollow: true})
	if err != nil {
		return err
	}
	defer f.Close()
	if replace && !strings.EqualFold(from, to) {
		// Only files replace files. Servers say "access denied" to the rest, or do it.
		target, err := s.stat(to, "")
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			return err
		case target.Dir || s.leadsToDir(from, f.Opened()):
			return errExists
		}
	}
	if err := f.Rename(to, replace); err != nil {
		return err
	}
	return f.Close()
}

// SetTime sets the time of the last change.
func (s *Storage) SetTime(ctx context.Context, name string, mtime int64) error {
	at, err := s.path(name)
	if err != nil {
		return err
	}
	_, err = run(ctx, s, func() (struct{}, error) {
		f, err := s.share.OpenWith(at, smb2.OpenOptions{Access: smb2.AccessWriteAttributes, Share: smb2.ShareAll})
		if err != nil {
			return struct{}{}, err
		}
		defer f.Close()
		if err := f.SetTime(clock(mtime), 0); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, f.Close()
	}, nil)
	return err
}

// clock returns the time for mtime, where 0 is now.
func clock(mtime int64) time.Time {
	if mtime == 0 {
		return time.Now()
	}
	return time.Unix(0, mtime)
}

// Space returns the size of the storage and what is free for this account, which a quota may limit.
func (s *Storage) Space(ctx context.Context) (total, free int64, err error) {
	info, err := run(ctx, s, func() (smb2.FileFsInfo, error) { return s.share.Statfs(s.root) }, nil)
	if err != nil {
		return 0, 0, err
	}
	total, free = space(info)
	return total, free, nil
}

func space(info smb2.FileFsInfo) (total, free int64) {
	const most = 1 << 62
	bytes := func(blocks uint64) int64 {
		if size := info.BlockSize(); size > 0 && blocks > most/size {
			return most
		}
		return int64(blocks * info.BlockSize()) //nolint:gosec // it is below most
	}
	return bytes(info.TotalBlockCount()), bytes(info.AvailableBlockCount())
}
