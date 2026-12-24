package canvas

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The decisions of when to write a frame, with times given.
func TestWhenFramesAreWritten(t *testing.T) {
	fr := newFrames(FollowerOptions{Limits: DefaultLimits(), Every: time.Second})
	s := func(sc *script) []byte { return sc.b }
	at := func(ms int) time.Duration { return time.Duration(ms) * time.Millisecond }
	frame := func(out []byte, err error) bool {
		require.NoError(t, err)
		return len(out) > 0
	}

	assert.False(t, frame(fr.tick(0, false)), "nothing drawn")
	_, ok := fr.wait(0)
	assert.False(t, ok, "nothing to wait for")
	require.NoError(t, fr.apply(at(10), s((&script{}).ins("size", 0, 200, 100).fill(0, 0, 0, 200, 100, maskOver, 1, 2, 3, 255))))
	assert.False(t, frame(fr.tick(at(20), false)), "the frame of guacd isn't over")
	require.NoError(t, fr.apply(at(30), s((&script{}).ins("sync", 1))))
	assert.True(t, frame(fr.tick(at(40), false)), "the first frame at once")
	assert.Equal(t, at(30), fr.last, "the time of what it shows")

	// The next one no sooner than a second later.
	require.NoError(t, fr.apply(at(100), s((&script{}).fill(0, 0, 0, 1, 1, maskOver, 9, 9, 9, 255).ins("sync", 2))))
	assert.False(t, frame(fr.tick(at(500), false)))
	wait, ok := fr.wait(at(500))
	assert.True(t, ok)
	assert.Equal(t, at(530), wait)
	assert.False(t, frame(fr.before(at(1029))))
	assert.True(t, frame(fr.before(at(1030))), "before what came after it was due")
	assert.Equal(t, at(1030), fr.last)

	// In the middle of guacd's frame, it waits, but not forever.
	require.NoError(t, fr.apply(at(1500), s((&script{}).fill(0, 0, 0, 1, 1, maskOver, 8, 9, 9, 255))))
	assert.False(t, frame(fr.before(at(2100))), "not synced")
	assert.False(t, frame(fr.tick(at(2100), false)))
	wait, _ = fr.wait(at(2100))
	assert.Equal(t, at(930), wait, "the grace")
	assert.True(t, frame(fr.tick(at(3030), false)))
	assert.Equal(t, at(2030), fr.last)

	// At the end, the last frame, whatever its state.
	require.NoError(t, fr.apply(at(2500), s((&script{}).fill(0, 0, 0, 1, 1, maskOver, 7, 9, 9, 255))))
	assert.True(t, frame(fr.tick(at(2600), true)))
	assert.Equal(t, at(3030), fr.last, "still no sooner than a second after the last")
}

// recorded collects what a follower writes.
type recorded struct {
	mu sync.Mutex
	b  []byte
}

func (r *recorded) write(b []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.b = append(r.b, b...)
	return nil
}

func (r *recorded) bytes() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return bytes.Clone(r.b)
}

func TestFollower(t *testing.T) {
	text, checkpoints := readCapture(t, "testdata/xrdp.guac.gz", 1)
	var rec recorded
	f := Follow(FollowerOptions{Limits: DefaultLimits(), Write: rec.write})
	from := 0
	for _, to := range checkpoints {
		for p := from; p < to; { // one instruction at a time, as session.output gives them
			_, rest, err := split(text[p:to], nil)
			require.NoError(t, err)
			next := to - len(rest)
			require.NoError(t, f.Output(text[p:next]))
			p = next
		}
		from = to
	}
	f.MovePointer(300, 200)
	require.NoError(t, f.Close())
	require.ErrorContains(t, f.Output([]byte("4.sync,1.1;")), "ended")

	events, last := replay(t, rec.bytes())
	require.NotEmpty(t, events)
	assert.Equal(t, KindScreen, events[0].Kind)
	assert.Equal(t, KindPlace, events[len(events)-1].Kind)
	assert.Equal(t, 300, events[len(events)-1].X, "the person's own pointer")
	c := New(DefaultLimits())
	require.NoError(t, c.Apply(text))
	assert.Less(t, meanDifference(c.Picture(), last), 3.0)
	s := f.Stats()
	assert.Positive(t, s.Frames)
	assert.EqualValues(t, len(rec.bytes()), s.Written+4)
	assert.Positive(t, s.Memory)
}

func TestAResumedDesktopGoesOnInTheSameRecording(t *testing.T) {
	var rec recorded
	f := Follow(FollowerOptions{Limits: DefaultLimits(), Write: rec.write})
	require.NoError(t, f.Output((&script{}).ins("size", 0, 100, 100).fill(0, 0, 0, 100, 100, maskOver, 255, 0, 0, 255).ins("sync", 1).b))
	require.NoError(t, f.Reset())
	// The new link: a layer that is new to the canvas, and drawing that needs an empty one.
	require.NoError(t, f.Output((&script{}).ins("size", 0, 120, 80).fill(0, 0, 0, 10, 10, maskOver, 0, 0, 255, 255).ins("sync", 1).b))
	require.NoError(t, f.Close())
	events, last := replay(t, rec.bytes())
	assert.Equal(t, KindScreen, events[0].Kind)
	assert.Equal(t, 120, last.Rect.Dx())
	r, _, b, _ := last.At(50, 50).RGBA()
	assert.Less(t, r+b, uint32(0x1000), "nothing of the old screen: %v", last.At(50, 50))
}

func TestAFailedFollower(t *testing.T) {
	var rec recorded
	f := Follow(FollowerOptions{Limits: DefaultLimits(), Write: rec.write})
	require.NoError(t, f.Output((&script{}).ins("size", 0, 100, 100).ins("arc", 0, 1, 1, 1, 0, 1, 0).b))
	<-f.Failed()
	require.ErrorIs(t, f.Err(), ErrUnsupported)
	require.ErrorIs(t, f.Output([]byte("4.sync,1.1;")), ErrUnsupported)
	require.ErrorIs(t, f.Close(), ErrUnsupported)

	// Storing fails.
	stored := errors.New("the disk is full")
	f = Follow(FollowerOptions{Limits: DefaultLimits(), Write: func([]byte) error { return stored }})
	<-f.Failed()
	require.ErrorIs(t, f.Output([]byte("4.sync,1.1;")), stored)
	f.Close()

	// A panic is contained.
	f = Follow(FollowerOptions{Limits: DefaultLimits(), Write: func([]byte) error { panic("hunter2") }})
	<-f.Failed()
	assert.NotContains(t, f.Err().Error(), "hunter2")
	f.Close()
}

// A slow store holds up the output, as a slow browser does, only once the queue is full.
func TestOutputWaitsWhenTheQueueIsFull(t *testing.T) {
	release := make(chan struct{})
	var rec recorded
	f := Follow(FollowerOptions{Limits: DefaultLimits(), MaxQueued: 1000, Write: func(b []byte) error {
		<-release // the header waits
		return rec.write(b)
	}})
	one := (&script{}).ins("size", 0, 10, 10).ins("name", string(make([]byte, 400))).b
	require.NoError(t, f.Output(one)) // taken as the first batch, or queued
	require.NoError(t, f.Output(one))
	done := make(chan error)
	go func() {
		err := f.Output(one)
		if err == nil {
			err = f.Output(one)
		}
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatal(err, "the queue holds no more than 1000 bytes")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	require.NoError(t, <-done)
	require.NoError(t, f.Close())
	assert.Positive(t, f.Stats().Waited)
	assert.LessOrEqual(t, f.Stats().MaxQueued, int64(1000))
}

// Followers that share a gate of one draw one at a time, never while one of them waits for its store, and a panic
// gives the gate back.
func TestFollowersShareAGate(t *testing.T) {
	gate := make(chan struct{}, 1)
	release := make(chan struct{})
	var slow atomic.Bool
	blocked := Follow(FollowerOptions{Limits: DefaultLimits(), Gate: gate, Every: 500 * time.Millisecond, Write: func([]byte) error {
		if slow.Load() {
			<-release
		}
		return nil
	}})
	slow.Store(true)
	screen := (&script{}).ins("size", 0, 200, 100).fill(0, 0, 0, 200, 100, maskOver, 1, 2, 3, 255)
	require.NoError(t, blocked.Output(screen.b))
	require.NoError(t, blocked.Output((&script{}).ins("sync", 1, 0).b))

	written := make(chan struct{}, 100)
	other := Follow(FollowerOptions{Limits: DefaultLimits(), Gate: gate, Every: 500 * time.Millisecond, Write: func(b []byte) error {
		if len(b) > 4 {
			written <- struct{}{}
		}
		return nil
	}})
	require.NoError(t, other.Output(screen.b))
	require.NoError(t, other.Output((&script{}).ins("sync", 1, 0).b))
	select {
	case <-written:
	case <-time.After(10 * time.Second):
		t.Fatal("a follower waiting for its store held the gate", other.Err(), blocked.Err())
	}
	close(release)
	require.NoError(t, blocked.Close())
	require.NoError(t, other.Close())
	assert.Empty(t, gate)
}

func TestSetEvery(t *testing.T) {
	f := Follow(FollowerOptions{})
	assert.Equal(t, time.Second, f.Every())
	f.SetEvery(5 * time.Second)
	assert.Equal(t, 5*time.Second, f.Every())
	f.SetEvery(time.Millisecond)
	assert.Equal(t, 500*time.Millisecond, f.Every())
	require.NoError(t, f.Close())
}

// screenOf is a desktop of a size, filled, and a copy of all of it onto itself, which is 50 bytes and takes
// milliseconds to draw.
func screenOf(w, h int) (screen, copyAll []byte) {
	screen = (&script{}).ins("size", 0, w, h).fill(0, 0, 0, w, h, maskCopy, 10, 20, 30, 255).ins("sync", 1).b
	return screen, (&script{}).ins("copy", 0, 0, 0, w, h, maskOver, 0, 1, 1).b
}

// flood sends copies of the whole screen as fast as Output takes them, size bytes at a time, until stop is closed
// or Output fails.
func flood(f *Follower, copyAll []byte, size int, stop <-chan struct{}) <-chan error {
	return floodEvery(f, copyAll, size, 0, stop)
}

// floodEvery is flood with a pause of every between two Outputs.
func floodEvery(f *Follower, copyAll []byte, size int, every time.Duration, stop <-chan struct{}) <-chan error {
	done := make(chan error, 1)
	var burst []byte
	for len(burst) < size {
		burst = append(burst, copyAll...)
	}
	go func() {
		for {
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
			if err := f.Output(burst); err != nil {
				done <- err
				return
			}
			if every > 0 {
				time.Sleep(every)
			}
		}
	}()
	return done
}

// One desktop that draws without a pause holds up the drawing of another that shares the gate by a slice and a frame
// at most, and its output not at all; also one that holds back rather than end.
func TestADesktopDoesntHoldUpAnother(t *testing.T) {
	if raced {
		t.Skip("measures nothing with the race detector: the busy one's frames hold the gate for seconds")
	}
	for _, holdBack := range []bool{false, true} {
		t.Run(fmt.Sprint("holding back ", holdBack), func(t *testing.T) {
			aDesktopDoesntHoldUpAnother(t, holdBack)
		})
	}
}

func aDesktopDoesntHoldUpAnother(t *testing.T, holdBack bool) {
	gate := make(chan struct{}, 1)
	busy := Follow(FollowerOptions{Limits: DefaultLimits(), Gate: gate, MaxBehind: time.Second, MaxWait: time.Second,
		HoldBack: holdBack})
	other := Follow(FollowerOptions{Limits: DefaultLimits(), Gate: gate})
	screen, copyAll := screenOf(1920, 1080)
	require.NoError(t, busy.Output(screen))
	require.NoError(t, other.Output(screen))
	stop := make(chan struct{})
	var flooded <-chan error
	if holdBack { // as session.output sends it: an instruction at a time
		flooded = floodEvery(busy, copyAll, 1, 0, stop)
	} else {
		flooded = flood(busy, copyAll, 64<<10, stop)
	}

	small := (&script{}).fill(0, 5, 5, 50, 50, maskOver, 1, 2, 3, 255).ins("sync", 2).b
	var chunk []byte
	for len(chunk) < 20<<10 {
		chunk = append(chunk, small...)
	}
	var worst time.Duration
	for range 60 { // 3 s
		began := time.Now()
		require.NoError(t, other.Output(chunk))
		worst = max(worst, time.Since(began))
		time.Sleep(50 * time.Millisecond)
	}
	close(stop)
	err := <-flooded
	require.NoError(t, other.Close())
	busy.Close()
	s, b := other.Stats(), busy.Stats()
	t.Logf("the other desktop: longest Output %v (waited %v), at most %v behind; the busy one: %v behind, waited %v, %v",
		worst, s.Waited, s.MaxBehind, b.MaxBehind, b.Waited, err)
	assert.Less(t, worst, 100*time.Millisecond, "the other desktop's output waited")
	assert.Less(t, s.MaxBehind, 500*time.Millisecond, "the other desktop's recording fell behind")
	if holdBack {
		assert.NoError(t, err, "held back, not ended")
		assert.Less(t, b.MaxBehind, 2*time.Second, "about MaxBehind")
		return
	}
	assert.LessOrEqual(t, b.MaxBehind, 2*time.Second+500*time.Millisecond, "MaxBehind and MaxWait, and a slice")
	if err != nil {
		assert.ErrorIs(t, err, ErrBehind)
	}
}

// Drawing is priced by what it costs: output that is cheap in bytes and dear to draw waits for room, and the
// recording stays within MaxBehind.
func TestDrawingIsPricedByItsCost(t *testing.T) {
	if raced {
		t.Skip("measures nothing with the race detector: one copy may take most of MaxBehind")
	}
	f := Follow(FollowerOptions{Limits: DefaultLimits(), MaxBehind: time.Second, MaxWait: time.Minute,
		HoldBack: true})
	screen, copyAll := screenOf(800, 600)
	require.NoError(t, f.Output(screen))
	for range 100 { // what it learns the price from
		require.NoError(t, f.Output(copyAll))
	}
	sent := int64(bytes.Count(screen, []byte(";")) + 100)
	require.Eventually(t, func() bool { return f.Stats().Instructions >= sent }, 10*time.Second, 10*time.Millisecond)
	stop := make(chan struct{})
	flooded := flood(f, copyAll, 1, stop) // a copy at a time: no one Output may be dearer than MaxBehind
	time.Sleep(3 * time.Second)
	close(stop)
	require.NoError(t, <-flooded)
	require.NoError(t, f.Close())
	s := f.Stats()
	t.Logf("%d instructions, at most %v behind, %v waited, queue at most %d bytes", s.Instructions, s.MaxBehind,
		s.Waited, s.MaxQueued)
	assert.Positive(t, s.Waited)
	assert.Less(t, s.MaxBehind, 2*time.Second, "about MaxBehind, not the minutes 8 MiB of copies take")
	assert.Less(t, s.MaxQueued, int64(1<<20), "not 8 MiB of copies")
}

// A store that doesn't answer: a recording that must not hold up the desktop ends after MaxBehind, and Output never
// waits more than MaxWait; another one holds up the output for MaxWait, then ends, also if it holds back: nothing
// is drawn meanwhile.
func TestAStoreThatDoesntAnswer(t *testing.T) {
	for i, wait := range []time.Duration{20 * time.Millisecond, time.Second, time.Second} {
		hang := make(chan struct{})
		var calls atomic.Int64
		f := Follow(FollowerOptions{Limits: DefaultLimits(), MaxBehind: 300 * time.Millisecond, MaxWait: wait, HoldBack: i == 2,
			Write: func([]byte) error {
				if calls.Add(1) > 1 { // the header goes through
					<-hang
				}
				return nil
			}})
		screen, _ := screenOf(640, 480)
		require.NoError(t, f.Output(screen))
		small := (&script{}).fill(0, 5, 5, 50, 50, maskOver, 1, 2, 3, 255).ins("sync", 2).b
		var worst time.Duration
		began := time.Now()
		var err error
		for err == nil && time.Since(began) < 10*time.Second {
			at := time.Now()
			err = f.Output(small)
			worst = max(worst, time.Since(at))
			time.Sleep(10 * time.Millisecond)
		}
		ended := time.Since(began)
		close(hang)
		f.Close()
		t.Logf("MaxWait %v, holding back %v: the longest Output %v, ended after %v: %v", wait, i == 2, worst, ended, err)
		require.ErrorIs(t, err, ErrBehind)
		most := wait + 200*time.Millisecond
		if i == 2 { // from the last progress, the first picture, which a slow machine draws while Output waits
			most += wait
		}
		assert.Less(t, worst, most)
		assert.Less(t, ended, 1300*time.Millisecond+wait+time.Second, "the first frame, MaxBehind and MaxWait")
	}
}

// Abort ends a follower at once, with what it had queued let go.
func TestFollowerAbort(t *testing.T) {
	gate := make(chan struct{}, 1)
	gate <- struct{}{} // another holds the gate: nothing is drawn
	f := Follow(FollowerOptions{Limits: DefaultLimits(), Gate: gate, MaxWait: time.Minute})
	require.NoError(t, f.Output([]byte("4.size,1.0,2.64,2.64;4.sync,1.1;")))
	f.Abort(ErrBehind)
	<-gate
	<-f.Over()
	assert.ErrorIs(t, f.Err(), ErrBehind)
	assert.ErrorIs(t, f.Output([]byte("4.sync,1.1;")), ErrBehind)
	f.mu.Lock()
	assert.Nil(t, f.queue)
	f.mu.Unlock()
}

// overload: n desktops that each send a full-screen copy every `every`, sharing a gate of one, for d. Returns the
// followers' stats, each desktop's longest Output, and its error.
func overload(t *testing.T, n int, every, d time.Duration, o FollowerOptions) ([]Stats, []time.Duration, []error) {
	gate := make(chan struct{}, 1)
	screen, copyAll := screenOf(1920, 1080)
	stats, worst, errs := make([]Stats, n), make([]time.Duration, n), make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		o := o
		o.Limits, o.Gate = DefaultLimits(), gate
		f := Follow(o)
		require.NoError(t, f.Output(screen))
		wg.Go(func() {
			end := time.Now().Add(d)
			next := time.Now()
			for time.Now().Before(end) {
				began := time.Now()
				if err := f.Output(copyAll); err != nil {
					errs[i] = err
					break
				}
				worst[i] = max(worst[i], time.Since(began))
				next = next.Add(every)
				if wait := time.Until(next); wait > 0 {
					time.Sleep(wait)
				}
			}
			if err := f.Close(); errs[i] == nil {
				errs[i] = err
			}
			stats[i] = f.Stats()
		})
	}
	wg.Wait()
	return stats, worst, errs
}

// Three desktops that each need a core, drawn on one: a recording that holds back is not ended while drawing goes
// on; it falls behind about MaxBehind/2, and each Output waits a fraction of a second at most.
func TestSteadyOverloadHoldsBack(t *testing.T) {
	if testing.Short() || raced {
		t.Skip("takes a core for 10 s, and measures nothing with the race detector")
	}
	d := 10 * time.Second
	if v := os.Getenv("RPORT_TEST_OVERLOAD"); v != "" { // to measure longer
		var err error
		d, err = time.ParseDuration(v)
		require.NoError(t, err)
	}
	stats, worst, errs := overload(t, 3, 2*time.Millisecond, d, FollowerOptions{HoldBack: true})
	for i := range stats {
		t.Logf("desktop %d: %d instructions, at most %v behind, longest Output %v, waited %v in all, err %v", i,
			stats[i].Instructions, stats[i].MaxBehind, worst[i], stats[i].Waited, errs[i])
	}
	for i := range stats {
		assert.NoError(t, errs[i])
		assert.Less(t, stats[i].MaxBehind, 3*time.Second, "MaxBehind")
		assert.Less(t, worst[i], time.Second)
	}
}

// A recording that holds back ends MaxWait after its last progress, not MaxWait after it was noticed.
func TestHoldBackEndsMaxWaitAfterTheLastProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{}, 1)
		gate <- struct{}{} // another holds the gate: nothing is drawn
		f := Follow(FollowerOptions{Limits: DefaultLimits(), Gate: gate, MaxBehind: time.Second, MaxWait: 5 * time.Second,
			HoldBack: true})
		require.NoError(t, f.Output([]byte("4.size,1.0,2.64,2.64;4.sync,1.1;")))
		time.Sleep(2 * time.Second)
		go func() { // progress while Output waits
			time.Sleep(time.Second)
			f.progressAt.Store(time.Now().UnixNano())
		}()
		began := time.Now()
		assert.ErrorIs(t, f.Output([]byte("4.sync,1.2;")), ErrBehind)
		assert.Equal(t, 6*time.Second, time.Since(began))
		<-gate
		f.Close()
	})
}

// A machine that pauses while a slice has drawn a few bytes makes drawing look very dear. That may slow down a desktop
// that is held back, but a recording that ends when it holds up the desktop goes by how far behind it really is.
func TestAPauseOfTheMachineEndsNoRecording(t *testing.T) {
	for _, holdBack := range []bool{false, true} {
		f := &Follower{o: FollowerOptions{MaxQueued: 8 << 20, MaxBehind: 3 * time.Second, HoldBack: holdBack}, now: time.Now}
		f.start = time.Now().Add(-time.Minute)
		f.queued, f.first = 100<<10, time.Minute-200*time.Millisecond
		f.drawing.Store(int64(f.first))
		f.perKiB.Store(int64(time.Millisecond))
		f.sliceDrawn.Store(30)
		f.sliceAt.Store(time.Now().Add(-180 * time.Millisecond).UnixNano())
		assert.Equal(t, holdBack, f.fullLocked(1000), "held back %v", holdBack)
		f.drawing.Store(int64(56 * time.Second))
		assert.True(t, f.fullLocked(1000), "really behind")
	}
}

// Every resize of a desktop leaves pointer pictures of guacd behind: many of them end no recording.
func TestManyResizes(t *testing.T) {
	c := New(DefaultLimits())
	for i := range 1000 {
		s := (&script{}).ins("size", 0, 800+i%50, 600).ins("size", -1-2*i, 32, 32).ins("size", -2-2*i, 11, 19).
			ins("cursor", 0, 0, -1-2*i, 0, 0, 32, 32)
		require.NoError(t, c.Apply(s.b), i)
	}
}
