package blobstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"runtime"
	"strings"
	"time"
)

// Modes of what a directory store creates: only the server's own user reads the blobs.
const (
	dirMode  = 0o700
	fileMode = 0o600
)

// tmpPrefix starts the names of files being written. ValidName refuses names starting with '.', so they can't
// collide with a blob, and List skips them.
const tmpPrefix = ".tmp-"

// Dir is a Store in a directory: each blob is a file, each '/' of its name a subdirectory. All access goes through an
// os.Root, so no name or symbolic link reaches outside the directory.
type Dir struct {
	root *os.Root
	path string
}

// OpenDir opens the directory store at dir, an absolute path, creating it if needed.
func OpenDir(dir string) (*Dir, error) {
	if !pathIsAbs(dir) {
		return nil, fmt.Errorf("blobstore: the directory %q is not an absolute path", dir)
	}
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, fmt.Errorf("blobstore: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("blobstore: %w", err)
	}
	return &Dir{root: root, path: dir}, nil
}

func pathIsAbs(p string) bool {
	if runtime.GOOS == "windows" {
		return len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') || strings.HasPrefix(p, `\\`)
	}
	return strings.HasPrefix(p, "/")
}

// Path is the directory.
func (d *Dir) Path() string { return d.path }

// Close releases the directory.
func (d *Dir) Close() error { return d.root.Close() }

// Put writes data to a temporary file next to the blob, syncs it, and links it under its name, which fails if the
// name exists: a reader never sees a partial blob, and a blob is never replaced.
func (d *Dir) Put(ctx context.Context, name string, data []byte) error {
	if err := ValidName(name); err != nil {
		return err
	}
	if len(data) > MaxBlobBytes {
		return ErrTooLarge
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := path.Dir(name)
	tmp, err := d.writeTemp(dir, data)
	if err != nil {
		return err
	}
	defer func() { _ = d.root.Remove(tmp) }()
	err = d.root.Link(tmp, name)
	if err != nil && !errors.Is(err, fs.ErrExist) {
		// A file system without hard links: check, then rename. Not atomic against a second writer of the same name,
		// which doesn't happen: each name has one writer.
		if _, statErr := d.root.Lstat(name); statErr == nil {
			err = fs.ErrExist
		} else {
			err = d.root.Rename(tmp, name)
		}
	}
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w: %s", ErrExists, name)
	}
	if err != nil {
		return fmt.Errorf("blobstore: %w", err)
	}
	return d.syncDir(dir)
}

// writeTemp writes data to a new temporary file in dir, synced, and returns its name.
func (d *Dir) writeTemp(dir string, data []byte) (string, error) {
	nonce := make([]byte, 12)
	_, _ = rand.Read(nonce)
	tmp := path.Join(dir, tmpPrefix+hex.EncodeToString(nonce))
	var f *os.File
	var err error
	// A Delete that removes the empty directory at the same time makes the create fail: make it again.
	for range 3 {
		if err = d.root.MkdirAll(dir, dirMode); err != nil {
			continue
		}
		f, err = d.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
		if err == nil || !errors.Is(err, fs.ErrNotExist) {
			break
		}
	}
	if err != nil {
		return "", fmt.Errorf("blobstore: %w", err)
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = d.root.Remove(tmp)
		return "", fmt.Errorf("blobstore: %w", err)
	}
	return tmp, nil
}

// syncDir makes the new name in dir durable.
func (d *Dir) syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil // directories can't be synced there; NTFS journals names
	}
	f, err := d.root.Open(dir)
	if err != nil {
		return fmt.Errorf("blobstore: %w", err)
	}
	defer f.Close()
	if err := f.Sync(); err != nil {
		return fmt.Errorf("blobstore: %w", err)
	}
	return nil
}

// Get reads a blob.
func (d *Dir) Get(ctx context.Context, name string) ([]byte, error) {
	if err := ValidName(name); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := d.root.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	if err != nil {
		return nil, fmt.Errorf("blobstore: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("blobstore: %w", err)
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxBlobBytes+1))
	if err != nil {
		return nil, fmt.Errorf("blobstore: %w", err)
	}
	if len(data) > MaxBlobBytes {
		return nil, ErrTooLarge
	}
	return data, nil
}

// Delete removes a blob, then the directories that it leaves empty.
func (d *Dir) Delete(ctx context.Context, name string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if st, err := d.root.Lstat(name); err == nil && st.IsDir() {
		return nil // not a blob
	}
	if err := d.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("blobstore: %w", err)
	}
	// Remove fails on a directory that isn't empty, which is what keeps the others.
	for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
		if d.root.Remove(dir) != nil {
			break
		}
	}
	return nil
}

// List walks the directory of prefix.
func (d *Dir) List(ctx context.Context, prefix string, fn func(Info) error) error {
	if err := ValidPrefix(prefix); err != nil {
		return err
	}
	start := "."
	if i := strings.LastIndexByte(prefix, '/'); i >= 0 {
		start = prefix[:i]
	}
	err := fs.WalkDir(d.root.FS(), start, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if p == start && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if p != start && strings.HasPrefix(e.Name(), ".") {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			// skip directories that can't hold a match
			if p != "." && !strings.HasPrefix(p+"/", prefix) && !strings.HasPrefix(prefix, p+"/") {
				return fs.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || !strings.HasPrefix(p, prefix) || ValidName(p) != nil {
			return nil
		}
		st, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil // deleted meanwhile
		}
		if err != nil {
			return err
		}
		return fn(Info{Name: p, Size: st.Size(), Modified: st.ModTime()})
	})
	if err != nil {
		return fmt.Errorf("blobstore: %w", err)
	}
	return nil
}

// RemoveLeftovers removes the temporary files of writes that started before then and never finished: the server
// stopped while writing.
func (d *Dir) RemoveLeftovers(ctx context.Context, before time.Time) (int, error) {
	n := 0
	err := fs.WalkDir(d.root.FS(), ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.IsDir() || !strings.HasPrefix(e.Name(), tmpPrefix) {
			return nil
		}
		st, err := e.Info()
		if err != nil || !st.ModTime().Before(before) {
			return nil //nolint:nilerr // gone meanwhile, or still being written
		}
		if err := d.root.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		n++
		return nil
	})
	if err != nil {
		return n, fmt.Errorf("blobstore: %w", err)
	}
	return n, nil
}
