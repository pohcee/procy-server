package remotesession

import "unicode/utf8"

// ring keeps the last bytes of a session's output. Positions are absolute: the first byte a session
// ever printed is at 0. It grows as needed, up to max. It isn't safe for concurrent use.
type ring struct {
	buf        []byte
	max        int
	start, end int64 // the oldest byte kept, and the next one to be written
}

func newRing(maxBytes int) *ring { return &ring{max: maxBytes} }

// write adds p, dropping the oldest bytes if there is no room.
func (r *ring) write(p []byte) {
	if skip := len(p) - r.max; skip > 0 {
		r.end += int64(skip)
		r.start = r.end
		p = p[skip:]
	}
	r.grow(int(r.end-r.start) + len(p))
	for len(p) > 0 {
		n := copy(r.buf[r.end%int64(len(r.buf)):], p)
		r.end += int64(n)
		p = p[n:]
	}
	r.start = max(r.start, r.end-int64(len(r.buf)))
}

func (r *ring) grow(need int) {
	if need <= len(r.buf) || len(r.buf) == r.max {
		return
	}
	bigger := make([]byte, min(r.max, max(need, 2*len(r.buf), 4096)))
	for off := r.start; off < r.end; {
		// Bounded by the part up to the end of either buffer.
		to := bigger[off%int64(len(bigger)):]
		to = to[:min(int64(len(to)), r.end-off)]
		off += int64(r.read(to, off))
	}
	r.buf = bigger
}

// read copies what is kept from position off on, which must be within start and end.
func (r *ring) read(p []byte, off int64) int {
	total := 0
	for len(p) > 0 && off < r.end {
		from := r.buf[off%int64(len(r.buf)):]
		from = from[:min(int64(len(from)), r.end-off)]
		n := copy(p, from)
		p, off, total = p[n:], off+int64(n), total+n
	}
	return total
}

// resumeAt says where to continue for a browser that has received that many bytes. truncated means
// that bytes before that position are lost; it then doesn't start within a UTF-8 character.
func (r *ring) resumeAt(received int64) (off int64, truncated bool) {
	if received > r.end {
		return r.end, true // nothing it may have is ours
	}
	if received >= r.start {
		return received, false
	}
	off = r.start
	var b [1]byte
	for range utf8.UTFMax - 1 {
		if r.read(b[:], off) == 0 || utf8.RuneStart(b[0]) {
			break
		}
		off++
	}
	return off, true
}

// drop forgets what was kept. Positions go on from where they are.
func (r *ring) drop() {
	r.buf, r.start = nil, r.end
}
