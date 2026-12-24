// Package canvas follows what guacd draws for a remote desktop, as the browser's Guacamole client does, so that the
// picture can be recorded without the Guacamole client. It understands what guacd's RDP support sends (guacd 1.6):
// layers and buffers, images (PNG, JPEG, WebP), copies, filled rectangles, the pointer, and nothing more. Drawing that
// it doesn't follow is an error rather than a wrong picture. Clipboard, sound, files and keys are not kept: their data
// is dropped without being looked at.
//
// What it is given comes from a machine that may be hostile: every size is checked before memory is taken, and
// Limits caps the whole. Errors, never panics.
package canvas

import (
	"errors"
	"fmt"
	"image"
)

// Errors of Apply. The canvas can't be used after one.
var (
	// ErrUnsupported: drawing that the canvas doesn't follow.
	ErrUnsupported = errors.New("the remote desktop drew something that can't be recorded")
	// ErrLimit: more than Limits allows.
	ErrLimit = errors.New("the remote desktop's picture is too large to record")
	// ErrInvalid: not what guacd sends.
	ErrInvalid = errors.New("the remote desktop sent a picture that is not valid")
	// ErrBehind: of a follower, drawing fell too far behind the desktop (FollowerOptions.MaxWait).
	ErrBehind = errors.New("the recording could not keep up with the desktop")
)

// Limits bound what the canvas holds.
type Limits struct {
	MaxSide       int   // width and height of a layer or an image
	MaxScreen     int   // pixels of the screen (the default layer)
	MaxPointer    int   // width and height of the pointer
	MaxLayers     int   // layers and buffers besides the default layer
	MaxStreams    int   // images being received at once
	MaxImageBytes int   // one image as sent
	MaxPending    int   // drawing waiting for an image to arrive
	MaxPath       int   // rectangles of one fill
	MaxMemory     int64 // pixels of all layers, images being received and the decoding of one
}

// DefaultLimits fit a desktop of up to 4096×2160 (remotedesktop.FitSize gives 3840×2160 at most), which takes about
// 71 MB with guacd's copy of the last frame, and 142 MB more while an image as large is decoded (DesktopMemory). A
// larger screen is refused. A desktop of 1920×1080 takes about 17 MB, and 33 MB more while decoding.
func DefaultLimits() Limits {
	return Limits{
		MaxSide:       4096,
		MaxScreen:     4096 * 2176,
		MaxPointer:    512,
		MaxLayers:     4096, // guacd leaves a pointer picture or two behind each time the desktop is resized; MaxMemory bounds them
		MaxStreams:    64,
		MaxImageBytes: 32 << 20,
		MaxPending:    16384,
		MaxPath:       4096,
		MaxMemory:     224 << 20,
	}
}

// maxVisible is how many visible layers there may be besides the default one: drawing the picture goes through all
// layers for each of them. guacd's RDP support makes none.
const maxVisible = 64

// Canvas is the picture of one desktop. Its methods must not be called concurrently.
type Canvas struct {
	lim     Limits
	layers  map[int]*layer // the default layer is 0, visible layers above, buffers below
	root    *layer
	streams map[int]*stream
	pending []op // drawing in the order it came; the first may wait for its image
	err     error

	used int64 // memory: layers and images being received
	peak int64 // the most of used
	work int64 // pixels drawn, decoded or moved, what drawing costs
	// grow, if not nil, is told what the canvas will hold, and the size of the screen it will have, before it takes
	// memory; an error refuses it.
	grow  func(used, screen int64) error
	order int // for siblings of the same z, the one placed last is on top

	pointer pointer
	synced  bool // the last instruction ended a frame

	dirty   image.Rectangle // of the picture, since Changes
	visible int             // visible layers besides the default one

	el [][]byte
}

// pointer is what the browser shows as the pointer: a layer of its own, and where it is.
type pointer struct {
	l          *layer
	hotX, hotY int
	x, y       int
	shape      int // counts changes of l and the hotspot
	moved      int // counts changes of x and y
}

// op is drawing that the browser does in order. If img is set, it waits until that image has arrived.
type op struct {
	img *stream
	run func() error
}

// New returns an empty canvas.
func New(lim Limits) *Canvas {
	c := &Canvas{lim: lim}
	c.Reset()
	return c
}

// Reset empties the canvas, as a new connection to guacd starts with an empty screen. It also clears an error.
func (c *Canvas) Reset() {
	c.root = &layer{index: 0, alpha: 255, pathClosed: true}
	c.layers = map[int]*layer{0: c.root}
	c.streams = map[int]*stream{}
	c.pending = nil
	c.err = nil
	c.used = 0
	c.visible = 0
	c.synced = true
	shape := c.pointer.shape + 1
	c.pointer = pointer{l: &layer{index: 0, alpha: 255, pathClosed: true}, shape: shape, moved: c.pointer.moved + 1}
	c.dirty = image.Rect(0, 0, 1<<30, 1<<30)
}

// Err is the error that stopped the canvas, nil if none did.
func (c *Canvas) Err() error { return c.err }

// Apply follows one or more whole instructions, as guacd sent them.
func (c *Canvas) Apply(p []byte) error {
	if c.err != nil {
		return c.err
	}
	for len(p) > 0 {
		var err error
		if p, err = c.next(p); err != nil {
			return err
		}
	}
	return nil
}

// next follows the first instruction of p, and returns the rest.
func (c *Canvas) next(p []byte) ([]byte, error) {
	if c.err != nil {
		return nil, c.err
	}
	var err error
	c.el, p, err = split(p, c.el[:0])
	if err == nil {
		err = c.instruction(c.el)
	}
	if err != nil {
		c.err = err
		c.pending = nil
		c.streams = map[int]*stream{}
		return nil, err
	}
	return p, nil
}

// Synced is true when the picture is whole: guacd ended a frame and nothing waits for an image.
func (c *Canvas) Synced() bool { return c.synced && len(c.pending) == 0 }

// Memory is what the canvas holds now, in bytes.
func (c *Canvas) Memory() int64 { return c.used }

// Size is the size of the screen.
func (c *Canvas) Size() (width, height int) { return c.root.w, c.root.h }

func (c *Canvas) instruction(el [][]byte) error {
	args := el[1:]
	switch opcode := string(el[0]); opcode {
	case "sync":
		c.synced = true
		return nil
	case "size":
		return c.size(args)
	case "img":
		return c.img(args)
	case "blob":
		return c.blob(args)
	case "end":
		return c.end(args)
	case "copy":
		return c.copy(args)
	case "rect":
		return c.rect(args)
	case "cfill":
		return c.cfill(args)
	case "cursor":
		return c.cursor(args)
	case "mouse":
		return c.mouse(args)
	case "dispose":
		return c.dispose(args)
	case "move":
		return c.move(args)
	case "shade":
		return c.shade(args)

	// Streams that are not pictures: their data is dropped, and they may not take the place of an image.
	case "audio", "clipboard", "file", "pipe", "argv":
		return c.otherStream(args, 0)
	case "body":
		return c.otherStream(args, 1)

	// Nothing to draw: the connection, its users and its state.
	case "ack", "args", "disconnect", "error", "filesystem", "key", "log", "msg", "name", "nop", "ready", "required",
		"set", "touch", "undefine":
		// set: of the layer properties, "miter-limit" changes only lines, which are refused, and "multi-touch" nothing.
		return nil
	}
	// Drawing that guacd's RDP support doesn't do (paths, lines, transforms, raster operations, the old image
	// instructions, nested instructions, video played into a layer), and whatever else could draw.
	return fmt.Errorf("%w (%.32q)", ErrUnsupported, el[0])
}

// layerAt returns the layer of an index, made if it doesn't exist, as the browser does.
func (c *Canvas) layerAt(index int) (*layer, error) {
	if l := c.layers[index]; l != nil {
		return l, nil
	}
	if len(c.layers) > c.lim.MaxLayers {
		return nil, fmt.Errorf("%w: too many layers", ErrLimit)
	}
	l := &layer{index: index, alpha: 255, pathClosed: true, autosize: index < 0}
	if index > 0 { // the size of the screen, on top of it
		if c.visible >= maxVisible {
			return nil, fmt.Errorf("%w: too many visible layers", ErrLimit)
		}
		if err := c.resize(l, c.root.w, c.root.h); err != nil {
			return nil, err
		}
		c.order++
		l.parent, l.order = c.root, c.order
		c.visible++
		c.changedAll()
	}
	c.layers[index] = l
	return l, nil
}

// schedule runs drawing now, or after the drawing that waits for an image.
func (c *Canvas) schedule(o op) error {
	c.synced = false // until guacd ends the frame this belongs to
	if len(c.pending) == 0 && (o.img == nil || o.img.done) {
		return o.run()
	}
	if len(c.pending) >= c.lim.MaxPending {
		return fmt.Errorf("%w: too much drawing waits for an image", ErrLimit)
	}
	c.pending = append(c.pending, o)
	return nil
}

// drain runs the drawing that no longer waits.
func (c *Canvas) drain() error {
	for len(c.pending) > 0 {
		o := c.pending[0]
		if o.img != nil && !o.img.done {
			return nil
		}
		c.pending[0] = op{}
		c.pending = c.pending[1:]
		if err := o.run(); err != nil {
			return err
		}
	}
	c.pending = nil
	return nil
}

func (c *Canvas) size(args [][]byte) error {
	var index, w, h int
	if err := ints(args, &index, &w, &h); err != nil {
		return err
	}
	l, err := c.layerAt(index)
	if err != nil {
		return err
	}
	return c.schedule(op{run: func() error { return c.resize(l, w, h) }})
}

// resize changes the size of a layer as Guacamole.Layer.resize does.
func (c *Canvas) resize(l *layer, w, h int) error {
	if w == l.w && h == l.h {
		return nil
	}
	if w < 0 || h < 0 || w > c.lim.MaxSide || h > c.lim.MaxSide {
		return fmt.Errorf("%w: a layer of %d×%d", ErrLimit, w, h)
	}
	if l == c.root && c.lim.MaxScreen > 0 && w*h > c.lim.MaxScreen {
		return fmt.Errorf("%w: a screen of %d×%d", ErrLimit, w, h)
	}
	cw, ch := roundCanvas(w), roundCanvas(h)
	if cw != l.cw || ch != l.ch {
		if l.drawn && l.pix != nil && (min(l.w, w) == 0 || min(l.h, h) == 0) {
			// The browser fails to keep nothing of a layer that was drawn on (Guacamole.Layer.resize), and draws no
			// more.
			return fmt.Errorf("%w: a layer that was drawn on made empty", ErrInvalid)
		}
		grow := int64(cw)*int64(ch)*4 - l.bytes()
		screen := c.root.bytes()
		if l == c.root {
			screen = int64(cw) * int64(ch) * 4
		}
		if err := c.takeAs(grow, screen); err != nil {
			return err
		}
		old := l.pix
		l.pix, l.cw, l.ch = nil, cw, ch
		c.cost(image.Rect(0, 0, cw, ch))
		if cw > 0 && ch > 0 {
			l.pix = image.NewRGBA(image.Rect(0, 0, cw, ch))
			if old != nil { // what was within the old size and still is
				keep := image.Rect(0, 0, min(l.w, w), min(l.h, h)).Intersect(old.Rect)
				for y := keep.Min.Y; y < keep.Max.Y; y++ {
					copy(l.pix.Pix[l.pix.PixOffset(0, y):l.pix.PixOffset(keep.Max.X, y)],
						old.Pix[old.PixOffset(0, y):old.PixOffset(keep.Max.X, y)])
				}
			}
		}
		l.path = nil // a canvas that changes its size forgets its path
	} else {
		l.path, l.pathClosed = nil, false // Layer.reset
	}
	l.w, l.h = w, h
	c.changed(l, image.Rect(0, 0, 1<<30, 1<<30))
	return nil
}

// fit makes a buffer large enough for what is drawn on it, as Guacamole.Layer's autosize does.
func (c *Canvas) fit(l *layer, x, y, w, h int) error {
	if !l.autosize {
		return nil
	}
	return c.resize(l, max(l.w, x+w), max(l.h, y+h))
}

func (c *Canvas) take(n int64) error { return c.takeAs(n, c.root.bytes()) }

func (c *Canvas) takeAs(n, screen int64) error {
	if c.used+n > c.lim.MaxMemory {
		return fmt.Errorf("%w: more than %d MB", ErrLimit, c.lim.MaxMemory>>20)
	}
	if c.grow != nil && n > 0 {
		if err := c.grow(c.used+n, screen); err != nil {
			return err
		}
	}
	c.used += n
	c.peak = max(c.peak, c.used)
	return nil
}

// Work is what the canvas has done so far, in pixels drawn, decoded or moved: what an instruction costs, which its
// size doesn't tell (a copy of the whole screen is 50 bytes).
func (c *Canvas) Work() int64 { return c.work }

// cost counts the pixels of a rectangle as work.
func (c *Canvas) cost(r image.Rectangle) { c.work += int64(r.Dx()) * int64(r.Dy()) }

// PeakMemory is the most that the canvas has held, in bytes.
func (c *Canvas) PeakMemory() int64 { return c.peak }

// roundCanvas is the size of the browser's canvas for a layer: a multiple of 64.
func roundCanvas(n int) int { return (n + 63) &^ 63 }

func (c *Canvas) copy(args [][]byte) error {
	var srcIndex, sx, sy, sw, sh, mask, dstIndex, dx, dy int
	if err := ints(args, &srcIndex, &sx, &sy, &sw, &sh, &mask, &dstIndex, &dx, &dy); err != nil {
		return err
	}
	if !knownMask(mask) {
		return fmt.Errorf("%w (copy with channel mask %d)", ErrUnsupported, mask)
	}
	src, err := c.layerAt(srcIndex)
	if err != nil {
		return err
	}
	dst, err := c.layerAt(dstIndex)
	if err != nil {
		return err
	}
	return c.schedule(op{run: func() error { return c.copyRect(src, sx, sy, sw, sh, dst, dx, dy, mask) }})
}

// copyRect is Guacamole.Layer.copy.
func (c *Canvas) copyRect(src *layer, sx, sy, sw, sh int, dst *layer, dx, dy, mask int) error {
	if sw < 0 || sh < 0 {
		return fmt.Errorf("%w: a copy of a negative size", ErrInvalid)
	}
	if sx >= src.cw || sy >= src.ch {
		return nil
	}
	sw, sh = min(sw, src.cw-sx), min(sh, src.ch-sy)
	if sw == 0 || sh == 0 {
		return nil
	}
	if src.pix == nil {
		return fmt.Errorf("%w: a copy from an empty layer", ErrInvalid) // the browser stops there
	}
	// drawImage clips the source to the canvas it comes from, and the destination with it.
	from := image.Rect(sx, sy, sx+sw, sy+sh)
	clipped := from.Intersect(src.pix.Rect)
	if clipped.Empty() {
		return nil
	}
	dx, dy = dx+clipped.Min.X-sx, dy+clipped.Min.Y-sy
	if err := c.fit(dst, dx, dy, clipped.Dx(), clipped.Dy()); err != nil {
		return err
	}
	if dst.pix == nil {
		return nil
	}
	img := src.pix.SubImage(clipped).(*image.RGBA)
	c.cost(clipped)
	if unbounded(mask) {
		c.cost(dst.pix.Rect)
	}
	if src == dst { // drawn as it was before
		c.cost(clipped)
		tmp := image.NewRGBA(image.Rect(0, 0, clipped.Dx(), clipped.Dy()))
		for y := 0; y < clipped.Dy(); y++ {
			copy(tmp.Pix[y*tmp.Stride:], img.Pix[y*img.Stride:y*img.Stride+4*clipped.Dx()])
		}
		img = tmp
	}
	r := image.Rect(dx, dy, dx+clipped.Dx(), dy+clipped.Dy())
	dst.drawn = true
	drawImage(dst.pix, r, img, mask)
	c.changed(dst, r, mask)
	return nil
}

func (c *Canvas) rect(args [][]byte) error {
	var index, x, y, w, h int
	if err := ints(args, &index, &x, &y, &w, &h); err != nil {
		return err
	}
	l, err := c.layerAt(index)
	if err != nil {
		return err
	}
	return c.schedule(op{run: func() error {
		if l.pathClosed {
			l.path, l.pathClosed = l.path[:0], false
		}
		if err := c.fit(l, x, y, w, h); err != nil {
			return err
		}
		if len(l.path) >= c.lim.MaxPath {
			return fmt.Errorf("%w: a path of too many rectangles", ErrLimit)
		}
		// A rectangle of a negative width or height goes the other way round: where it overlaps one that doesn't,
		// nothing is filled.
		dir := int16(1)
		if w < 0 != (h < 0) {
			dir = -1
		}
		l.path = append(l.path, pathRect{image.Rect(x, y, x+w, y+h), dir})
		return nil
	}})
}

func (c *Canvas) cfill(args [][]byte) error {
	var mask, index, r, g, b, a int
	if err := ints(args, &mask, &index, &r, &g, &b, &a); err != nil {
		return err
	}
	if !knownMask(mask) {
		return fmt.Errorf("%w (cfill with channel mask %d)", ErrUnsupported, mask)
	}
	l, err := c.layerAt(index)
	if err != nil {
		return err
	}
	col := premultiply(clampByte(r), clampByte(g), clampByte(b), clampByte(a))
	return c.schedule(op{run: func() error {
		// A fill doesn't begin a new path: guacd fills the same rectangle twice to clear it first.
		l.pathClosed, l.drawn = true, true
		if l.pix == nil {
			return nil
		}
		if len(l.path) > 1 { // fill counts the windings of each pixel
			var bounds image.Rectangle
			for _, p := range l.path {
				bounds = bounds.Union(p.r.Intersect(l.pix.Rect))
			}
			n := int64(bounds.Dx()) * int64(bounds.Dy()) * 3
			if err := c.take(n); err != nil {
				return err
			}
			defer func() { c.used -= n }()
		}
		area := fill(l.pix, l.path, col, mask)
		c.cost(area)
		for _, p := range l.path {
			c.cost(p.r.Intersect(l.pix.Rect))
		}
		c.changed(l, area, mask)
		return nil
	}})
}

func (c *Canvas) cursor(args [][]byte) error {
	var hotX, hotY, index, sx, sy, sw, sh int
	if err := ints(args, &hotX, &hotY, &index, &sx, &sy, &sw, &sh); err != nil {
		return err
	}
	src, err := c.layerAt(index)
	if err != nil {
		return err
	}
	return c.schedule(op{run: func() error {
		if sw > c.lim.MaxPointer || sh > c.lim.MaxPointer {
			return fmt.Errorf("%w: a pointer of %d×%d", ErrLimit, sw, sh)
		}
		p := &c.pointer
		p.hotX, p.hotY = hotX, hotY
		p.shape++
		// The pointer is a layer of the browser's that is resized, and replaced where the source has something.
		if err := c.resize(p.l, sw, sh); err != nil {
			return err
		}
		return c.copyRect(src, sx, sy, sw, sh, p.l, 0, 0, maskCopy)
	}})
}

func (c *Canvas) mouse(args [][]byte) error {
	var x, y int
	if err := ints(args[:min(len(args), 2)], &x, &y); err != nil {
		return err
	}
	c.MovePointer(x, y) // at once, as the browser does
	return nil
}

// MovePointer sets where the pointer is. guacd tells where it is only to those who don't move it: the person's own
// movements are known from what the browser sends.
func (c *Canvas) MovePointer(x, y int) {
	// far outside any screen is as good as the edge of the format
	x, y = max(-1, min(x, maxNumber)), max(-1, min(y, maxNumber))
	if c.pointer.x != x || c.pointer.y != y {
		c.pointer.x, c.pointer.y = x, y
		c.pointer.moved++
	}
}

func (c *Canvas) dispose(args [][]byte) error {
	var index int
	if err := ints(args[:min(len(args), 1)], &index); err != nil {
		return err
	}
	switch {
	case index > 0:
		l, err := c.layerAt(index)
		if err != nil {
			return err
		}
		delete(c.layers, index)
		return c.schedule(op{run: func() error {
			if !l.disposed {
				l.disposed, l.parent = true, nil
				c.visible--
				c.used -= l.bytes()
				l.pix, l.cw, l.ch = nil, 0, 0
				c.changedAll()
			}
			return nil
		}})
	case index < 0:
		if l := c.layers[index]; l != nil {
			delete(c.layers, index)
			return c.schedule(op{run: func() error {
				c.used -= l.bytes()
				l.pix, l.cw, l.ch = nil, 0, 0
				return nil
			}})
		}
	}
	return nil // the default layer stays
}

func (c *Canvas) move(args [][]byte) error {
	var index, parentIndex, x, y, z int
	if err := ints(args, &index, &parentIndex, &x, &y, &z); err != nil {
		return err
	}
	if index <= 0 || parentIndex < 0 {
		return nil // as the browser: only visible layers move, and only into visible layers
	}
	l, err := c.layerAt(index)
	if err != nil {
		return err
	}
	parent, err := c.layerAt(parentIndex)
	if err != nil {
		return err
	}
	return c.schedule(op{run: func() error {
		for p := parent; p != nil; p = p.parent {
			if p == l {
				return fmt.Errorf("%w: a layer moved into itself", ErrInvalid)
			}
		}
		if l.disposed {
			return nil
		}
		if l.parent != parent {
			c.order++
			l.parent, l.order = parent, c.order
		}
		l.x, l.y, l.z = x, y, z
		c.changedAll()
		return nil
	}})
}

func (c *Canvas) shade(args [][]byte) error {
	var index, a int
	if err := ints(args, &index, &a); err != nil {
		return err
	}
	if index < 0 {
		return nil // buffers have no opacity
	}
	l, err := c.layerAt(index)
	if err != nil {
		return err
	}
	return c.schedule(op{run: func() error {
		l.alpha = int(clampByte(a))
		c.changedAll()
		return nil
	}})
}

// changed notes drawing on a layer. Drawing with a mode that clears what is outside changed the whole layer.
func (c *Canvas) changed(l *layer, r image.Rectangle, mask ...int) {
	if len(mask) > 0 && unbounded(mask[0]) {
		r = image.Rect(0, 0, 1<<30, 1<<30)
	}
	switch {
	case l == c.root:
		c.dirty = c.dirty.Union(r)
	case l.index > 0 && !l.disposed:
		c.changedAll() // drawing on a visible layer is rare: the whole screen is compared
	}
}

func (c *Canvas) changedAll() {
	c.dirty = image.Rect(0, 0, 1<<30, 1<<30)
}

// layer is a Guacamole.Layer: a canvas whose size is a multiple of 64 and at least the layer's.
type layer struct {
	index      int
	w, h       int // the layer's size
	cw, ch     int // its canvas's
	pix        *image.RGBA
	autosize   bool       // a buffer grows with what is drawn on it
	drawn      bool       // something was drawn on it
	path       []pathRect // what the next fill fills
	pathClosed bool       // the next rectangle starts a new path

	// Visible layers: where they are, above which ones.
	parent   *layer
	x, y, z  int
	order    int
	alpha    int
	disposed bool
}

// pathRect is a rectangle of a path, and the direction it goes round in.
type pathRect struct {
	r   image.Rectangle
	dir int16
}

func (l *layer) bytes() int64 { return int64(l.cw) * int64(l.ch) * 4 }

func clampByte(v int) uint8 { return uint8(max(0, min(255, v))) }
