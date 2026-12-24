package canvas

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"time"
)

// The format of a desktop recording, version 1.
//
// A recording is a header and then events in the order of their time. The header is the 4 bytes "PDR" and the
// version, 1. An event is:
//
//	kind  1 byte
//	at    uvarint (encoding/binary): milliseconds since the recording started, never less than the event before's
//	size  uvarint: the length of body, at most 16 MiB
//	body  the numbers of the kind as uvarints, then an image if it has one
//
// Kinds:
//
//	1 screen   width, height, JPEG. The whole screen, which has this size until the next screen event. Replay can
//	           start at any screen event, with the pointer events of the same time that follow it.
//	2 tiles    x, y, width, height, JPEG. A part of the screen that changed, drawn over what is there. Within the
//	           screen; there is a screen event before it.
//	3 pointer  hotspot x, y, PNG with transparency. The pointer's shape, at most 512×512, the hotspot within it.
//	           Without the PNG: no pointer is shown.
//	4 place    x, y. Where the pointer's hotspot is. It may be outside the screen.
//
// A JPEG is baseline, of exactly the width and height before it. A player draws a screen event on a cleared canvas,
// tiles over it, and the pointer on top. A recording may be stored in parts split between events; a part that starts
// with a screen event can be replayed on its own (ResumeDecoder). Unknown kinds are an error: a new kind is a new
// version.
const (
	Version   = 1
	magic     = "PDR"
	maxBody   = 16 << 20
	maxNumber = 1 << 16
	// MaxScreen is the most width and height of a screen; MaxPointerSide of the pointer's picture.
	MaxScreen      = 4096
	MaxPointerSide = 512
)

// clampNumber keeps a number that the person or the remote machine chose within what the format can hold.
func clampNumber(v int) int { return max(0, min(v, maxNumber)) }

// Kind is the kind of an event.
type Kind byte

// Kinds of events.
const (
	KindScreen  Kind = 1
	KindTiles   Kind = 2
	KindPointer Kind = 3
	KindPlace   Kind = 4
)

// Event is an event of a recording.
type Event struct {
	Kind Kind
	At   time.Duration // since the recording started, in milliseconds
	// X and Y are where tiles go, the pointer's hotspot, or the pointer's place.
	X, Y int
	// Width and Height are the size of the screen or of the tiles.
	Width, Height int
	// Image is the JPEG of a screen or tiles, or the PNG of the pointer. A decoder's is valid until its next event.
	Image []byte
}

// ErrFormat: not a valid recording.
var ErrFormat = errors.New("not a valid desktop recording")

// AppendHeader appends the header of a recording.
func AppendHeader(b []byte) []byte {
	return append(append(b, magic...), Version)
}

// AppendEvent appends an event.
func AppendEvent(b []byte, e Event) []byte {
	var numbers []int
	switch e.Kind {
	case KindScreen:
		numbers = []int{e.Width, e.Height}
	case KindTiles:
		numbers = []int{e.X, e.Y, e.Width, e.Height}
	case KindPointer, KindPlace:
		numbers = []int{e.X, e.Y}
	}
	var head [4 * binary.MaxVarintLen64]byte
	n := 0
	for _, v := range numbers {
		n += binary.PutUvarint(head[n:], uint64(max(v, 0)))
	}
	b = append(b, byte(e.Kind))
	b = binary.AppendUvarint(b, uint64(max(e.At.Milliseconds(), 0)))
	b = binary.AppendUvarint(b, uint64(n+len(e.Image)))
	b = append(b, head[:n]...)
	return append(b, e.Image...)
}

// Decoder reads a recording and checks that it is valid, also with respect to the events before.
type Decoder struct {
	r       *bufio.Reader
	at      time.Duration
	w, h    int // of the screen, 0 before the first screen event
	body    []byte
	started bool // a screen event has been read
	// Images: decode the images too, not just their headers.
	Images bool
}

// NewDecoder starts reading a recording at its header.
func NewDecoder(r io.Reader) (*Decoder, error) {
	d := &Decoder{r: bufio.NewReader(r)}
	var head [len(magic) + 1]byte
	if _, err := io.ReadFull(d.r, head[:]); err != nil {
		return nil, fmt.Errorf("%w: no header", ErrFormat)
	}
	if string(head[:len(magic)]) != magic {
		return nil, fmt.Errorf("%w: no header", ErrFormat)
	}
	if head[len(magic)] != Version {
		return nil, fmt.Errorf("%w: version %d", ErrFormat, head[len(magic)])
	}
	return d, nil
}

// ResumeDecoder reads a part of a recording of a version, which must start with a screen event.
func ResumeDecoder(r io.Reader, version int) (*Decoder, error) {
	if version != Version {
		return nil, fmt.Errorf("%w: version %d", ErrFormat, version)
	}
	return &Decoder{r: bufio.NewReader(r)}, nil
}

// ContinueDecoder reads a part of a recording of a version that comes after a screen of width×height (0×0: none
// yet), so that it may start with tiles.
func ContinueDecoder(r io.Reader, version, width, height int) (*Decoder, error) {
	d, err := ResumeDecoder(r, version)
	if err != nil {
		return nil, err
	}
	if width > 0 && height > 0 {
		d.w, d.h, d.started = width, height, true
	}
	return d, nil
}

// Screen is the size of the screen after the events read so far, 0×0 before the first screen event.
func (d *Decoder) Screen() (width, height int) { return d.w, d.h }

// Head returns the kind and time of the first event in b, which holds whole events (a frame Write got).
func Head(b []byte) (Kind, time.Duration, bool) {
	if len(b) < 2 {
		return 0, 0, false
	}
	ms, n := binary.Uvarint(b[1:])
	if n <= 0 || ms > 1<<40 {
		return 0, 0, false
	}
	return Kind(b[0]), time.Duration(ms) * time.Millisecond, true //nolint:gosec // G115: bounded above
}

// IsHeader is true if b is the header of a recording, as Write gets it first.
func IsHeader(b []byte) bool {
	return len(b) == len(magic)+1 && string(b[:len(magic)]) == magic
}

// Next returns the next event, or io.EOF after the last.
func (d *Decoder) Next() (Event, error) {
	kind, err := d.r.ReadByte()
	if err == io.EOF {
		return Event{}, io.EOF
	}
	if err != nil {
		return Event{}, err
	}
	ms, err := binary.ReadUvarint(d.r)
	if err != nil || ms > 1<<40 {
		return Event{}, fmt.Errorf("%w: a time", ErrFormat)
	}
	size, err := binary.ReadUvarint(d.r)
	if err != nil || size > maxBody {
		return Event{}, fmt.Errorf("%w: a size", ErrFormat)
	}
	at := time.Duration(ms) * time.Millisecond
	if at < d.at {
		return Event{}, fmt.Errorf("%w: an event before the one before it", ErrFormat)
	}
	if cap(d.body) < int(size) {
		d.body = make([]byte, size)
	}
	body := d.body[:size]
	if _, err := io.ReadFull(d.r, body); err != nil {
		return Event{}, fmt.Errorf("%w: it ends within an event", ErrFormat)
	}
	e := Event{Kind: Kind(kind), At: at}
	switch e.Kind {
	case KindScreen:
		err = d.screen(&e, body)
	case KindTiles:
		err = d.tiles(&e, body)
	case KindPointer:
		err = d.pointer(&e, body)
	case KindPlace:
		var rest []byte
		rest, err = numbers(body, &e.X, &e.Y)
		if err == nil && len(rest) > 0 {
			err = fmt.Errorf("%w: a place", ErrFormat)
		}
	default:
		err = fmt.Errorf("%w: an event of kind %d", ErrFormat, kind)
	}
	if err != nil {
		return Event{}, err
	}
	d.at = at
	return e, nil
}

func (d *Decoder) screen(e *Event, body []byte) error {
	rest, err := numbers(body, &e.Width, &e.Height)
	if err != nil {
		return err
	}
	if e.Width < 1 || e.Height < 1 || e.Width > MaxScreen || e.Height > MaxScreen {
		return fmt.Errorf("%w: a screen of %d×%d", ErrFormat, e.Width, e.Height)
	}
	if err := d.checkJPEG(rest, e.Width, e.Height); err != nil {
		return err
	}
	e.Image = rest
	d.w, d.h, d.started = e.Width, e.Height, true
	return nil
}

func (d *Decoder) tiles(e *Event, body []byte) error {
	rest, err := numbers(body, &e.X, &e.Y, &e.Width, &e.Height)
	if err != nil {
		return err
	}
	if !d.started {
		return fmt.Errorf("%w: tiles before a screen", ErrFormat)
	}
	if e.Width < 1 || e.Height < 1 || e.X+e.Width > d.w || e.Y+e.Height > d.h {
		return fmt.Errorf("%w: tiles outside the screen", ErrFormat)
	}
	if err := d.checkJPEG(rest, e.Width, e.Height); err != nil {
		return err
	}
	e.Image = rest
	return nil
}

func (d *Decoder) pointer(e *Event, body []byte) error {
	rest, err := numbers(body, &e.X, &e.Y)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		return nil // none
	}
	config, err := png.DecodeConfig(bytes.NewReader(rest))
	if err != nil {
		return fmt.Errorf("%w: a pointer", ErrFormat)
	}
	e.Width, e.Height = config.Width, config.Height
	if e.Width < 1 || e.Height < 1 || e.Width > MaxPointerSide || e.Height > MaxPointerSide || e.X >= e.Width || e.Y >= e.Height {
		return fmt.Errorf("%w: a pointer of %d×%d", ErrFormat, e.Width, e.Height)
	}
	if d.Images {
		img, err := png.Decode(bytes.NewReader(rest))
		if err != nil || img.Bounds() != image.Rect(0, 0, e.Width, e.Height) {
			return fmt.Errorf("%w: a pointer", ErrFormat)
		}
	}
	e.Image = rest
	return nil
}

func (d *Decoder) checkJPEG(b []byte, w, h int) error {
	if progressiveJPEG(b) {
		return fmt.Errorf("%w: a progressive JPEG", ErrFormat)
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || config.Width != w || config.Height != h {
		return fmt.Errorf("%w: a JPEG that is not of its size", ErrFormat)
	}
	if d.Images {
		img, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil || img.Bounds() != image.Rect(0, 0, w, h) {
			return fmt.Errorf("%w: a JPEG", ErrFormat)
		}
	}
	return nil
}

// numbers reads uvarints of at most maxNumber.
func numbers(b []byte, to ...*int) ([]byte, error) {
	for _, p := range to {
		v, n := binary.Uvarint(b)
		if n <= 0 || v > maxNumber {
			return nil, fmt.Errorf("%w: a number", ErrFormat)
		}
		*p, b = int(v), b[n:]
	}
	return b, nil
}
