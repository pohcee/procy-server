package canvas

import (
	"image"
	"slices"
)

// Picture returns what the screen shows, without the pointer: the default layer and the visible layers on it. It is
// valid until the next call of a method of the canvas, and nil before the screen has a size.
func (c *Canvas) Picture() *image.RGBA {
	w, h := c.root.w, c.root.h
	if w <= 0 || h <= 0 || c.root.pix == nil {
		return nil
	}
	screen := image.Rect(0, 0, w, h)
	if c.visible == 0 && c.root.alpha == 255 {
		return c.root.pix.SubImage(screen).(*image.RGBA)
	}
	flat := image.NewRGBA(screen) // rare: guacd's RDP support draws on the default layer only
	c.drawLayer(flat, c.root, image.Point{}, 255, screen)
	return flat
}

// Changes returns what may have changed on the screen since the last call.
func (c *Canvas) Changes() image.Rectangle {
	r := c.dirty.Intersect(image.Rect(0, 0, c.root.w, c.root.h))
	c.dirty = image.Rectangle{}
	return r
}

// drawLayer draws a layer and those on it, as the browser shows them: each layer within its size, at the opacity
// that it and the layers it is on have.
func (c *Canvas) drawLayer(dst *image.RGBA, l *layer, at image.Point, alpha int, clip image.Rectangle) {
	if l.w <= 0 || l.h <= 0 {
		return
	}
	alpha = alpha * l.alpha / 255
	r := image.Rect(at.X, at.Y, at.X+l.w, at.Y+l.h).Intersect(clip)
	if l.pix != nil && !r.Empty() && alpha > 0 {
		src := l.pix.SubImage(r.Sub(at)).(*image.RGBA)
		if alpha == 255 {
			drawImage(dst, r, src, maskOver)
		} else {
			faded := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
			for y := range r.Dy() {
				s := src.Pix[src.PixOffset(src.Rect.Min.X, src.Rect.Min.Y+y):][:4*r.Dx()]
				d := faded.Pix[y*faded.Stride:][:4*r.Dx()]
				for i := range s {
					d[i] = div255(int(s[i]) * alpha)
				}
			}
			drawImage(dst, r, faded, maskOver)
		}
	}
	var children []*layer
	for _, child := range c.layers {
		if child.parent == l && !child.disposed && child != l {
			children = append(children, child)
		}
	}
	slices.SortFunc(children, func(a, b *layer) int {
		if a.z != b.z {
			return a.z - b.z
		}
		return a.order - b.order
	})
	for _, child := range children {
		c.drawLayer(dst, child, at.Add(image.Pt(child.x, child.y)), alpha, r)
	}
}

// Pointer is the pointer as the browser shows it.
type Pointer struct {
	Image      *image.RGBA // nil if there is none; valid until the canvas changes
	HotX, HotY int         // the point of Image that is at X, Y
	X, Y       int
	Shape      int // changes with Image and the hotspot
	Moved      int // changes with X and Y
}

// Pointer returns the pointer.
func (c *Canvas) Pointer() Pointer {
	p := c.pointer
	out := Pointer{HotX: p.hotX, HotY: p.hotY, X: p.x, Y: p.y, Shape: p.shape, Moved: p.moved}
	if l := p.l; l.pix != nil && l.w > 0 && l.h > 0 {
		out.Image = l.pix.SubImage(image.Rect(0, 0, l.w, l.h)).(*image.RGBA)
	}
	return out
}
