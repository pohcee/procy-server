package canvas

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDrawingThatIsNotFollowedIsAnError(t *testing.T) {
	for _, opcode := range []string{"arc", "clip", "close", "cstroke", "curve", "distort", "identity", "jpeg", "png", "lfill",
		"line", "lstroke", "pop", "push", "reset", "start", "transfer", "transform", "video", "nest", "drawsomething"} {
		c := New(DefaultLimits())
		s := (&script{}).ins("size", 0, 100, 100).ins(opcode, 0, 1, 2, 3)
		err := c.Apply(s.b)
		require.ErrorIs(t, err, ErrUnsupported, opcode)
		assert.ErrorIs(t, c.Apply((&script{}).ins("sync", 1).b), ErrUnsupported, "it stays failed")
	}
	// Composite operations that the browser doesn't have.
	for _, mask := range []int{0, 3, 5, 7, 0xd, 16} {
		c := New(DefaultLimits())
		s := (&script{}).ins("size", 0, 100, 100).ins("rect", 0, 0, 0, 10, 10).ins("cfill", mask, 0, 1, 2, 3, 255)
		require.ErrorIs(t, c.Apply(s.b), ErrUnsupported, mask)
	}
}

func TestWhatDoesNotDrawIsIgnored(t *testing.T) {
	c := New(DefaultLimits())
	s := (&script{}).ins("size", 0, 100, 100).fill(0, 0, 0, 100, 100, maskOver, 1, 2, 3, 255)
	for _, i := range [][]any{{"ack", 1, "OK", 0}, {"args", "VERSION_1_5_0"}, {"error", "x", 256}, {"filesystem", 1, "x"},
		{"key", 65, 1}, {"log", "x"}, {"msg", 0, "a"}, {"name", "x"}, {"nop"}, {"ready", "$x"}, {"required", "password"},
		{"set", 0, "multi-touch", 1}, {"set", 0, "miter-limit", 4}, {"touch", 1, 2, 3}, {"undefine", 1}, {"disconnect"}} {
		s.ins(i[0].(string), i[1:]...)
	}
	require.NoError(t, c.Apply(s.b))
	assert.Equal(t, color.RGBA{1, 2, 3, 255}, c.Picture().RGBAAt(50, 50))
}

// Clipboard, sound and files: their data is dropped unread, so it can't reach a recording.
func TestClipboardSoundAndFilesAreDropped(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte("hunter2 is the password"))
	c := New(DefaultLimits())
	require.NoError(t, c.Apply((&script{}).ins("size", 0, 64, 64).fill(0, 0, 0, 64, 64, maskOver, 9, 9, 9, 255).b))
	s := &script{}
	s.ins("clipboard", 7, "text/plain").ins("blob", 7, secret).ins("end", 7)
	s.ins("audio", 8, "audio/L16;rate=44100,channels=2").ins("blob", 8, secret).ins("blob", 8, secret).ins("end", 8)
	s.ins("file", 9, "application/octet-stream", "notes.txt").ins("blob", 9, secret).ins("end", 9)
	s.ins("pipe", 10, "text/plain", "x").ins("blob", 10, secret).ins("argv", 11, "text/plain", "password")
	s.ins("blob", 11, secret).ins("body", 1, 12, "text/plain", "/x").ins("blob", 12, secret).checkpoint()
	before := c.Memory()
	require.NoError(t, c.Apply(s.b))
	assert.Equal(t, before, c.Memory())
	assert.Empty(t, c.streams)

	e := NewEncoder(EncoderOptions{})
	out, err := e.Frame(AppendHeader(nil), c, 0)
	require.NoError(t, err)
	assert.False(t, bytes.Contains(out, []byte("hunter2")))
	assert.False(t, bytes.Contains(out, []byte(secret)))

	// An image can't take over a stream that isn't one, nor the other way round.
	c = New(DefaultLimits())
	require.ErrorIs(t, c.Apply((&script{}).ins("img", 3, maskOver, 0, "image/png", 0, 0).ins("clipboard", 3, "text/plain").b), ErrInvalid)
	c = New(DefaultLimits())
	require.ErrorIs(t, c.Apply((&script{}).ins("img", 3, maskOver, 0, "image/png", 0, 0).ins("img", 3, maskOver, 0, "image/png", 0, 0).b), ErrInvalid)
	c = New(DefaultLimits())
	require.ErrorIs(t, c.Apply((&script{}).ins("img", 3, maskOver, 0, "image/gif", 0, 0).b), ErrUnsupported)
}

// pngHeader is the start of a PNG of any size: what DecodeConfig reads.
func pngHeader(w, h uint32) []byte {
	b := []byte("\x89PNG\r\n\x1a\n")
	ihdr := binary.BigEndian.AppendUint32(nil, w)
	ihdr = binary.BigEndian.AppendUint32(ihdr, h)
	ihdr = append(ihdr, 8, 6, 0, 0, 0)
	b = binary.BigEndian.AppendUint32(b, 13) // the length of IHDR
	chunk := append([]byte("IHDR"), ihdr...)
	b = append(b, chunk...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(chunk))
}

func TestLimits(t *testing.T) {
	small := DefaultLimits()
	small.MaxMemory = 8 << 20
	cases := map[string]*script{
		"a layer too wide": (&script{}).ins("size", 0, 5000, 10),
		"a negative size":  (&script{}).ins("size", 0, -1, 10),
		"too much memory":  (&script{}).ins("size", 0, 2000, 2000),
		"too many layers": func() *script {
			s := &script{}
			for i := range 4100 {
				s.ins("size", -1-i, 1, 1)
			}
			return s
		}(),
		"too many visible layers": func() *script {
			s := &script{}
			for i := range 70 {
				s.ins("size", 1+i, 1, 1)
			}
			return s
		}(),
		"a pointer too big":  (&script{}).ins("size", -1, 600, 600).ins("cursor", 0, 0, -1, 0, 0, 600, 600),
		"an image too big":   (&script{}).ins("size", 0, 100, 100).image(maskOver, 0, "image/png", 0, 0, pngHeader(5000, 10)),
		"an image too heavy": (&script{}).ins("size", 0, 100, 100).image(maskOver, 0, "image/png", 0, 0, pngHeader(2000, 2000)),
		"too many images": func() *script {
			s := &script{}
			for i := range 70 {
				s.ins("img", i, maskOver, 0, "image/png", 0, 0)
			}
			return s
		}(),
		"a path too long": func() *script {
			s := (&script{}).ins("size", 0, 10, 10)
			for range 5000 {
				s.ins("rect", 0, 0, 0, 1, 1)
			}
			return s
		}(),
		"too much waits": func() *script {
			s := (&script{}).ins("size", 0, 10, 10).ins("img", 1, maskOver, 0, "image/png", 0, 0)
			for range 20000 {
				s.ins("rect", 0, 0, 0, 1, 1)
			}
			return s
		}(),
	}
	for name, s := range cases {
		c := New(small)
		assert.ErrorIs(t, c.Apply(s.b), ErrLimit, name)
		assert.LessOrEqual(t, c.PeakMemory(), small.MaxMemory, name)
	}

	// An image of more bytes than allowed.
	lim := DefaultLimits()
	lim.MaxImageBytes = 10000
	c := New(lim)
	s := (&script{}).ins("img", 1, maskOver, 0, "image/png", 0, 0)
	blob := base64.StdEncoding.EncodeToString(make([]byte, 6000))
	s.ins("blob", 1, blob).ins("blob", 1, blob)
	require.ErrorIs(t, c.Apply(s.b), ErrLimit)
}

func TestNotValid(t *testing.T) {
	for name, text := range map[string]string{
		"no instruction":      "hello;",
		"ends early":          "4.size,1.0,3.10",
		"a long length":       "1234567890.x;",
		"not a number":        "4.size,1.0,2.1x,2.10;",
		"a large number":      "4.size,1.0,10.1234567890,2.10;",
		"too few values":      "4.size,1.0,2.10;",
		"bad UTF-8":           "4.name,1.\xff;",
		"bad data":            "3.img,1.1,2.14,1.0,9.image/png,1.0,1.0;4.blob,1.1,3.a!b;",
		"not an image":        "4.size,1.0,2.10,2.10;3.img,1.1,2.14,1.0,9.image/png,1.0,1.0;4.blob,1.1,4.AAAA;3.end,1.1;",
		"a copy of minus":     "4.size,1.0,2.10,2.10;4.copy,1.0,1.0,1.0,2.-1,1.1,2.14,1.0,1.0,1.0;",
		"a layer in itself":   "4.size,1.1,2.10,2.10;4.size,1.2,2.10,2.10;4.move,1.1,1.2,1.0,1.0,1.0;4.move,1.2,1.1,1.0,1.0,1.0;",
		"a drawn layer to 0":  "4.size,1.0,2.10,2.10;4.rect,1.0,1.0,1.0,1.1,1.1;5.cfill,2.14,1.0,1.1,1.1,1.1,1.1;4.size,1.0,1.0,2.10;",
		"a copy from nothing": "4.size,1.0,2.10,2.10;4.size,2.-1,2.10,2.10;4.size,2.-1,1.0,1.0;4.copy,2.-1,2.-5,2.-5,1.9,1.9,2.14,1.0,1.0,1.0;",
	} {
		c := New(DefaultLimits())
		assert.ErrorIs(t, c.Apply([]byte(text)), ErrInvalid, name)
	}
}

func TestAProgressiveJPEGIsRefused(t *testing.T) {
	b := jpegOf(opaque(16, 16), 80)
	require.False(t, progressiveJPEG(b))
	i := bytes.Index(b, []byte{0xff, 0xc0})
	require.Positive(t, i)
	b[i+1] = 0xc2
	require.True(t, progressiveJPEG(b))
	c := New(DefaultLimits())
	require.ErrorIs(t, c.Apply((&script{}).ins("size", 0, 16, 16).image(maskOver, 0, "image/jpeg", 0, 0, b).b), ErrUnsupported)
}

// Go's decoder skips bytes that are not markers, "\xff\x00" and fill bytes: a progressive JPEG hidden behind them
// is found as well.
func TestAProgressiveJPEGBehindJunkIsRefused(t *testing.T) {
	sample, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "src/image/testdata/video-001.q50.444.progressive.jpeg"))
	if err != nil {
		t.Skip(err)
	}
	require.True(t, progressiveJPEG(sample))
	for name, junk := range map[string][]byte{
		"a byte":       {0x00},
		"bytes":        {0x12, 0x34, 0x56},
		"ff 00":        {0xff, 0x00},
		"a lone ff":    {0x01, 0xff, 0x00, 0x02},
		"a restart":    {0xff, 0xd3},
		"fill and app": {0xff, 0xff, 0xff, 0xe5, 0x00, 0x04, 0xff, 0xc0},
	} {
		b := append(append([]byte{0xff, 0xd8}, junk...), sample[2:]...)
		_, err := jpeg.Decode(bytes.NewReader(b))
		require.NoError(t, err, name) // what the browser and Go would draw
		assert.True(t, progressiveJPEG(b), name)
		c := New(DefaultLimits())
		assert.ErrorIs(t, c.Apply((&script{}).ins("size", 0, 16, 16).image(maskOver, 0, "image/jpeg", 0, 0, b).b),
			ErrUnsupported, name)
	}
}

// Every byte of a hostile image ends in an error or a picture, never in a crash or in memory beyond the limits.
func TestCutImages(t *testing.T) {
	lossy, err := os.ReadFile("testdata/images/lossyalpha.webp")
	require.NoError(t, err)
	lossless, err := os.ReadFile("testdata/images/lossless.webp")
	require.NoError(t, err)
	for _, img := range []struct {
		mime string
		data []byte
	}{
		{"image/png", pngOf(translucent(40, 30))},
		{"image/jpeg", jpegOf(opaque(40, 30), 50)},
		{"image/webp", lossy},
		{"image/webp", lossless},
	} {
		for n := range len(img.data) {
			for _, data := range [][]byte{img.data[:n], flip(img.data, n)} {
				c := New(DefaultLimits())
				err := c.Apply((&script{}).ins("size", 0, 64, 64).image(maskOver, 0, img.mime, 0, 0, data).b)
				if err != nil {
					assert.True(t, strings.Contains(err.Error(), ErrInvalid.Error()) || strings.Contains(err.Error(), ErrLimit.Error()),
						"%s cut at %d: %v", img.mime, n, err)
				}
				assert.Empty(t, c.pending)
			}
		}
	}
}

func flip(b []byte, i int) []byte {
	b = bytes.Clone(b)
	b[i] ^= 0xff
	return b
}

func TestResetEmptiesTheCanvas(t *testing.T) {
	c := New(DefaultLimits())
	require.NoError(t, c.Apply((&script{}).ins("size", 0, 100, 100).ins("size", -1, 50, 50).fill(0, 0, 0, 10, 10, maskOver, 1, 1, 1, 255).ins("img", 1, maskOver, 0, "image/png", 0, 0).b))
	assert.NotZero(t, c.Memory())
	c.Reset()
	assert.Nil(t, c.Picture())
	assert.Zero(t, c.Memory())
	assert.Empty(t, c.streams)
	w, h := c.Size()
	assert.Zero(t, w+h)
}

func TestChangesAndSync(t *testing.T) {
	c := New(DefaultLimits())
	require.NoError(t, c.Apply((&script{}).ins("size", 0, 300, 200).ins("sync", 1).b))
	assert.True(t, c.Synced())
	assert.Equal(t, image.Rect(0, 0, 300, 200), c.Changes())
	assert.True(t, c.Changes().Empty())

	require.NoError(t, c.Apply((&script{}).fill(0, 10, 20, 30, 40, maskOver, 1, 2, 3, 255).b))
	assert.False(t, c.Synced())
	assert.Equal(t, image.Rect(10, 20, 40, 60), c.Changes())
	require.NoError(t, c.Apply((&script{}).ins("sync", 2).b))
	assert.True(t, c.Synced())

	// An image that hasn't arrived holds back what comes after it, as in the browser.
	s := (&script{}).ins("img", 5, maskOver, 0, "image/png", 0, 0)
	data := pngOf(opaque(20, 20))
	s.ins("blob", 5, base64.StdEncoding.EncodeToString(data)).fill(0, 5, 5, 5, 5, maskOver, 255, 0, 0, 255).ins("sync", 3)
	require.NoError(t, c.Apply(s.b))
	assert.False(t, c.Synced(), "waits for the image")
	assert.Equal(t, color.RGBA{1, 2, 3, 255}, c.Picture().RGBAAt(15, 25), "nothing drawn yet")
	require.NoError(t, c.Apply((&script{}).ins("end", 5).b))
	assert.True(t, c.Synced())
	assert.Equal(t, color.RGBA{255, 0, 0, 255}, c.Picture().RGBAAt(6, 6), "the fill is over the image")
	assert.Equal(t, opaque(20, 20).RGBAAt(15, 15), c.Picture().RGBAAt(15, 15))
}
