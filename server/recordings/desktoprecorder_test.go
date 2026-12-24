package recordings_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io/fs"
	mrand "math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/recordings/blobstore"
	"github.com/pohcee/procy-server/server/remotedesktop/canvas"
	"github.com/pohcee/procy-server/server/repotest"
)

// guac writes instructions as guacd does.
type guac struct {
	b      []byte
	stream int
}

func (g *guac) ins(opcode string, args ...any) *guac {
	el := append([]string{opcode}, make([]string, len(args))...)
	for i, a := range args {
		el[i+1] = fmt.Sprint(a)
	}
	for i, e := range el {
		if i > 0 {
			g.b = append(g.b, ',')
		}
		g.b = strconv.AppendInt(g.b, int64(utf8.RuneCountInString(e)), 10)
		g.b = append(g.b, '.')
		g.b = append(g.b, e...)
	}
	g.b = append(g.b, ';')
	return g
}

const maskOver = 0xE

func (g *guac) fill(x, y, w, h int, c color.RGBA) *guac {
	return g.ins("rect", 0, x, y, w, h).ins("cfill", maskOver, 0, c.R, c.G, c.B, 255)
}

func (g *guac) image(x, y int, data []byte) *guac {
	g.stream++
	g.ins("img", g.stream, maskOver, 0, "image/png", x, y)
	for len(data) > 0 {
		n := min(len(data), 6048)
		g.ins("blob", g.stream, base64.StdEncoding.EncodeToString(data[:n]))
		data = data[n:]
	}
	return g.ins("end", g.stream)
}

func (g *guac) sync() *guac { return g.ins("sync", 1, 1) }

func (g *guac) take() []byte {
	b := g.b
	g.b = nil
	return b
}

func pngOf(w, h int, c color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// faultyBlobs fails Put on request, or takes its time.
type faultyBlobs struct {
	blobstore.Store
	mu    sync.Mutex
	fail  error
	delay time.Duration // a Put takes this long; one that doesn't answer waits for its context
	puts  int
	get   error // Get fails with it
}

func (f *faultyBlobs) Get(ctx context.Context, name string) ([]byte, error) {
	f.mu.Lock()
	fail := f.get
	f.mu.Unlock()
	if fail != nil {
		return nil, fail
	}
	return f.Store.Get(ctx, name)
}

func (f *faultyBlobs) Put(ctx context.Context, name string, data []byte) error {
	f.mu.Lock()
	fail, delay := f.fail, f.delay
	f.puts++
	f.mu.Unlock()
	if fail != nil {
		return fail
	}
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return f.Store.Put(ctx, name, data)
}

func (f *faultyBlobs) slow(delay time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.delay = delay
}

func (f *faultyBlobs) failWith(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = err
}

type desktopEnv struct {
	*env
	dir   string
	blobs *faultyBlobs
}

func newDesktopEnv(t *testing.T, o recordings.Options) *desktopEnv {
	e := newEnv(t, o)
	dir := filepath.Join(t.TempDir(), "blobs")
	d, err := blobstore.OpenDir(dir)
	require.NoError(t, err)
	t.Cleanup(func() { d.Close() })
	fb := &faultyBlobs{Store: d}
	e.svc.SetDesktopStore(recordings.NewDesktopBlobs(e.store, fb, time.Now, nil), nil)
	return &desktopEnv{env: e, dir: dir, blobs: fb}
}

func (e *desktopEnv) startDesktop(ctx context.Context, required bool) *recordings.DesktopRecorder {
	e.t.Helper()
	r, err := e.svc.StartDesktop(ctx, recordings.Start{SessionID: "s1", ClientID: "c1", ClientName: "desk-01",
		Username: "alice", Login: "desk", Kind: "rdp", Host: "127.0.0.1", Port: 3389, Cols: 320, Rows: 200, Required: required})
	require.NoError(e.t, err)
	return r
}

// pictures returns every event of a desktop recording, and the gaps, page by page.
func (e *desktopEnv) pictures(ctx context.Context, id string) ([]recordings.Picture, []recordings.Gap) {
	e.t.Helper()
	var events []recordings.Picture
	var gaps []recordings.Gap
	from := 0
	for {
		page, err := e.svc.Pictures(ctx, id, from, -1)
		require.NoError(e.t, err)
		events = append(events, page.Events...)
		gaps = append(gaps, page.Gaps...)
		if page.Done {
			return events, gaps
		}
		require.Greater(e.t, page.Next, from)
		from = page.Next
	}
}

// blobFile is the file of a part of a recording in the directory store.
func (e *desktopEnv) blobFile(id string, seq int) string {
	e.t.Helper()
	var found string
	_ = filepath.WalkDir(e.dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Base(filepath.Dir(p)) == id && filepath.Base(p) == fmt.Sprintf("%010d", seq) {
			found = p
		}
		return nil
	})
	require.NotEmpty(e.t, found, "the file of part %d of %s", seq, id)
	return found
}

// draw shows a screen of one color, then changes a small square once a second for seconds.
func draw(t *testing.T, r *recordings.DesktopRecorder, base color.RGBA, seconds int) {
	t.Helper()
	g := &guac{}
	// a band of noise: a whole picture costs more than small changes, as on a real desktop
	require.NoError(t, r.Output(g.ins("size", 0, 320, 200).fill(0, 0, 320, 200, base).image(0, 0, noise(320, 80, 1)).image(0, 120, noise(320, 80, 2)).sync().take()))
	for i := range seconds {
		time.Sleep(time.Second)
		c := color.RGBA{uint8(i * 20), 255 - uint8(i*20), 128, 255}
		require.NoError(t, r.Output(g.fill(10, 10, 16, 16, c).sync().take()))
	}
	time.Sleep(time.Second)
	synctest.Wait()
}

// noise is a picture that JPEG can't make small.
func noise(w, h int, seed uint64) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	rnd := mrand.New(mrand.NewPCG(seed, 1))
	for p := range img.Pix {
		img.Pix[p] = byte(rnd.UintN(256)) //nolint:gosec // G115: below 256
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func center(t *testing.T, events []recordings.Picture) color.Color {
	t.Helper()
	for _, ev := range events {
		if ev.K == "screen" {
			img, err := jpeg.Decode(bytes.NewReader(ev.Img))
			require.NoError(t, err)
			return img.At(ev.W/2, ev.H/2)
		}
	}
	t.Fatal("no whole picture")
	return nil
}

func near(t *testing.T, want color.RGBA, got color.Color) {
	t.Helper()
	r, g, b, _ := got.RGBA()
	d := func(a uint8, b uint32) int { return max(int(a)-int(b>>8), int(b>>8)-int(a)) }
	assert.LessOrEqual(t, d(want.R, r)+d(want.G, g)+d(want.B, b), 24, "%v is not %v", got, want)
}

var (
	red  = color.RGBA{220, 30, 30, 255}
	blue = color.RGBA{30, 30, 220, 255}
)

func TestDesktopRecordAndReplay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		r := e.startDesktop(e.ctx, true)
		draw(t, r, red, 25)
		r.MovePointer(100, 60)
		r.Close("closed")

		rec, err := e.svc.Verify(e.ctx, r.ID())
		require.NoError(t, err)
		assert.Equal(t, recordings.KindDesktop, rec.Kind)
		assert.Equal(t, recordings.StateComplete, rec.State)
		assert.Equal(t, recordings.IntegrityVerified, rec.Integrity)
		assert.GreaterOrEqual(t, rec.Blobs, 3, "a part every 10 s")
		assert.EqualValues(t, 1000, rec.PictureEveryMs)
		parts, err := e.svc.DesktopParts(e.ctx, r.ID())
		require.NoError(t, err)
		require.Len(t, parts, rec.Blobs)
		assert.True(t, parts[0].Screen, "it starts with a whole picture")
		var stored int64
		for i, p := range parts {
			assert.Equal(t, i, p.Seq)
			assert.LessOrEqual(t, p.EndMs-p.AtMs, int64(10000), "a part holds at most 10 s")
			stored += p.StoredBytes
		}
		assert.Equal(t, stored, rec.DesktopBytes)
		used, err := e.svc.DesktopUsed(e.ctx)
		require.NoError(t, err)
		assert.Equal(t, stored, used)
		termUsed, err := e.svc.Used(e.ctx)
		require.NoError(t, err)
		assert.Zero(t, termUsed, "apart from terminals")

		events, gaps := e.pictures(e.ctx, r.ID())
		assert.Empty(t, gaps)
		near(t, red, center(t, events))
		last := events[len(events)-1]
		assert.Equal(t, "place", last.K)
		assert.Equal(t, 100, last.X, "the person's pointer")
		for i := 1; i < len(events); i++ {
			assert.GreaterOrEqual(t, events[i].T, events[i-1].T, "in order")
		}

		_, err = e.svc.Events(e.ctx, r.ID(), 0)
		assert.ErrorIs(t, err, recordings.ErrDesktopRecording)

		// from the middle: the last whole picture before
		page, err := e.svc.Pictures(e.ctx, r.ID(), 0, 20000)
		require.NoError(t, err)
		require.NotEmpty(t, page.Events)
		assert.Equal(t, "screen", page.Events[0].K)
	})
}

func TestDesktopRecordingOfAnotherOrganization(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		ra := e.startDesktop(e.ctx, false)
		draw(t, ra, red, 2)
		ra.Close("closed")
		b := repotest.Ctx(repotest.TenantB)
		rb := e.startDesktop(b, false)
		draw(t, rb, blue, 2)
		rb.Close("closed")

		_, err := e.svc.Pictures(b, ra.ID(), 0, -1)
		assert.ErrorIs(t, err, recordings.ErrNotFound)
		_, err = e.svc.DesktopParts(b, ra.ID())
		assert.ErrorIs(t, err, recordings.ErrNotFound)
		assert.ErrorIs(t, e.svc.Delete(b, ra.ID()), recordings.ErrNotFound)

		// B's part put in place of A's: refused, and named
		data, err := os.ReadFile(e.blobFile(rb.ID(), 0))
		require.NoError(t, err)
		fa := e.blobFile(ra.ID(), 0)
		require.NoError(t, os.Chmod(fa, 0o600))
		require.NoError(t, os.WriteFile(fa, data, 0o600)) //nolint:gosec // G703: a file of the test's own store
		events, gaps := e.pictures(e.ctx, ra.ID())
		require.NotEmpty(t, gaps)
		assert.Equal(t, recordings.GapChanged, gaps[0].Reason)
		assert.Zero(t, gaps[0].FromPart)
		for _, ev := range events {
			if ev.K == "screen" {
				t.Fatalf("a picture of the other organization was shown")
			}
		}
	})
}

func TestDesktopPartsMissingOrChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		r := e.startDesktop(e.ctx, false)
		draw(t, r, red, 14) // a part with the whole picture, one without
		require.NoError(t, r.Reset())
		draw(t, r, blue, 2) // a part with a whole picture
		r.Close("closed")
		parts, err := e.svc.DesktopParts(e.ctx, r.ID())
		require.NoError(t, err)
		require.Len(t, parts, 3, "%+v", parts)
		require.True(t, parts[0].Screen, "%+v", parts)
		require.False(t, parts[1].Screen, "%+v", parts)
		require.True(t, parts[2].Screen)

		// a part cut short
		f := e.blobFile(r.ID(), 1)
		data, err := os.ReadFile(f)
		require.NoError(t, err)
		require.NoError(t, os.Chmod(f, 0o600))
		require.NoError(t, os.WriteFile(f, data[:len(data)/2], 0o600)) //nolint:gosec // G703: a file of the test's own store
		events, gaps := e.pictures(e.ctx, r.ID())
		assert.Equal(t, []recordings.Gap{{FromPart: 1, ToPart: 1, FromT: parts[1].AtMs, ToT: parts[2].AtMs, Reason: recordings.GapChanged}}, gaps)
		near(t, red, center(t, events))

		// the first part gone: what follows it can't be drawn until the next whole picture
		require.NoError(t, os.Remove(e.blobFile(r.ID(), 0)))
		events, gaps = e.pictures(e.ctx, r.ID())
		assert.Equal(t, []recordings.Gap{
			{FromPart: 0, ToPart: 0, FromT: parts[0].AtMs, ToT: parts[2].AtMs, Reason: recordings.GapMissing},
			{FromPart: 1, ToPart: 1, FromT: parts[1].AtMs, ToT: parts[2].AtMs, Reason: recordings.GapAfterGap},
		}, gaps)
		near(t, blue, center(t, events))

		rec, err := e.svc.Verify(e.ctx, r.ID())
		require.NoError(t, err)
		assert.Equal(t, recordings.IntegrityVerified, rec.Integrity, "the list of parts is whole; the parts are checked when replayed")
	})
}

func TestDesktopResumedGoesOnInTheSameRecording(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		r := e.startDesktop(e.ctx, true)
		draw(t, r, red, 2)
		require.NoError(t, r.Reset()) // the websocket came back
		draw(t, r, blue, 2)
		r.Close("closed")
		list, n, err := e.svc.List(e.ctx, recordings.Filter{Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, 1, n, "one recording")
		assert.Equal(t, r.ID(), list[0].ID)
		events, gaps := e.pictures(e.ctx, r.ID())
		assert.Empty(t, gaps)
		var screens []color.Color
		for _, ev := range events {
			if ev.K == "screen" {
				img, err := jpeg.Decode(bytes.NewReader(ev.Img))
				require.NoError(t, err)
				screens = append(screens, img.At(ev.W/2, ev.H/2))
			}
		}
		require.GreaterOrEqual(t, len(screens), 2)
		near(t, red, screens[0])
		near(t, blue, screens[len(screens)-1])
	})
}

func TestDesktopStoreFailsHalfway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		r := e.startDesktop(e.ctx, true)
		draw(t, r, red, 12) // a part stored
		e.blobs.failWith(errors.New("the bucket is gone"))
		g := &guac{}
		var err error
		for i := 0; i < 30 && err == nil; i++ {
			time.Sleep(time.Second)
			err = r.Output(g.fill(40, 40, 8, 8, color.RGBA{uint8(i), 0, 0, 255}).sync().take())
		}
		require.Error(t, err, "the session is told: nothing more may be shown")
		select {
		case <-r.Failed():
		default:
			t.Fatal("not failed")
		}
		assert.ErrorContains(t, r.Err(), "the bucket is gone")
		require.Error(t, r.Output(g.sync().take()), "and stays failed")
		r.Close("recording failed")

		rec, err := e.svc.Verify(e.ctx, r.ID())
		require.NoError(t, err)
		assert.Equal(t, recordings.StateFailed, rec.State)
		assert.Equal(t, recordings.IntegrityVerified, rec.Integrity, "what was stored is sealed")
		assert.Positive(t, rec.Blobs)
		events, gaps := e.pictures(e.ctx, r.ID())
		assert.Empty(t, gaps)
		near(t, red, center(t, events))
	})
}

func TestDesktopRequiredCantStart(t *testing.T) {
	e := newDesktopEnv(t, recordings.Options{})
	e.svc.SetDesktopStore(nil, nil)
	_, err := e.svc.StartDesktop(e.ctx, recordings.Start{SessionID: "s", ClientID: "c", Username: "u", Kind: "rdp", Required: true})
	var u *recordings.Unavailable
	require.ErrorAs(t, err, &u)
	assert.Contains(t, u.Error(), "can't store recordings of desktops")
	list, _, err := e.svc.List(e.ctx, recordings.Filter{Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, list, "no row")

	e = newDesktopEnv(t, recordings.Options{})
	e.vault.lock(true)
	_, err = e.svc.StartDesktop(e.ctx, recordings.Start{SessionID: "s", ClientID: "c", Username: "u", Kind: "rdp", Required: true})
	require.ErrorAs(t, err, &u)
}

func TestDesktopSlowsDownNearItsLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{Desktop: recordings.DesktopOptions{Limits: recordings.Limits{Session: 400 << 10}}})
		r := e.startDesktop(e.ctx, false)
		assert.Equal(t, time.Second, r.Every())
		g := &guac{}
		require.NoError(t, r.Output(g.ins("size", 0, 320, 200).fill(0, 0, 320, 200, red).sync().take()))
		var everies []time.Duration
		for i := 0; i < 600 && r.Err() == nil; i++ {
			time.Sleep(time.Second)
			if err := r.Output(g.image(i%4*64, 0, noise(64, 64, uint64(i))).sync().take()); err != nil {
				break
			}
			if len(everies) == 0 || everies[len(everies)-1] != r.Every() {
				everies = append(everies, r.Every())
			}
		}
		synctest.Wait()
		assert.Equal(t, []time.Duration{time.Second, recordings.SlowEvery, recordings.SlowerEvery}, everies)
		require.ErrorIs(t, r.Err(), recordings.ErrSessionFull)
		r.Close("closed")
		rec, err := e.svc.Get(e.ctx, r.ID())
		require.NoError(t, err)
		assert.Equal(t, recordings.StateTruncated, rec.State)
		assert.LessOrEqual(t, rec.DesktopBytes, int64(400<<10))
	})
}

func TestDesktopNeverRecordsClipboardOrSound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		r := e.startDesktop(e.ctx, true)
		secret := "hunter2 is the password"
		b64 := base64.StdEncoding.EncodeToString([]byte(secret))
		g := &guac{}
		require.NoError(t, r.Output(g.ins("size", 0, 320, 200).fill(0, 0, 320, 200, red).sync().take()))
		for i := range 3 {
			time.Sleep(time.Second)
			g.ins("clipboard", 70+i, "text/plain").ins("blob", 70+i, b64).ins("end", 70+i)
			g.ins("audio", 80+i, "audio/L16;rate=44100,channels=2").ins("blob", 80+i, b64).ins("end", 80+i)
			g.ins("file", 90+i, "application/octet-stream", "notes.txt").ins("blob", 90+i, b64).ins("end", 90+i)
			require.NoError(t, r.Output(g.fill(5, 5, 5, 5, blue).sync().take()))
		}
		time.Sleep(time.Second)
		r.Close("closed")
		events, _ := e.pictures(e.ctx, r.ID())
		require.NotEmpty(t, events)
		for _, ev := range events {
			assert.Contains(t, []string{"screen", "tiles", "pointer", "place"}, ev.K)
			assert.False(t, bytes.Contains(ev.Img, []byte(secret)))
			assert.False(t, bytes.Contains(ev.Img, []byte(b64)))
		}
		// and what is stored, opened
		parts, err := e.svc.DesktopParts(e.ctx, r.ID())
		require.NoError(t, err)
		rec, err := e.svc.Get(e.ctx, r.ID())
		require.NoError(t, err)
		key, err := e.vault.Decrypt(e.ctx, rec.DataKey)
		require.NoError(t, err)
		for _, p := range parts {
			plain, err := e.svc.Blobs().ReadTagged(e.ctx, key, r.ID(), p.Seq, p.Tag)
			require.NoError(t, err)
			assert.False(t, bytes.Contains(plain, []byte(secret)))
			assert.False(t, bytes.Contains(plain, []byte(b64)))
			assert.False(t, bytes.Contains(plain, []byte("notes.txt")))
		}
	})
}

func TestDesktopHostileImagesEndInAnError(t *testing.T) {
	good := pngOf(8, 8, red)
	e := newDesktopEnv(t, recordings.Options{})
	for i := range good {
		for _, bad := range [][]byte{
			append(append(bytes.Clone(good[:i]), good[i]^0xff), good[i+1:]...), // one byte changed
			good[:i], // cut short
		} {
			r := e.startDesktop(e.ctx, true)
			g := &guac{}
			err := r.Output(g.ins("size", 0, 32, 32).image(0, 0, bad).sync().take())
			r.Close("closed") // whatever the canvas made of it, nothing panics
			if err == nil {
				err = r.Err()
			}
			_ = err // an error or a picture: both are fine, a crash isn't
		}
	}
	// the server's own: all of it went to the store or failed, and every row ended
	list, n, err := e.svc.List(e.ctx, recordings.Filter{Limit: 1000})
	require.NoError(t, err)
	assert.Equal(t, 2*len(good), n)
	for _, rec := range list {
		assert.NotEqual(t, recordings.StateRecording, rec.State)
	}
}

func TestDesktopServerStopsWithoutClosing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		r := e.startDesktop(e.ctx, true)
		draw(t, r, red, 12)
		// the process is killed: nothing closes the recording; another server's upkeep finds it
		time.Sleep(recordings.TouchEvery * 3)
		synctest.Wait()
		rec, err := e.svc.Get(e.ctx, r.ID())
		require.NoError(t, err)
		assert.Equal(t, recordings.StateRecording, rec.State, "alive while it touches")

		svc2 := recordings.NewService(e.store, e.vault, recordings.Options{})
		svc2.SetDesktopStore(recordings.NewDesktopBlobs(e.store, e.blobs, time.Now, nil), nil)
		n, err := e.store.Interrupt(e.ctx, -time.Second)
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		rec, err = svc2.Verify(e.ctx, r.ID())
		require.NoError(t, err)
		assert.Equal(t, recordings.StateInterrupted, rec.State)
		assert.Equal(t, recordings.IntegrityUnsealed, rec.Integrity)
		page, err := svc2.Pictures(e.ctx, r.ID(), 0, -1)
		require.NoError(t, err)
		assert.Empty(t, page.Gaps)
		near(t, red, center(t, page.Events))
		r.Close("closed")
	})
}

func TestDeletingADesktopRecording(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		r := e.startDesktop(e.ctx, true)
		draw(t, r, red, 12)
		assert.ErrorIs(t, e.svc.Delete(e.ctx, r.ID()), recordings.ErrInProgress)
		r.Close("closed")
		b := repotest.Ctx(repotest.TenantB)
		other := e.startDesktop(b, false)
		draw(t, other, blue, 2)
		other.Close("closed")

		require.NoError(t, e.svc.Delete(e.ctx, r.ID()))
		_, err := e.svc.Get(e.ctx, r.ID())
		assert.ErrorIs(t, err, recordings.ErrNotFound)
		files := 0
		_ = filepath.WalkDir(e.dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && !strings.Contains(p, "/.") {
				files++
				assert.Contains(t, p, other.ID(), "only the other recording's are left")
			}
			return nil
		})
		assert.Positive(t, files)
		used, err := e.svc.DesktopUsed(e.ctx)
		require.NoError(t, err)
		assert.Zero(t, used)

		// the blobs of an organization that is deleted
		n, err := e.svc.DeleteOrganizationDesktops(context.Background(), repotest.TenantB)
		require.NoError(t, err)
		assert.Equal(t, files, n)
	})
}

// The person moves the pointer anywhere they like, also far outside the screen: the recording stays readable.
func TestDesktopPointerFarAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		r := e.startDesktop(e.ctx, true)
		g := &guac{}
		require.NoError(t, r.Output(g.ins("size", 0, 320, 200).fill(0, 0, 320, 200, red).image(0, 0, noise(320, 80, 1)).sync().take()))
		for i, at := range [][2]int{{100000, 5}, {-5, 7}, {1 << 40, -(1 << 40)}, {65536, 65537}, {3, 4}} {
			time.Sleep(time.Second)
			r.MovePointer(at[0], at[1])
			require.NoError(t, r.Output(g.fill(10, 10, 16, 16, color.RGBA{byte(40 * i), 0, 0, 255}).sync().take())) //nolint:gosec // G115: below 256
		}
		// the remote machine's own mouse instruction too
		time.Sleep(time.Second)
		require.NoError(t, r.Output(g.ins("mouse", 999999999, -999999999, 0, 1).fill(10, 10, 16, 16, blue).sync().take()))
		time.Sleep(time.Second)
		synctest.Wait()
		r.Close("closed")
		rec, err := e.svc.Verify(e.ctx, r.ID())
		require.NoError(t, err)
		assert.Equal(t, recordings.IntegrityVerified, rec.Integrity)
		events, gaps := e.pictures(e.ctx, r.ID())
		assert.Empty(t, gaps)
		var places [][2]int
		for _, ev := range events {
			if ev.K == "place" {
				places = append(places, [2]int{ev.X, ev.Y})
			}
		}
		assert.Contains(t, places, [2]int{3, 4})
		for _, p := range places {
			assert.LessOrEqual(t, p[0], 1<<16)
			assert.LessOrEqual(t, p[1], 1<<16)
		}
	})
}

// A part that is as stored, but not a valid recording (a fault of the server that wrote it), is named unreadable.
func TestDesktopPartUnreadable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		r := e.startDesktop(e.ctx, false)
		draw(t, r, red, 2)
		time.Sleep(recordings.PartEvery)
		synctest.Wait()
		rec, err := e.svc.Get(e.ctx, r.ID())
		require.NoError(t, err)
		require.Equal(t, 1, rec.Blobs)
		key, err := e.vault.Decrypt(e.ctx, rec.DataKey)
		require.NoError(t, err)
		// the next part, written as the recorder would, of bytes that aren't the format
		bad := append([]byte("PDR\x01"), 4, 0x88, 0x01, 2, 0xff, 0xff, 0xff, 0xff, 0x0f, 0)
		_, err = e.svc.Blobs().WritePart(e.ctx, key, r.ID(), recordings.Part{Seq: 1, AtMs: 3000, EndMs: 3000}, bad, recordings.Limits{})
		require.NoError(t, err)
		r.Close("closed") // its own last part fails: the count moved on
		_, gaps := e.pictures(e.ctx, r.ID())
		require.NotEmpty(t, gaps)
		assert.Equal(t, recordings.GapUnreadable, gaps[0].Reason)
		assert.Equal(t, 1, gaps[0].FromPart)
	})
}

// A store that doesn't answer: a recording that isn't required never holds up the desktop noticeably and ends, one
// that is required holds it up for a few seconds and ends; the person is told by the error. Both are sealed later, as
// failed because they could not keep up.
func TestDesktopStoreThatDoesntAnswer(t *testing.T) {
	for _, required := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			e := newDesktopEnv(t, recordings.Options{})
			r := e.startDesktop(e.ctx, required)
			draw(t, r, red, 12) // a part stored
			e.blobs.slow(time.Hour)
			g := &guac{}
			var err error
			var worst time.Duration
			began := time.Now()
			for i := 0; i < 60 && err == nil; i++ { // the whole screen changes: a part each second
				time.Sleep(time.Second)
				at := time.Now()
				err = r.Output(g.image(0, 0, noise(320, 200, uint64(i))).sync().take())
				worst = max(worst, time.Since(at))
			}
			t.Logf("required %v: the longest Output %v, failed after %v: %v", required, worst, time.Since(began), err)
			require.ErrorIs(t, err, canvas.ErrBehind)
			if required {
				assert.LessOrEqual(t, worst, 5*time.Second)
			} else {
				assert.LessOrEqual(t, worst, 20*time.Millisecond)
			}
			assert.Less(t, time.Since(began), 15*time.Second, "two parts in memory, MaxBehind and MaxWait")

			at := time.Now()
			r.Close("closed")
			assert.LessOrEqual(t, time.Since(at), 10*time.Second, "Close waits no longer")
			<-r.Done()
			rec, err := e.svc.Verify(e.ctx, r.ID())
			require.NoError(t, err)
			assert.Equal(t, recordings.StateFailed, rec.State)
			assert.Equal(t, recordings.ReasonBehind, rec.EndReason)
			assert.Equal(t, recordings.IntegrityVerified, rec.Integrity, "what was stored is sealed")
			assert.Positive(t, rec.Blobs)
		})
	}
}

// Close waits so long, then the rest is stored and sealed in the background; a server that stops waits for it.
func TestDesktopClosedWhileTheStoreIsSlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		r := e.startDesktop(e.ctx, true)
		draw(t, r, red, 3)
		e.blobs.slow(25 * time.Second)
		at := time.Now()
		r.Close("closed")
		assert.Equal(t, 10*time.Second, time.Since(at))
		select {
		case <-r.Done():
			t.Fatal("sealed before the part was stored")
		default:
		}
		require.NoError(t, e.svc.WaitDesktops(e.ctx))
		assert.Equal(t, 25*time.Second, time.Since(at))
		rec, err := e.svc.Verify(e.ctx, r.ID())
		require.NoError(t, err)
		assert.Equal(t, recordings.StateComplete, rec.State)
		assert.Equal(t, recordings.IntegrityVerified, rec.Integrity)
		assert.Equal(t, 1, rec.Blobs)
		events, gaps := e.pictures(e.ctx, r.ID())
		assert.Empty(t, gaps)
		near(t, red, center(t, events))
	})
}

// A desktop closed while the server waits for the others to be sealed is waited for too.
func TestWaitDesktopsWhileOneCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		a, b := e.startDesktop(e.ctx, true), e.startDesktop(e.ctx, true)
		draw(t, a, red, 3)
		draw(t, b, red, 3)
		e.blobs.slow(25 * time.Second)
		at := time.Now()
		a.Close("closed")
		waited := make(chan error, 1)
		go func() { waited <- e.svc.WaitDesktops(e.ctx) }()
		time.Sleep(5 * time.Second)
		b.Close("closed") // during the wait
		require.NoError(t, <-waited)
		assert.Greater(t, time.Since(at), 25*time.Second)
		for _, r := range []*recordings.DesktopRecorder{a, b} {
			select {
			case <-r.Done():
			default:
				t.Fatal("not sealed")
			}
		}
		require.NoError(t, e.svc.WaitDesktops(e.ctx), "none left")
	})
}

// Desktops take from the memory of the server's recordings: one that doesn't fit isn't recorded, and one that grows
// past what is left fails.
func TestDesktopMemory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		each := recordings.DesktopMemoryOf(320, 200)
		e := newDesktopEnv(t, recordings.Options{Desktop: recordings.DesktopOptions{Memory: 2*each + each/2}})
		a, b := e.startDesktop(e.ctx, true), e.startDesktop(e.ctx, false)
		_, err := e.svc.StartDesktop(e.ctx, recordings.Start{SessionID: "s3", ClientID: "c1", Username: "alice",
			Kind: "rdp", Cols: 320, Rows: 200, Required: true})
		var u *recordings.Unavailable
		require.ErrorAs(t, err, &u)
		assert.Contains(t, u.Message, "as many desktops now as its memory allows")
		list, _, err := e.svc.List(e.ctx, recordings.Filter{Limit: 10})
		require.NoError(t, err)
		assert.Len(t, list, 2, "no row for it")

		a.Close("closed")
		<-a.Done()
		c := e.startDesktop(e.ctx, true)
		draw(t, c, red, 2)

		// b grows to a screen that doesn't fit in what is left
		g := &guac{}
		err = b.Output(g.ins("size", 0, 1920, 1080).image(0, 0, noise(1920, 1080, 7)).sync().take())
		if err == nil {
			<-b.Failed()
			err = b.Err()
		}
		require.ErrorIs(t, err, canvas.ErrLimit)
		assert.ErrorContains(t, err, "memory")

		// b's session goes on unrecorded; what b took is given back already, so another desktop fits
		synctest.Wait()
		used, _ := e.svc.DesktopMemory()
		assert.Less(t, used, each+each/2, "c's, and b's parts until b's session ends")
		d := e.startDesktop(e.ctx, true)
		draw(t, d, red, 2)
		b.Close("closed")
		c.Close("closed")
		d.Close("closed")
		<-b.Done()
		<-c.Done()
		<-d.Done()
		used, limit := e.svc.DesktopMemory()
		assert.Zero(t, used, "all given back")
		assert.Equal(t, 2*each+each/2, limit)
	})
}

// A store that can't be read: the replay says so (503), and names no gap that may not be there.
func TestDesktopStoreUnreadable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newDesktopEnv(t, recordings.Options{})
		r := e.startDesktop(e.ctx, true)
		draw(t, r, red, 2)
		r.Close("closed")
		e.blobs.mu.Lock()
		e.blobs.get = errors.New("the bucket doesn't answer")
		e.blobs.mu.Unlock()
		_, err := e.svc.Pictures(e.ctx, r.ID(), 0, -1)
		var apiErr errors2.APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, recordings.ErrNoDesktopStore.ErrCode, apiErr.ErrCode)
	})
}
