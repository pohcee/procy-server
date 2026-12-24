package canvas

import (
	"runtime"
	"strings"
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
