package smbsource

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path"
	"strings"
	"time"

	smb2 "github.com/cloudsoda/go-smb2"

	"github.com/pohcee/procy-server/client/storage/copy/source"
)

// maxRequests bounds the calls to the server under way at once. A copy runs up to 8 transfers; the rest is listing.
const maxRequests = 32

const (
	listPortion      = 1000
	attributeNormal  = 0x80 // FILE_ATTRIBUTE_NORMAL: "no attributes", since 0 means "don't change"
	attributeReparse = 0x400
)

var errEnded = errors.New("the connection to the server has ended")

type smbFS struct {
	conn    net.Conn
	session *smb2.Session
	share   *smb2.Share
	root    string // backslash separated, "" for the whole share
	slots   chan struct{}
}

var _ source.FS = (*smbFS)(nil)

// run does work without ctx, since the library can't stop in the middle of a request (see PROCY.md of the library). If
// ctx ends first, run returns, and undo gets what do still brought about. A panic of the library ends the connection.
func run[T any](ctx context.Context, s *smbFS, do func() (T, error), undo func(T)) (T, error) {
	var zero T
	select {
	case s.slots <- struct{}{}:
	case <-s.session.Done():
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
		func() {
			defer func() {
				if p := recover(); p != nil {
					_ = s.conn.Close()
					r = result{err: fmt.Errorf("the SMB client failed: %v", p)}
				}
			}()
			r.v, r.err = do()
		}()
		select {
		case done <- r:
		case <-left:
			if r.err == nil && undo != nil {
				undo(r.v)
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

// explain says when an error comes from a connection that has ended: nothing works after that.
func (s *smbFS) explain(err error) error {
	if err == nil {
		return nil
	}
	var transport *smb2.TransportError
	select {
	case <-s.session.Done():
	default:
		if !errors.As(err, &transport) {
			return err
		}
	}
	return fmt.Errorf("%w: %w", errEnded, err)
}

// path returns where a slash path of the copy is in the share.
func (s *smbFS) path(name string) (string, error) {
	var parts []string
	if s.root != "" {
		parts = append(parts, s.root)
	}
	if name != "" {
		for part := range strings.SplitSeq(name, "/") {
			if part == "" || part == "." || part == ".." || !validName(part) {
				return "", &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
			}
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, `\`), nil
}

func base(name string) string { return path.Base("/" + name) }

// listable reports whether a name is one, and not a path. A server could send anything.
func listable(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00")
}

func entryOf(name string, fi *smb2.FileStat) source.Entry {
	e := source.Entry{Name: name, MTime: fi.LastWriteTime}
	switch t := fi.Mode().Type(); {
	case fi.ReparsePointTag == smb2.IOReparseTagDFS: // a link to another server
		e.Kind = source.Link
	case t == 0:
		e.Size = max(fi.EndOfFile, 0)
	case t == os.ModeDir:
		e.Kind = source.Dir
	case t&(os.ModeSymlink|os.ModeIrregular) != 0:
		e.Kind = source.Link
	default:
		e.Kind = source.Other
	}
	return e
}

func fileStat(info os.FileInfo) (*smb2.FileStat, error) {
	fi, ok := info.(*smb2.FileStat)
	if !ok {
		return nil, fmt.Errorf("unexpected file information %T", info)
	}
	return fi, nil
}

func (s *smbFS) ReadDir(ctx context.Context, dir string) ([]source.Entry, error) {
	at, err := s.path(dir)
	if err != nil {
		return nil, err
	}
	return run(ctx, s, func() ([]source.Entry, error) {
		d, err := s.share.OpenWith(at, smb2.OpenOptions{
			Access: smb2.AccessRead | smb2.AccessReadAttributes, Share: smb2.ShareAll, Folder: true})
		if err != nil {
			return nil, err
		}
		defer d.Close()
		var all []source.Entry
		for {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			infos, err := d.Readdir(listPortion)
			for _, info := range infos {
				if fi, ok := info.(*smb2.FileStat); ok && listable(fi.FileName) {
					all = append(all, entryOf(fi.FileName, fi))
				}
			}
			if errors.Is(err, io.EOF) {
				return all, nil
			}
			if err != nil {
				return nil, err
			}
		}
	}, nil)
}

func (s *smbFS) Stat(ctx context.Context, name string) (source.Entry, error) {
	at, err := s.path(name)
	if err != nil {
		return source.Entry{}, err
	}
	return run(ctx, s, func() (source.Entry, error) {
		info, err := s.share.Lstat(at)
		if err != nil {
			return source.Entry{}, err
		}
		fi, err := fileStat(info)
		if err != nil {
			return source.Entry{}, err
		}
		return entryOf(base(name), fi), nil
	}, nil)
}

func (s *smbFS) Open(ctx context.Context, name string) (source.Reader, error) {
	at, err := s.path(name)
	if err != nil {
		return nil, err
	}
	f, err := run(ctx, s, func() (*smb2.File, error) {
		f, err := s.share.OpenWith(at, smb2.OpenOptions{
			Access: smb2.AccessRead | smb2.AccessReadAttributes, Share: smb2.ShareAll, File: true, NoFollow: true})
		if err != nil {
			return nil, err
		}
		// A link is never read, nor a pipe or a file of another server. The answer to the open has no reparse tag; ask
		// for it, since some reparse points are ordinary files (deduplicated ones, for example).
		fi := f.Opened()
		if fi.FileAttributes&attributeReparse != 0 {
			info, err := f.Stat()
			if err == nil {
				fi, err = fileStat(info)
			}
			if err != nil {
				_ = f.Close()
				return nil, err
			}
		}
		if entryOf(name, fi).Kind != source.File {
			_ = f.Close()
			return nil, fmt.Errorf("%s is not a regular file", name)
		}
		return f, nil
	}, func(f *smb2.File) { _ = f.Close() })
	if err != nil {
		return nil, err
	}
	return &reader{s: s, f: f, name: base(name)}, nil
}

// reader reads a file. Its calls don't take a context; the engine closes the FS to stop them.
type reader struct {
	s    *smbFS
	f    *smb2.File
	name string
	off  int64 // of Read
}

func (r *reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	n, err := r.f.ReadAt(p, r.off)
	r.off += int64(n)
	switch {
	case errors.Is(err, io.EOF) || err == nil && n == 0:
		return n, io.EOF
	case err != nil:
		return n, r.s.explain(err)
	}
	return n, nil
}

func (r *reader) ReadAt(p []byte, off int64) (n int, err error) {
	for n < len(p) { // the library may return less than there is
		m, err := r.f.ReadAt(p[n:], off+int64(n))
		n += m
		switch {
		case errors.Is(err, io.EOF) || err == nil && m == 0:
			return n, io.EOF
		case err != nil:
			return n, r.s.explain(err)
		}
	}
	return n, nil
}

func (r *reader) Stat() (source.Entry, error) {
	info, err := r.f.Stat()
	if err != nil {
		return source.Entry{}, r.s.explain(err)
	}
	fi, err := fileStat(info)
	if err != nil {
		return source.Entry{}, err
	}
	return entryOf(r.name, fi), nil
}

func (r *reader) Close() error { return r.s.explain(r.f.Close()) }

// CreateTemp makes a hidden file that nobody else can write to while it is written.
func (s *smbFS) CreateTemp(ctx context.Context, dir string) (source.Writer, error) {
	for range 10 {
		var b [8]byte
		_, _ = rand.Read(b[:])
		name := source.Join(dir, source.TempPrefix+hex.EncodeToString(b[:])+source.TempSuffix)
		at, err := s.path(name)
		if err != nil {
			return nil, err
		}
		f, err := run(ctx, s, func() (*smb2.File, error) {
			return s.share.OpenWith(at, smb2.OpenOptions{
				Access: smb2.AccessWrite | smb2.AccessReadAttributes, Share: smb2.ShareRead,
				Attributes: smb2.AttributeHidden, Create: true, File: true})
		}, func(f *smb2.File) { _ = f.Close() })
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return &writer{s: s, f: f, name: name}, nil
	}
	return nil, errors.New("no free temporary name")
}

type writer struct {
	s    *smbFS
	f    *smb2.File
	name string
}

func (w *writer) Write(p []byte) (int, error) {
	n, err := w.f.Write(p)
	if err == nil && n < len(p) {
		err = io.ErrShortWrite
	}
	return n, w.s.explain(err)
}

func (w *writer) Name() string { return w.name }

func (w *writer) Close() error { return w.s.explain(w.f.Close()) }

// Rename replaces a file at to (SMB's FileRenameInformation with ReplaceIfExists). A temporary file loses its hidden
// attribute on the way.
func (s *smbFS) Rename(ctx context.Context, from, to string) error {
	old, err := s.path(from)
	if err != nil {
		return err
	}
	target, err := s.path(to)
	if err != nil {
		return err
	}
	if from == "" || to == "" {
		return &fs.PathError{Op: "rename", Path: from, Err: fs.ErrInvalid}
	}
	temp := source.IsTemp(base(from))
	_, err = run(ctx, s, func() (struct{}, error) {
		access := uint32(smb2.AccessDelete | smb2.AccessReadAttributes)
		if temp {
			access |= smb2.AccessWriteAttributes
		}
		f, err := s.share.OpenWith(old, smb2.OpenOptions{Access: access, Share: smb2.ShareAll, NoFollow: true})
		if err != nil {
			return struct{}{}, err
		}
		defer f.Close()
		if fi := f.Opened(); temp && fi.FileAttributes&smb2.AttributeHidden != 0 {
			attributes := fi.FileAttributes &^ smb2.AttributeHidden
			if attributes == 0 {
				attributes = attributeNormal
			}
			if err := f.SetTime(fi.LastWriteTime, attributes); err != nil {
				return struct{}{}, err
			}
		}
		if err := f.Rename(target, true); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, f.Close()
	}, nil)
	return err
}

// Remove deletes a file, a link (not what it leads to) or an empty folder.
func (s *smbFS) Remove(ctx context.Context, name string) error {
	at, err := s.path(name)
	if err != nil {
		return err
	}
	if name == "" {
		return &fs.PathError{Op: "remove", Path: name, Err: fs.ErrInvalid}
	}
	_, err = run(ctx, s, func() (struct{}, error) {
		f, err := s.share.OpenWith(at, smb2.OpenOptions{
			Access: smb2.AccessDelete | smb2.AccessReadAttributes, Share: smb2.ShareAll, NoFollow: true})
		if err != nil {
			return struct{}{}, err
		}
		defer f.Close()
		if err := f.DeleteOnClose(true); err != nil { // a folder that isn't empty is refused here
			return struct{}{}, err
		}
		return struct{}{}, f.Close()
	}, nil)
	return err
}

func (s *smbFS) MkdirAll(ctx context.Context, dir string) error {
	if dir == "" {
		return nil
	}
	at, err := s.path(dir)
	if err != nil {
		return err
	}
	_, err = run(ctx, s, func() (struct{}, error) { return struct{}{}, s.share.MkdirAll(at, 0o777) }, nil)
	return err
}

func (s *smbFS) Chtimes(ctx context.Context, name string, mtime time.Time) error {
	at, err := s.path(name)
	if err != nil {
		return err
	}
	_, err = run(ctx, s, func() (struct{}, error) {
		f, err := s.share.OpenWith(at, smb2.OpenOptions{Access: smb2.AccessWriteAttributes, Share: smb2.ShareAll, NoFollow: true})
		if err != nil {
			return struct{}{}, err
		}
		defer f.Close()
		if err := f.SetTime(mtime, 0); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, f.Close()
	}, nil)
	return err
}

// WindowsNames is true: servers follow Windows rules for names, and find "a" as "A" unless somebody has gone out of
// their way to change that.
func (s *smbFS) WindowsNames() bool { return true }

// Close ends the connection, and with it everything under way. The server closes the files itself.
func (s *smbFS) Close() error {
	_ = s.conn.Close()
	return nil
}
