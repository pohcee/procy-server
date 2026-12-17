// Package drives lets a program on somebody's computer work with files that the server reaches through a device: it
// answers requests that come in frames over a websocket, from a Storage. It knows nothing of users, sign-ins or how a
// storage is reached.
package drives

import (
	"context"
	"io"
)

// Entry describes a file or folder.
type Entry struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	MTime    int64  `json:"mtime"` // nanoseconds since 1970, as exact as the storage has it
	Dir      bool   `json:"dir"`
	ReadOnly bool   `json:"read_only"`
}

// Expect is what a file must still be like. The numbers are those of an Entry.
type Expect struct {
	Absent bool  `json:"absent,omitempty"`
	Size   int64 `json:"size"`
	MTime  int64 `json:"mtime"`
}

// Met reports whether the file that is there now (nil for none) is as expected. Without expectations, anything is.
func (e *Expect) Met(now *Entry) bool {
	switch {
	case e == nil:
		return true
	case e.Absent || now == nil:
		return e.Absent && now == nil
	}
	return !now.Dir && e.Size == now.Size && e.MTime == now.MTime
}

// Storage is a tree of files. Its paths are relative, with slashes and without "." and ".." (CheckPath); "" is the root.
// It is safe for concurrent use. Its errors are an *Error where the person can do something about it.
type Storage interface {
	// List calls emit with some entries at a time, from one goroutine. It ends with the error of emit.
	List(ctx context.Context, path string, emit func([]Entry) error) error
	Stat(ctx context.Context, path string) (Entry, error)
	// Open opens a file for reading. The Entry is that of the opened file.
	Open(ctx context.Context, path string) (File, Entry, error)
	// Create begins to replace or add a file of size bytes, which gets the modification time mtime (0: the time of
	// Commit). Nothing is visible under path before Commit, unless the old file would lose its owner or permissions that
	// way: then it is rewritten in place, with other writers kept out. It fails with CodeChanged if expect isn't met.
	//
	// A file that is rewritten in place has the time mtime from the start where the protocol allows it, and at least
	// after Abort. That is how the computer tells a file that it damaged itself from one that somebody else changed.
	Create(ctx context.Context, path string, size, mtime int64, expect *Expect) (Writer, error)
	Mkdir(ctx context.Context, path string) error
	// Remove deletes a file or link, or with dir an empty folder.
	Remove(ctx context.Context, path string, dir bool) error
	// Rename moves a file or folder. Something at the target is an error (CodeExists) unless replace is set, which only
	// replaces files.
	Rename(ctx context.Context, from, to string, replace bool) error
	SetTime(ctx context.Context, path string, mtime int64) error
	// Space returns the size of the storage and what is free for this account, in bytes.
	Space(ctx context.Context) (total, free int64, err error)
	CaseSensitive() bool
	// Encrypted reports whether the device can't read what passes through it.
	Encrypted() bool
	// Close ends everything that is under way.
	Close() error
}

// File is an open file. ReadAt may be called from several goroutines.
type File interface {
	io.ReaderAt
	io.Closer
}

// Writer is a file that is being written. WriteAt may be called from several goroutines, and every byte is written
// once. One of Commit and Abort ends it.
type Writer interface {
	io.WriterAt
	// Commit completes the file and returns what it is like then. It checks once more that the file there is as
	// expected. After an error the Writer is over, as after Abort.
	Commit(ctx context.Context) (Entry, error)
	// Abort leaves the old file as it was. Where that isn't possible, the error is an *Error with CodeIncomplete.
	Abort() error
}

// Codes of an Error.
const (
	CodeNotFound    = "not_found"
	CodeExists      = "exists"
	CodeChanged     = "changed" // the file isn't as expected
	CodeDenied      = "denied"
	CodeReadOnly    = "read_only"
	CodeNotEmpty    = "not_empty"
	CodeIsDir       = "is_dir"
	CodeNotDir      = "not_dir"
	CodeInUse       = "in_use"
	CodeNoSpace     = "no_space"
	CodeBadName     = "bad_name"
	CodeBadRequest  = "bad_request"
	CodeCanceled    = "canceled"
	CodeUnsupported = "unsupported"
	CodeIncomplete  = "incomplete" // the file on the device is damaged now
	CodeFailed      = "failed"
)

// Error is a failure that the computer is told about. Message is shown to the person, and holds no secret.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }
