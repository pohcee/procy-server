package canvas

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"time"
)

// Tile is the side of the squares that the screen is compared in. Changed squares next to each other in a row are
// written as one picture.
const Tile = 64

// EncoderOptions say how pictures are written.
type EncoderOptions struct {
	Quality    int           // of the JPEGs; 50 if 0
	WholeEvery time.Duration // the most time between two whole pictures, if the screen changes; 5 minutes if 0
}

// WholeAfter is how many times the bytes of the last whole picture the tiles since then may take before the next
// change is written as a whole picture: jumping in a replay then reads at most that much before the time it wants,
// and a quiet desktop doesn't pay for whole pictures it doesn't need.
const WholeAfter = 2

// Encoder writes what changes on a canvas as events of a recording (format.go).
type Encoder struct {
	o         EncoderOptions
	prev      *image.RGBA // what the events written show
	lastWhole time.Duration
	// wholeBytes is the size of the last whole picture, tileBytes of the tiles written since
	wholeBytes, tileBytes int
	shape                 int // the pointer's, as last written
	moved                 int
	pointed               bool // a pointer event has been written
	buf                   bytes.Buffer
	runs                  []image.Rectangle
}

// NewEncoder returns an encoder for a new recording.
func NewEncoder(o EncoderOptions) *Encoder {
	if o.Quality <= 0 {
		o.Quality = 50
	}
	if o.WholeEvery <= 0 {
		o.WholeEvery = 5 * time.Minute
	}
	return &Encoder{o: o}
}

// Memory is what the encoder holds, in bytes.
func (e *Encoder) Memory() int64 {
	if e.prev == nil {
		return int64(e.buf.Cap())
	}
	return int64(len(e.prev.Pix) + e.buf.Cap())
}

// Frame appends the events of what changed on the canvas since the last frame. at is the time of the canvas's
// state, since the recording started; it is never less than the last frame's. A canvas without a screen gives
// nothing.
func (e *Encoder) Frame(dst []byte, c *Canvas, at time.Duration) ([]byte, error) {
	changes := c.Changes()
	pic := c.Picture()
	if pic == nil {
		return dst, nil
	}
	size := pic.Rect.Size()
	if size.X > MaxScreen || size.Y > MaxScreen {
		return dst, fmt.Errorf("%w: a screen of %d×%d", ErrLimit, size.X, size.Y)
	}
	whole := e.prev == nil || e.prev.Rect.Size() != size
	e.runs = e.runs[:0]
	if !whole && !changes.Empty() {
		changed := e.compare(pic, changes)
		all := ((size.X + Tile - 1) / Tile) * ((size.Y + Tile - 1) / Tile)
		// A screen that mostly changed is written whole: it costs as much, and replay can start there.
		whole = changed > 0 && (at-e.lastWhole >= e.o.WholeEvery || 4*changed >= 3*all || e.tileBytes >= WholeAfter*e.wholeBytes)
	}
	var err error
	if whole {
		if e.prev == nil || e.prev.Rect.Size() != size {
			e.prev = image.NewRGBA(image.Rectangle{Max: size})
		}
		keep(e.prev, pic, e.prev.Rect)
		if err = e.jpeg(pic); err != nil {
			return dst, err
		}
		dst = AppendEvent(dst, Event{Kind: KindScreen, At: at, Width: size.X, Height: size.Y, Image: e.buf.Bytes()})
		e.lastWhole, e.pointed = at, false
		e.wholeBytes, e.tileBytes = e.buf.Len(), 0
	} else {
		for _, r := range e.runs {
			keep(e.prev, pic, r)
			if err = e.jpeg(pic.SubImage(r.Add(pic.Rect.Min))); err != nil {
				return dst, err
			}
			dst = AppendEvent(dst, Event{Kind: KindTiles, At: at, X: r.Min.X, Y: r.Min.Y, Width: r.Dx(), Height: r.Dy(),
				Image: e.buf.Bytes()})
			e.tileBytes += e.buf.Len()
		}
	}
	p := c.Pointer()
	if !e.pointed || p.Shape != e.shape {
		ev := Event{Kind: KindPointer, At: at}
		if p.Image != nil && p.Image.Rect.Dx() <= MaxPointerSide && p.Image.Rect.Dy() <= MaxPointerSide {
			ev.X = max(0, min(p.HotX, p.Image.Rect.Dx()-1))
			ev.Y = max(0, min(p.HotY, p.Image.Rect.Dy()-1))
			e.buf.Reset()
			if err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&e.buf, p.Image); err != nil {
				return dst, err
			}
			ev.Image = e.buf.Bytes()
		}
		dst = AppendEvent(dst, ev)
	}
	if !e.pointed || p.Moved != e.moved {
		dst = AppendEvent(dst, Event{Kind: KindPlace, At: at, X: clampNumber(p.X), Y: clampNumber(p.Y)})
	}
	e.shape, e.moved, e.pointed = p.Shape, p.Moved, true
	return dst, nil
}

// compare finds the tiles within r that differ from the last frame, joined along their rows into e.runs, and returns
// how many there are.
func (e *Encoder) compare(pic *image.RGBA, r image.Rectangle) int {
	size := pic.Rect.Size()
	count := 0
	for ty := r.Min.Y / Tile * Tile; ty < r.Max.Y; ty += Tile {
		bottom := min(ty+Tile, size.Y)
		run := -1
		for tx := r.Min.X / Tile * Tile; tx < r.Max.X; tx += Tile {
			right := min(tx+Tile, size.X)
			same := true
			for y := ty; y < bottom && same; y++ {
				a := pic.Pix[pic.PixOffset(pic.Rect.Min.X+tx, pic.Rect.Min.Y+y):][:4*(right-tx)]
				b := e.prev.Pix[e.prev.PixOffset(tx, y):][:4*(right-tx)]
				same = bytes.Equal(a, b)
			}
			switch {
			case !same && run < 0:
				run = tx
				count++
			case !same:
				count++
			case run >= 0:
				e.runs = append(e.runs, image.Rect(run, ty, tx, bottom))
				run = -1
			}
		}
		if run >= 0 {
			e.runs = append(e.runs, image.Rect(run, ty, min((r.Max.X+Tile-1)/Tile*Tile, size.X), bottom))
		}
	}
	return count
}

// jpeg encodes img, at a lower quality if it wouldn't fit an event (noise on a large screen).
func (e *Encoder) jpeg(img image.Image) error {
	for _, q := range []int{e.o.Quality, 20, 5} {
		e.buf.Reset()
		if err := jpeg.Encode(&e.buf, img, &jpeg.Options{Quality: min(q, e.o.Quality)}); err != nil {
			return err
		}
		if e.buf.Len() <= maxBody-64 {
			return nil
		}
	}
	return fmt.Errorf("%w: a picture of %d bytes", ErrLimit, e.buf.Len())
}

// keep copies r of pic, whose origin may not be 0, to prev.
func keep(prev, pic *image.RGBA, r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(prev.Pix[prev.PixOffset(r.Min.X, y):][:4*r.Dx()],
			pic.Pix[pic.PixOffset(pic.Rect.Min.X+r.Min.X, pic.Rect.Min.Y+y):][:4*r.Dx()])
	}
}
