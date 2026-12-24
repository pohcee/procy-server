package canvas

import (
	"bytes"
	"io"
	"os"
	"testing"
	"time"
)

func fuzzLimits() Limits {
	lim := DefaultLimits()
	lim.MaxSide, lim.MaxPointer, lim.MaxMemory, lim.MaxImageBytes = 600, 64, 24<<20, 1<<20
	return lim
}

// FuzzCanvas: drawing from a hostile machine ends in an error or a picture, within the limits; the recording of a
// picture is always valid.
func FuzzCanvas(f *testing.F) {
	for _, s := range []*script{
		(&script{}).ins("size", 0, 100, 80).fill(0, 5, 5, 20, 20, maskOver, 1, 2, 3, 200).ins("sync", 1),
		(&script{}).ins("size", -1, 32, 32).image(maskOver, -1, "image/png", 0, 0, pngOf(translucent(8, 8))).ins("cursor", 1, 1, -1, 0, 0, 8, 8),
		(&script{}).ins("size", 1, 10, 10).ins("move", 1, 0, 3, 3, 1).ins("shade", 1, 100).ins("dispose", 1),
		(&script{}).ins("size", 0, 64, 64).ins("copy", 0, -3, 2, 40, 40, maskCopy, 0, 7, 9).ins("rect", 0, 1, 1, -5, 4).ins("cfill", maskXor, 0, 9, 9, 9, 9),
		(&script{}).ins("size", 0, 64, 64).image(maskSourceIn, 0, "image/jpeg", 3, 3, jpegOf(opaque(9, 9), 40)),
	} {
		f.Add(s.b)
	}
	if text, err := os.ReadFile("testdata/images/lossy.webp"); err == nil {
		f.Add((&script{}).ins("size", 0, 128, 128).image(maskOver, 0, "image/webp", 0, 0, text).b)
	}
	f.Fuzz(func(t *testing.T, text []byte) {
		lim := fuzzLimits()
		c := New(lim)
		err := c.Apply(text)
		if c.PeakMemory() > lim.MaxMemory {
			t.Fatalf("%d bytes held", c.PeakMemory())
		}
		if err != nil {
			return
		}
		rec, err := NewEncoder(EncoderOptions{}).Frame(AppendHeader(nil), c, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		checkRecording(t, rec)
	})
}

// FuzzImage: an image of any bytes.
func FuzzImage(f *testing.F) {
	lossless, _ := os.ReadFile("testdata/images/lossless.webp")
	lossy, _ := os.ReadFile("testdata/images/lossyalpha.webp")
	f.Add(byte(0), pngOf(translucent(20, 10)))
	f.Add(byte(1), jpegOf(opaque(20, 10), 50))
	f.Add(byte(2), lossless)
	f.Add(byte(2), lossy)
	f.Fuzz(func(t *testing.T, kind byte, data []byte) {
		mime := []string{"image/png", "image/jpeg", "image/webp"}[int(kind)%3]
		lim := fuzzLimits()
		c := New(lim)
		_ = c.Apply((&script{}).ins("size", 0, 64, 64).image(int(kind>>4)%16, 0, mime, int(kind>>2)%5-2, 1, data).b)
		if c.PeakMemory() > lim.MaxMemory {
			t.Fatalf("%d bytes held", c.PeakMemory())
		}
	})
}

// FuzzDecoder: a recording of any bytes is read or refused.
func FuzzDecoder(f *testing.F) {
	rec := AppendHeader(nil)
	rec = AppendEvent(rec, Event{Kind: KindScreen, Width: 16, Height: 8, Image: jpegOf(opaque(16, 8), 50)})
	rec = AppendEvent(rec, Event{Kind: KindTiles, At: time.Second, X: 8, Width: 8, Height: 8, Image: jpegOf(opaque(8, 8), 50)})
	rec = AppendEvent(rec, Event{Kind: KindPointer, At: time.Second, Image: pngOf(translucent(4, 4))})
	rec = AppendEvent(rec, Event{Kind: KindPlace, At: 2 * time.Second, X: 3, Y: 4})
	f.Add(rec)
	f.Fuzz(func(t *testing.T, b []byte) {
		d, err := NewDecoder(bytes.NewReader(b))
		if err != nil {
			return
		}
		d.Images = true
		for range 1000 {
			if _, err := d.Next(); err != nil {
				return
			}
		}
	})
}

func checkRecording(t *testing.T, rec []byte) {
	t.Helper()
	d, err := NewDecoder(bytes.NewReader(rec))
	if err != nil {
		t.Fatal(err)
	}
	d.Images = true
	for {
		if _, err := d.Next(); err == io.EOF {
			return
		} else if err != nil {
			t.Fatal(err)
		}
	}
}
