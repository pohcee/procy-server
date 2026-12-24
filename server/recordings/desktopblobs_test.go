package recordings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/recordings/blobstore"
	"github.com/pohcee/procy-server/share/tenant"
)

var errCrash = errors.New("the server stopped")

// crasher makes the n-th change (of rows or blobs, counted together) fail, and every change after it: the server
// stopped there. With after, the n-th change is made before it fails: the server stopped before hearing back.
type crasher struct {
	mu      sync.Mutex
	n       int
	after   bool
	changes int
	dead    bool
}

// change is called before each change; apply makes it.
func (c *crasher) change(apply func() error) error {
	if c == nil {
		return apply()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dead {
		return errCrash
	}
	c.changes++
	if c.changes == c.n {
		c.dead = true
		if c.after {
			_ = apply()
		}
		return errCrash
	}
	return apply()
}

// memBlobs is a blobstore.Store in memory, with its own clock.
type memBlobs struct {
	mu    sync.Mutex
	blobs map[string]memBlob
	now   func() time.Time
	crash *crasher
}

type memBlob struct {
	data []byte
	at   time.Time
}

func newMemBlobs(now func() time.Time) *memBlobs {
	return &memBlobs{blobs: map[string]memBlob{}, now: now}
}

func (m *memBlobs) Put(_ context.Context, name string, data []byte) error {
	if err := blobstore.ValidName(name); err != nil {
		return err
	}
	return m.crash.change(func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, ok := m.blobs[name]; ok {
			return blobstore.ErrExists
		}
		m.blobs[name] = memBlob{data: slices.Clone(data), at: m.now()}
		return nil
	})
}

func (m *memBlobs) Get(_ context.Context, name string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.blobs[name]
	if !ok {
		return nil, blobstore.ErrNotFound
	}
	return slices.Clone(b.data), nil
}

func (m *memBlobs) Delete(_ context.Context, name string) error {
	return m.crash.change(func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.blobs, name)
		return nil
	})
}

func (m *memBlobs) List(_ context.Context, prefix string, fn func(blobstore.Info) error) error {
	m.mu.Lock()
	var infos []blobstore.Info
	for n, b := range m.blobs {
		if strings.HasPrefix(n, prefix) {
			infos = append(infos, blobstore.Info{Name: n, Size: int64(len(b.data)), Modified: b.at})
		}
	}
	m.mu.Unlock()
	for _, i := range infos {
		if err := fn(i); err != nil {
			return err
		}
	}
	return nil
}

func (m *memBlobs) names() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n []string
	for k := range m.blobs {
		n = append(n, k)
	}
	slices.Sort(n)
	return n
}

// fakeRows keeps desktop rows in memory.
type fakeRows struct {
	mu    sync.Mutex
	rows  map[tenant.ID]map[string]*fakeRow
	crash *crasher
}

type fakeRow struct {
	DesktopRow
	recording bool
	stored    int64
}

func newFakeRows() *fakeRows { return &fakeRows{rows: map[tenant.ID]map[string]*fakeRow{}} }

func (f *fakeRows) create(tid tenant.ID, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows[tid] == nil {
		f.rows[tid] = map[string]*fakeRow{}
	}
	f.rows[tid][id] = &fakeRow{DesktopRow: DesktopRow{ID: id}, recording: true}
}

func (f *fakeRows) end(tid tenant.ID, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.rows[tid][id]
	r.recording, r.Ended = false, true
}

func (f *fakeRows) get(tid tenant.ID, id string) (DesktopRow, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rows[tid][id]
	if !ok {
		return DesktopRow{}, false
	}
	return r.DesktopRow, true
}

func (f *fakeRows) row(ctx context.Context, id string) (*fakeRow, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	r, ok := f.rows[tid][id]
	if !ok {
		return nil, ErrNotFound
	}
	return r, nil
}

func (f *fakeRows) Tenants(context.Context) ([]tenant.ID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var t []tenant.ID
	for tid := range f.rows {
		t = append(t, tid)
	}
	return t, nil
}

func (f *fakeRows) DesktopRows(ctx context.Context) ([]DesktopRow, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []DesktopRow
	for _, r := range f.rows[tid] {
		out = append(out, r.DesktopRow)
	}
	return out, nil
}

func (f *fakeRows) CountBlob(ctx context.Context, id string, p Part, limits Limits) error {
	seq, size := p.Seq, p.StoredBytes
	return f.crash.change(func() error {
		f.mu.Lock()
		defer f.mu.Unlock()
		r, err := f.row(ctx, id)
		if errors.Is(err, ErrNotFound) || err == nil && (!r.recording || r.Deleting) {
			return ErrEnded
		}
		if err != nil {
			return err
		}
		if seq != r.Blobs {
			return fmt.Errorf("blob %d out of order, %d expected", seq, r.Blobs)
		}
		if limits.Session > 0 && r.stored+size > limits.Session {
			return ErrSessionFull
		}
		r.Blobs++
		r.stored += size
		return nil
	})
}

func (f *fakeRows) UncountBlob(ctx context.Context, id string, seq int, size int64) error {
	return f.crash.change(func() error {
		f.mu.Lock()
		defer f.mu.Unlock()
		r, err := f.row(ctx, id)
		if err != nil {
			return err
		}
		if seq == r.Blobs-1 {
			r.Blobs--
			r.stored -= size
		}
		return nil
	})
}

func (f *fakeRows) StartDelete(ctx context.Context, id string) error {
	return f.crash.change(func() error {
		f.mu.Lock()
		defer f.mu.Unlock()
		r, err := f.row(ctx, id)
		if err != nil {
			return err
		}
		if r.recording {
			return ErrInProgress
		}
		r.Deleting = true
		return nil
	})
}

func (f *fakeRows) DeleteRow(ctx context.Context, id string) error {
	return f.crash.change(func() error {
		f.mu.Lock()
		defer f.mu.Unlock()
		tid, _ := tenant.FromContext(ctx)
		delete(f.rows[tid], id)
		return nil
	})
}

func (f *fakeRows) MarkMissing(ctx context.Context, id string, missing int) error {
	return f.crash.change(func() error {
		f.mu.Lock()
		defer f.mu.Unlock()
		r, err := f.row(ctx, id)
		if err != nil {
			return err
		}
		r.MissingBlobs = missing
		return nil
	})
}

// blobsWorld is a store, rows and a clock.
type blobsWorld struct {
	now   time.Time
	store *memBlobs
	rows  *fakeRows
	d     *DesktopBlobs
	key   []byte
}

func newBlobsWorld(_ *testing.T) *blobsWorld {
	w := &blobsWorld{now: time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC), rows: newFakeRows(), key: newDataKey()}
	clock := func() time.Time { return w.now }
	w.store = newMemBlobs(clock)
	w.d = NewDesktopBlobs(w.rows, w.store, clock, nil)
	return w
}

func (w *blobsWorld) crashAt(n int, after bool) {
	c := &crasher{n: n, after: after}
	w.store.crash, w.rows.crash = c, c
}

func (w *blobsWorld) restart() {
	w.store.crash, w.rows.crash = nil, nil
}

// record makes a recording of n blobs in tid, ended.
func (w *blobsWorld) record(t *testing.T, tid tenant.ID, id string, n int) {
	ctx := tenant.WithID(context.Background(), tid)
	w.rows.create(tid, id)
	for i := range n {
		_, err := w.d.Write(ctx, w.key, id, i, fmt.Appendf(nil, "%s %s picture %d", tid, id, i), Limits{})
		require.NoError(t, err)
	}
	w.rows.end(tid, id)
}

func (w *blobsWorld) sweep(t *testing.T) SweepResult {
	res, err := w.d.Sweep(context.Background())
	require.NoError(t, err)
	return res
}

func TestDesktopBlobWriteAndRead(t *testing.T) {
	w := newBlobsWorld(t)
	ctx := tenant.WithID(context.Background(), "org-a")
	w.rows.create("org-a", "rec1")
	sealed, err := w.d.Write(ctx, w.key, "rec1", 0, []byte("picture"), Limits{})
	require.NoError(t, err)
	assert.Len(t, BlobTag(sealed), TagBytes)
	assert.NotContains(t, string(sealed), "picture", "sealed before it is stored")
	assert.Equal(t, []string{"desktop/org-a/rec1/0000000000"}, w.store.names())
	got, err := w.d.Read(ctx, w.key, "rec1", 0)
	require.NoError(t, err)
	assert.Equal(t, "picture", string(got))
	_, err = w.d.Read(ctx, w.key, "rec1", 1)
	assert.ErrorIs(t, err, ErrBlobMissing)

	// out of order, over the limit, or on an ended recording: nothing is stored
	_, err = w.d.Write(ctx, w.key, "rec1", 5, []byte("x"), Limits{})
	assert.Error(t, err)
	_, err = w.d.Write(ctx, w.key, "rec1", 1, make([]byte, 1000), Limits{Session: 1000})
	assert.ErrorIs(t, err, ErrSessionFull)
	w.rows.end("org-a", "rec1")
	_, err = w.d.Write(ctx, w.key, "rec1", 1, []byte("x"), Limits{})
	assert.ErrorIs(t, err, ErrEnded)
	_, err = w.d.Write(ctx, w.key, "gone", 0, []byte("x"), Limits{})
	assert.ErrorIs(t, err, ErrEnded)
	assert.Len(t, w.store.names(), 1)

	_, err = w.d.Write(context.Background(), w.key, "rec1", 1, []byte("x"), Limits{})
	assert.ErrorIs(t, err, tenant.ErrMissing)
}

func TestDesktopBlobNames(t *testing.T) {
	for _, c := range []struct {
		tid  tenant.ID
		id   string
		want string
	}{
		{"default", "0123abcd", "desktop/default/0123abcd/0000000007"},
		{"Org", "r", "desktop/=9tp6e/r/0000000007"},
		{"org", "R", "desktop/org/=a8/0000000007"},
		{"_system", "../x", "desktop/_system/=5on2uu0/0000000007"},
		{"a/b", "a.b", "desktop/=c4nm4/=c4n64/0000000007"},
	} {
		name, err := desktopBlobName(c.tid, c.id, 7)
		require.NoError(t, err)
		assert.Equal(t, c.want, name)
		require.NoError(t, blobstore.ValidName(name))
		tid, id, seq, ok := parseDesktopBlobName(name)
		assert.True(t, ok)
		assert.Equal(t, c.tid, tid)
		assert.Equal(t, c.id, id)
		assert.Equal(t, 7, seq)
	}
	// "Org" and "org" are not one organization, also on a file system that ignores case
	a, _ := desktopBlobName("Org", "r", 0)
	b, _ := desktopBlobName("org", "r", 0)
	assert.NotEqual(t, strings.ToLower(a), strings.ToLower(b))

	_, err := desktopBlobName("", "r", 0)
	assert.Error(t, err)
	_, err = desktopBlobName("org", strings.Repeat("x", 200), 0)
	assert.Error(t, err)
	_, err = desktopBlobName("org", "r", -1)
	assert.Error(t, err)
	for _, bad := range []string{"desktop/org/r/7", "desktop/org/r/+000000007", "desktop/=org/r/0000000007",
		"desktop/=dtp6e/r/0000000007" /* "org" encoded: not canonical */, "desktop/org/r/0000000007/x", "other/org/r/0000000007"} {
		_, _, _, ok := parseDesktopBlobName(bad)
		assert.False(t, ok, bad)
	}
}

func TestDesktopBlobsCantMoveBetweenOrganizations(t *testing.T) {
	ctx := context.Background()
	dir, err := blobstore.OpenDir(filepath.Join(t.TempDir(), "blobs"))
	require.NoError(t, err)
	defer dir.Close()
	rows := newFakeRows()
	d := NewDesktopBlobs(rows, dir, nil, nil)
	keyA, keyB := newDataKey(), newDataKey()
	ctxA, ctxB := tenant.WithID(ctx, "org-a"), tenant.WithID(ctx, "org-b")
	rows.create("org-a", "reca")
	rows.create("org-b", "recb")
	for i := range 2 {
		_, err := d.Write(ctxA, keyA, "reca", i, fmt.Appendf(nil, "secret of a %d", i), Limits{})
		require.NoError(t, err)
		_, err = d.Write(ctxB, keyB, "recb", i, fmt.Appendf(nil, "of b %d", i), Limits{})
		require.NoError(t, err)
	}
	file := func(tid tenant.ID, id string, seq int) string {
		n, err := desktopBlobName(tid, id, seq)
		require.NoError(t, err)
		return filepath.Join(dir.Path(), filepath.FromSlash(n))
	}
	swap := func(a, b string) {
		da, err := os.ReadFile(a)
		require.NoError(t, err)
		db, err := os.ReadFile(b)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(a, db, 0o600)) //nolint:gosec // the test's own files
		require.NoError(t, os.WriteFile(b, da, 0o600)) //nolint:gosec // as above
	}

	// organization b can't read a's recording by its id: names are per organization
	_, err = d.Read(ctxB, keyB, "reca", 0)
	assert.ErrorIs(t, err, ErrBlobMissing)

	// files swapped between organizations open nowhere
	swap(file("org-a", "reca", 0), file("org-b", "recb", 0))
	_, err = d.Read(ctxA, keyA, "reca", 0)
	assert.ErrorIs(t, err, ErrBlobChanged)
	_, err = d.Read(ctxB, keyB, "recb", 0)
	assert.ErrorIs(t, err, ErrBlobChanged)
	// nor with the other organization's key: the place is bound too
	_, err = d.Read(ctxA, keyB, "reca", 0)
	assert.ErrorIs(t, err, ErrBlobChanged)

	// swapped within a recording: the number is bound
	swap(file("org-a", "reca", 0), file("org-b", "recb", 0))
	swap(file("org-a", "reca", 0), file("org-a", "reca", 1))
	_, err = d.Read(ctxA, keyA, "reca", 0)
	assert.ErrorIs(t, err, ErrBlobChanged)
	swap(file("org-a", "reca", 0), file("org-a", "reca", 1))
	got, err := d.Read(ctxA, keyA, "reca", 1)
	require.NoError(t, err)
	assert.Equal(t, "secret of a 1", string(got))

	// cut short, or emptied
	f := file("org-a", "reca", 1)
	data, err := os.ReadFile(f)
	require.NoError(t, err)
	for _, cut := range []int{len(data) - 1, len(data) / 2, TagBytes, 0} {
		require.NoError(t, os.WriteFile(f, data[:cut], 0o600)) //nolint:gosec // as above
		_, err = d.Read(ctxA, keyA, "reca", 1)
		assert.ErrorIs(t, err, ErrBlobChanged, "cut at %d", cut)
	}
	require.NoError(t, os.Remove(f))
	_, err = d.Read(ctxA, keyA, "reca", 1)
	assert.ErrorIs(t, err, ErrBlobMissing)
}

func TestDesktopBlobDelete(t *testing.T) {
	w := newBlobsWorld(t)
	w.record(t, "org-a", "rec1", 3)
	w.record(t, "org-a", "rec10", 2) // shares the start of the id
	ctx := tenant.WithID(context.Background(), "org-a")
	w.rows.create("org-a", "live")
	assert.ErrorIs(t, w.d.Delete(ctx, "live"), ErrInProgress)
	assert.ErrorIs(t, w.d.Delete(ctx, "nope"), ErrNotFound)
	require.NoError(t, w.d.Delete(ctx, "rec1"))
	_, ok := w.rows.get("org-a", "rec1")
	assert.False(t, ok)
	assert.Equal(t, []string{"desktop/org-a/rec10/0000000000", "desktop/org-a/rec10/0000000001"}, w.store.names())
}

func TestDesktopBlobsDeleteOrganization(t *testing.T) {
	w := newBlobsWorld(t)
	w.record(t, "org-a", "rec1", 3)
	w.record(t, "org-a", "rec2", 1)
	w.record(t, "org-ab", "rec1", 1) // shares the start of the organization
	n, err := w.d.DeleteOrganization(context.Background(), "org-a")
	require.NoError(t, err)
	assert.Equal(t, 4, n)
	assert.Equal(t, []string{"desktop/org-ab/rec1/0000000000"}, w.store.names())

	// stopping halfway: the rest goes with the sweeper, a day after the organization's rows are gone
	w.record(t, "org-c", "rec1", 3)
	w.crashAt(2, false)
	_, err = w.d.DeleteOrganization(context.Background(), "org-c")
	require.ErrorIs(t, err, errCrash)
	w.restart()
	delete(w.rows.rows, "org-c")
	assert.Zero(t, w.sweep(t).OrphansDeleted, "not before a day")
	w.now = w.now.Add(OrphanAge + time.Minute)
	assert.Equal(t, 2, w.sweep(t).OrphansDeleted)
	assert.Equal(t, []string{"desktop/org-ab/rec1/0000000000"}, w.store.names())
}

// consistent checks what must hold after a sweep a day later: every blob is counted by a row, and every row's blobs
// are there or marked missing.
func consistent(t *testing.T, w *blobsWorld, step string) {
	t.Helper()
	for _, n := range w.store.names() {
		tid, id, seq, ok := parseDesktopBlobName(n)
		require.True(t, ok, step)
		r, ok := w.rows.get(tid, id)
		require.True(t, ok, "%s: blob %s without a row", step, n)
		require.Less(t, seq, r.Blobs, "%s: blob %s not counted", step, n)
		require.False(t, r.Deleting, "%s: deletion not finished", step)
	}
	for tid, rows := range w.rows.rows {
		for id, r := range rows {
			present := 0
			for s := range r.Blobs {
				n, _ := desktopBlobName(tid, id, s)
				if slices.Contains(w.store.names(), n) {
					present++
				}
			}
			require.Equal(t, r.Blobs-present, r.MissingBlobs, "%s: %s/%s missing blobs not marked", step, tid, id)
		}
	}
}

func TestDesktopBlobsCrashAtEveryStep(t *testing.T) {
	ctx := tenant.WithID(context.Background(), "org-a")
	ops := map[string]func(w *blobsWorld) error{
		"write": func(w *blobsWorld) error {
			w.rows.create("org-a", "new")
			for i := range 3 {
				if _, err := w.d.Write(ctx, w.key, "new", i, []byte("pic"), Limits{}); err != nil {
					w.rows.end("org-a", "new") // the recording ends failed, or interrupted
					return err
				}
			}
			w.rows.end("org-a", "new")
			return nil
		},
		"delete": func(w *blobsWorld) error { return w.d.Delete(ctx, "old") },
	}
	for name, op := range ops {
		for _, after := range []bool{false, true} {
			for step := 1; ; step++ {
				label := fmt.Sprintf("%s, stopped at change %d (made: %t)", name, step, after)
				w := newBlobsWorld(t)
				w.record(t, "org-a", "old", 3)
				w.record(t, "org-b", "other", 2)
				w.crashAt(step, after)
				err := op(w)
				w.restart()
				// a day later, the sweeper has put things right
				w.now = w.now.Add(OrphanAge + time.Minute)
				res := w.sweep(t)
				consistent(t, w, label)
				// a second sweep finds nothing to do
				again := w.sweep(t)
				assert.Zero(t, again.OrphansDeleted+again.UncountedDeleted+again.DeletionsFinished, label)
				// the other organization is untouched
				r, ok := w.rows.get("org-b", "other")
				require.True(t, ok, label)
				assert.Equal(t, 2, r.Blobs, label)
				for i := range 2 {
					_, rerr := w.d.Read(tenant.WithID(context.Background(), "org-b"), w.key, "other", i)
					require.NoError(t, rerr, label)
				}
				if name == "delete" {
					// either it never started, or it is finished
					left := slices.DeleteFunc(w.store.names(), func(n string) bool {
						return !strings.HasPrefix(n, "desktop/org-a/")
					})
					if r, ok := w.rows.get("org-a", "old"); ok {
						assert.Equal(t, 3, r.Blobs, label)
						assert.Len(t, left, 3, label)
						assert.Zero(t, res.DeletionsFinished, label)
					} else {
						assert.Empty(t, left, label)
					}
				}
				if !errors.Is(err, errCrash) {
					require.NoError(t, err, label)
					assert.Greater(t, step, 3, "%s: crashed at too few steps", label)
					break // the operation finished before the step
				}
			}
		}
	}
}

func TestDesktopBlobsSweepReportsMissing(t *testing.T) {
	w := newBlobsWorld(t)
	w.record(t, "org-a", "rec1", 4)
	w.rows.create("org-a", "live")
	ctx := tenant.WithID(context.Background(), "org-a")
	_, err := w.d.Write(ctx, w.key, "live", 0, []byte("x"), Limits{})
	require.NoError(t, err)
	for _, s := range []int{1, 3} {
		n, _ := desktopBlobName("org-a", "rec1", s)
		delete(w.store.blobs, n)
	}
	n, _ := desktopBlobName("org-a", "live", 0)
	delete(w.store.blobs, n)
	res := w.sweep(t)
	assert.Equal(t, map[tenant.ID]map[string]int{"org-a": {"rec1": 2}}, res.Missing, "only ended recordings")
	r, _ := w.rows.get("org-a", "rec1")
	assert.Equal(t, 2, r.MissingBlobs)

	// a recording whose row says it has blobs, and none is left
	w.record(t, "org-a", "rec2", 2)
	for s := range 2 {
		n, _ := desktopBlobName("org-a", "rec2", s)
		delete(w.store.blobs, n)
	}
	res = w.sweep(t)
	assert.Equal(t, 2, res.Missing["org-a"]["rec2"])

	// blobs that aren't ours are left alone
	require.NoError(t, w.store.Put(context.Background(), "desktop/org-a/rec1/7", []byte("x")))
	w.now = w.now.Add(2 * OrphanAge)
	res = w.sweep(t)
	assert.Equal(t, 1, res.Unknown)
	assert.Contains(t, w.store.names(), "desktop/org-a/rec1/7")
}

func TestDesktopBlobsSweepKeepsYoungOrphans(t *testing.T) {
	w := newBlobsWorld(t)
	// blobs whose row isn't visible (yet, or any more): kept for a day
	require.NoError(t, w.store.Put(context.Background(), "desktop/org-a/rec1/0000000000", []byte("x")))
	w.now = w.now.Add(OrphanAge - time.Minute)
	assert.Zero(t, w.sweep(t).OrphansDeleted)
	w.now = w.now.Add(2 * time.Minute)
	assert.Equal(t, 1, w.sweep(t).OrphansDeleted)
	assert.Empty(t, w.store.names())
}

// failingRows can't read the rows of one organization.
type failingRows struct {
	*fakeRows
	fail tenant.ID
}

func (f failingRows) DesktopRows(ctx context.Context) ([]DesktopRow, error) {
	if tid, _ := tenant.FromContext(ctx); tid == f.fail {
		return nil, errors.New("database unavailable")
	}
	return f.fakeRows.DesktopRows(ctx)
}

func TestDesktopBlobsSweepDeletesNothingOfUnreadRows(t *testing.T) {
	w := newBlobsWorld(t)
	w.record(t, "org-a", "rec1", 2)
	w.now = w.now.Add(2 * OrphanAge)
	d := NewDesktopBlobs(failingRows{w.rows, "org-a"}, w.store, func() time.Time { return w.now }, nil)
	_, err := d.Sweep(context.Background())
	assert.ErrorContains(t, err, "database unavailable")
	assert.Len(t, w.store.names(), 2)
}

func TestDesktopBlobsSweepRemovesLeftovers(t *testing.T) {
	ctx := context.Background()
	dir, err := blobstore.OpenDir(filepath.Join(t.TempDir(), "blobs"))
	require.NoError(t, err)
	defer dir.Close()
	require.NoError(t, os.MkdirAll(filepath.Join(dir.Path(), "desktop/org-a/rec1"), 0o700))
	tmp := filepath.Join(dir.Path(), "desktop/org-a/rec1/.tmp-x")
	require.NoError(t, os.WriteFile(tmp, []byte("partial"), 0o600))
	now := time.Now().Add(2 * time.Hour)
	d := NewDesktopBlobs(newFakeRows(), dir, func() time.Time { return now }, nil)
	res, err := d.Sweep(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, res.LeftoversRemoved)
	assert.NoFileExists(t, tmp)
}

func TestTerminalSealUnchanged(t *testing.T) {
	// desktop blobs have their own domain: a terminal chunk doesn't open as a blob, nor the reverse
	key := newDataKey()
	chunk, err := seal(key, "org", "r", 0, []byte("blocks"))
	require.NoError(t, err)
	_, err = openBlob(key, "org", "r", 0, chunk)
	assert.ErrorIs(t, err, ErrBlobChanged)
	blob, err := sealBlob(key, "org", "r", 0, []byte("blocks"))
	require.NoError(t, err)
	_, err = open(key, "org", "r", 0, blob)
	assert.Error(t, err)
	_, err = sealBlob(key, "org", "r", 0, make([]byte, MaxBlobPlain+1))
	assert.ErrorIs(t, err, blobstore.ErrTooLarge)
}

// landsButFails stores a blob and then says it failed, as a bucket whose answer was lost after all retries.
type landsButFails struct{ *memBlobs }

func (l landsButFails) Put(ctx context.Context, name string, data []byte) error {
	_ = l.memBlobs.Put(ctx, name, data)
	return errors.New("timeout")
}

func TestDesktopBlobWriteThatLandedAfterAll(t *testing.T) {
	w := newBlobsWorld(t)
	ctx := tenant.WithID(context.Background(), "org-a")
	w.rows.create("org-a", "rec1")
	d := NewDesktopBlobs(w.rows, landsButFails{w.store}, func() time.Time { return w.now }, nil)
	_, err := d.Write(ctx, w.key, "rec1", 0, []byte("x"), Limits{})
	require.Error(t, err)
	r, _ := w.rows.get("org-a", "rec1")
	assert.Zero(t, r.Blobs, "taken back")
	w.rows.end("org-a", "rec1")
	assert.Len(t, w.store.names(), 1)
	assert.Zero(t, w.sweep(t).UncountedDeleted, "not before a day")
	w.now = w.now.Add(OrphanAge + time.Minute)
	assert.Equal(t, 1, w.sweep(t).UncountedDeleted)
	assert.Empty(t, w.store.names())
}
