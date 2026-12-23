package recordings_test

import (
	"bytes"
	"crypto/rand"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/recordings"
)

// Output that compresses very well (`yes`) makes few chunks: each holds up to MaxChunkOutput, not ChunkBytes of it.
func TestVeryCompressibleOutputMakesFewChunks(t *testing.T) {
	e := newEnv(t, recordings.Options{})
	r := e.start(false)
	line := bytes.Repeat([]byte("y\r\n"), 32<<10/3)
	const total = 64 << 20
	sent := 0
	for sent < total {
		require.NoError(t, r.Output(line))
		sent += len(line)
	}
	r.Close("exited")
	rec, err := e.svc.Get(e.ctx, r.ID())
	require.NoError(t, err)
	assert.EqualValues(t, sent, rec.OutputBytes)
	// before: one chunk (a row and a transaction) per 64 KiB of events, 1024 for 64 MiB
	assert.LessOrEqual(t, rec.Chunks, total/recordings.MaxChunkOutput+2, "at most MaxChunkOutput of events a chunk")
	t.Logf("%d MiB of `yes`: %d chunks, %d bytes stored", total>>20, rec.Chunks, rec.StoredBytes)

	// replayed in pages of bounded output
	from, pages, got := 0, 0, 0
	for {
		page, err := e.svc.Events(e.ctx, r.ID(), from)
		require.NoError(t, err)
		n := len(output(page.Events))
		assert.LessOrEqual(t, n, recordings.MaxChunkOutput, "a page of at most MaxChunkOutput of output")
		got += n
		pages++
		from = *page.Next
		if page.Done {
			break
		}
	}
	assert.Equal(t, sent, got)
	assert.GreaterOrEqual(t, pages, total/recordings.MaxChunkOutput-1)
}

func TestLimitOnASessionsOutput(t *testing.T) {
	e := newEnv(t, recordings.Options{Limits: recordings.Limits{SessionOutput: 1 << 20}})
	r := e.start(false)
	require.NoError(t, r.Output(make([]byte, 1<<20-10)))
	require.ErrorIs(t, r.Output([]byte("0123456789abcdef")), recordings.ErrSessionFull)
	r.Close("exited")
	rec, err := e.svc.Get(e.ctx, r.ID())
	require.NoError(t, err)
	assert.Equal(t, recordings.StateTruncated, rec.State)
	assert.EqualValues(t, 1<<20, rec.OutputBytes, "up to the limit")
	got := output(e.replay(r.ID()))
	assert.Equal(t, "0123456789", string(got[len(got)-10:]))
}

// Sizes with no output between them are one event; the same size twice is none.
func TestResizesCoalesce(t *testing.T) {
	e := newEnv(t, recordings.Options{})
	r := e.start(false) // 80x24
	for i := range 100000 {
		require.NoError(t, r.Resize(100+i%50, 30))
	}
	require.NoError(t, r.Resize(120, 40))
	require.NoError(t, r.Output([]byte("x")))
	require.NoError(t, r.Resize(120, 40))
	require.NoError(t, r.Resize(90, 20))
	r.Close("exited")
	events := e.replay(r.ID())
	require.Len(t, events, 3)
	assert.Equal(t, [2]int{120, 40}, [2]int{events[0].Cols, events[0].Rows})
	assert.Equal(t, "x", string(events[1].Output))
	assert.Equal(t, [2]int{90, 20}, [2]int{events[2].Cols, events[2].Rows})
}

// A hostile page can't make replay crawl: sizes are recorded at most once a second, and the last one always is.
func TestResizesAtMostOncePerSecond(t *testing.T) {
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}
	e := newEnv(t, recordings.Options{Now: clock})
	r := e.start(false) // 80x24
	for i := range 1000 {
		require.NoError(t, r.Output([]byte("x")))
		require.NoError(t, r.Resize(100+i%50, 30))
		advance(10 * time.Millisecond)
	}
	require.NoError(t, r.Output([]byte("y")))
	require.NoError(t, r.Resize(132, 43))
	r.Close("exited")
	var sizes [][2]int
	var out []byte
	for _, ev := range e.replay(r.ID()) {
		if ev.Output != nil {
			out = append(out, ev.Output...)
		} else {
			sizes = append(sizes, [2]int{ev.Cols, ev.Rows})
		}
	}
	assert.LessOrEqual(t, len(sizes), 1+1+10+1, "the start, the first change, one a second for 10 s, the last")
	assert.Equal(t, [2]int{132, 43}, sizes[len(sizes)-1], "the last size is recorded")
	assert.Equal(t, strings.Repeat("x", 1000)+"y", string(out), "all output")
}

// Many small events make more chunks, and pages of a bounded number of events.
func TestManyEventsArePagedInBounds(t *testing.T) {
	e := newEnv(t, recordings.Options{})
	r := e.start(false)
	var sent []byte
	for i := range 100000 {
		b := []byte{byte('a' + i%26)}
		require.NoError(t, r.Output(b))
		require.NoError(t, r.Resize(80+i%2, 24))
		sent = append(sent, b...)
	}
	r.Close("exited")
	rec, err := e.svc.Get(e.ctx, r.ID())
	require.NoError(t, err)
	assert.GreaterOrEqual(t, rec.Chunks, 100000/recordings.MaxChunkEvents)

	var got []byte
	from := 0
	for {
		page, err := e.svc.Events(e.ctx, r.ID(), from)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(page.Events), 20000, "events in a page")
		got = append(got, output(page.Events)...)
		from = *page.Next
		if page.Done {
			break
		}
	}
	assert.Equal(t, sent, got)
}

func TestSeal(t *testing.T) {
	setup := func(t *testing.T) (*env, string) {
		e := newEnv(t, recordings.Options{})
		r := e.start(false)
		noise := make([]byte, 3*recordings.ChunkBytes)
		_, _ = rand.Read(noise)
		require.NoError(t, r.Output(noise))
		r.Close("exited")
		return e, r.ID()
	}
	integrity := func(t *testing.T, e *env, id string) string {
		t.Helper()
		rec, err := e.svc.Verify(e.ctx, id)
		require.NoError(t, err)
		return rec.Integrity
	}

	t.Run("verified", func(t *testing.T) {
		e, id := setup(t)
		assert.Equal(t, recordings.IntegrityVerified, integrity(t, e, id))
	})
	for name, change := range map[string]string{
		"another user":        "UPDATE session_recordings SET username = 'mallory'",
		"another device":      "UPDATE session_recordings SET client_id = 'other'",
		"another time":        "UPDATE session_recordings SET started_at = started_at - 3600000",
		"how it ended":        "UPDATE session_recordings SET state = 'failed'",
		"the last chunk":      "DELETE FROM session_recording_chunks WHERE seq = (SELECT max(seq) FROM session_recording_chunks)",
		"a chunk's content":   "UPDATE session_recording_chunks SET data = data || x'00' WHERE seq = 0",
		"fewer chunks":        "UPDATE session_recordings SET chunks = chunks - 1",
		"the seal itself":     "UPDATE session_recordings SET seal = x'00' || seal",
		"another recording's": "UPDATE session_recordings SET id = 'x' || id",
	} {
		t.Run(name, func(t *testing.T) {
			e, id := setup(t)
			_, err := e.db.Exec(change)
			require.NoError(t, err)
			if name == "another recording's" {
				id = "x" + id
				_, err = e.db.Exec("UPDATE session_recording_chunks SET recording_id = 'x' || recording_id")
				require.NoError(t, err)
			}
			assert.Equal(t, recordings.IntegrityChanged, integrity(t, e, id))
		})
	}
	t.Run("unsealed", func(t *testing.T) {
		e := newEnv(t, recordings.Options{})
		r := e.start(false)
		assert.Equal(t, recordings.IntegrityUnsealed, integrity(t, e, r.ID()), "still recording")
		r.Abandon()
		assert.Equal(t, recordings.IntegrityUnsealed, integrity(t, e, r.ID()), "its server stopped")
	})
}

func TestShorteningTheRetention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, recordings.Options{MinRetentionDays: 5})
		_, _, err := e.svc.PutSetting(e.ctx, "on", 4, "jason", true)
		assert.Error(t, err, "under the server's minimum")
		_, change, err := e.svc.PutSetting(e.ctx, "on", 30, "jason", false)
		require.NoError(t, err, "the first choice")
		assert.Equal(t, recordings.Change{}, change)

		r := e.start(false)
		require.NoError(t, r.Output([]byte("evidence")))
		r.Close("exited")
		time.Sleep(20 * 24 * time.Hour)

		_, _, err = e.svc.PutSetting(e.ctx, "on", 10, "ida", false)
		require.ErrorIs(t, err, recordings.ErrConfirmationRequired)
		st, change, err := e.svc.PutSetting(e.ctx, "on", 10, "ida", true)
		require.NoError(t, err)
		assert.True(t, change.Shortened)
		assert.True(t, time.Now().Add(recordings.ShorteningGrace).Equal(change.DeletesFrom))
		days, until := st.EffectiveRetentionDays(time.Now())
		assert.Equal(t, 30, days, "kept as long as before for now")
		assert.Equal(t, change.DeletesFrom, until)

		n, err := e.svc.Sweep(e.ctx)
		require.NoError(t, err)
		assert.Zero(t, n, "nothing deleted in the first 7 days")
		time.Sleep(recordings.ShorteningGrace - time.Hour)
		n, err = e.svc.Sweep(e.ctx)
		require.NoError(t, err)
		assert.Zero(t, n)

		// lengthening and shortening again in the grace keeps what the longest kept
		_, _, err = e.svc.PutSetting(e.ctx, "on", 12, "ida", false)
		require.NoError(t, err, "longer than the new retention: no confirmation")
		time.Sleep(2 * time.Hour)
		n, err = e.svc.Sweep(e.ctx)
		require.NoError(t, err)
		assert.Equal(t, 1, n, "after 7 days, the shorter retention applies")

		_, _, err = e.svc.PutSetting(e.ctx, "off", 12, "ida", false)
		require.ErrorIs(t, err, recordings.ErrConfirmationRequired, "turning recording off")
		_, change, err = e.svc.PutSetting(e.ctx, "off", 12, "ida", true)
		require.NoError(t, err)
		assert.True(t, change.TurnedOff)
		assert.False(t, change.Shortened)
	})
}

func TestDisabledServer(t *testing.T) {
	e := newEnv(t, recordings.Options{Disabled: true})
	_, _, err := e.svc.PutSetting(e.ctx, "required", 30, "jason", false)
	require.NoError(t, err)
	_, err = e.svc.Check(e.ctx)
	var unavailable *recordings.Unavailable
	require.ErrorAs(t, err, &unavailable, "required, and this server doesn't record")
	assert.Contains(t, unavailable.Message, "this server doesn't record")

	_, _, err = e.svc.PutSetting(e.ctx, "on", 30, "jason", false)
	require.NoError(t, err)
	mode, err := e.svc.Check(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, recordings.On, mode)
	_, err = e.svc.Start(e.ctx, recordings.Start{SessionID: "s"})
	require.ErrorAs(t, err, &unavailable, "on: the session goes on, unrecorded")
}
