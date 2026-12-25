package source

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Local opens a folder on the device. Everything goes through an os.Root, so no name, link or ".." leads out of it.
func Local(path string) Opener {
	return func(_ context.Context, create bool) (FS, error) {
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("%q is not an absolute path", path)
		}
		if create {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return nil, err
			}
		}
		fi, err := os.Stat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("%s: %w", path, ErrRootMissing)
		case err != nil:
			return nil, err
		case !fi.IsDir():
			return nil, fmt.Errorf("%s is not a folder", path)
		}
		root, err := os.OpenRoot(path)
		if err != nil {
			return nil, err
		}
		return &local{root: root}, nil
	}
}

type local struct{ root *os.Root }

// name turns a slash path into one for the root.
func (l *local) name(p string) string {
	if p == "" {
		return "."
	}
	return filepath.FromSlash(p)
}

func entryOf(name string, fi fs.FileInfo) Entry {
	e := Entry{Name: name, MTime: fi.ModTime()}
	switch m := fi.Mode(); {
	case m.IsRegular():
		e.Size = fi.Size()
	case m.IsDir():
		e.Kind = Dir
	case m&fs.ModeSymlink != 0 || m&fs.ModeIrregular != 0: // Windows reports junctions and other reparse points as irregular
		e.Kind = Link
	default:
		e.Kind = Other
	}
	return e
}

func (l *local) ReadDir(ctx context.Context, dir string) ([]Entry, error) {
	f, err := l.root.Open(l.name(dir))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var all []Entry
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		des, err := f.ReadDir(1000)
		for _, de := range des {
			fi, err := de.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue // deleted meanwhile
			}
			if err != nil {
				return nil, err
			}
			all = append(all, l.entry(Join(dir, de.Name()), fi))
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return all, nil
			}
			return nil, err
		}
	}
}

func (l *local) Stat(_ context.Context, name string) (Entry, error) {
	fi, err := l.root.Lstat(l.name(name))
	if err != nil {
		return Entry{}, err
	}
	return l.entry(name, fi), nil
}

// entry is entryOf, with the files of cloud and tiering file systems on Windows taken as files.
func (l *local) entry(name string, fi fs.FileInfo) Entry {
	e := entryOf(filepath.Base(l.name(name)), fi)
	if fi.Mode()&fs.ModeIrregular != 0 && regularReparse(filepath.Join(l.root.Name(), l.name(name))) {
		e.Kind, e.Size = File, fi.Size()
	}
	return e
}

type localFile struct{ *os.File }

func (f localFile) Stat() (Entry, error) {
	fi, err := f.File.Stat()
	if err != nil {
		return Entry{}, err
	}
	return entryOf(filepath.Base(f.Name()), fi), nil
}

func (l *local) Open(_ context.Context, name string) (Reader, error) {
	// Lstat first: Root follows links that stay inside it, and a link is never copied.
	if fi, err := l.root.Lstat(l.name(name)); err != nil {
		return nil, err
	} else if l.entry(name, fi).Kind != File {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	f, err := l.root.Open(l.name(name))
	if err != nil {
		return nil, err
	}
	return localFile{f}, nil
}

type localWriter struct {
	*os.File
	name string
}

func (w *localWriter) Name() string { return w.name }

func (l *local) CreateTemp(_ context.Context, dir string) (Writer, error) {
	for range 10 {
		var b [8]byte
		_, _ = rand.Read(b[:])
		name := Join(dir, TempPrefix+hex.EncodeToString(b[:])+TempSuffix)
		f, err := l.root.OpenFile(l.name(name), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		hide(filepath.Join(l.root.Name(), l.name(name)))
		return &localWriter{File: f, name: name}, nil
	}
	return nil, errors.New("no free temporary name")
}

func (l *local) Rename(_ context.Context, from, to string) error {
	err := l.root.Rename(l.name(from), l.name(to))
	if err != nil && runtime.GOOS == "windows" {
		// A file that someone else has open can't be replaced; a moment later it often can (virus scanners).
		time.Sleep(200 * time.Millisecond)
		err = l.root.Rename(l.name(from), l.name(to))
	}
	if err == nil && IsTemp(filepath.Base(l.name(from))) {
		unhide(filepath.Join(l.root.Name(), l.name(to)))
	}
	return err
}

func (l *local) Remove(_ context.Context, name string) error { return l.root.Remove(l.name(name)) }

func (l *local) MkdirAll(_ context.Context, dir string) error {
	if dir == "" {
		return nil
	}
	return l.root.MkdirAll(l.name(dir), 0o755)
}

func (l *local) Chtimes(_ context.Context, name string, mtime time.Time) error {
	return l.root.Chtimes(l.name(name), time.Time{}, mtime)
}

func (l *local) WindowsNames() bool { return runtime.GOOS == "windows" }

func (l *local) Close() error { return l.root.Close() }
