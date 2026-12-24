package recordings

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/remotedesktop/canvas"
	"github.com/pohcee/procy-server/share/tenant"
)

// How the parts of a desktop recording are cut. A part is stored when it holds PartBytes, when its first frame is
// PartEvery old, and before a whole picture, so that jumping in a replay starts at the beginning of a part. One part
// is stored at a time, and one more waits in memory; when both are under way, drawing waits, and so does the desktop
// (canvas.Follower: at most MaxWait, then the recording ends). A store that doesn't take a part within writeTimeout
// ends the recording. A server that stops without closing its recordings loses what is not stored: with a store that
// answers at once, the part that fills (PartEvery at most) and what the canvas has queued (MaxBehind and MaxWait at
// most, canvas.FollowerOptions; for a required one, which holds back instead, about what it draws in MaxBehind/2); with a slow one also the part that waits and the one being stored, each of which may
// wait writeTimeout: about a minute and a half at the very most.
//
// What a bucket costs in writes: at most one object every PartEvery while the screen changes (360 an hour), more only
// while more than PartBytes change in PartEvery (scrolling without a pause, about 1.2 GB an hour, makes about 600),
// and none while nothing changes. Class A operations at about $0.005 per 1000 make that $0.002 to $0.004 per recorded
// hour at most.
const (
	PartBytes = 2 << 20
	PartEvery = 10 * time.Second
	// desktopCloseTimeout bounds how long Close waits for the canvas to draw what is queued and the last parts to be
	// stored. They go on after it, and the recording is sealed when they are done.
	desktopCloseTimeout = 10 * time.Second
	// desktopMaxWait is how long the desktop may be held up by a required recording whose drawing or store makes no
	// progress (canvas.FollowerOptions.MaxWait, with HoldBack: overload that leaves progress slows the desktop down);
	// one that isn't required never holds it up noticeably, and ends when it would.
	desktopMaxWait         = 5 * time.Second
	desktopMaxWaitOptional = 20 * time.Millisecond
)

// ReasonBehind is the end reason of a desktop recording that ended because it could not keep up with the desktop: the
// store or the drawing was too slow (canvas.ErrBehind).
const ReasonBehind = "recording_behind"

// Slowing down before the session's limit: from these parts of it on, a picture every SlowEvery or SlowerEvery at
// most, so that a desktop that changes all the time reaches its limit later.
const (
	SlowFrom    = 0.5
	SlowEvery   = 2 * time.Second
	SlowerFrom  = 0.8
	SlowerEvery = 5 * time.Second
)

// DesktopRecorder records one remote desktop: the instructions guacd sends to the browser are followed on a canvas
// (canvas.Follower), whose frames are cut into parts and stored as blobs. Its methods may be called from several
// goroutines.
type DesktopRecorder struct {
	s      *Service
	ctx    context.Context // the tenant; outlives the session's own contexts
	tid    tenant.ID
	rec    Recording
	key    []byte
	blobs  *DesktopBlobs
	limits Limits
	every  time.Duration // as configured
	f      *canvas.Follower

	stop     chan struct{}
	loopDone chan struct{}
	failed   chan struct{}
	done     chan struct{} // closed when the recording is sealed, or failed to be
	parts    chan desktopPart
	storing  atomic.Int32  // parts sent to the storer and not stored yet: one being stored, one more waiting
	stored0  chan struct{} // closed when the storer has ended

	mu        sync.Mutex
	part      []byte // the part that fills, with its header
	meta      Part
	partSince time.Time // when its first frame came
	width     int       // of the screen after the frames so far
	height    int
	seq       int
	stored    time.Time // the last part or touch
	closeOnce sync.Once
	metered   *metering.Span
	givenBack atomic.Bool // what the follower took, but for the parts' memory

	// What is stored, for the seal: written by the storer, read after it ended.
	chain       []byte
	storedParts int
	storedBytes int64
	storedPlain int64

	failMu sync.Mutex
	err    error
	state  string
}

// desktopPart is a part to store.
type desktopPart struct {
	meta Part
	data []byte
}

func (r *DesktopRecorder) now() time.Time { return r.s.o.Now() }

// Done is closed when the recording has ended and is sealed, or failed to be, after Close.
func (r *DesktopRecorder) Done() <-chan struct{} { return r.done }

// ID is the recording's.
func (r *DesktopRecorder) ID() string { return r.rec.ID }

// Every is the least time between two pictures now: longer near the session's limit.
func (r *DesktopRecorder) Every() time.Duration { return r.f.Every() }

// Failed is closed when the recording has failed; Err says why.
func (r *DesktopRecorder) Failed() <-chan struct{} { return r.failed }

// Err returns why the recording failed, nil if it didn't.
func (r *DesktopRecorder) Err() error {
	r.failMu.Lock()
	defer r.failMu.Unlock()
	return r.err
}

func (r *DesktopRecorder) fail(err error) {
	state := StateFailed
	if errors.Is(err, ErrSessionFull) || errors.Is(err, ErrOrganizationFull) {
		state = StateTruncated
	}
	r.failMu.Lock()
	if r.err != nil {
		r.failMu.Unlock()
		return
	}
	r.err, r.state = err, state
	r.metered.End()
	close(r.failed)
	r.failMu.Unlock()
	if state == StateFailed {
		r.s.log.Errorf("recording %s: %v", r.rec.ID, err)
	}
	// the session may go on for hours unrecorded: let another desktop have the memory now
	r.f.Abort(err)
	go r.giveFollowerBack()
}

// giveFollowerBack gives back what the follower took, once it has ended, but for the parts' memory: they may still be
// stored (finish gives that back). Once only, whichever of a failure and Close comes first.
func (r *DesktopRecorder) giveFollowerBack() {
	<-r.f.Over()
	if r.givenBack.CompareAndSwap(false, true) {
		r.s.memory.Give(r.f.Reserved() - desktopPartsMemory)
	}
}

// Output takes instructions for the browser, in order. It waits while the canvas has too much to draw, and returns an
// error once the recording has failed or is closed.
func (r *DesktopRecorder) Output(p []byte) error {
	if err := r.Err(); err != nil {
		return err
	}
	if err := r.f.Output(p); err != nil {
		r.fail(err)
		return r.Err()
	}
	return nil
}

// Resize does nothing: the screen's size comes with the drawing.
func (r *DesktopRecorder) Resize(int, int) error { return r.Err() }

// Reset starts a new screen within the recording: a desktop that connects again starts empty.
func (r *DesktopRecorder) Reset() error {
	if err := r.f.Reset(); err != nil {
		r.fail(err)
	}
	return r.Err()
}

// MovePointer records where the person moved the pointer (guacd doesn't send it back). It never waits.
func (r *DesktopRecorder) MovePointer(x, y int) { r.f.MovePointer(x, y) }

// write takes what the canvas writes: the header, then the events of one frame at a time. It runs on the follower's
// goroutine, and waits while two parts are being stored.
func (r *DesktopRecorder) write(b []byte) error {
	if canvas.IsHeader(b) {
		return nil // each part has its own
	}
	kind, at, ok := canvas.Head(b)
	if !ok {
		return canvas.ErrFormat
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.Err(); err != nil {
		return err
	}
	if len(r.part) > 0 && (kind == canvas.KindScreen || len(r.part)+len(b) > PartBytes) {
		r.cutLocked()
		if err := r.Err(); err != nil {
			return err
		}
	}
	if len(r.part) == 0 {
		r.part = canvas.AppendHeader(r.part)
		r.meta = Part{Seq: r.seq, AtMs: at.Milliseconds(), Screen: kind == canvas.KindScreen, Width: r.width, Height: r.height}
		r.partSince = r.now()
	}
	if kind == canvas.KindScreen {
		d, err := canvas.ResumeDecoder(bytes.NewReader(b), canvas.Version)
		if err != nil {
			return err
		}
		e, err := d.Next()
		if err != nil {
			return err
		}
		r.width, r.height = e.Width, e.Height
	}
	if len(r.part)+len(b) > MaxBlobPlain {
		return errors.New("a picture of the desktop is too large to store")
	}
	r.part = append(r.part, b...)
	r.meta.EndMs = at.Milliseconds()
	return nil
}

// cutLocked passes the part that fills to the storer. It waits while two parts are under way, unless the recording
// has failed: then the part is dropped. r.mu is held.
func (r *DesktopRecorder) cutLocked() {
	if len(r.part) == 0 {
		return
	}
	p := desktopPart{r.meta, r.part}
	r.part = make([]byte, 0, min(2*len(p.data), PartBytes+(PartBytes>>2)))
	r.seq++
	r.stored = r.now()
	r.storing.Add(1)
	select {
	case r.parts <- p:
		return
	default:
	}
	select {
	case r.parts <- p:
	case <-r.failed:
		r.storing.Add(-1)
	}
}

// storeParts stores the parts in order, until r.parts is closed. After the store failed, it stores no more.
func (r *DesktopRecorder) storeParts() {
	defer close(r.stored0)
	failed := false
	for p := range r.parts {
		if !failed {
			if err := r.store(p.meta, p.data); err != nil {
				failed = true
				r.fail(err)
			}
		}
		r.storing.Add(-1)
	}
}

func (r *DesktopRecorder) store(meta Part, data []byte) error {
	ctx, cancel := context.WithTimeout(r.ctx, writeTimeout)
	defer cancel()
	sealed, err := r.blobs.WritePart(ctx, r.key, r.rec.ID, meta, data, r.limits)
	if err != nil {
		return err
	}
	r.chain = chainNext(r.chain, meta.Seq, BlobTag(sealed))
	r.storedParts++
	r.storedBytes += int64(len(sealed)) + BlobOverhead
	r.storedPlain += int64(len(data))
	r.slowDown()
	return nil
}

// slowDown takes fewer pictures as the recording nears its limit.
func (r *DesktopRecorder) slowDown() {
	if r.limits.Session <= 0 {
		return
	}
	every := r.every
	used := float64(r.storedBytes) / float64(r.limits.Session)
	switch {
	case used >= SlowerFrom:
		every = max(every, SlowerEvery)
	case used >= SlowFrom:
		every = max(every, SlowEvery)
	}
	if every != r.f.Every() {
		r.f.SetEvery(every)
	}
}

// loop stores a part that waits too long, says that the recording is alive, and notices a canvas that failed.
func (r *DesktopRecorder) loop() {
	defer close(r.loopDone)
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-r.f.Failed():
			r.fail(r.f.Err())
			return
		case <-r.stop:
			return
		}
		if !r.mu.TryLock() {
			continue // the follower waits to pass on a part: this is for the next tick
		}
		now := r.now()
		touch := false
		switch {
		case r.Err() != nil:
			r.mu.Unlock()
			return
		case len(r.part) > 0 && now.Sub(r.partSince) >= PartEvery:
			if r.storing.Load() < 2 { // else the follower waits already; this one is cut by the next tick
				r.cutLocked()
			}
		case r.storing.Load() == 0 && now.Sub(r.stored) >= TouchEvery:
			r.stored, touch = now, true
		}
		r.mu.Unlock()
		if touch { // without r.mu: the follower doesn't wait for it
			ctx, cancel := context.WithTimeout(r.ctx, writeTimeout)
			err := r.s.store.Touch(ctx, r.rec.ID)
			cancel()
			if err != nil {
				r.fail(err)
			}
		}
	}
}

// Close draws what is queued, stores what is left, and ends and seals the recording; reason is why its session ended.
// It waits desktopCloseTimeout at most: what is left goes on in the background, and is waited for by
// Service.WaitDesktops. A recording that is never sealed is found interrupted later.
func (r *DesktopRecorder) Close(reason string) {
	r.closeOnce.Do(func() {
		r.metered.End()
		r.s.closeStarts()
		go func() {
			defer r.s.closeEnds()
			defer close(r.done)
			r.finish(reason)
		}()
		t := time.NewTimer(desktopCloseTimeout)
		defer t.Stop()
		select {
		case <-r.done:
		case <-t.C:
			r.s.log.Infof("recording %s: its last pictures are still being stored", r.rec.ID)
		}
	})
}

// finish is Close's work. Each part that is stored waits writeTimeout at most, and so does ending the recording.
func (r *DesktopRecorder) finish(reason string) {
	if err := r.f.Close(); err != nil {
		r.fail(err)
	}
	close(r.stop)
	<-r.loopDone
	r.mu.Lock()
	r.cutLocked()
	r.mu.Unlock()
	close(r.parts)
	<-r.stored0

	rec := r.rec
	rec.State = StateComplete
	r.failMu.Lock()
	if r.err != nil {
		rec.State = r.state
		if errors.Is(r.err, canvas.ErrBehind) {
			reason = ReasonBehind
		}
	}
	r.failMu.Unlock()
	ended := r.now().UTC().Truncate(time.Millisecond)
	rec.EndReason, rec.EndedAt, rec.DurationMs = reason, &ended, ended.Sub(r.rec.StartedAt).Milliseconds()
	rec.Blobs, rec.DesktopBytes, rec.OutputBytes = r.storedParts, r.storedBytes, r.storedPlain
	sealed, err := sealRecording(r.key, r.tid, desktopSealed(rec), r.chain)
	if err != nil {
		r.s.log.Errorf("recording %s: sealing it: %v", r.rec.ID, err)
	}
	r.giveFollowerBack()
	r.s.memory.Give(desktopPartsMemory)
	ctx, cancel := context.WithTimeout(r.ctx, writeTimeout)
	defer cancel()
	if err := r.s.store.FinishDesktop(ctx, r.rec.ID, rec.State, reason, ended, rec.DurationMs, sealed); err != nil {
		r.s.log.Errorf("recording %s: ending it: %v", r.rec.ID, err)
	}
}
