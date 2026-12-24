package recordings

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/remotedesktop/canvas"
	"github.com/pohcee/procy-server/share/tenant"
)

// How the parts of a desktop recording are cut. A part is stored when it holds PartBytes, when its first frame is
// PartEvery old, and before a whole picture, so that jumping in a replay starts at the beginning of a part. A server
// that stops without closing its recordings loses at most PartEvery, and the queue of the canvas.
//
// What a bucket costs in writes: at most one object every PartEvery while the screen changes (360 an hour), more only
// while more than PartBytes change in PartEvery (scrolling without a pause, about 1.2 GB an hour, makes about 600),
// and none while nothing changes. Class A operations at about $0.005 per 1000 make that $0.002 to $0.004 per recorded
// hour at most.
const (
	PartBytes = 2 << 20
	PartEvery = 10 * time.Second
	// desktopCloseTimeout bounds Close: the canvas draws what is queued and the last part is stored.
	desktopCloseTimeout = 10 * time.Second
)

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

	mu        sync.Mutex
	part      []byte // the part that fills, with its header
	meta      Part
	partSince time.Time // when its first frame came
	width     int       // of the screen after the frames so far
	height    int
	seq       int
	writing   chan struct{} // closed when the part under way is stored; nil if none
	stored    time.Time     // the last part or touch
	closeOnce sync.Once
	metered   *metering.Span

	// What is stored, for the seal: written by the part under way, read after it (see waitLocked).
	chain       []byte
	storedParts int
	storedBytes int64
	storedPlain int64

	failMu sync.Mutex
	err    error
	state  string
}

func (r *DesktopRecorder) now() time.Time { return r.s.o.Now() }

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
// goroutine, and waits while the part before is being stored.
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

// cutLocked stores the part that fills, after the one before is stored. r.mu is held.
func (r *DesktopRecorder) cutLocked() {
	r.waitLocked()
	if len(r.part) == 0 || r.Err() != nil {
		return
	}
	data, meta := r.part, r.meta
	r.part = make([]byte, 0, min(2*len(data), PartBytes+(PartBytes>>2)))
	r.seq++
	r.stored = r.now()
	done := make(chan struct{})
	r.writing = done
	go func() {
		defer close(done)
		if err := r.store(meta, data); err != nil {
			r.fail(err)
		}
	}()
}

func (r *DesktopRecorder) waitLocked() {
	if r.writing != nil {
		<-r.writing
		r.writing = nil
	}
}

func (r *DesktopRecorder) idleLocked() bool {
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
		r.mu.Lock()
		now := r.now()
		switch {
		case r.Err() != nil:
			r.mu.Unlock()
			return
		case len(r.part) > 0 && now.Sub(r.partSince) >= PartEvery:
			if r.idleLocked() { // a part under way holds up the follower already; this one is cut by the next tick
				r.cutLocked()
			}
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

// Close draws what is queued, stores what is left, and ends and seals the recording; reason is why its session ended.
// It returns within desktopCloseTimeout, also if the store doesn't answer: the recording is found interrupted later.
func (r *DesktopRecorder) Close(reason string) {
	r.closeOnce.Do(func() {
		r.metered.End()
		ctx, cancel := context.WithTimeout(r.ctx, desktopCloseTimeout)
		defer cancel()
		flushed := make(chan struct{})
		go func() {
			defer close(flushed)
			if err := r.f.Close(); err != nil {
				r.fail(err)
			}
			close(r.stop)
			<-r.loopDone
			r.mu.Lock()
			defer r.mu.Unlock()
			r.cutLocked()
			r.waitLocked()
		}()
		select {
		case <-flushed:
		case <-ctx.Done():
			r.s.log.Errorf("recording %s: the last pictures were not stored in time", r.rec.ID)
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
		rec.EndReason, rec.EndedAt, rec.DurationMs = reason, &ended, ended.Sub(r.rec.StartedAt).Milliseconds()
		rec.Blobs, rec.DesktopBytes, rec.OutputBytes = r.storedParts, r.storedBytes, r.storedPlain
		sealed, err := sealRecording(r.key, r.tid, desktopSealed(rec), r.chain)
		if err != nil {
			r.s.log.Errorf("recording %s: sealing it: %v", r.rec.ID, err)
		}
		if err := r.s.store.FinishDesktop(ctx, r.rec.ID, rec.State, reason, ended, rec.DurationMs, sealed); err != nil {
			r.s.log.Errorf("recording %s: ending it: %v", r.rec.ID, err)
		}
	})
}
