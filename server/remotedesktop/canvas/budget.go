package canvas

import "sync/atomic"

// Budget is the memory that the recorders of a process share. Each takes what its desktop needs at most before it
// starts (DesktopMemory), and more if the desktop grows; a desktop that doesn't fit isn't recorded.
type Budget struct {
	limit int64
	used  atomic.Int64
}

// NewBudget returns a budget of limit bytes.
func NewBudget(limit int64) *Budget { return &Budget{limit: limit} }

// Take takes n bytes if they fit.
func (b *Budget) Take(n int64) bool {
	for {
		used := b.used.Load()
		if used+n > b.limit {
			return false
		}
		if b.used.CompareAndSwap(used, used+n) {
			return true
		}
	}
}

// Give gives back n bytes.
func (b *Budget) Give(n int64) { b.used.Add(-n) }

// Used is how much is taken.
func (b *Budget) Used() int64 { return b.used.Load() }

// Limit is how much may be taken.
func (b *Budget) Limit() int64 { return b.limit }

// DesktopMemory is the most that following and encoding a desktop of width×height takes, besides the queue
// (FollowerOptions.MaxQueued, twice) and what the frames are written to: the screen and guacd's copy of the last frame,
// the decoding of an image as large as the screen (a lossless WebP takes the most), the pointer, and of the encoder
// the picture last written, the screen made of several layers, and a whole picture encoded.
func DesktopMemory(width, height int) int64 {
	return screenBytes(width, height)*(2+4+3) + pointerMemory
}

// screenBytes is what one layer of the size of the screen takes.
func screenBytes(width, height int) int64 {
	return int64(roundCanvas(max(width, 0))) * int64(roundCanvas(max(height, 0))) * 4
}

// pointerMemory is the pointer at its largest, and its copy.
const pointerMemory = 2 * 512 * 512 * 4
