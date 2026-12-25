// Package source is the device side of a copy: a folder on the device (Local) or a folder in an SMB share on its network
// (package smbsource). Names are slash paths relative to the copy's folder; "" is the folder itself.
package source

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
)

// ErrRootMissing is returned by an Opener when the copy's folder doesn't exist (an unmounted disk or share, a deleted
// folder). The engine then holds the copy instead of taking the folder for empty.
var ErrRootMissing = errors.New("the folder doesn't exist")

// Kind of an entry.
type Kind uint8

const (
	File  Kind = iota
	Dir        // a folder
	Link       // a symbolic link or another reparse point: never followed
	Other      // a device, pipe, socket...: never copied
)

// Entry is a file or folder. Name is the last part of its path.
type Entry struct {
	Name  string
	Kind  Kind
	Size  int64
	MTime time.Time
}

// Reader reads a file. ReadAt and Read may be used together (Read from the start, ReadAt anywhere).
type Reader interface {
	io.Reader
	io.ReaderAt
	io.Closer
	// Stat returns the open file's size and modification time.
	Stat() (Entry, error)
}

// Writer writes a new, hidden file made by CreateTemp. The caller closes it, then renames or removes it by Name.
type Writer interface {
	io.Writer
	// Name is the temporary file's path.
	Name() string
	Close() error
}

// FS is the copy's folder. It is safe for concurrent use.
type FS interface {
	// ReadDir lists a folder, in no particular order. Links are reported as Link, not followed.
	ReadDir(ctx context.Context, dir string) ([]Entry, error)
	// Stat describes name without following a link. A missing name gives an error that errors.Is fs.ErrNotExist.
	Stat(ctx context.Context, name string) (Entry, error)
	Open(ctx context.Context, name string) (Reader, error)
	// CreateTemp makes a new empty file with a hidden name (TempPrefix...TempSuffix) in folder dir.
	CreateTemp(ctx context.Context, dir string) (Writer, error)
	// Rename moves from to to, replacing a file at to.
	Rename(ctx context.Context, from, to string) error
	// Remove deletes a file or an empty folder.
	Remove(ctx context.Context, name string) error
	MkdirAll(ctx context.Context, dir string) error
	Chtimes(ctx context.Context, name string, mtime time.Time) error
	// WindowsNames reports whether names follow Windows rules (forbidden characters, reserved names, no trailing dot
	// or space) and are compared without regard to case.
	WindowsNames() bool
	Close() error
}

// Opener opens the copy's folder for one run. It returns ErrRootMissing (errors.Is) if the folder doesn't exist, unless
// create is true: then it makes the folder (and its parents).
type Opener func(ctx context.Context, create bool) (FS, error)

// Temporary files of downloads are named TempPrefix + random + TempSuffix. Walks skip them.
const (
	TempPrefix = ".procy-"
	TempSuffix = ".tmp"
)

// IsTemp reports whether name is one of our temporary files.
func IsTemp(name string) bool {
	return strings.HasPrefix(name, TempPrefix) && strings.HasSuffix(name, TempSuffix)
}

// Join joins slash path parts, leaving out empty ones.
func Join(dir, name string) string {
	switch {
	case dir == "":
		return name
	case name == "":
		return dir
	}
	return dir + "/" + name
}
