package canvas

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pohcee/procy-server/server/contain"
)

// How a follower is meant to be hooked up (remotesession.session.output calls Recorder.Output with each instruction
// for the browser, in order, before the browser gets it):
//
//   - Output copies the instruction into a queue and returns: the live desktop waits for no drawing or encoding.
//     Another goroutine draws the queue on a canvas in order, and writes frames from it.
//   - The queue is bounded (MaxQueued). When it is full, Output waits, which holds up the desktop as a slow browser
//     does, and as the terminal recorder does when storing is slow. Write is called on the follower's goroutine:
//     a slow store fills the queue in the same way.
//   - A failure (drawing that can't be followed, a limit, Write's error, a panic) closes Failed and makes every
//     later Output return the error. For a required recording, session.output then shows nothing more; what was
//     shown before is at most the queue and one frame interval, which a recording of pictures once a second may miss
//     anyway.
//   - The person's own pointer movements reach guacd from the browser and are not in the output: the session's
//     input path calls MovePointer, which never waits.
//   - A desktop that connects again (a resumed websocket, a new link) calls Reset before the new link's output; the
//     recording goes on.

// FollowerOptions configure a follower.
type FollowerOptions struct {
	Limits  Limits
	Encoder EncoderOptions
	// Every is the least time between two frames: 1 s if 0, at least 500 ms.
	Every time.Duration
	// MaxQueued is how many bytes of output may wait to be drawn before Output waits: 8 MiB if 0.
	MaxQueued int
	// Write stores the recording: the header first, then events, in order. It is called on the follower's goroutine,
	// never concurrently, and may wait. An error ends the follower. b is valid only during the call. Each call after
	// the header holds the events of one frame, all of the same time.
	Write func(b []byte) error
	// Gate, if not nil, is held while drawing and encoding, never while Write waits: followers that share one with a
	// capacity of n use at most n cores together, so that live desktops and other requests keep the rest.
	Gate chan struct{}
}

// Follower records a desktop's output off the output path.
type Follower struct {
	o     FollowerOptions
	start time.Time
	now   func() time.Time
	wake  chan struct{}
	over  chan struct{} // closed when the goroutine has ended
	fail  chan struct{} // closed on failure

	mu        sync.Mutex
	space     *sync.Cond // signaled when the queue was taken
	queue     []byte     // records: kind byte, nanoseconds since start (8 bytes), length (4 bytes), instruction
	spare     []byte
	queued    int
	maxQueued int
	closing   bool
	err       error

	pointerX, pointerY atomic.Int64
	pointerMoves       atomic.Int64
	every              atomic.Int64 // nanoseconds, see SetEvery
	holds              bool         // the gate, on the follower's goroutine

	stats struct {
		busy, waited     atomic.Int64 // nanoseconds: drawing and encoding; Output waiting for room
		encoding         atomic.Int64 // nanoseconds: of busy, writing frames
		frames, written  atomic.Int64
		instructions     atomic.Int64
		memory, maxQueue atomic.Int64
	}
}

const (
	recordOutput = 1
	recordReset  = 2
	recordHead   = 13
	// syncGrace is how long a frame may wait for guacd to end the frame it is in.
	syncGrace = time.Second
)

// Follow starts a follower.
func Follow(o FollowerOptions) *Follower {
	return follow(o, time.Now)
}

func follow(o FollowerOptions, now func() time.Time) *Follower {
	if o.Every <= 0 {
		o.Every = time.Second
	}
	o.Every = max(o.Every, 500*time.Millisecond)
	if o.MaxQueued <= 0 {
		o.MaxQueued = 8 << 20
	}
	f := &Follower{o: o, start: now(), now: now, wake: make(chan struct{}, 1), over: make(chan struct{}),
		fail: make(chan struct{})}
	f.every.Store(int64(o.Every))
	f.space = sync.NewCond(&f.mu)
	go f.run()
	return f
}

// Output queues an instruction, or several, as guacd sent them. It waits while the queue is full.
func (f *Follower) Output(p []byte) error {
	return f.put(recordOutput, p)
}

// Reset starts the canvas anew, after what came before: a new connection to guacd starts with an empty screen.
func (f *Follower) Reset() error {
	return f.put(recordReset, nil)
}

func (f *Follower) put(kind byte, p []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.queued > 0 && f.queued+len(p) > f.o.MaxQueued {
		waiting := time.Now()
		for f.err == nil && !f.closing && f.queued > 0 && f.queued+len(p) > f.o.MaxQueued {
			f.space.Wait()
		}
		f.stats.waited.Add(int64(time.Since(waiting)))
	}
	switch {
	case f.err != nil:
		return f.err
	case f.closing:
		return errors.New("the recording has ended")
	}
	at := f.now().Sub(f.start)
	f.queue = append(f.queue, kind)
	f.queue = binary.LittleEndian.AppendUint64(f.queue, uint64(at))     //nolint:gosec // G115: not negative
	f.queue = binary.LittleEndian.AppendUint32(f.queue, uint32(len(p))) //nolint:gosec // G115: instructions are small
	f.queue = append(f.queue, p...)
	f.queued += len(p) + recordHead
	if f.queued > f.maxQueued {
		f.maxQueued = f.queued
		f.stats.maxQueue.Store(int64(f.queued))
	}
	f.signal()
	return nil
}

func (f *Follower) signal() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// MovePointer sets where the pointer is: the person's own movements, which guacd doesn't send back. It never waits.
func (f *Follower) MovePointer(x, y int) {
	f.pointerX.Store(int64(x))
	f.pointerY.Store(int64(y))
	f.pointerMoves.Add(1)
	f.signal()
}

// SetEvery changes the least time between two frames, from the next frame on (at least 500 ms).
func (f *Follower) SetEvery(every time.Duration) {
	f.every.Store(int64(max(every, 500*time.Millisecond)))
	f.signal()
}

// Every is the least time between two frames now.
func (f *Follower) Every() time.Duration { return time.Duration(f.every.Load()) }

// Failed is closed when the recording has failed; Err says why.
func (f *Follower) Failed() <-chan struct{} { return f.fail }

// Err is why the recording failed, nil if it didn't.
func (f *Follower) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

// Close draws what is queued, writes the last frame and ends. It returns the follower's error.
func (f *Follower) Close() error {
	f.mu.Lock()
	f.closing = true
	f.space.Broadcast()
	f.mu.Unlock()
	f.signal()
	<-f.over
	return f.Err()
}

func (f *Follower) failed(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err == nil {
		f.err = err
		close(f.fail)
	}
	f.space.Broadcast()
}

// Stats are what a follower has done, for measuring.
type Stats struct {
	Busy         time.Duration // drawing and encoding
	Encoding     time.Duration // of Busy, writing frames
	Waited       time.Duration // Output waiting for room in the queue
	Frames       int64
	Written      int64 // bytes of the recording
	Instructions int64
	Memory       int64 // the most that the canvas has held, and what the encoder holds
	MaxQueued    int64 // the most bytes queued at once
}

// Stats returns what the follower has done so far.
func (f *Follower) Stats() Stats {
	return Stats{
		Busy:         time.Duration(f.stats.busy.Load()),
		Encoding:     time.Duration(f.stats.encoding.Load()),
		Waited:       time.Duration(f.stats.waited.Load()),
		Frames:       f.stats.frames.Load(),
		Written:      f.stats.written.Load(),
		Instructions: f.stats.instructions.Load(),
		Memory:       f.stats.memory.Load(),
		MaxQueued:    f.stats.maxQueue.Load(),
	}
}

func (f *Follower) run() {
	defer close(f.over)
	fr := newFrames(f.o)
	p := contain.Do(func() { f.loop(fr) })
	if f.holds { // a panic while drawing
		f.leave()
	}
	if p != nil {
		f.failed(fmt.Errorf("%w: %s", ErrInvalid, p))
	}
}

func (f *Follower) loop(fr *frames) {
	if err := f.writeHeader(); err != nil {
		f.failed(err)
		return
	}
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	moves := int64(0)
	for {
		f.mu.Lock()
		batch, closing := f.queue, f.closing
		f.queue, f.spare, f.queued = f.spare[:0], nil, 0
		f.space.Broadcast()
		f.mu.Unlock()

		f.enter()
		began := time.Now()
		fr.every = f.Every()
		err := f.apply(fr, batch)
		if m := f.pointerMoves.Load(); m != moves && err == nil {
			moves = m
			fr.c.MovePointer(int(f.pointerX.Load()), int(f.pointerY.Load()))
			fr.dirty = true
		}
		if err == nil {
			err = f.flush(fr.tick(f.now().Sub(f.start), closing))
		}
		f.stats.busy.Add(int64(time.Since(began)))
		f.leave()
		f.stats.frames.Store(fr.count)
		f.stats.encoding.Store(int64(fr.encoding))
		f.stats.memory.Store(fr.c.PeakMemory() + fr.e.Memory())
		f.mu.Lock()
		f.spare = batch[:0]
		f.mu.Unlock()
		if err != nil {
			f.failed(err)
			return
		}
		if closing {
			return
		}
		if wait, ok := fr.wait(f.now().Sub(f.start)); ok {
			timer.Reset(wait)
		} else {
			timer.Stop()
		}
		select {
		case <-f.wake:
		case <-timer.C:
		}
	}
}

// apply draws a batch of the queue, writing frames that fall due between its instructions.
func (f *Follower) apply(fr *frames, batch []byte) error {
	for len(batch) > 0 {
		kind := batch[0]
		at := time.Duration(binary.LittleEndian.Uint64(batch[1:])) //nolint:gosec // G115: written by put
		n := int(binary.LittleEndian.Uint32(batch[9:]))
		data := batch[recordHead : recordHead+n]
		batch = batch[recordHead+n:]
		if err := f.flush(fr.before(at)); err != nil {
			return err
		}
		if kind == recordReset {
			fr.c.Reset()
			fr.dirty = true
			continue
		}
		f.stats.instructions.Add(1)
		if err := fr.apply(at, data); err != nil {
			return err
		}
	}
	return nil
}

func (f *Follower) flush(events []byte, err error) error {
	if err != nil || len(events) == 0 {
		return err
	}
	f.stats.written.Add(int64(len(events)))
	return f.write(events)
}

func (f *Follower) writeHeader() error {
	if f.o.Write == nil {
		return nil
	}
	return f.o.Write(AppendHeader(nil))
}

// write calls Write without the gate: a slow store holds up this desktop only.
func (f *Follower) write(b []byte) error {
	if f.o.Write == nil {
		return nil
	}
	f.leave()
	defer f.enter()
	return f.o.Write(b)
}

func (f *Follower) enter() {
	if f.o.Gate != nil {
		f.o.Gate <- struct{}{}
		f.holds = true
	}
}

func (f *Follower) leave() {
	if f.o.Gate != nil {
		f.holds = false
		<-f.o.Gate
	}
}

// frames decides when frames are written: at most one in Every, only if something changed, and if possible
// between two of guacd's frames, so that a picture isn't half drawn.
type frames struct {
	c        *Canvas
	e        *Encoder
	every    time.Duration
	last     time.Duration // the time of the last frame; -every before the first
	applied  time.Duration // the time of the last instruction drawn
	dirty    bool          // drawn on since the last frame
	out      []byte
	count    int64         // frames written
	encoding time.Duration // writing them
}

func newFrames(o FollowerOptions) *frames {
	return &frames{c: New(o.Limits), e: NewEncoder(o.Encoder), every: o.Every, last: -o.Every}
}

func (fr *frames) apply(at time.Duration, p []byte) error {
	fr.applied = max(fr.applied, at)
	fr.dirty = true
	return fr.c.Apply(p)
}

// before writes a frame, if one is due, before an instruction that came at a time.
func (fr *frames) before(at time.Duration) ([]byte, error) {
	if !fr.dirty || at < fr.last+fr.every || !fr.c.Synced() {
		return nil, nil
	}
	return fr.frame()
}

// tick writes a frame if one is due now, also in the middle of guacd's frame if that takes too long, or if the
// recording ends.
func (fr *frames) tick(now time.Duration, ending bool) ([]byte, error) {
	due := fr.last + fr.every
	switch {
	case !fr.dirty:
		return nil, nil
	case ending, now >= due && fr.c.Synced(), now >= due+syncGrace:
		return fr.frame()
	}
	return nil, nil
}

// wait is how long until tick may write a frame.
func (fr *frames) wait(now time.Duration) (time.Duration, bool) {
	if !fr.dirty {
		return 0, false
	}
	due := fr.last + fr.every
	if !fr.c.Synced() && now >= due {
		due += syncGrace
	}
	return max(due-now, time.Millisecond), true
}

func (fr *frames) frame() ([]byte, error) {
	at := max(fr.last+fr.every, fr.applied)
	began := time.Now()
	defer func() { fr.encoding += time.Since(began) }()
	var err error
	fr.out, err = fr.e.Frame(fr.out[:0], fr.c, at)
	if err != nil {
		return nil, err
	}
	fr.last, fr.dirty = at, false
	fr.count++
	return fr.out, nil
}
