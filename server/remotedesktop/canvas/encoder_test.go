package canvas

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// replay plays a recording as a player does, and returns its events and the last picture with the pointer.
func replay(t *testing.T, recording []byte) ([]Event, *image.RGBA) {
	t.Helper()
	d, err := NewDecoder(bytes.NewReader(recording))
	require.NoError(t, err)
	d.Images = true
	var events []Event
	var screen *image.RGBA
	var pointer image.Image
	var hx, hy, px, py int
	for {
		e, err := d.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		e.Image = bytes.Clone(e.Image)
		events = append(events, e)
		switch e.Kind {
		case KindScreen, KindTiles:
			img, err := jpeg.Decode(bytes.NewReader(e.Image))
			require.NoError(t, err)
			if e.Kind == KindScreen {
				screen = image.NewRGBA(image.Rect(0, 0, e.Width, e.Height))
			}
			draw.Draw(screen, image.Rect(e.X, e.Y, e.X+e.Width, e.Y+e.Height), img, image.Point{}, draw.Src)
		case KindPointer:
			pointer, hx, hy = nil, e.X, e.Y
			if e.Image != nil {
				pointer, err = png.Decode(bytes.NewReader(e.Image))
				require.NoError(t, err)
			}
		case KindPlace:
			px, py = e.X, e.Y
		}
	}
	if screen != nil && pointer != nil {
		b := pointer.Bounds()
		draw.Draw(screen, b.Add(image.Pt(px-hx, py-hy)), pointer, b.Min, draw.Over)
	}
	return events, screen
}

// meanDifference of the color channels; transparent counts as black, as in a JPEG.
func meanDifference(a, b *image.RGBA) float64 {
	sum := 0
	for y := range a.Rect.Dy() {
		for x := range a.Rect.Dx() {
			p, q := a.RGBAAt(a.Rect.Min.X+x, a.Rect.Min.Y+y), b.RGBAAt(b.Rect.Min.X+x, b.Rect.Min.Y+y)
			for _, d := range []int{int(p.R) - int(q.R), int(p.G) - int(q.G), int(p.B) - int(q.B)} {
				sum += max(d, -d)
			}
		}
	}
	return float64(sum) / float64(3*a.Rect.Dx()*a.Rect.Dy())
}

func kinds(events []Event) (k []Kind) {
	for _, e := range events {
		k = append(k, e.Kind)
	}
	return k
}

func TestFrames(t *testing.T) {
	c := New(DefaultLimits())
	e := NewEncoder(EncoderOptions{})
	rec := AppendHeader(nil)
	frame := func(at time.Duration, s *script) []Event {
		t.Helper()
		if s != nil {
			require.NoError(t, c.Apply(s.b))
		}
		before := len(rec)
		var err error
		rec, err = e.Frame(rec, c, at)
		require.NoError(t, err)
		d, err := ResumeDecoder(bytes.NewReader(rec[before:]), Version)
		require.NoError(t, err)
		d.w, d.h, d.started = c.root.w, c.root.h, true // the screen of a frame before
		var events []Event
		for {
			e, err := d.Next()
			if err == io.EOF {
				return events
			}
			require.NoError(t, err)
			events = append(events, e)
		}
	}
	assert.Empty(t, frame(0, nil), "no screen yet")

	first := frame(0, (&script{}).ins("size", 0, 1000, 300).image(maskOver, 0, "image/png", 0, 0, pngOf(opaque(1000, 300))))
	require.Equal(t, []Kind{KindScreen, KindPointer, KindPlace}, kinds(first))
	assert.Equal(t, 1000, first[0].Width)
	assert.Nil(t, first[1].Image, "no pointer yet")

	assert.Empty(t, frame(time.Second, nil), "nothing changed")

	// Changed tiles next to each other in a row are one picture; the others are pictures of their own.
	tiles := frame(2*time.Second, (&script{}).fill(0, 70, 10, 100, 10, maskOver, 255, 0, 0, 255).fill(0, 900, 290, 5, 5, maskOver, 0, 0, 0, 255))
	require.Equal(t, []Kind{KindTiles, KindTiles}, kinds(tiles))
	assert.Equal(t, Event{Kind: KindTiles, At: 2 * time.Second, X: 64, Y: 0, Width: 128, Height: 64}, Event{Kind: tiles[0].Kind, At: tiles[0].At, X: tiles[0].X, Y: tiles[0].Y, Width: tiles[0].Width, Height: tiles[0].Height})
	assert.Equal(t, image.Rect(896, 256, 960, 300), image.Rect(tiles[1].X, tiles[1].Y, tiles[1].X+tiles[1].Width, tiles[1].Y+tiles[1].Height), "cut at the screen's edge")

	// Drawn again the same: nothing changed.
	assert.Empty(t, frame(3*time.Second, (&script{}).fill(0, 70, 10, 100, 10, maskOver, 255, 0, 0, 255)))

	// The pointer: its shape and where it is.
	s := (&script{}).ins("size", -1, 16, 16).image(maskCopy, -1, "image/png", 0, 0, pngOf(translucent(16, 16)))
	pointer := frame(4*time.Second, s.ins("cursor", 2, 3, -1, 0, 0, 16, 16).ins("mouse", 500, 100, 0, 1))
	require.Equal(t, []Kind{KindPointer, KindPlace}, kinds(pointer))
	assert.Equal(t, image.Pt(2, 3), image.Pt(pointer[0].X, pointer[0].Y))
	assert.Equal(t, image.Pt(500, 100), image.Pt(pointer[1].X, pointer[1].Y))
	c.MovePointer(-5, 7)
	moved := frame(5*time.Second, nil)
	require.Equal(t, []Kind{KindPlace}, kinds(moved))
	assert.Equal(t, image.Pt(0, 7), image.Pt(moved[0].X, moved[0].Y))

	// A whole picture every 5 minutes with changes, with the pointer again.
	assert.Equal(t, []Kind{KindTiles}, kinds(frame(299*time.Second, (&script{}).fill(0, 0, 0, 1, 1, maskOver, 1, 1, 1, 255))))
	assert.Empty(t, frame(310*time.Second, nil), "not without changes")
	assert.Equal(t, []Kind{KindScreen, KindPointer, KindPlace}, kinds(frame(311*time.Second, (&script{}).fill(0, 0, 0, 1, 1, maskOver, 2, 1, 1, 255))))
	assert.Equal(t, []Kind{KindTiles}, kinds(frame(312*time.Second, (&script{}).fill(0, 0, 0, 1, 1, maskOver, 3, 1, 1, 255))))

	// A screen that mostly changed is whole; so is one of another size.
	assert.Equal(t, KindScreen, frame(313*time.Second, (&script{}).fill(0, 0, 0, 800, 300, maskOver, 0, 99, 0, 255))[0].Kind)
	resized := frame(314*time.Second, (&script{}).ins("size", 0, 640, 480))
	assert.Equal(t, Event{Kind: KindScreen, Width: 640, Height: 480}, Event{Kind: resized[0].Kind, Width: resized[0].Width, Height: resized[0].Height})

	// The recording shows what the canvas shows.
	_, last := replay(t, rec)
	want := image.NewRGBA(image.Rect(0, 0, 640, 480))
	draw.Draw(want, want.Rect, c.Picture(), image.Point{}, draw.Src)
	p := c.Pointer()
	draw.Draw(want, p.Image.Rect.Add(image.Pt(p.X-p.HotX, p.Y-p.HotY)), p.Image, image.Point{}, draw.Over)
	assert.Less(t, meanDifference(want, last), 3.0)
}

// Tiles that add up to twice the last whole picture make the next change a whole picture, long before 5 minutes.
func TestAWholePictureAfterTilesOfTwiceItsSize(t *testing.T) {
	c := New(DefaultLimits())
	e := NewEncoder(EncoderOptions{})
	require.NoError(t, c.Apply((&script{}).ins("size", 0, 640, 320).fill(0, 0, 0, 640, 320, maskOver, 200, 200, 200, 255).b))
	out, err := e.Frame(nil, c, 0)
	require.NoError(t, err)
	require.Equal(t, KindScreen, Kind(out[0]))
	screens, tiles := 0, 0
	for i := 1; i < 200 && screens == 0; i++ {
		// noise in one tile at a time: a sixth of the screen, never most of it
		r, g := i*37%256, i*91%256
		s := &script{}
		for y := 0; y < 64; y += 2 {
			s.fill(0, (i%10)*64, y, 64, 1, maskOver, r, g, y*4, 255)
		}
		require.NoError(t, c.Apply(s.b))
		out, err = e.Frame(out[:0], c, time.Duration(i)*time.Second)
		require.NoError(t, err)
		if Kind(out[0]) == KindScreen {
			screens++
		} else {
			tiles++
		}
	}
	assert.Equal(t, 1, screens, "a whole picture, well before 5 minutes")
	assert.GreaterOrEqual(t, e.wholeBytes, 1)
	assert.Greater(t, tiles, 1)
}

func TestARecordingOfARealDesktopShowsWhatTheCanvasShows(t *testing.T) {
	text, checkpoints := readCapture(t, "testdata/xrdp.guac.gz", 10)
	c := New(DefaultLimits())
	e := NewEncoder(EncoderOptions{})
	rec := AppendHeader(nil)
	from := 0
	for k, to := range checkpoints {
		require.NoError(t, c.Apply(text[from:to]))
		from = to
		var err error
		rec, err = e.Frame(rec, c, time.Duration(k)*time.Second)
		require.NoError(t, err)
	}
	events, last := replay(t, rec)
	assert.Equal(t, KindScreen, events[0].Kind)
	assert.Less(t, meanDifference(c.Picture(), last), 3.0, "the pointer is small")
	assert.Less(t, len(rec), len(text)/2)
}

func TestTheDecoderChecks(t *testing.T) {
	screen := AppendEvent(nil, Event{Kind: KindScreen, At: time.Second, Width: 100, Height: 50, Image: jpegOf(opaque(100, 50), 50)})
	tiles := AppendEvent(nil, Event{Kind: KindTiles, At: time.Second, X: 64, Y: 0, Width: 36, Height: 50, Image: jpegOf(opaque(36, 50), 50)})
	pointer := AppendEvent(nil, Event{Kind: KindPointer, At: time.Second, X: 1, Y: 1, Image: pngOf(translucent(8, 8))})
	place := AppendEvent(nil, Event{Kind: KindPlace, At: time.Second, X: 5000, Y: 1})
	head := AppendHeader(nil)
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	read := func(b []byte) error {
		d, err := NewDecoder(bytes.NewReader(b))
		if err != nil {
			return err
		}
		d.Images = true
		for {
			if _, err := d.Next(); err != nil {
				if err == io.EOF {
					return nil
				}
				return err
			}
		}
	}
	require.NoError(t, read(join(head, screen, tiles, pointer, place, AppendEvent(nil, Event{Kind: KindPointer, At: 2 * time.Second}))))

	bad := map[string][]byte{
		"no header":         screen,
		"another version":   join([]byte("PDR\x02"), screen),
		"tiles first":       join(head, tiles, screen),
		"outside":           join(head, screen, AppendEvent(nil, Event{Kind: KindTiles, X: 80, Width: 36, Height: 50, At: time.Second, Image: jpegOf(opaque(36, 50), 50)})),
		"a JPEG of a size":  join(head, AppendEvent(nil, Event{Kind: KindScreen, Width: 100, Height: 51, Image: jpegOf(opaque(100, 50), 50)})),
		"not a JPEG":        join(head, AppendEvent(nil, Event{Kind: KindScreen, Width: 100, Height: 50, Image: []byte("hello")})),
		"a PNG for a JPEG":  join(head, AppendEvent(nil, Event{Kind: KindScreen, Width: 8, Height: 8, Image: pngOf(translucent(8, 8))})),
		"back in time":      join(head, screen, AppendEvent(nil, Event{Kind: KindPlace, At: 0})),
		"an unknown kind":   join(head, screen, []byte{9, 0, 0}),
		"cut":               join(head, screen)[:len(head)+len(screen)-5],
		"a large body":      join(head, []byte{1, 0, 0xff, 0xff, 0xff, 0xff, 0x0f}),
		"a large number":    join(head, AppendEvent(nil, Event{Kind: KindPlace, X: 1 << 20})),
		"a hotspot outside": join(head, AppendEvent(nil, Event{Kind: KindPointer, X: 8, Image: pngOf(translucent(8, 8))})),
		"a large pointer":   join(head, AppendEvent(nil, Event{Kind: KindPointer, Image: pngOf(translucent(600, 1))})),
		"a place with more": join(head, []byte{4, 0, 3, 1, 1, 1}),
	}
	for name, b := range bad {
		err := read(b)
		assert.ErrorIs(t, err, ErrFormat, name)
	}

	// A part that starts with a screen can be read alone; one that starts with tiles can't.
	d, err := ResumeDecoder(bytes.NewReader(join(screen, tiles)), Version)
	require.NoError(t, err)
	_, err = d.Next()
	require.NoError(t, err)
	d, err = ResumeDecoder(bytes.NewReader(tiles), Version)
	require.NoError(t, err)
	_, err = d.Next()
	require.ErrorIs(t, err, ErrFormat)
	_, err = ResumeDecoder(bytes.NewReader(nil), 2)
	require.ErrorIs(t, err, ErrFormat)
}

func TestAProgressiveJPEGIsNotAValidRecording(t *testing.T) {
	b := jpegOf(opaque(8, 8), 50)
	b[bytes.Index(b, []byte{0xff, 0xc0})+1] = 0xc2
	_, err := NewDecoder(bytes.NewReader(nil))
	require.ErrorIs(t, err, ErrFormat)
	d, err := NewDecoder(bytes.NewReader(append(AppendHeader(nil), AppendEvent(nil, Event{Kind: KindScreen, Width: 8, Height: 8, Image: b})...)))
	require.NoError(t, err)
	_, err = d.Next()
	require.ErrorIs(t, err, ErrFormat)
}
