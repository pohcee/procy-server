package canvas

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The golden pictures in testdata/golden are what the browser's Guacamole client (guacamole-common-js 1.6.0, in
// headless Chromium) draws for the scenarios of scenarios_test.go. To draw them again and compare with them:
//
//	PROCY_TEST_GUACAMOLE_JS=.../guacamole-common-js/dist/cjs/guacamole-common.js \
//	NODE_PATH=.../node_modules (with playwright) go test -run TestGolden ./server/remotedesktop/canvas/
//
// PROCY_TEST_GOLDEN_UPDATE=1 then writes them to testdata/golden. PROCY_TEST_GOLDEN_OUT=dir writes the canvas's own
// pictures there, to look at differences.
func TestGolden(t *testing.T) {
	scenarios := allScenarios(t)
	golden := "testdata/golden"
	if js := os.Getenv("PROCY_TEST_GUACAMOLE_JS"); js != "" {
		golden = renderInBrowser(t, js, scenarios)
		if os.Getenv("PROCY_TEST_GOLDEN_UPDATE") != "" {
			require.NoError(t, os.RemoveAll("testdata/golden"))
			require.NoError(t, os.CopyFS("testdata/golden", os.DirFS(golden)))
		}
	}
	for _, s := range scenarios {
		t.Run(s.name, func(t *testing.T) {
			c := New(DefaultLimits())
			from := 0
			for k, to := range s.checkpoints {
				require.NoError(t, c.Apply(s.text[from:to]), "up to checkpoint %d", k)
				from = to
				require.True(t, c.Synced() || len(c.pending) == 0, "everything is drawn at checkpoint %d", k)
				name := fmt.Sprintf("%s-%d", s.name, k)
				var layer *image.RGBA
				if c.root.pix != nil && c.root.w > 0 && c.root.h > 0 {
					layer = c.root.pix.SubImage(image.Rect(0, 0, c.root.w, c.root.h)).(*image.RGBA)
				}
				compare(t, golden, name, layer, s.tolerance)
				if s.layers {
					compare(t, golden, name+"-flat", c.Picture(), s.tolerance)
				} else {
					compare(t, golden, name, c.Picture(), s.tolerance) // the default layer is the picture
				}
				p := c.Pointer()
				compare(t, golden, name+"-pointer", p.Image, tolerance{})
				if p.Image != nil {
					var hot struct{ X, Y int }
					b, err := os.ReadFile(filepath.Join(golden, name+"-pointer.json"))
					require.NoError(t, err)
					require.NoError(t, json.Unmarshal(b, &hot))
					assert.Equal(t, hot, struct{ X, Y int }{p.HotX, p.HotY}, "the pointer's hotspot at %s", name)
				}
			}
		})
	}
}

// tolerance is how far the canvas may be from the browser: rounding of compositing, and decoders of lossy formats
// that differ (Chromium's libjpeg-turbo upsamples the colors more smoothly than Go).
type tolerance struct {
	max  int     // the largest difference of a channel
	mean float64 // the mean difference of the channels
	over int     // how many channels may differ by more than 2
}

func compare(t *testing.T, dir, name string, got *image.RGBA, tol tolerance) {
	t.Helper()
	tol.max, tol.mean = max(tol.max, 2), max(tol.mean, 0.25)
	if out := os.Getenv("PROCY_TEST_GOLDEN_OUT"); out != "" && got != nil {
		f, err := os.Create(filepath.Join(out, name+".png")) //nolint:gosec // G703: a directory the tester chose
		require.NoError(t, err)
		require.NoError(t, png.Encode(f, got))
		require.NoError(t, f.Close())
	}
	f, err := os.Open(filepath.Join(dir, name+".png"))
	if os.IsNotExist(err) {
		assert.Nil(t, got, "%s: the browser shows nothing", name)
		return
	}
	require.NoError(t, err)
	defer f.Close()
	want, err := png.Decode(f)
	require.NoError(t, err)
	if !assert.NotNil(t, got, "%s: the browser shows something", name) {
		return
	}
	require.Equal(t, want.Bounds().Size(), got.Rect.Size(), name)
	worst, sum, over, over2 := 0, 0, 0, 0
	at := image.Point{}
	b := want.Bounds()
	for y := range b.Dy() {
		for x := range b.Dx() {
			w := color.RGBAModel.Convert(want.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
			g := got.RGBAAt(got.Rect.Min.X+x, got.Rect.Min.Y+y)
			// Chromium keeps premultiplied pixels and unpremultiplies them for PNG: compare premultiplied.
			for _, d := range [4]int{int(w.R) - int(g.R), int(w.G) - int(g.G), int(w.B) - int(g.B), int(w.A) - int(g.A)} {
				d = max(d, -d)
				sum += d
				if d > 2 {
					over2++
				}
				if d > tol.max {
					over++
				}
				if d > worst {
					worst, at = d, image.Pt(x, y)
				}
			}
		}
	}
	mean := float64(sum) / float64(4*b.Dx()*b.Dy())
	if tol.over == 0 {
		tol.over = 4 * b.Dx() * b.Dy()
	}
	assert.True(t, worst <= tol.max && mean <= tol.mean && over2 <= tol.over,
		"%s: the largest difference is %d at %v (%d channels over %d, %d over 2), the mean %.3f", name, worst, at, over,
		tol.max, over2, mean)
}

// renderInBrowser draws the scenarios with guacamole-common-js and returns the directory of the pictures.
func renderInBrowser(t *testing.T, js string, scenarios []scenario) string {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	require.NoError(t, os.Mkdir(out, 0o755))
	type jobScenario struct {
		Name        string `json:"name"`
		File        string `json:"file"`
		Checkpoints []int  `json:"checkpoints"`
		Layers      bool   `json:"layers"`
	}
	job := struct {
		Guacamole string        `json:"guacamole"`
		Out       string        `json:"out"`
		Scenarios []jobScenario `json:"scenarios"`
	}{Guacamole: js, Out: out}
	for _, s := range scenarios {
		file := filepath.Join(dir, s.name+".guac")
		require.NoError(t, os.WriteFile(file, s.text, 0o600))
		job.Scenarios = append(job.Scenarios, jobScenario{s.name, file, s.checkpoints, s.layers})
	}
	b, err := json.Marshal(job)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "job.json"), b, 0o600))
	script, err := filepath.Abs("testdata/browser/render.mjs")
	require.NoError(t, err)
	cmd := exec.Command("node", script, filepath.Join(dir, "job.json")) // #nosec G204 -- a test's own script
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	require.NoError(t, cmd.Run())
	return out
}

// readCapture reads instructions as guacd sent them, gzipped, and places checkpoints after every so many frames.
func readCapture(t *testing.T, path string, frames int) ([]byte, []int) {
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	z, err := gzip.NewReader(f)
	require.NoError(t, err)
	text, err := io.ReadAll(z)
	require.NoError(t, err)
	var checkpoints []int
	syncs := 0
	for p, el := 0, [][]byte(nil); p < len(text); {
		var rest []byte
		el, rest, err = split(text[p:], el[:0])
		require.NoError(t, err)
		p = len(text) - len(rest)
		if string(el[0]) == "sync" {
			if syncs++; syncs%frames == 0 {
				checkpoints = append(checkpoints, p)
			}
		}
	}
	if len(checkpoints) == 0 || checkpoints[len(checkpoints)-1] != len(text) {
		checkpoints = append(checkpoints, len(text))
	}
	return text, checkpoints
}
