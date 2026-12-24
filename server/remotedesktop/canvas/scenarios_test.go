package canvas

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"strconv"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

// scenario is drawing for TestGolden: instructions, and the places in them to compare the pictures at.
type scenario struct {
	name        string
	text        []byte
	checkpoints []int
	tolerance   tolerance
	layers      bool // compare the picture with Guacamole.Display.flatten
}

// script writes instructions as guacd does.
type script struct {
	b           []byte
	stream      int
	checkpoints []int
}

func (s *script) ins(opcode string, args ...any) *script {
	el := append([]string{opcode}, make([]string, len(args))...)
	for i, a := range args {
		el[i+1] = fmt.Sprint(a)
	}
	for i, e := range el {
		if i > 0 {
			s.b = append(s.b, ',')
		}
		s.b = strconv.AppendInt(s.b, int64(utf8.RuneCountInString(e)), 10)
		s.b = append(s.b, '.')
		s.b = append(s.b, e...)
	}
	s.b = append(s.b, ';')
	return s
}

// image sends an image as guacd does: in blobs of at most 6048 bytes.
func (s *script) image(mask, layer int, mime string, x, y int, data []byte) *script {
	s.stream++
	s.ins("img", s.stream, mask, layer, mime, x, y)
	for len(data) > 0 {
		n := min(len(data), 6048)
		s.ins("blob", s.stream, base64.StdEncoding.EncodeToString(data[:n]))
		data = data[n:]
	}
	return s.ins("end", s.stream)
}

func (s *script) fill(layer, x, y, w, h, mask, r, g, b, a int) *script {
	return s.ins("rect", layer, x, y, w, h).ins("cfill", mask, layer, r, g, b, a)
}

func (s *script) checkpoint() *script {
	s.ins("sync", len(s.checkpoints), 1)
	s.checkpoints = append(s.checkpoints, len(s.b))
	return s
}

func (s *script) scenario(name string) scenario {
	return scenario{name: name, text: s.b, checkpoints: s.checkpoints}
}

// Test images.

func pngOf(img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func jpegOf(img image.Image, quality int) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality}); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func b8(v int) uint8 { return clampByte(v) }

// translucent has every alpha, from transparent to opaque, and colors.
func translucent(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{b8(x * 255 / w), b8(y * 255 / h), b8(255 - x*255/w), b8((x + y) * 255 / (w + h - 2))})
		}
	}
	return img
}

// opaque has colors and sharp edges.
func opaque(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{b8(x * 255 / w), b8(255 - y*255/h), b8((x * y) % 256), 255}
			if (x/8+y/8)%2 == 0 {
				c.B = 255 - c.B
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

var masks = []int{maskDestinationIn, maskDestinationOut, maskSourceIn, maskSourceAtop, maskSourceOut, maskDestinationAtop,
	maskXor, maskDestinationOver, maskCopy, maskOver, maskLighter}

// background draws, on a buffer, two translucent rectangles that overlap.
func (s *script) background(layer int) *script {
	return s.fill(layer, 0, 0, 40, 30, maskOver, 200, 30, 30, 160).fill(layer, 15, 10, 35, 30, maskOver, 30, 30, 200, 255)
}

func allScenarios(t *testing.T) []scenario {
	var all []scenario

	// Each channel mask, for an image, a fill and a copy, on buffers of their own: some clear the whole buffer.
	s := &script{}
	s.ins("size", 0, 11*60, 3*50)
	for i, m := range masks {
		for row, draw := range []func(b int){
			func(b int) { s.image(m, b, "image/png", 10, 8, pngOf(translucent(30, 24))) },
			func(b int) { s.fill(b, 10, 8, 30, 24, m, 250, 200, 0, 140) },
			func(b int) {
				s.background(-50).image(maskCopy, -50, "image/png", 0, 0, pngOf(translucent(30, 24)))
				s.ins("copy", -50, 0, 0, 30, 24, m, b, 10, 8)
			},
		} {
			b := -1 - i - 11*row
			s.ins("size", b, 50, 40).background(b)
			draw(b)
			s.ins("copy", b, 0, 0, 50, 40, maskOver, 0, 60*i, 50*row)
		}
	}
	all = append(all, s.checkpoint().scenario("masks"))

	// Copies: clipped by the source's canvas (a multiple of 64), from outside it, onto themselves in all directions.
	s = &script{}
	s.ins("size", 0, 300, 200).image(maskOver, 0, "image/png", 0, 0, pngOf(opaque(300, 200))).checkpoint()
	s.ins("copy", 0, 10, 10, 100, 60, maskOver, 0, 20, 20)    // down and right, overlapping
	s.ins("copy", 0, 150, 100, 100, 60, maskOver, 0, 140, 90) // up and left, overlapping
	s.ins("copy", 0, 250, 150, 200, 200, maskOver, 0, 0, 100) // beyond the layer: within its canvas
	s.ins("copy", 0, -20, -30, 60, 60, maskOver, 0, 200, 0)   // from before the canvas
	s.ins("copy", 0, 400, 0, 50, 50, maskOver, 0, 0, 0)       // from past it: nothing
	s.ins("size", -1, 0, 0).ins("copy", -1, 0, 0, 10, 10, maskOver, 0, 0, 0)
	all = append(all, s.checkpoint().scenario("copies"))

	// Buffers grow with what is drawn on them; layers keep what is within both sizes, and their canvas a multiple of 64.
	s = &script{}
	s.ins("size", 0, 200, 150)
	s.image(maskOver, -1, "image/png", 30, 20, pngOf(opaque(50, 40))) // a buffer of 0×0 grows to 80×60
	s.fill(-1, 70, 50, 30, 30, maskOver, 0, 255, 0, 255)              // and to 100×80
	s.ins("copy", -1, 0, 0, 100, 80, maskOver, 0, 0, 0).checkpoint()
	s.ins("size", 0, 100, 100).image(maskOver, 0, "image/png", 90, 90, pngOf(opaque(30, 30)))        // within the canvas of 128
	s.ins("size", 0, 120, 110).ins("copy", 0, 100, 100, 28, 28, maskOver, 0, 0, 0).checkpoint()      // the same canvas
	s.ins("size", 0, 50, 300).ins("size", 0, 200, 300).checkpoint()                                  // a new canvas
	s.ins("size", -2, 30, 30).ins("size", -2, 0, 0).ins("copy", -2, 0, 0, 10, 10, maskOver, 0, 0, 0) // never drawn on
	s.ins("size", 0, 64, 64).checkpoint()
	all = append(all, s.scenario("sizes"))

	// Paths: guacd clears and fills one rectangle with two fills; rectangles of one path overlap once; a new size
	// forgets the path.
	s = &script{}
	s.ins("size", 0, 200, 100).fill(0, 0, 0, 200, 100, maskOver, 255, 255, 255, 255)
	s.ins("size", -1, 100, 100).fill(-1, 0, 0, 100, 100, maskOver, 0, 0, 255, 255)
	s.ins("rect", -1, 10, 10, 50, 50).ins("cfill", maskDestinationOut, -1, 0, 0, 0, 255).ins("cfill", maskOver, -1, 255, 0, 0, 128)
	s.ins("rect", -1, 40, 40, 50, 50).ins("rect", -1, 60, 20, -30, 30).ins("cfill", maskOver, -1, 0, 255, 0, 100)
	s.ins("rect", -1, 0, 0, 20, 20).ins("size", -1, 100, 101).ins("cfill", maskOver, -1, 255, 255, 0, 255)
	s.ins("rect", -1, 80, 0, 20, 20).ins("size", -1, 140, 101).ins("rect", -1, 80, 80, 20, 20).ins("cfill", maskOver, -1, 255, 0, 255, 255)
	s.ins("copy", -1, 0, 0, 140, 101, maskOver, 0, 0, 0)
	all = append(all, s.checkpoint().scenario("paths"))

	// The pointer: drawn on a buffer, copied; the next one of the same size is drawn over the last.
	s = &script{}
	s.ins("size", 0, 100, 100).ins("size", -1, 32, 32)
	s.image(maskOver, -1, "image/png", 0, 0, pngOf(translucent(32, 32))).ins("cursor", 3, 4, -1, 0, 0, 32, 32).checkpoint()
	s.fill(-1, 0, 0, 32, 32, maskDestinationOut, 0, 0, 0, 255).fill(-1, 8, 8, 16, 16, maskOver, 0, 0, 0, 255)
	s.ins("cursor", 10, 10, -1, 0, 0, 32, 32).checkpoint()
	s.ins("cursor", 1, 2, -1, 4, 4, 20, 24).ins("mouse", 50, 60, 0, 1).checkpoint()
	all = append(all, s.scenario("pointer"))

	// Visible layers: placed, stacked, faded, nested, disposed.
	s = &script{}
	s.ins("size", 0, 200, 150).fill(0, 0, 0, 200, 150, maskOver, 40, 80, 120, 255)
	s.ins("size", 1, 60, 50).fill(1, 0, 0, 60, 50, maskOver, 255, 0, 0, 255).ins("move", 1, 0, 20, 30, 1)
	s.ins("size", 2, 60, 50).fill(2, 0, 0, 60, 50, maskOver, 0, 255, 0, 255).ins("move", 2, 0, 50, 50, 0)
	s.ins("size", 3, 30, 20).fill(3, 0, 0, 30, 20, maskOver, 255, 255, 0, 255).ins("move", 3, 2, 10, 10, 0).checkpoint()
	s.ins("shade", 2, 128).ins("move", 2, 0, 50, 50, 2).checkpoint()
	s.ins("dispose", 1).checkpoint()
	layered := s.scenario("layers")
	layered.layers = true
	all = append(all, layered)

	// The formats guacd sends, with and without transparency.
	s = &script{}
	s.ins("size", 0, 400, 100).fill(0, 0, 0, 400, 100, maskOver, 90, 90, 90, 255)
	gray := image.NewGray(image.Rect(0, 0, 40, 40))
	for i := range gray.Pix {
		gray.Pix[i] = uint8(i * 7)
	}
	deep := image.NewNRGBA64(image.Rect(0, 0, 40, 40))
	for y := range 40 {
		for x := range 40 {
			deep.SetNRGBA64(x, y, color.NRGBA64{uint16(x * 1600), uint16(y * 1600), 30000, uint16((x + y) * 800)})
		}
	}
	paletted := image.NewPaletted(image.Rect(0, 0, 40, 40), color.Palette{color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 0, 255, 100}, color.NRGBA{}})
	for i := range paletted.Pix {
		paletted.Pix[i] = uint8(i % 3)
	}
	s.image(maskOver, 0, "image/png", 0, 0, pngOf(gray)).image(maskOver, 0, "image/png", 50, 0, pngOf(deep))
	s.image(maskOver, 0, "image/png", 100, 0, pngOf(paletted))
	lossless, err := os.ReadFile("testdata/images/lossless.webp")
	require.NoError(t, err)
	s.image(maskOver, 0, "image/webp", 150, 0, lossless)
	all = append(all, s.checkpoint().scenario("formats"))

	// Lossy images: Chromium smooths the colors of a JPEG or WebP that has fewer of them than pixels, Go doesn't.
	s = &script{}
	s.ins("size", 0, 400, 100).image(maskOver, 0, "image/jpeg", 0, 0, jpegOf(opaque(100, 100), 90))
	s.image(maskOver, 0, "image/jpeg", 100, 0, jpegOf(translucent(100, 100), 50))
	for i, name := range []string{"lossy", "lossyalpha"} {
		b, err := os.ReadFile("testdata/images/" + name + ".webp")
		require.NoError(t, err)
		s.image(maskOver, 0, "image/webp", 200+i*100, 0, b)
	}
	lossy := s.checkpoint().scenario("lossy")
	lossy.tolerance = tolerance{max: 60, mean: 3}
	all = append(all, lossy)

	// What guacd 1.6 sent for an xrdp desktop: typing, scrolling, the pointer, an animation.
	text, checkpoints := readCapture(t, "testdata/xrdp.guac.gz", 40)
	all = append(all, scenario{name: "xrdp", text: text, checkpoints: checkpoints, tolerance: tolerance{max: 12, over: 3000}}) // Chromium differs in 2 columns of some WebP images

	return all
}
