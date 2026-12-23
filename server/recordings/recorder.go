package recordings

import (
	"context"
	"errors"
	"sync"
	"time"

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
)

// Recorder records one session. Its methods may be called from several goroutines; Output and Resize keep the order
// of their calls.
//
// It holds at most one chunk that fills and one that is being stored: when storing is slower than the output, Output
// waits, which holds up the session's output as a slow browser does.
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

	mu        sync.Mutex
	buf       []byte
	bufSince  time.Time // when buf got its first event
	bufAt     int64     // the time of that event, since the start
	bufOutput int
	seq       int
	writing   chan struct{} // closed when the chunk under way is stored; nil if none
	stored    time.Time     // the last chunk or touch
	closed    bool
	closeOnce sync.Once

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
	close(r.failed)
	if state == StateFailed {
		r.s.log.Errorf("recording %s: %v", r.rec.ID, err)
	}
}

// Output records output of the session. It returns an error once the recording has failed or is closed.
func (r *Recorder) Output(p []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.usable(); err != nil {
		return err
	}
	t := r.ms()
	for len(p) > 0 {
		room := ChunkBytes - maxEvent - len(r.buf)
		if room <= 0 {
			r.flushLocked()
			if err := r.Err(); err != nil {
				return err
			}
			continue
		}
		n := min(room, len(p))
		r.add(t, func(b []byte) []byte { return appendOutput(b, t, p[:n]) })
		r.bufOutput += n
		p = p[n:]
	}
	if len(r.buf) >= ChunkBytes-maxEvent {
		r.flushLocked()
	}
	return r.Err()
}

// Resize records a new terminal size.
func (r *Recorder) Resize(cols, rows int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.usable(); err != nil {
		return err
	}
	if len(r.buf) > ChunkBytes-maxEvent {
		r.flushLocked()
	}
	t := r.ms()
	r.add(t, func(b []byte) []byte { return appendResize(b, t, cols, rows) })
	return r.Err()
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

// add appends an event to the chunk that fills. r.mu is held.
func (r *Recorder) add(t int64, event func([]byte) []byte) {
	if len(r.buf) == 0 {
		r.bufSince, r.bufAt = r.now(), t
		if r.buf == nil {
			r.buf = make([]byte, 0, 4<<10)
		}
	}
	r.buf = event(r.buf)
}

// flushLocked stores the chunk that fills, after the one before is stored. r.mu is held.
func (r *Recorder) flushLocked() {
	r.waitLocked()
	if len(r.buf) == 0 || r.Err() != nil {
		return
	}
	events, output, seq, at := r.buf, r.bufOutput, r.seq, r.bufAt
	r.buf, r.bufOutput = nil, 0
	r.seq++
	r.stored = r.now()
	done := make(chan struct{})
	r.writing = done
	go func() {
		defer close(done)
		if err := r.write(seq, at, output, events); err != nil {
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

func (r *Recorder) write(seq int, at int64, output int, events []byte) error {
	sealed, err := seal(r.key, r.tid, r.rec.ID, seq, events)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.ctx, writeTimeout)
	defer cancel()
	return r.s.store.Append(ctx, r.rec.ID, Chunk{Seq: seq, AtMs: at, OutputBytes: output, Data: sealed}, r.s.o.Limits, r.now())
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
		now := r.now()
		switch {
		case r.Err() != nil:
			r.mu.Unlock()
			return
		case len(r.buf) > 0 && now.Sub(r.bufSince) >= FlushAfter:
			r.flushLocked()
		case r.idleLocked() && now.Sub(r.stored) >= TouchEvery:
			r.stored = now
			ctx, cancel := context.WithTimeout(r.ctx, writeTimeout)
			err := r.s.store.Touch(ctx, r.rec.ID, now)
			cancel()
			if err != nil {
				r.fail(err)
			}
		}
		r.mu.Unlock()
	}
}

// Close stores what is left and ends the recording; reason is why its session ended. It returns within a few seconds,
// also if the database doesn't answer: the recording is then found interrupted later.
func (r *Recorder) Close(reason string) {
	r.closeOnce.Do(func() {
		close(r.stop)
		ctx, cancel := context.WithTimeout(r.ctx, closeTimeout)
		defer cancel()
		flushed := make(chan struct{})
		go func() {
			defer close(flushed)
			<-r.loopDone
			r.mu.Lock()
			defer r.mu.Unlock()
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
		state := StateComplete
		r.failMu.Lock()
		if r.err != nil {
			state = r.state
		}
		r.failMu.Unlock()
		ended := r.now()
		if err := r.s.store.Finish(ctx, r.rec.ID, state, reason, ended, ended.Sub(r.start).Milliseconds()); err != nil {
			r.s.log.Errorf("recording %s: ending it: %v", r.rec.ID, err)
		}
	})
}
