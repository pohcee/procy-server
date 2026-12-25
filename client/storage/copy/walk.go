package copy

import (
	"context"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/pohcee/procy-server/client/storage/copy/source"
)

// localItem is a file or folder on the device, as the walk found it. Folders have a trailing slash in Path.
type localItem struct {
	Path  string
	Dir   bool
	Size  int64
	MTime time.Time
	// Empty: a folder with nothing in it that is copied.
	Empty bool
	// Unknown: this path (and, for a folder, everything in it) is left alone in this run: it was changed in the last
	// seconds, or it can't be read, or its name can't be a bucket name. Err says why, for the copy's errors (nil for
	// files that are only too new).
	Unknown bool
	Err     error
}

// skipper decides which paths a copy leaves out, on both sides.
type skipper struct{ patterns []string }

// skipped reports whether p (a slash path, folders with a trailing slash) or a folder it is in is left out: a pattern
// matches the name of one of its parts, or the path of one of them (without the trailing slash).
func (s skipper) skipped(p string) bool {
	p = strings.TrimSuffix(p, "/")
	for i := 0; ; {
		j := strings.IndexByte(p[i:], '/')
		end := len(p)
		if j >= 0 {
			end = i + j
		}
		name, prefix := p[i:end], p[:end]
		if source.IsTemp(name) {
			return true
		}
		for _, pat := range s.patterns {
			if ok, _ := path.Match(pat, name); ok {
				return true
			}
			if strings.Contains(pat, "/") {
				if ok, _ := path.Match(pat, prefix); ok {
					return true
				}
			}
		}
		if j < 0 {
			return false
		}
		i = end + 1
	}
}

// walker lists the device folder depth first, in the byte order of the paths (the order of bucket listings and of the
// index). Memory is the listings of the folders on the way down, not the whole tree.
type walker struct {
	ctx     context.Context
	fsys    source.FS
	skip    skipper
	since   time.Time // files modified after this are Unknown (still being written)
	windows bool
	prefixN int // length of the object prefix, for the name length check
	stack   []frame
	started bool
	err     error // fatal: the root can't be listed
}

type frame struct {
	dir     string // "" or "a/b/"
	entries []source.Entry
	i       int
}

// key orders entries so that the full paths come out in byte order: a folder "a" sorts as "a/".
func key(e source.Entry) string {
	if e.Kind == source.Dir {
		return e.Name + "/"
	}
	return e.Name
}

func (w *walker) list(dir string) ([]source.Entry, error) {
	entries, err := w.fsys.ReadDir(w.ctx, strings.TrimSuffix(dir, "/"))
	if err != nil {
		return nil, err
	}
	kept := entries[:0]
	for _, e := range entries {
		if e.Kind != source.File && e.Kind != source.Dir {
			continue // links and devices are never copied
		}
		if w.skip.skipped(dir + key(e)) {
			continue
		}
		kept = append(kept, e)
	}
	slices.SortFunc(kept, func(a, b source.Entry) int { return strings.Compare(key(a), key(b)) })
	return kept, nil
}

// next returns the next item, or false at the end (check w.err).
func (w *walker) next() (localItem, bool) {
	if !w.started {
		w.started = true
		entries, err := w.list("")
		if err != nil {
			w.err = err
			return localItem{}, false
		}
		w.stack = append(w.stack, frame{entries: entries})
	}
	for len(w.stack) > 0 {
		if w.ctx.Err() != nil {
			w.err = w.ctx.Err()
			return localItem{}, false
		}
		top := &w.stack[len(w.stack)-1]
		if top.i == len(top.entries) {
			w.stack = w.stack[:len(w.stack)-1]
			continue
		}
		e := top.entries[top.i]
		top.i++
		p := top.dir + key(e)
		item := localItem{Path: p, Dir: e.Kind == source.Dir, Size: e.Size, MTime: e.MTime}
		if err := checkObjectPath(p, w.prefixN); err != nil {
			item.Unknown, item.Err = true, err
			return item, true
		}
		if !item.Dir {
			if e.MTime.After(w.since) {
				item.Unknown = true
			}
			return item, true
		}
		children, err := w.list(p)
		if err != nil {
			item.Unknown, item.Err = true, err
			return item, true
		}
		item.Empty = len(children) == 0
		w.stack = append(w.stack, frame{dir: p, entries: children})
		return item, true
	}
	return localItem{}, false
}
