// Package drivestest has a storage in memory for tests.
package drivestest

import (
	"context"
	"io"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/drives"
)

// Memory is a storage in memory. Its hooks are called without a lock, and may block, fail or panic.
type Memory struct {
	// OnRead and OnWrite are called for each part of a file, OnCommit before a file gets its name.
	OnRead, OnWrite func(path string, off int64, n int) error
	OnCommit        func(path string) error
	OnAbort         func(path string) error // its error is that of Abort

	mu     sync.Mutex
	files  map[string]*node
	closed bool
	open   int
}

type node struct {
	dir   bool
	data  []byte
	mtime int64
}

var _ drives.Storage = (*Memory)(nil)

// New returns a storage with nothing in it.
func New() *Memory { return &Memory{files: map[string]*node{"": {dir: true}}} }

// Again opens m once more after it was closed.
func (m *Memory) Again() *Memory {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = false
	return m
}

// Put adds a file.
func (m *Memory) Put(name string, data []byte, mtime int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[name] = &node{data: data, mtime: mtime}
}

// Get returns a file's contents, and whether it is there.
func (m *Memory) Get(name string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.files[name]
	if n == nil {
		return nil, false
	}
	return n.data, true
}

// Closed tells whether the storage was closed, and how many files are still open.
func (m *Memory) Closed() (closed bool, open int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed, m.open
}

func fail(code, message string) error { return &drives.Error{Code: code, Message: message} }

func (m *Memory) find(name string) (*node, error) {
	if m.closed {
		return nil, io.ErrClosedPipe
	}
	n := m.files[name]
	if n == nil {
		return nil, fail(drives.CodeNotFound, "It isn't there.")
	}
	return n, nil
}

func entry(name string, n *node) drives.Entry {
	return drives.Entry{Name: path.Base("/" + name), Size: int64(len(n.data)), MTime: n.mtime, Dir: n.dir}
}

func parent(name string) string {
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		return name[:i]
	}
	return ""
}

func (m *Memory) List(_ context.Context, dir string, each func([]drives.Entry) error) error {
	m.mu.Lock()
	_, err := m.find(dir)
	var all []drives.Entry
	for name, n := range m.files {
		if name != "" && parent(name) == dir {
			all = append(all, entry(name, n))
		}
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}
	slices.SortFunc(all, func(a, b drives.Entry) int { return strings.Compare(a.Name, b.Name) })
	for part := range slices.Chunk(all, 100) {
		if err := each(part); err != nil {
			return err
		}
	}
	return nil
}

func (m *Memory) Stat(_ context.Context, name string) (drives.Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, err := m.find(name)
	if err != nil {
		return drives.Entry{}, err
	}
	return entry(name, n), nil
}

func (m *Memory) Open(_ context.Context, name string) (drives.File, drives.Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, err := m.find(name)
	if err != nil {
		return nil, drives.Entry{}, err
	}
	m.open++
	return &file{m, name}, entry(name, n), nil
}

type file struct {
	m    *Memory
	name string
}

func (f *file) ReadAt(p []byte, off int64) (int, error) {
	if f.m.OnRead != nil {
		if err := f.m.OnRead(f.name, off, len(p)); err != nil {
			return 0, err
		}
	}
	f.m.mu.Lock()
	defer f.m.mu.Unlock()
	n, err := f.m.find(f.name)
	if err != nil {
		return 0, err
	}
	var c int
	if off < int64(len(n.data)) {
		c = copy(p, n.data[off:])
	}
	if c < len(p) {
		return c, io.EOF
	}
	return c, nil
}

func (f *file) Close() error {
	f.m.mu.Lock()
	defer f.m.mu.Unlock()
	f.m.open--
	return nil
}

type writer struct {
	m      *Memory
	name   string
	data   []byte
	mtime  int64
	expect *drives.Expect
}

func (m *Memory) Create(_ context.Context, name string, size, mtime int64, expect *drives.Expect) (drives.Writer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.find(parent(name)); err != nil {
		return nil, err
	}
	if size > 1<<30 {
		return nil, fail(drives.CodeNoSpace, "There isn't enough space.")
	}
	w := &writer{m, name, make([]byte, size), mtime, expect}
	if err := w.check(); err != nil {
		return nil, err
	}
	m.open++
	return w, nil
}

func (w *writer) check() error {
	var now *drives.Entry
	if n := w.m.files[w.name]; n != nil {
		e := entry(w.name, n)
		now = &e
	}
	if !w.expect.Met(now) {
		return fail(drives.CodeChanged, "The file was changed.")
	}
	return nil
}

func (w *writer) WriteAt(p []byte, off int64) (int, error) {
	if w.m.OnWrite != nil {
		if err := w.m.OnWrite(w.name, off, len(p)); err != nil {
			return 0, err
		}
	}
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	if w.m.closed {
		return 0, io.ErrClosedPipe
	}
	return copy(w.data[off:], p), nil
}

func (w *writer) Commit(ctx context.Context) (drives.Entry, error) {
	if w.m.OnCommit != nil {
		if err := w.m.OnCommit(w.name); err != nil {
			return drives.Entry{}, err
		}
	}
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	w.m.open--
	if w.m.closed {
		return drives.Entry{}, io.ErrClosedPipe
	}
	if err := ctx.Err(); err != nil {
		return drives.Entry{}, err
	}
	if err := w.check(); err != nil {
		return drives.Entry{}, err
	}
	if w.mtime == 0 {
		w.mtime = time.Now().UnixNano()
	}
	n := &node{data: w.data, mtime: w.mtime}
	w.m.files[w.name] = n
	return entry(w.name, n), nil
}

func (w *writer) Abort() error {
	w.m.mu.Lock()
	w.m.open--
	w.m.mu.Unlock()
	if w.m.OnAbort != nil {
		return w.m.OnAbort(w.name)
	}
	return nil
}

func (m *Memory) SetTime(_ context.Context, name string, mtime int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, err := m.find(name)
	if err == nil {
		n.mtime = mtime
	}
	return err
}

func (m *Memory) Mkdir(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.find(parent(name)); err != nil {
		return err
	}
	if m.files[name] != nil {
		return fail(drives.CodeExists, "It is there already.")
	}
	m.files[name] = &node{dir: true}
	return nil
}

func (m *Memory) Remove(_ context.Context, name string, dir bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, err := m.find(name)
	switch {
	case err != nil:
		return err
	case n.dir && !dir:
		return fail(drives.CodeIsDir, "It is a folder.")
	case !n.dir && dir:
		return fail(drives.CodeNotDir, "It isn't a folder.")
	}
	for other := range m.files {
		if strings.HasPrefix(other, name+"/") {
			return fail(drives.CodeNotEmpty, "The folder isn't empty.")
		}
	}
	delete(m.files, name)
	return nil
}

func (m *Memory) Rename(_ context.Context, from, to string, replace bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.find(from); err != nil {
		return err
	}
	if m.files[to] != nil && !replace {
		return fail(drives.CodeExists, "It is there already.")
	}
	for name, n := range m.files {
		if name == from || strings.HasPrefix(name, from+"/") {
			delete(m.files, name)
			m.files[to+name[len(from):]] = n
		}
	}
	return nil
}

func (m *Memory) Space(context.Context) (total, free int64, err error) { return 1 << 40, 1 << 39, nil }

func (m *Memory) CaseSensitive() bool { return true }

func (m *Memory) Encrypted() bool { return true }

func (m *Memory) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return nil
}
