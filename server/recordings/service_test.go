package recordings_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/tenant"
)

// fakeVault encrypts with a fixed key per tenant, like the vault does, and can be locked.
type fakeVault struct {
	mu     sync.Mutex
	locked bool
}

func (v *fakeVault) key(ctx context.Context) []byte {
	tid, _ := tenant.FromContext(ctx)
	return bytes.Repeat([]byte(tid+"-"), 32)[:32]
}

func (v *fakeVault) Encrypt(ctx context.Context, plain []byte) (string, error) {
	if v.IsLocked(ctx) {
		return "", errors.New("locked")
	}
	return vault.EncryptValue(plain, v.key(ctx))
}

func (v *fakeVault) Decrypt(ctx context.Context, encoded string) ([]byte, error) {
	if v.IsLocked(ctx) {
		return nil, errors.New("locked")
	}
	return vault.DecryptValue(encoded, v.key(ctx))
}

func (v *fakeVault) IsLocked(context.Context) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.locked
}

func (v *fakeVault) lock(locked bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.locked = locked
}

// faultyStore fails or hangs Append on request.
type faultyStore struct {
	recordings.Store
	mu    sync.Mutex
	fail  error
	hang  bool
	reads int
}

func (s *faultyStore) Setting(ctx context.Context) (recordings.Setting, bool, error) {
	s.mu.Lock()
	s.reads++
	s.mu.Unlock()
	return s.Store.Setting(ctx)
}

func (s *faultyStore) settingReads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

func (s *faultyStore) set(fail error, hang bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail, s.hang = fail, hang
}

func (s *faultyStore) Append(ctx context.Context, id string, c recordings.Chunk, l recordings.Limits) error {
	s.mu.Lock()
	fail, hang := s.fail, s.hang
	s.mu.Unlock()
	if hang {
		<-ctx.Done()
		return ctx.Err()
	}
	if fail != nil {
		return fail
	}
	return s.Store.Append(ctx, id, c, l)
}

type env struct {
	t     *testing.T
	db    *sqlx.DB
	path  string
	store *faultyStore
	vault *fakeVault
	svc   *recordings.Service
	ctx   context.Context
}

func newEnv(t *testing.T, o recordings.Options) *env {
	dir := t.TempDir()
	db := openDBAt(t, filepath.Join(dir, "recordings.db"))
	e := &env{t: t, db: db, path: filepath.Join(dir, "recordings.db"), store: &faultyStore{Store: recordings.NewSQLiteStore(db)},
		vault: &fakeVault{}, ctx: repotest.Ctx(repotest.TenantA)}
	e.svc = recordings.NewService(e.store, e.vault, o)
	return e
}

func (e *env) start(required bool) *recordings.Recorder {
	e.t.Helper()
	r, err := e.svc.Start(e.ctx, recordings.Start{SessionID: "s1", ClientID: "c1", ClientName: "web-01", Username: "alice",
		Login: "ubuntu", Kind: "ssh", Host: "127.0.0.1", Port: 22, Cols: 80, Rows: 24, Required: required})
	require.NoError(e.t, err)
	return r
}

// replay returns every event of a recording, page by page.
func (e *env) replay(id string) []recordings.Event {
	e.t.Helper()
	var events []recordings.Event
	from := 0
	for {
		page, err := e.svc.Events(e.ctx, id, from)
		require.NoError(e.t, err)
		events = append(events, page.Events...)
		require.NotNil(e.t, page.Next)
		from = *page.Next
		if page.Done {
			return events
		}
	}
}

func output(events []recordings.Event) []byte {
	var out []byte
	for _, ev := range events {
		out = append(out, ev.Output...)
	}
	return out
}

func randomInt(n int) int {
	v, _ := rand.Int(rand.Reader, big.NewInt(int64(n)))
	return int(v.Int64())
}

func TestRecordAndReplay(t *testing.T) {
	e := newEnv(t, recordings.Options{})
	r := e.start(true)
	require.NoError(t, r.Output([]byte("$ ls\r\n")))
	require.NoError(t, r.Resize(120, 40))
	require.NoError(t, r.Output([]byte("caf\xc3")))  // é split between two writes
	require.NoError(t, r.Output([]byte("\xa9\r\n"))) // ... and its second half
	r.Close("exited")

	rec, err := e.svc.Get(e.ctx, r.ID())
	require.NoError(t, err)
	assert.Equal(t, recordings.StateComplete, rec.State)
	assert.Equal(t, "exited", rec.EndReason)
	assert.Equal(t, "web-01", rec.ClientName)
	assert.True(t, rec.Required)
	assert.EqualValues(t, len("$ ls\r\ncafé\r\n"), rec.OutputBytes)
	require.NotNil(t, rec.EndedAt)

	events := e.replay(r.ID())
	require.Len(t, events, 5)
	assert.Equal(t, 80, events[0].Cols, "the size at the start")
	assert.Equal(t, 24, events[0].Rows)
	assert.Equal(t, 120, events[2].Cols)
	assert.Equal(t, "$ ls\r\ncafé\r\n", string(output(events)))

	// what the API sends
	b, err := json.Marshal(events[:2])
	require.NoError(t, err)
	assert.JSONEq(t, `[{"t":`+jsonInt(events[0].T)+`,"cols":80,"rows":24},{"t":`+jsonInt(events[1].T)+`,"o":"JCBscw0K"}]`, string(b))

	assert.ErrorIs(t, r.Output([]byte("late")), recordings.ErrEnded, "nothing after the end")
}

func jsonInt(v int64) string { b, _ := json.Marshal(v); return string(b) }

func TestLargeFastOutputIsKeptWhole(t *testing.T) {
	e := newEnv(t, recordings.Options{})
	r := e.start(false)
	var sent []byte
	text := []byte("ünïcödé ✓ 日本語 lines of output\r\n")
	for len(sent) < 3<<20 {
		var p []byte
		if randomInt(4) == 0 {
			p = make([]byte, randomInt(70<<10)) // binary, also larger than a chunk
			_, _ = rand.Read(p)
		} else {
			p = bytes.Repeat(text, randomInt(3000)+1)
			p = p[:randomInt(len(p))+1] // cut anywhere, also inside a character
		}
		require.NoError(t, r.Output(p))
		sent = append(sent, p...)
	}
	r.Close("exited")

	rec, err := e.svc.Get(e.ctx, r.ID())
	require.NoError(t, err)
	assert.EqualValues(t, len(sent), rec.OutputBytes)
	assert.Greater(t, rec.Chunks, 1, "in chunks")
	got := output(e.replay(r.ID()))
	assert.True(t, bytes.Equal(sent, got), "every byte, in order: %d of %d", len(got), len(sent))
}

func TestStoredEncrypted(t *testing.T) {
	e := newEnv(t, recordings.Options{})
	r := e.start(false)
	secret := []byte("TOP-SECRET-ON-SCREEN ")
	require.NoError(t, r.Output(bytes.Repeat(secret, 10000)))
	r.Close("exited")
	assert.Equal(t, bytes.Repeat(secret, 10000), output(e.replay(r.ID())))

	for _, name := range []string{e.path, e.path + "-wal"} {
		b, err := os.ReadFile(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		require.NoError(t, err)
		assert.False(t, bytes.Contains(b, []byte("TOP-SECRET")), "nothing in clear in %s", name)
	}

	other := repotest.Ctx(repotest.TenantB)
	_, err := e.svc.Events(other, r.ID(), 0)
	assert.ErrorIs(t, err, recordings.ErrNotFound, "another organization")

	e.vault.lock(true)
	_, err = e.svc.Events(e.ctx, r.ID(), 0)
	assert.ErrorIs(t, err, recordings.ErrVaultLocked)
}

// A deleted recording leaves nothing behind in the files of a standalone server: neither its chunks nor its key.
func TestDeletedLeavesNothingInTheFile(t *testing.T) {
	e := newEnv(t, recordings.Options{})
	r := e.start(false)
	chunk := make([]byte, 3*recordings.ChunkBytes)
	_, _ = rand.Read(chunk) // doesn't compress: what is stored is as long, and unlike anything else
	require.NoError(t, r.Output(chunk))
	r.Close("exited")
	rec, err := e.store.Get(e.ctx, r.ID())
	require.NoError(t, err)
	chunks, err := e.store.Chunks(e.ctx, r.ID(), 0, 1)
	require.NoError(t, err)
	require.Len(t, chunks, 1)
	sealed := chunks[0].Data[100:132]

	contains := func(name string, what []byte) bool {
		b, err := os.ReadFile(name)
		if errors.Is(err, os.ErrNotExist) {
			return false
		}
		require.NoError(t, err)
		return bytes.Contains(b, what)
	}
	files := []string{e.path, e.path + "-wal"}
	found := false
	for _, name := range files {
		found = found || contains(name, sealed)
	}
	require.True(t, found, "the test looks for what is stored")

	require.NoError(t, e.svc.Delete(e.ctx, r.ID()))
	for _, name := range files {
		assert.False(t, contains(name, sealed), "a chunk in %s", name)
		assert.False(t, contains(name, []byte(rec.DataKey)), "the key in %s", name)
	}
}

func TestFlushesWhatWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, recordings.Options{})
		r := e.start(false)
		require.NoError(t, r.Output([]byte("hello")))
		rec, err := e.svc.Get(e.ctx, r.ID())
		require.NoError(t, err)
		assert.Zero(t, rec.Chunks, "kept in memory for now")

		time.Sleep(recordings.FlushAfter + 2*time.Second)
		synctest.Wait()
		rec, err = e.svc.Get(e.ctx, r.ID())
		require.NoError(t, err)
		assert.Equal(t, 1, rec.Chunks, "stored after FlushAfter")

		// a stopped server: the sweeper of another one finds it interrupted
		time.Sleep(recordings.TouchEvery + 2*time.Second)
		synctest.Wait()
		rec, err = e.svc.Get(e.ctx, r.ID())
		require.NoError(t, err)
		assert.WithinDuration(t, time.Now(), rec.SeenAt, 5*time.Second, "alive without output")
		r.Close("exited")
	})
}

func TestInterruptedAndRetention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var expired []int
		e := newEnv(t, recordings.Options{Expired: func(_ context.Context, n int) { expired = append(expired, n) }})
		_, _, err := e.svc.PutSetting(e.ctx, "on", 2, "sam", false)
		require.NoError(t, err)
		lost := e.start(false)
		require.NoError(t, lost.Output([]byte("before the crash")))
		time.Sleep(recordings.FlushAfter + 2*time.Second)
		synctest.Wait()
		lost.Abandon() // the server died: nothing more is said

		time.Sleep(recordings.StaleAfter + time.Minute)
		_, err = e.svc.Sweep(context.Background())
		require.NoError(t, err)
		rec, err := e.svc.Get(e.ctx, lost.ID())
		require.NoError(t, err)
		assert.Equal(t, recordings.StateInterrupted, rec.State)
		assert.Equal(t, "before the crash", string(output(e.replay(lost.ID()))), "what was stored can be replayed")

		time.Sleep(47 * time.Hour)
		kept := e.start(false)
		kept.Close("exited")
		time.Sleep(2 * time.Hour)
		n, err := e.svc.Sweep(context.Background())
		require.NoError(t, err)
		assert.Equal(t, 1, n, "the interrupted one ended over 2 days ago")
		assert.Equal(t, []int{1}, expired)
		_, err = e.svc.Get(e.ctx, lost.ID())
		assert.ErrorIs(t, err, recordings.ErrNotFound)
		_, err = e.svc.Get(e.ctx, kept.ID())
		require.NoError(t, err)
	})
}

func TestLimits(t *testing.T) {
	e := newEnv(t, recordings.Options{Limits: recordings.Limits{Session: 2 * recordings.ChunkBytes, Organization: 5 * recordings.ChunkBytes / 2}})
	r := e.start(true)
	noise := make([]byte, 5*recordings.ChunkBytes) // doesn't compress
	_, _ = rand.Read(noise)
	err := r.Output(noise)
	require.ErrorIs(t, err, recordings.ErrSessionFull)
	select {
	case <-r.Failed():
	default:
		t.Fatal("Failed is closed")
	}
	r.Close("recording_failed")
	rec, err := e.svc.Get(e.ctx, r.ID())
	require.NoError(t, err)
	assert.Equal(t, recordings.StateTruncated, rec.State)
	assert.LessOrEqual(t, rec.StoredBytes, int64(2*recordings.ChunkBytes))
	used, err := e.svc.Used(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, rec.StoredBytes, used)

	r2 := e.start(false)
	require.ErrorIs(t, r2.Output(noise), recordings.ErrOrganizationFull)
	r2.Close("exited")

	_, _, err = e.svc.PutSetting(e.ctx, "required", 30, "sam", false)
	require.NoError(t, err)
	_, err = e.svc.Check(e.ctx)
	var unavailable *recordings.Unavailable
	require.ErrorAs(t, err, &unavailable, "full")
	assert.Contains(t, unavailable.Message, "delete recordings")
	_, err = e.svc.Start(e.ctx, recordings.Start{SessionID: "s", Required: true})
	require.ErrorAs(t, err, &unavailable)

	// deleting makes room
	require.NoError(t, e.svc.Delete(e.ctx, r.ID()))
	mode, err := e.svc.Check(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, recordings.Required, mode)
}

func TestCheck(t *testing.T) {
	e := newEnv(t, recordings.Options{})
	mode, err := e.svc.Check(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, recordings.Off, mode, "off by default")

	_, _, err = e.svc.PutSetting(e.ctx, "on", 30, "sam", false)
	require.NoError(t, err)
	e.vault.lock(true)
	mode, err = e.svc.Check(e.ctx)
	require.NoError(t, err, "on goes on unrecorded")
	assert.Equal(t, recordings.On, mode)
	_, err = e.svc.Start(e.ctx, recordings.Start{SessionID: "s"})
	var unavailable *recordings.Unavailable
	require.ErrorAs(t, err, &unavailable)
	assert.Contains(t, unavailable.Message, "vault is locked")

	_, _, err = e.svc.PutSetting(e.ctx, "required", 30, "sam", false)
	require.NoError(t, err)
	mode, err = e.svc.Check(e.ctx)
	assert.Equal(t, recordings.Required, mode)
	require.ErrorAs(t, err, &unavailable)

	for _, bad := range []struct {
		mode string
		days int
	}{{"always", 30}, {"on", 0}, {"on", recordings.DefaultMaxRetentionDays + 1}} {
		_, _, err = e.svc.PutSetting(e.ctx, bad.mode, bad.days, "sam", true)
		assert.Error(t, err, bad)
	}
}

func TestFailures(t *testing.T) {
	t.Run("a write fails", func(t *testing.T) {
		e := newEnv(t, recordings.Options{})
		r := e.start(true)
		e.store.set(errors.New("disk full"), false)
		noise := make([]byte, 3*recordings.ChunkBytes) // doesn't compress: makes chunks
		_, _ = rand.Read(noise)
		err := r.Output(noise)
		if err == nil { // the second chunk may still be under way
			<-r.Failed()
			err = r.Err()
		}
		require.ErrorContains(t, err, "disk full")
		r.Close("recording_failed")
		rec, err := e.svc.Get(e.ctx, r.ID())
		require.NoError(t, err)
		assert.Equal(t, recordings.StateFailed, rec.State)
	})

	t.Run("the database hangs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := newEnv(t, recordings.Options{})
			r := e.start(true)
			e.store.set(nil, true)
			require.NoError(t, r.Output([]byte("x")))
			start := time.Now()
			r.Close("server_stopping")
			assert.LessOrEqual(t, time.Since(start), 5*time.Second, "Close doesn't wait for long")
			synctest.Wait()
			time.Sleep(time.Minute) // the write gives up
			synctest.Wait()
		})
	})
}

type usageWriter struct {
	mu   sync.Mutex
	recs []metering.Record
}

func (w *usageWriter) WriteUsage(_ context.Context, recs []metering.Record) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.recs = append(w.recs, recs...)
	return nil
}

// The time recorded counts until the recording stops, by kind: a desktop's apart from a terminal's.
func TestTimeRecordedIsMetered(t *testing.T) {
	var mu sync.Mutex
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	pass := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	w := &usageWriter{}
	meter := metering.New(metering.Options{Node: "n", Writer: w, Now: clock})
	e := newEnv(t, recordings.Options{Meter: meter})
	terminal := e.start(false)
	desktop, err := e.svc.Start(e.ctx, recordings.Start{SessionID: "s2", ClientID: "c1", Username: "alice",
		Kind: metering.RecordingKindDesktop})
	require.NoError(t, err)
	pass(40 * time.Second)
	terminal.Close("exited")
	pass(20 * time.Second)
	desktop.Close("exited")
	pass(time.Hour)
	require.NoError(t, meter.Close())
	got := map[string]int64{}
	for _, r := range w.recs {
		for _, d := range r.Deltas {
			got[string(r.Tenant)+"/"+string(d.Metric)] += d.Value
		}
	}
	assert.Equal(t, map[string]int64{"a/recording_terminal_seconds": 40, "a/recording_desktop_seconds": 60}, got)
}
