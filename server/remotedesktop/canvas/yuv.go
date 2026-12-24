package canvas

import "image"

// Lossy WebP holds colors as YUV of a limited range (16 to 235), at half the resolution of the picture. Go's decoder
// returns that as image.YCbCr, which image/draw converts as the full range of JPEG: white would be gray. The
// browser decodes with libwebp, which these follow: its conversion (src/dsp/yuv.h) and its "fancy" upsampling of the
// colors (src/dsp/upsampling.c).

func webpClip(v int) uint8 {
	const fix2, mask2 = 6, (256 << 6) - 1
	switch {
	case v&^mask2 == 0:
		return uint8(v >> fix2) //nolint:gosec // G115: within 0 and 255 here
	case v < 0:
		return 0
	}
	return 255
}

func webpRGB(y, u, v int) (r, g, b uint8) {
	mult := func(x, c int) int { return (x * c) >> 8 }
	yy := mult(y, 19077)
	return webpClip(yy + mult(v, 26149) - 14234), webpClip(yy - mult(u, 6419) - mult(v, 13320) + 8708),
		webpClip(yy + mult(u, 33050) - 17685)
}

// webpToRGBA converts a lossy WebP. alpha, if not nil, is its transparency, of the same size as the picture.
func webpToRGBA(m *image.YCbCr, alpha []uint8, alphaStride int) *image.RGBA {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if m.SubsampleRatio != image.YCbCrSubsampleRatio420 {
		drawSrc(out, m, b.Min) // not what the VP8 decoder makes
		return out
	}
	cw := (w + 1) / 2
	lastChroma := (h+1)/2 - 1
	us, vs := make([]int, w), make([]int, w)
	for y := range h {
		// The chroma rows this row lies between: near counts three times, far once.
		near, far := 0, 0
		if y > 0 {
			j := (y + 1) / 2
			if y%2 == 1 { // the upper row of a pair
				near, far = j-1, min(j, lastChroma)
			} else {
				near, far = j, j-1
			}
		}
		upsample(us, m.Cb[m.COffset(b.Min.X, b.Min.Y+2*near):][:cw], m.Cb[m.COffset(b.Min.X, b.Min.Y+2*far):][:cw])
		upsample(vs, m.Cr[m.COffset(b.Min.X, b.Min.Y+2*near):][:cw], m.Cr[m.COffset(b.Min.X, b.Min.Y+2*far):][:cw])
		row := out.Pix[y*out.Stride:]
		ys := m.Y[m.YOffset(b.Min.X, b.Min.Y+y):]
		for x := range w {
			r, g, bl := webpRGB(int(ys[x]), us[x], vs[x])
			a := uint8(255)
			if alpha != nil {
				a = alpha[y*alphaStride+x]
			}
			if a == 255 {
				row[4*x], row[4*x+1], row[4*x+2], row[4*x+3] = r, g, bl, 255
			} else {
				p := premultiply(r, g, bl, a)
				copy(row[4*x:4*x+4], p[:])
			}
		}
	}
	return out
}

// upsample doubles a row of colors as libwebp does, weighing the near row 3 and the far one 1.
func upsample(out []int, near, far []uint8) {
	w := len(out)
	n := func(i int) int { return int(near[i]) }
	f := func(i int) int { return int(far[i]) }
	out[0] = (3*n(0) + f(0) + 2) >> 2
	last := (w - 1) >> 1
	for x := 1; x <= last; x++ {
		avg := n(x-1) + n(x) + f(x-1) + f(x) + 8
		out[2*x-1] = ((avg+2*(n(x)+f(x-1)))>>3 + n(x-1)) >> 1
		out[2*x] = ((avg+2*(n(x-1)+f(x)))>>3 + n(x)) >> 1
	}
	if w%2 == 0 {
		out[w-1] = (3*n(last) + f(last) + 2) >> 2
	}
}
