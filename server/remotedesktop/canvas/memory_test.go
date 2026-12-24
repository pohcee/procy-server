package canvas

import (
	"image"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// What a desktop of 1920×1080 takes, drawn as guacd 1.6 draws it: the screen, guacd's copy of the last frame, the
// pointer and its copy.
func TestMemoryOfADesktop(t *testing.T) {
	c := New(DefaultLimits())
	s := (&script{}).ins("size", 0, 1920, 1080).ins("size", -1, 1920, 1080).ins("size", -2, 32, 32).ins("size", -3, 32, 32)
	s.image(maskOver, 0, "image/png", 0, 0, pngOf(opaque(1920, 1080)))
	s.ins("copy", 0, 0, 0, 1920, 1080, maskOver, -1, 0, 0)
	s.image(maskOver, -2, "image/png", 0, 0, pngOf(translucent(32, 32))).ins("cursor", 0, 0, -2, 0, 0, 32, 32).ins("sync", 1)
	require.NoError(t, c.Apply(s.b))
	assert.InDelta(t, 2*1920*1088*4, c.Memory(), 64<<10)
	peak := c.PeakMemory()
	assert.Less(t, peak, int64(60<<20), "with the decoding of a whole screen")
	e := NewEncoder(EncoderOptions{})
	_, err := e.Frame(nil, c, time.Second)
	require.NoError(t, err)
	t.Logf("held %.1f MB, at most %.1f MB, the encoder %.1f MB", float64(c.Memory())/1e6, float64(peak)/1e6, float64(e.Memory())/1e6)
	assert.Less(t, c.Memory()+e.Memory(), int64(30<<20))
}

// A hostile machine can't make the canvas take more than its limit, and nothing is allocated for what is refused.
func TestMemoryOfAHostileDesktop(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxMemory = 64 << 20
	var before, after runtime.MemStats

	// Refused before anything is allocated: an image that says it is large.
	c := New(lim)
	runtime.GC()
	runtime.ReadMemStats(&before)
	err := c.Apply((&script{}).ins("size", 0, 100, 100).image(maskOver, 0, "image/png", 0, 0, pngHeader(4096, 4096)).b)
	require.ErrorIs(t, err, ErrLimit)
	runtime.ReadMemStats(&after)
	assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(1<<20))

	// Layers until the limit.
	c = New(lim)
	s := &script{}
	for i := range 60 {
		s.ins("size", -1-i, 4096, 4096)
	}
	runtime.GC()
	runtime.ReadMemStats(&before)
	require.ErrorIs(t, c.Apply(s.b), ErrLimit)
	runtime.GC()
	runtime.ReadMemStats(&after)
	assert.LessOrEqual(t, c.PeakMemory(), lim.MaxMemory)
	assert.Less(t, after.HeapAlloc, before.HeapAlloc+(64<<20)+(8<<20)) // MaxMemory and some
	runtime.KeepAlive(c)

	// Images that are received and never end.
	c = New(lim)
	s = &script{}
	blob := strings.Repeat("QUFB", 1512)
	for i := range 60 {
		s.ins("img", i, maskOver, 0, "image/png", 0, 0)
		for range 300 {
			s.ins("blob", i, blob)
		}
	}
	require.ErrorIs(t, c.Apply(s.b), ErrLimit)
	assert.LessOrEqual(t, c.PeakMemory(), lim.MaxMemory)
}

// peakHeap samples the live heap while run runs, and returns its most above what it was before. The garbage collector
// runs often meanwhile, so that what is sampled is close to what is held.
func peakHeap(run func()) int64 {
	defer debug.SetGCPercent(debug.SetGCPercent(5))
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	base := int64(m.HeapAlloc) //nolint:gosec // G115: small
	var peak atomic.Int64
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			peak.Store(max(peak.Load(), int64(m.HeapAlloc)-base)) //nolint:gosec // G115: small
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	run()
	close(stop)
	<-done
	return peak.Load()
}

// desktopDrawing is what a desktop of w×h draws: as an ordinary one (a whole screen, tiles, copies, the pointer), or
// as a hostile one (buffers of the screen's size until the canvas's limit, a whole screen of 16-bit PNG, which takes
// the most to decode, and the queue filled with an image that never ends).
func desktopDrawing(w, h int, hostile bool) [][]byte {
	var out [][]byte
	s := (&script{}).ins("size", 0, w, h).ins("size", -1, w, h)
	s.image(maskOver, 0, "image/png", 0, 0, pngOf(opaque(w, h))).ins("copy", 0, 0, 0, w, h, maskOver, -1, 0, 0)
	s.image(maskOver, -2, "image/png", 0, 0, pngOf(translucent(32, 32))).ins("cursor", 0, 0, -2, 0, 0, 32, 32).ins("sync", 1)
	out = append(out, s.b)
	tile := pngOf(translucent(64, 64))
	for i := range 200 {
		t := (&script{}).image(maskOver, 0, "image/png", (i*64)%w, (i*64/w*64)%h, tile)
		t.ins("copy", 0, 0, 0, w, h/2, maskOver, 0, 0, 1).ins("sync", 2+i)
		out = append(out, t.b)
	}
	if !hostile {
		return out
	}
	s = &script{}
	for i := range 3 {
		s.ins("size", -10-i, w, h)
	}
	big := image.NewNRGBA64(image.Rect(0, 0, w, h))
	s.image(maskOver, 0, "image/png", 0, 0, pngOf(big)).ins("sync", 300)
	out = append(out, s.b)
	s = (&script{}).ins("img", 99, maskOver, 0, "image/png", 0, 0)
	blob := strings.Repeat("QUFB", 16<<10)
	for range 100 {
		s.ins("blob", 99, blob)
	}
	return append(out, s.b)
}

// What recording desktops takes, measured, against what they take from the budget. The numbers go in the docs of
// [recordings] desktop_memory_mb.
func TestMemoryOfDesktopsMeasured(t *testing.T) {
	if testing.Short() || slower > 1 {
		t.Skip("takes some hundreds of MB, and measures nothing true with the race detector")
	}
	for _, c := range []struct {
		w, h, desktops int
		hostile        bool
	}{
		{1920, 1080, 1, false}, {1920, 1080, 1, true}, {1920, 1080, 3, false}, {1920, 1080, 3, true},
		{4096, 2160, 1, false}, {4096, 2160, 1, true},
	} {
		drawing := desktopDrawing(c.w, c.h, c.hostile)
		budget := NewBudget(1 << 40)
		gate := make(chan struct{}, 2)
		var followers []*Follower
		peak := peakHeap(func() {
			var wg sync.WaitGroup
			for range c.desktops {
				reserved := DesktopMemory(c.w, c.h) + QueueMemory(FollowerOptions{})
				require.True(t, budget.Take(reserved))
				f := Follow(FollowerOptions{Limits: DefaultLimits(), Gate: gate, Budget: budget, Reserved: reserved,
					MaxBehind: time.Minute, Write: func([]byte) error { return nil }})
				followers = append(followers, f)
				wg.Go(func() {
					for _, p := range drawing {
						if f.Output(p) != nil {
							return
						}
					}
				})
			}
			wg.Wait()
			for _, f := range followers {
				f.Close()
			}
		})
		var errs []error
		for _, f := range followers {
			errs = append(errs, f.Err())
		}
		t.Logf("%d of %d×%d, hostile %v: peak %d MiB, from the budget %d MiB (%d MiB each at the start); %v", c.desktops,
			c.w, c.h, c.hostile, peak>>20, budget.Used()>>20, (DesktopMemory(c.w, c.h)+QueueMemory(FollowerOptions{}))>>20,
			errs)
		assert.LessOrEqual(t, peak, budget.Used()+16<<20, "what is held is in the budget")
		if !c.hostile {
			for _, err := range errs {
				require.NoError(t, err)
			}
		}
	}
}
