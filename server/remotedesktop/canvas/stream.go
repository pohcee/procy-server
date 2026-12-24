package canvas

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/webp"
)

// stream is an image being received.
type stream struct {
	mime string
	data []byte
	done bool
}

func (c *Canvas) img(args [][]byte) error {
	if len(args) != 6 {
		return fmt.Errorf("%w: img", ErrInvalid)
	}
	var index, mask, layerIndex, x, y int
	if err := ints([][]byte{args[0], args[1], args[2], args[4], args[5]}, &index, &mask, &layerIndex, &x, &y); err != nil {
		return err
	}
	mime := string(args[3])
	switch mime {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return fmt.Errorf("%w (an image of type %.32q)", ErrUnsupported, mime)
	}
	if !knownMask(mask) {
		return fmt.Errorf("%w (img with channel mask %d)", ErrUnsupported, mask)
	}
	if c.streams[index] != nil {
		return fmt.Errorf("%w: an image in place of another", ErrInvalid)
	}
	if len(c.streams) >= c.lim.MaxStreams {
		return fmt.Errorf("%w: too many images at once", ErrLimit)
	}
	l, err := c.layerAt(layerIndex)
	if err != nil {
		return err
	}
	s := &stream{mime: mime}
	c.streams[index] = s
	return c.schedule(op{img: s, run: func() error {
		defer func() {
			c.used -= int64(cap(s.data))
			s.data = nil
		}()
		return c.drawStream(l, x, y, s, mask)
	}})
}

func (c *Canvas) blob(args [][]byte) error {
	if len(args) != 2 {
		return fmt.Errorf("%w: blob", ErrInvalid)
	}
	var index int
	if err := ints(args[:1], &index); err != nil {
		return err
	}
	s := c.streams[index]
	if s == nil {
		return nil // not an image: sound, the clipboard or a file. Dropped unread.
	}
	n := base64.StdEncoding.DecodedLen(len(args[1]))
	if len(s.data)+n > c.lim.MaxImageBytes {
		return fmt.Errorf("%w: an image of more than %d MB", ErrLimit, c.lim.MaxImageBytes>>20)
	}
	if len(s.data)+n > cap(s.data) {
		grown := max(2*cap(s.data), len(s.data)+n, 4096)
		grown = min(grown, c.lim.MaxImageBytes)
		if err := c.take(int64(grown - cap(s.data))); err != nil {
			return err
		}
		data := make([]byte, len(s.data), grown)
		copy(data, s.data)
		s.data = data
	}
	m, err := base64.StdEncoding.Decode(s.data[len(s.data):len(s.data)+n], args[1])
	if err != nil {
		return fmt.Errorf("%w: an image's data", ErrInvalid)
	}
	s.data = s.data[:len(s.data)+m]
	return nil
}

func (c *Canvas) end(args [][]byte) error {
	var index int
	if err := ints(args[:min(len(args), 1)], &index); err != nil {
		return err
	}
	s := c.streams[index]
	if s == nil {
		return nil
	}
	delete(c.streams, index)
	s.done = true
	return c.drain()
}

// otherStream is a stream that is not an image. Its index may not be that of an image being received.
func (c *Canvas) otherStream(args [][]byte, at int) error {
	if len(args) <= at {
		return fmt.Errorf("%w: a stream", ErrInvalid)
	}
	var index int
	if err := ints(args[at:at+1], &index); err != nil {
		return err
	}
	if c.streams[index] != nil {
		return fmt.Errorf("%w: a stream in place of an image", ErrInvalid)
	}
	return nil
}

// drawStream decodes an image and draws it, as Guacamole.Display.drawStream does. The browser stops drawing at an image
// that it can't decode.
func (c *Canvas) drawStream(l *layer, x, y int, s *stream, mask int) error {
	var config image.Config
	var err error
	var perPixel int64 // memory that decoding takes, besides the result as RGBA
	r := bytes.NewReader(s.data)
	switch s.mime {
	case "image/png":
		config, err = png.DecodeConfig(r)
		perPixel = 8 // 16 bits per channel
	case "image/jpeg":
		if progressiveJPEG(s.data) {
			return fmt.Errorf("%w (a progressive JPEG)", ErrUnsupported) // which takes much more to decode
		}
		config, err = jpeg.DecodeConfig(r)
		perPixel = 5 // YCbCr, and what the decoder keeps besides
	case "image/webp":
		config, err = webp.DecodeConfig(r)
		perPixel = 12 // lossless, with its transforms
	}
	if err != nil {
		return fmt.Errorf("%w: an image that can't be read", ErrInvalid)
	}
	w, h := config.Width, config.Height
	if w <= 0 || h <= 0 || w > c.lim.MaxSide || h > c.lim.MaxSide {
		return fmt.Errorf("%w: an image of %d×%d", ErrLimit, w, h)
	}
	need := int64(w) * int64(h) * (perPixel + 4)
	if err := c.take(need); err != nil {
		return err
	}
	defer func() { c.used -= need }()
	c.work += int64(w) * int64(h) * 8 // decoding costs more than drawing

	r.Reset(s.data)
	var img image.Image
	switch s.mime {
	case "image/png":
		img, err = png.Decode(r)
	case "image/jpeg":
		img, err = jpeg.Decode(r)
	case "image/webp":
		img, err = webp.Decode(r)
	}
	if err != nil {
		return fmt.Errorf("%w: an image that can't be decoded", ErrInvalid)
	}
	if b := img.Bounds(); b.Dx() != w || b.Dy() != h {
		return fmt.Errorf("%w: an image that is not of its size", ErrInvalid)
	}
	// A buffer doesn't grow for an image: the browser's decoder gives it no size that Guacamole.Layer reads.
	l.drawn = true
	if l.pix == nil {
		return nil
	}
	dst := image.Rect(x, y, x+w, y+h)
	var rgba *image.RGBA
	switch m := img.(type) {
	case *image.YCbCr:
		if s.mime == "image/webp" {
			rgba = webpToRGBA(m, nil, 0)
		}
	case *image.NYCbCrA:
		rgba = webpToRGBA(&m.YCbCr, m.A, m.AStride)
	}
	if rgba == nil {
		rgba = toRGBA(img)
	}
	drawImage(l.pix, dst, rgba, mask)
	c.changed(l, dst, mask)
	return nil
}

// progressiveJPEG tells whether a JPEG is progressive. It reads the markers up to the first frame as image/jpeg does:
// bytes that are not a marker, "\xff\x00", fill bytes and restarts are skipped.
func progressiveJPEG(b []byte) bool {
	if len(b) < 2 || b[0] != 0xff || b[1] != 0xd8 {
		return false // DecodeConfig refuses it
	}
	for i := 2; i+2 <= len(b); {
		a, marker := b[i], b[i+1]
		i += 2
		for a != 0xff {
			if i >= len(b) {
				return false
			}
			a, marker = marker, b[i]
			i++
		}
		if marker == 0 {
			continue
		}
		for marker == 0xff {
			if i >= len(b) {
				return false
			}
			marker = b[i]
			i++
		}
		switch {
		case marker == 0xd9: // the end, without a frame
			return false
		case marker >= 0xd0 && marker <= 0xd7:
			continue
		case i+2 > len(b):
			return false
		}
		n := int(b[i])<<8 | int(b[i+1])
		switch {
		case marker == 0xc2:
			return true
		case marker == 0xc0 || marker == 0xc1 || marker == 0xda || n < 2:
			return false // another frame, or a scan or segment that the decoder refuses
		}
		i += n
	}
	return false
}

// toRGBA converts an image to premultiplied RGBA, as a canvas holds it.
func toRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	b := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	drawSrc(rgba, img, b.Min)
	return rgba
}
