package recordings

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/share/tenant"
)

// Timing of a recorder.
const (
	// FlushAfter is the longest that output waits in memory before it is stored: what a server that stops without
	// closing its recordings loses at most.
	FlushAfter = 5 * time.Second
	// TouchEvery is how often a recording without output says that it is still alive.
	TouchEvery = time.Minute
	// StaleAfter is when a recording that says nothing is taken to have lost its server.
	StaleAfter = 3 * time.Minute
	// writeTimeout is the longest that storing one chunk may take before the recording counts as failed.
	writeTimeout = 30 * time.Second
	// closeTimeout bounds Close, which a stopping server waits for.
	closeTimeout = 4 * time.Second
	tick         = time.Second
	// ResizeEvery is the least time between two sizes recorded with output between them; the last size is always
	// recorded, at most this late. A page that resizes all the time can't make a replay crawl.
	ResizeEvery = time.Second
)

// Recorder records one session. Its methods may be called from several goroutines; Output and Resize keep the order
// of their calls.
//
// It holds at most one block of events that fills, one chunk of compressed blocks that fills, and one chunk that is
// being stored: when storing is slower than the output, Output waits, which holds up the session's output as a slow
// browser does.
type Recorder struct {
	s        *Service
	ctx      context.Context // the tenant; outlives the session's own contexts
	tid      tenant.ID
	rec      Recording
	key      []byte
	start    time.Time
	stop     chan struct{}
	loopDone chan struct{}
	failed   chan struct{}

	mu          sync.Mutex
	buf         []byte    // the block that fills
	bufSince    time.Time // when buf got its first event
	bufAt       int64     // the time of that event, since the start
	bufOutput   int
	bufEvents   int
	blocks      []byte // the chunk that fills: compressed blocks
	chunkSince  time.Time
	chunkAt     int64
	chunkRaw    int
	chunkOutput int
	chunkEvents int
	lastResize  int // where the last event of buf starts if it is a size, -1 if not
	cols, rows  int // the last size recorded
	resizedAt   time.Time
	// pendingCols, pendingRows: a size that came too soon after the last one, recorded later; 0 if none
	pendingCols, pendingRows int
	output                   int64
	seq                      int
	writing                  chan struct{} // closed when the chunk under way is stored; nil if none
	stored                   time.Time     // the last chunk or touch
	closed                   bool
	closeOnce                sync.Once
	// metered counts the time recorded until it stops: it fails or is closed
	metered *metering.Span

	// What is stored, for the seal: written by the chunk under way, read after it (see waitLocked).
	chain        []byte
	storedChunks int
	storedOutput int64
	storedBytes  int64

	failMu sync.Mutex
	err    error
	state  string // StateFailed or StateTruncated after a failure
}

func (r *Recorder) now() time.Time { return r.s.o.Now() }

// ms returns the time since the start in milliseconds.
func (r *Recorder) ms() int64 { return r.now().Sub(r.start).Milliseconds() }

// ID is the recording's.
func (r *Recorder) ID() string { return r.rec.ID }

// Required is true if the session may not go on without its recording.
func (r *Recorder) Required() bool { return r.rec.Required }

// Failed is closed when the recording has failed; Err says why.
func (r *Recorder) Failed() <-chan struct{} { return r.failed }

// Err returns why the recording failed, nil if it didn't.
func (r *Recorder) Err() error {
	r.failMu.Lock()
	defer r.failMu.Unlock()
	return r.err
}

func (r *Recorder) fail(err error) {
	state := StateFailed
	if errors.Is(err, ErrSessionFull) || errors.Is(err, ErrOrganizationFull) {
		state = StateTruncated
	}
	r.failMu.Lock()
	defer r.failMu.Unlock()
	if r.err != nil {
		return
	}
	r.err, r.state = err, state
	r.metered.End()
	close(r.failed)
	if state == StateFailed {
		r.s.log.Errorf("recording %s: %v", r.rec.ID, err)
	}
}

// Output records output of the session. It returns an error once the recording has failed or is closed. Output past
// the limit on a session's output is not recorded: the recording is truncated there.
func (r *Recorder) Output(p []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.usable(); err != nil {
		return err
	}
	full := false
	if limit := r.s.o.Limits.SessionOutput; limit > 0 && r.output+int64(len(p)) > limit {
		p, full = p[:max(limit-r.output, 0)], true
	}
	r.output += int64(len(p))
	r.pendingLocked(false)
	t := r.ms()
	for len(p) > 0 {
		room := BlockBytes - maxEvent - len(r.buf)
		if room <= 0 {
			r.closeBlockLocked()
			if err := r.Err(); err != nil {
				return err
			}
			continue
		}
		n := min(room, len(p))
		r.add(t, func(b []byte) []byte { return appendOutput(b, t, p[:n]) })
		r.lastResize = -1
		r.bufOutput += n
		p = p[n:]
	}
	if len(r.buf) >= BlockBytes-maxEvent || r.bufEvents >= blockEvents {
		r.closeBlockLocked()
	}
	if full {
		r.flushLocked()
		r.waitLocked()
		r.fail(ErrSessionFull)
	}
	return r.Err()
}

// Resize records a new terminal size. Sizes with no output between them make one event: the last.
func (r *Recorder) Resize(cols, rows int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.usable(); err != nil {
		return err
	}
	r.pendingCols, r.pendingRows = 0, 0
	if cols == r.cols && rows == r.rows {
		return nil
	}
	if r.lastResize < 0 && !r.resizedAt.IsZero() && r.now().Sub(r.resizedAt) < ResizeEvery {
		r.pendingCols, r.pendingRows = cols, rows // recorded by the next output, tick or Close after ResizeEvery
		return nil
	}
	r.recordSizeLocked(cols, rows)
	return r.Err()
}

// pendingLocked records the size that waits, once ResizeEvery has gone by since the last one (or now, with all). r.mu
// is held.
func (r *Recorder) pendingLocked(all bool) {
	if r.pendingCols == 0 || (!all && r.now().Sub(r.resizedAt) < ResizeEvery) {
		return
	}
	cols, rows := r.pendingCols, r.pendingRows
	r.pendingCols, r.pendingRows = 0, 0
	r.recordSizeLocked(cols, rows)
}

// recordSizeLocked adds a size event, in place of a size with no output after it. r.mu is held.
func (r *Recorder) recordSizeLocked(cols, rows int) {
	r.cols, r.rows = cols, rows
	r.resizedAt = r.now()
	if r.lastResize >= 0 {
		r.buf = r.buf[:r.lastResize]
		r.bufEvents--
	}
	if len(r.buf) > BlockBytes-maxEvent || r.bufEvents >= blockEvents {
		r.closeBlockLocked()
	}
	t := r.ms()
	r.lastResize = len(r.buf)
	r.add(t, func(b []byte) []byte { return appendResize(b, t, cols, rows) })
}

// usable is nil if events may be added. r.mu is held.
func (r *Recorder) usable() error {
	if err := r.Err(); err != nil {
		return err
	}
	if r.closed {
		return ErrEnded
	}
	return nil
}

// add appends an event to the block that fills. r.mu is held.
func (r *Recorder) add(t int64, event func([]byte) []byte) {
	if len(r.buf) == 0 {
		r.bufSince, r.bufAt = r.now(), t
		if r.buf == nil {
			r.buf = make([]byte, 0, 4<<10)
		}
	}
	r.buf = event(r.buf)
	r.bufEvents++
}

// closeBlockLocked compresses the block that fills into the chunk that fills. It stores that chunk first if the block
// wouldn't fit, and after if the next block might not. r.mu is held.
func (r *Recorder) closeBlockLocked() {
	if len(r.buf) == 0 || r.Err() != nil {
		return
	}
	block, err := appendBlock(nil, r.buf)
	if err != nil {
		r.fail(err)
		return
	}
	if len(r.blocks) > 0 && len(r.blocks)+len(block) > ChunkBytes {
		r.writeChunkLocked()
	}
	if len(r.blocks) == 0 {
		r.chunkSince, r.chunkAt = r.bufSince, r.bufAt
	}
	r.blocks = append(r.blocks, block...)
	r.chunkRaw += len(r.buf)
	r.chunkOutput += r.bufOutput
	r.chunkEvents += r.bufEvents
	r.buf, r.bufOutput, r.bufEvents, r.lastResize = r.buf[:0], 0, 0, -1
	if r.chunkRaw > MaxChunkOutput-BlockBytes || r.chunkEvents > MaxChunkEvents-blockEvents {
		r.writeChunkLocked()
	}
}

// flushLocked stores all that waits, after the chunk under way. r.mu is held.
func (r *Recorder) flushLocked() {
	r.closeBlockLocked()
	r.writeChunkLocked()
}

// since is when the oldest event that waits was added, zero if none waits. r.mu is held.
func (r *Recorder) since() time.Time {
	switch {
	case len(r.blocks) > 0:
		return r.chunkSince
	case len(r.buf) > 0:
		return r.bufSince
	}
	return time.Time{}
}

// writeChunkLocked stores the chunk that fills, after the one before is stored. r.mu is held.
func (r *Recorder) writeChunkLocked() {
	r.waitLocked()
	if len(r.blocks) == 0 || r.Err() != nil {
		return
	}
	blocks, output, seq, at := r.blocks, r.chunkOutput, r.seq, r.chunkAt
	r.blocks, r.chunkOutput, r.chunkRaw, r.chunkEvents = nil, 0, 0, 0
	r.seq++
	r.stored = r.now()
	done := make(chan struct{})
	r.writing = done
	go func() {
		defer close(done)
		if err := r.write(seq, at, output, blocks); err != nil {
			r.fail(err)
		}
	}()
}

// idleLocked is true if no chunk is under way. r.mu is held.
func (r *Recorder) idleLocked() bool {
	if r.writing == nil {
		return true
	}
	select {
	case <-r.writing:
		r.writing = nil
		return true
	default:
		return false
	}
}

// waitLocked waits until the chunk under way is stored. r.mu is held.
func (r *Recorder) waitLocked() {
	if r.writing != nil {
		<-r.writing
		r.writing = nil
	}
}

func (r *Recorder) write(seq int, at int64, output int, blocks []byte) error {
	sealed, err := seal(r.key, r.tid, r.rec.ID, seq, blocks)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.ctx, writeTimeout)
	defer cancel()
	err = r.s.store.Append(ctx, r.rec.ID, Chunk{Seq: seq, AtMs: at, OutputBytes: output, Data: sealed}, r.s.o.Limits)
	if err != nil {
		return err
	}
	r.chain = chainNext(r.chain, seq, sealed[len(sealed)-TagBytes:])
	r.storedChunks++
	r.storedOutput += int64(output)
	r.storedBytes += int64(len(sealed)) + ChunkOverhead
	return nil
}

// loop stores what waits too long, and says that the recording is alive.
func (r *Recorder) loop() {
	defer close(r.loopDone)
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-r.stop:
			return
		}
		r.mu.Lock()
		if r.Err() == nil {
			r.pendingLocked(false)
		}
		now := r.now()
		since := r.since()
		switch {
		case r.Err() != nil:
			r.mu.Unlock()
			return
		case !since.IsZero() && now.Sub(since) >= FlushAfter:
			r.flushLocked()
		case r.idleLocked() && now.Sub(r.stored) >= TouchEvery:
			r.stored = now
			ctx, cancel := context.WithTimeout(r.ctx, writeTimeout)
			err := r.s.store.Touch(ctx, r.rec.ID)
			cancel()
			if err != nil {
				r.fail(err)
			}
		}
		r.mu.Unlock()
	}
}

// Close stores what is left, and ends and seals the recording; reason is why its session ended. It returns within a
// few seconds, also if the database doesn't answer: the recording is then found interrupted later, without a seal.
func (r *Recorder) Close(reason string) {
	r.closeOnce.Do(func() {
		r.metered.End()
		close(r.stop)
		ctx, cancel := context.WithTimeout(r.ctx, closeTimeout)
		defer cancel()
		flushed := make(chan struct{})
		go func() {
			defer close(flushed)
			<-r.loopDone
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.Err() == nil {
				r.pendingLocked(true)
			}
			r.closed = true
			r.flushLocked()
			r.waitLocked()
		}()
		select {
		case <-flushed:
		case <-ctx.Done():
			r.s.log.Errorf("recording %s: the last output was not stored in time", r.rec.ID)
			return
		}
		rec := r.rec
		rec.State = StateComplete
		r.failMu.Lock()
		if r.err != nil {
			rec.State = r.state
		}
		r.failMu.Unlock()
		ended := r.now().UTC().Truncate(time.Millisecond)
		rec.EndReason, rec.EndedAt, rec.DurationMs = reason, &ended, ended.Sub(r.start).Milliseconds()
		rec.Chunks, rec.OutputBytes, rec.StoredBytes = r.storedChunks, r.storedOutput, r.storedBytes
		sealed, err := sealRecording(r.key, r.tid, rec, r.chain)
		if err != nil {
			r.s.log.Errorf("recording %s: sealing it: %v", r.rec.ID, err)
		}
		if err := r.s.store.Finish(ctx, r.rec.ID, rec.State, reason, ended, rec.DurationMs, sealed); err != nil {
			r.s.log.Errorf("recording %s: ending it: %v", r.rec.ID, err)
		}
	})
}
