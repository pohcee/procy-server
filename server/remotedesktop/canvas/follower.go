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
//   - The queue is bounded in bytes (MaxQueued) and in time: drawing is priced by what it has cost lately per byte,
//     frames included, and with HoldBack gate waits too (a copy of the whole screen is 50 bytes and takes
//     milliseconds), and what is queued must be drawn within half of MaxBehind; the oldest output not drawn may be at
//     most MaxBehind old. Past these, Output waits for the follower, which holds up the desktop as a slow browser
//     does, but no longer than MaxWait: then the follower fails with ErrBehind. It also fails when the output it draws
//     is more than MaxBehind and MaxWait old, which output priced too cheaply can bring about. With HoldBack, MaxWait
//     counts from the last progress of drawing instead, and there is no limit on how far behind: a desktop that needs
//     more drawing than it gets is slowed down, not ended (each Output is one instruction of guacd, so the queue stays
//     about MaxBehind/2 long). Write is called on the follower's goroutine: a slow store holds up drawing, and so the
//     output.
//   - Followers that share a Gate give it back after a slice of drawing (gateSlice), in turn, so that one desktop's
//     drawing holds up another's by a slice at most, and its frames by the time one frame takes to encode.
//   - A failure (drawing that can't be followed, a limit, falling behind, Write's error, a panic) closes Failed and
//     makes every later Output return the error. For a required recording, session.output then shows nothing more;
//     what was shown before and is not recorded is what was queued, at most MaxBehind and MaxWait of output, and
//     one frame interval, which a recording of pictures once a second may miss anyway.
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
	// MaxBehind is how long output may wait to be drawn before Output waits: 3 s if 0.
	MaxBehind time.Duration
	// MaxWait is how long one Output may wait for the follower; then the follower fails with ErrBehind. 5 s if 0, a
	// millisecond at least.
	MaxWait time.Duration
	// HoldBack makes MaxWait count from the last progress of drawing, and lifts the limit on how far behind drawing
	// may be: for a recording without which the desktop isn't shown, overload slows the desktop down instead of
	// ending it.
	HoldBack bool
	// Write stores the recording: the header first, then events, in order. It is called on the follower's goroutine,
	// never concurrently, and may wait. An error ends the follower. b is valid only during the call. Each call after
	// the header holds the events of one frame, all of the same time.
	Write func(b []byte) error
	// Gate, if not nil, is held while drawing and encoding, never while Write waits: followers that share one with a
	// capacity of n use at most n cores together, so that live desktops and other requests keep the rest.
	Gate chan struct{}
	// Budget, if not nil, is the memory the follower takes from: Reserved is what the caller took for it already
	// (DesktopMemory of the screen it starts with, the queue and Overhead), and the follower takes more when the
	// canvas needs it. Reserved() is what was taken in all, which the caller gives back after Close.
	Budget   *Budget
	Reserved int64
	// Overhead is memory the caller holds for the follower's frames, counted with what the follower needs.
	Overhead int64
}

// QueueMemory is what the queue of a follower may hold, with its spare: MaxQueued twice.
func QueueMemory(o FollowerOptions) int64 {
	if o.MaxQueued <= 0 {
		return 2 * (8 << 20)
	}
	return 2 * int64(o.MaxQueued)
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
	first     time.Duration // the time of the first record of the queue, if any
	closing   bool
	err       error

	pointerX, pointerY atomic.Int64
	pointerMoves       atomic.Int64
	every              atomic.Int64  // nanoseconds, see SetEvery
	holds              bool          // the gate, on the follower's goroutine
	drawing            atomic.Int64  // the time of the next record of the batch being drawn; -1 if none
	perKiB             atomic.Int64  // nanoseconds that drawing a KiB of the queue has taken lately
	left               atomic.Int64  // bytes of the batch not drawn yet
	progressAt         atomic.Int64  // when a slice or a batch was last drawn, in Unix nanoseconds (HoldBack)
	sliceAt            atomic.Int64  // when the slice being drawn started, in Unix nanoseconds; 0 if none is
	sliceDrawn         atomic.Int64  // bytes of the queue it has drawn
	paused             time.Duration // waiting for the gate and for Write, on the follower's goroutine
	reserved           atomic.Int64  // taken from the budget
	priced             struct {      // what drawing took lately, on the follower's goroutine
		took  time.Duration
		bytes int64
	}

	stats struct {
		busy, waited     atomic.Int64 // nanoseconds: drawing and encoding; Output waiting for room
		encoding         atomic.Int64 // nanoseconds: of busy, writing frames
		frames, written  atomic.Int64
		instructions     atomic.Int64
		memory, maxQueue atomic.Int64
		behind           atomic.Int64 // nanoseconds: the most that drawing was behind
	}
}

const (
	recordOutput = 1
	recordReset  = 2
	recordHead   = 13
	// syncGrace is how long a frame may wait for guacd to end the frame it is in.
	syncGrace = time.Second
	// gateSlice and sliceWork are how long and how much (Canvas.Work) a follower draws before it gives the gate to
	// another one: about 15 ms of a core.
	gateSlice = 15 * time.Millisecond
	sliceWork = 16 << 20
	// priceWindow is how many bytes drawn lately the price of drawing comes from.
	priceWindow = 4 << 10
	// unpriced is how many bytes may wait before anything was drawn to price them by (HoldBack).
	unpriced = 4 << 10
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
	if o.MaxBehind <= 0 {
		o.MaxBehind = 3 * time.Second
	}
	if o.MaxWait <= 0 {
		o.MaxWait = 5 * time.Second
	}
	o.MaxWait = max(o.MaxWait, time.Millisecond)
	f := &Follower{o: o, start: now(), now: now, wake: make(chan struct{}, 1), over: make(chan struct{}),
		fail: make(chan struct{})}
	f.every.Store(int64(o.Every))
	f.drawing.Store(-1)
	if !o.HoldBack { // a recording that ends when it would hold up the desktop starts with the price low
		f.priced.bytes = priceWindow
	}
	f.reserved.Store(o.Reserved)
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
	if f.err == nil && !f.closing && f.fullLocked(len(p)) {
		f.waitLocked(len(p))
	}
	switch {
	case f.err != nil:
		return f.err
	case f.closing:
		return errors.New("the recording has ended")
	}
	at := f.now().Sub(f.start)
	if f.queued == 0 {
		f.first = at
	}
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

// fullLocked is true if n more bytes don't fit in the queue, or if drawing is more than MaxBehind behind.
func (f *Follower) fullLocked(n int) bool {
	if f.queued > 0 && f.queued+n > f.o.MaxQueued {
		return true
	}
	if pending := f.left.Load() + int64(f.queued); pending > 0 {
		price := f.price()
		if price == 0 && f.o.HoldBack && pending+int64(n) > unpriced {
			return true // nothing drawn yet to price it by
		}
		if time.Duration((pending+int64(n))*price>>10) > f.o.MaxBehind/2 {
			return true
		}
	}
	oldest := time.Duration(f.drawing.Load())
	if oldest < 0 {
		if f.queued == 0 {
			return false
		}
		oldest = f.first
	}
	return f.now().Sub(f.start)-oldest > f.o.MaxBehind
}

// price is what drawing a KiB of the queue costs: what it took lately, or, if more, what the slice being drawn
// takes so far, so that output that turned dear from one instruction to the next isn't let in at the old price
// until the slice ends.
func (f *Follower) price() int64 {
	price := f.perKiB.Load()
	if at := f.sliceAt.Load(); at != 0 {
		if took := time.Now().UnixNano() - at; took >= int64(time.Millisecond) {
			price = max(price, took<<10/max(f.sliceDrawn.Load(), 1))
		}
	}
	return price
}

// waitLocked waits until n more bytes fit, at most MaxWait. Then the follower has failed.
func (f *Follower) waitLocked(n int) {
	waiting := time.Now()
	defer func() { f.stats.waited.Add(int64(time.Since(waiting))) }()
	timeout := false
	t := time.AfterFunc(f.o.MaxWait, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		timeout = true
		f.space.Broadcast()
	})
	defer t.Stop()
	for f.err == nil && !f.closing && f.fullLocked(n) {
		if timeout {
			if left := f.o.MaxWait - time.Since(time.Unix(0, f.progressAt.Load())); f.o.HoldBack && left > 0 {
				timeout = false
				t.Reset(left)
				continue
			}
			f.failedLocked(ErrBehind)
			return
		}
		f.space.Wait()
	}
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

// Abort ends the follower with err, without drawing what is queued: the caller's recording has failed.
func (f *Follower) Abort(err error) {
	f.failed(err)
	f.signal()
}

// Over is closed when the follower's goroutine has ended: after Close, or after it failed. Its canvas and queue are
// let go then, and Reserved doesn't change any more.
func (f *Follower) Over() <-chan struct{} { return f.over }

func (f *Follower) failed(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failedLocked(err)
}

func (f *Follower) failedLocked(err error) {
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
	Memory       int64 // the most that the canvas has held, and what the encoder and the queue hold
	MaxQueued    int64 // the most bytes queued at once
	MaxBehind    time.Duration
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
		MaxBehind:    time.Duration(f.stats.behind.Load()),
	}
}

// Reserved is the memory taken from FollowerOptions.Budget, for the caller to give back after Close.
func (f *Follower) Reserved() int64 { return f.reserved.Load() }

// grow takes from the budget what the follower needs when the canvas holds used and the screen takes screen bytes:
// the canvas, the encoder (DesktopMemory), the queue and the caller's overhead.
func (f *Follower) grow(used, screen int64) error {
	need := used + 3*screen + QueueMemory(f.o) + f.o.Overhead
	if more := need - f.reserved.Load(); more > 0 && f.o.Budget != nil {
		if !f.o.Budget.Take(more) {
			return fmt.Errorf("%w: the memory this server keeps for recordings is in use", ErrLimit)
		}
		f.reserved.Add(more)
	}
	return nil
}

func (f *Follower) run() {
	defer close(f.over)
	fr := newFrames(f.o)
	fr.c.grow = f.grow
	p := contain.Do(func() { f.loop(fr) })
	if f.holds { // a panic while drawing
		f.leave()
	}
	if p != nil {
		f.failed(fmt.Errorf("%w: %s", ErrInvalid, p))
	}
	f.mu.Lock()
	if f.err != nil { // nothing more is queued
		f.queue, f.spare, f.queued = nil, nil, 0
	}
	f.mu.Unlock()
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
		batch, closing, failed := f.queue, f.closing, f.err != nil
		f.queue, f.spare, f.queued = f.spare[:0], nil, 0
		var err error
		f.left.Store(int64(len(batch)))
		if len(batch) > 0 {
			f.drawing.Store(int64(f.first))
			err = f.noteBehind(f.first)
		}
		f.space.Broadcast()
		f.mu.Unlock()
		if failed { // fell behind
			return
		}
		if err != nil {
			f.failed(err)
			return
		}

		taken, paused := time.Now(), f.paused
		f.enter()
		began := time.Now()
		if !f.o.HoldBack {
			taken, paused = began, f.paused
		}
		fr.every = f.Every()
		err = f.apply(fr, batch, taken, paused)
		f.mu.Lock()
		f.drawing.Store(-1)
		f.left.Store(0)
		f.progressAt.Store(time.Now().UnixNano())
		f.space.Broadcast()
		f.mu.Unlock()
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
		f.mu.Lock()
		f.spare = batch[:0]
		f.stats.memory.Store(fr.c.PeakMemory() + fr.e.Memory() + int64(cap(f.queue)+cap(f.spare)))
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

// apply draws a batch of the queue, writing frames that fall due between its instructions, a slice at a time.
// The price is what drawing takes from taken on, frames included, and not waiting for the store (paused is f.paused
// at taken). With HoldBack, taken is when the batch was taken from the queue, and waits for the gate count: that is
// what drawing costs when others draw too, which a desktop that is slowed down must follow. Without, they don't, so
// that another desktop's drawing doesn't make this one's output wait, and the recording end.
func (f *Follower) apply(fr *frames, batch []byte, taken time.Time, paused time.Duration) error {
	priced, size := taken, len(batch) // what the price counts from
	slice, work := time.Now(), fr.c.Work()
	sliced := f.paused
	f.sliceAt.Store(slice.UnixNano())
	f.sliceDrawn.Store(0)
	var data []byte // what is left of the record being drawn
	defer func() {
		f.sliceAt.Store(0)
		f.notePrice(size-len(batch)-len(data), time.Since(priced)-(f.paused-paused))
	}()
	for len(batch) > 0 {
		kind := batch[0]
		at := time.Duration(binary.LittleEndian.Uint64(batch[1:])) //nolint:gosec // G115: written by put
		n := int(binary.LittleEndian.Uint32(batch[9:]))
		data = batch[recordHead : recordHead+n]
		batch = batch[recordHead+n:]
		if err := f.flush(fr.before(at)); err != nil {
			return err
		}
		if kind == recordReset {
			fr.c.Reset()
			fr.dirty = true
			continue
		}
		for len(data) > 0 { // an instruction at a time: one record may take seconds to draw
			if time.Since(slice)-(f.paused-sliced) >= gateSlice || fr.c.Work()-work >= sliceWork {
				f.notePrice(size-len(batch)-len(data), time.Since(priced)-(f.paused-paused))
				f.left.Store(int64(len(batch) + len(data)))
				priced, paused, size = time.Now(), f.paused, len(batch)+len(data)
				f.sliceAt.Store(0)
				if err := f.yield(at); err != nil {
					return err
				}
				slice, sliced, work = time.Now(), f.paused, fr.c.Work()
				if !f.o.HoldBack {
					priced, paused = slice, f.paused
				}
				f.sliceDrawn.Store(0)
				f.sliceAt.Store(slice.UnixNano())
			}
			var err error
			if data, err = fr.next(at, data); err != nil {
				return err
			}
			f.sliceDrawn.Store(int64(size - len(batch) - len(data)))
			f.stats.instructions.Add(1)
		}
	}
	return nil
}

// yield notes how far drawing is, lets Output go on if it waited for that, and gives the gate to another follower
// that waits for it. The gate's channel hands it on in the order they came.
func (f *Follower) yield(at time.Duration) error {
	f.drawing.Store(int64(at))
	f.progressAt.Store(time.Now().UnixNano())
	err := f.noteBehind(at)
	f.mu.Lock()
	f.space.Broadcast()
	if f.err != nil {
		err = f.err
	}
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if f.holds {
		f.leave()
		f.enter()
	}
	return nil
}

// noteBehind keeps the most that drawing was behind, for Stats, and fails when it is too far behind; at is the time
// of the next record to draw.
func (f *Follower) noteBehind(at time.Duration) error {
	behind := f.now().Sub(f.start) - at
	if behind > time.Duration(f.stats.behind.Load()) {
		f.stats.behind.Store(int64(behind))
	}
	if !f.o.HoldBack && behind > f.o.MaxBehind+f.o.MaxWait {
		return ErrBehind
	}
	return nil
}

// notePrice notes what drawing n bytes of the queue took: the price is that of the last priceWindow bytes drawn. Without
// HoldBack, the first of them are taken as free, so that one dear instruction alone doesn't make output wait and the
// recording end; with HoldBack, it is what was drawn so far, and at most unpriced bytes wait before anything was.
func (f *Follower) notePrice(n int, took time.Duration) {
	if n <= 0 && took <= 0 {
		return
	}
	f.priced.took += took
	f.priced.bytes += int64(n)
	if f.priced.bytes > priceWindow {
		f.priced.took = time.Duration(int64(f.priced.took) * priceWindow / f.priced.bytes)
		f.priced.bytes = priceWindow
	}
	if f.priced.bytes > 0 {
		f.perKiB.Store(max(int64(f.priced.took)<<10/f.priced.bytes, 1))
	}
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
	began := time.Now()
	slice := f.sliceAt.Swap(0) // waiting for the store isn't drawing
	defer func() {
		f.paused += time.Since(began)
		if slice != 0 {
			f.sliceAt.Store(slice + int64(time.Since(began)))
		}
	}()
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

// next draws the first instruction of p and returns the rest.
func (fr *frames) next(at time.Duration, p []byte) ([]byte, error) {
	fr.applied = max(fr.applied, at)
	fr.dirty = true
	return fr.c.next(p)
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
