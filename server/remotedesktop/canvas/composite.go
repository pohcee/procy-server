package canvas

import (
	"image"
	"image/draw"
)

// Channel masks of the Guacamole protocol, and the canvas composite operations that the browser uses for them
// (Guacamole.Layer). Pixels are premultiplied, as in a canvas.
const (
	maskDestinationIn   = 0x1 // RIN
	maskDestinationOut  = 0x2 // ROUT: guacd clears with it
	maskSourceIn        = 0x4 // IN
	maskSourceAtop      = 0x6 // ATOP
	maskSourceOut       = 0x8 // OUT
	maskDestinationAtop = 0x9 // RATOP: guacd clears its copy of the last frame with it
	maskXor             = 0xA // XOR
	maskDestinationOver = 0xB // ROVER
	maskCopy            = 0xC // SRC
	maskOver            = 0xE // OVER: nearly all that guacd draws
	maskLighter         = 0xF // PLUS
)

// knownMask: the others (0x0, 0x3, 0x5, 0x7, 0xD) have no composite operation in the browser.
func knownMask(m int) bool {
	switch m {
	case maskDestinationIn, maskDestinationOut, maskSourceIn, maskSourceAtop, maskSourceOut, maskDestinationAtop,
		maskXor, maskDestinationOver, maskCopy, maskOver, maskLighter:
		return true
	}
	return false
}

// unbounded: the operation also changes the canvas outside of what is drawn, as if transparent black were drawn
// there, which clears it.
func unbounded(m int) bool {
	switch m {
	case maskDestinationIn, maskSourceIn, maskSourceOut, maskDestinationAtop, maskCopy:
		return true
	}
	return false
}

// premultiply returns a color as a canvas holds it.
func premultiply(r, g, b, a uint8) [4]uint8 {
	return [4]uint8{div255(int(r) * int(a)), div255(int(g) * int(a)), div255(int(b) * int(a)), a}
}

// div255 is x/255, rounded, for x up to 255*255.
func div255(x int) uint8 {
	x += 128
	return uint8((x + x>>8) >> 8) //nolint:gosec // G115: at most 255
}

// blend composes a source pixel with a destination pixel.
func blend(mask int, s, d []uint8) {
	sa, da := int(s[3]), int(d[3])
	var fs, fd int // factors, out of 255
	switch mask {
	case maskDestinationIn:
		fs, fd = 0, sa
	case maskDestinationOut:
		fs, fd = 0, 255-sa
	case maskSourceIn:
		fs, fd = da, 0
	case maskSourceAtop:
		fs, fd = da, 255-sa
	case maskSourceOut:
		fs, fd = 255-da, 0
	case maskDestinationAtop:
		fs, fd = 255-da, sa
	case maskXor:
		fs, fd = 255-da, 255-sa
	case maskDestinationOver:
		fs, fd = 255-da, 255
	case maskCopy:
		fs, fd = 255, 0
	case maskOver:
		fs, fd = 255, 255-sa
	case maskLighter:
		for i := range 4 {
			d[i] = uint8(min(255, int(s[i])+int(d[i]))) //nolint:gosec // G115: at most 255
		}
		return
	}
	for i := range 4 {
		d[i] = uint8(min(255, int(div255(int(s[i])*fs))+int(div255(int(d[i])*fd)))) //nolint:gosec // G115: at most 255
	}
}

// drawImage draws src at r on dst, as drawImage of a canvas does. src.Rect.Min is drawn at r.Min.
func drawImage(dst *image.RGBA, r image.Rectangle, src *image.RGBA, mask int) {
	clip := r.Intersect(dst.Rect)
	if unbounded(mask) {
		clearOutside(dst, clip, nil)
	}
	if clip.Empty() {
		return
	}
	sp := clip.Min.Sub(r.Min).Add(src.Rect.Min)
	n := 4 * clip.Dx()
	for y := 0; y < clip.Dy(); y++ {
		d := dst.Pix[dst.PixOffset(clip.Min.X, clip.Min.Y+y):][:n]
		s := src.Pix[src.PixOffset(sp.X, sp.Y+y):][:n]
		switch mask {
		case maskCopy:
			copy(d, s)
		case maskOver:
			for i := 0; i < n; i += 4 {
				switch a := s[i+3]; a {
				case 255:
					copy(d[i:i+4], s[i:i+4])
				case 0:
					if s[i]|s[i+1]|s[i+2] != 0 { // not premultiplied: lighter than transparent
						blend(mask, s[i:i+4], d[i:i+4])
					}
				default:
					blend(mask, s[i:i+4], d[i:i+4])
				}
			}
		default:
			for i := 0; i < n; i += 4 {
				blend(mask, s[i:i+4], d[i:i+4])
			}
		}
	}
}

// fill fills the rectangles of a path with a color, as fill() of a canvas does (nonzero winding), and returns what it
// changed.
func fill(dst *image.RGBA, path []pathRect, col [4]uint8, mask int) image.Rectangle {
	var bounds image.Rectangle
	for _, p := range path {
		bounds = bounds.Union(p.r.Intersect(dst.Rect))
	}
	var covered []bool // of bounds, when the rectangles are more than one
	if len(path) > 1 && !bounds.Empty() {
		winding := make([]int16, bounds.Dx()*bounds.Dy())
		for _, p := range path {
			r := p.r.Intersect(bounds)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				row := winding[(y-bounds.Min.Y)*bounds.Dx():]
				for x := r.Min.X; x < r.Max.X; x++ {
					row[x-bounds.Min.X] += p.dir
				}
			}
		}
		covered = make([]bool, len(winding))
		for i, w := range winding {
			covered[i] = w != 0
		}
	}
	if unbounded(mask) {
		clearOutside(dst, bounds, covered)
	}
	s := col[:]
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		d := dst.Pix[dst.PixOffset(bounds.Min.X, y):][:4*bounds.Dx()]
		for x := range bounds.Dx() {
			if covered != nil && !covered[(y-bounds.Min.Y)*bounds.Dx()+x] {
				continue
			}
			px := d[4*x : 4*x+4]
			switch {
			case mask == maskCopy, mask == maskOver && col[3] == 255:
				copy(px, s)
			default:
				blend(mask, s, px)
			}
		}
	}
	if unbounded(mask) {
		return dst.Rect
	}
	return bounds
}

// clearOutside makes the pixels of dst outside r transparent, and those inside r that covered leaves out.
func clearOutside(dst *image.RGBA, r image.Rectangle, covered []bool) {
	for y := dst.Rect.Min.Y; y < dst.Rect.Max.Y; y++ {
		row := dst.Pix[dst.PixOffset(dst.Rect.Min.X, y):][:4*dst.Rect.Dx()]
		if y < r.Min.Y || y >= r.Max.Y {
			clear(row)
			continue
		}
		clear(row[:4*(r.Min.X-dst.Rect.Min.X)])
		clear(row[4*(r.Max.X-dst.Rect.Min.X):])
		if covered != nil {
			in := covered[(y-r.Min.Y)*r.Dx():][:r.Dx()]
			for x, ok := range in {
				if !ok {
					clear(row[4*(r.Min.X-dst.Rect.Min.X+x):][:4])
				}
			}
		}
	}
}

// drawSrc copies an image to dst, converted.
func drawSrc(dst *image.RGBA, src image.Image, sp image.Point) {
	draw.Draw(dst, dst.Rect, src, sp, draw.Src)
}
