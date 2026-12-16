package drivestest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/drives"
)

// Code returns the code of an error, or the error's text if it has none, for comparing.
func Code(err error) string {
	var e *drives.Error
	switch {
	case err == nil:
		return ""
	case errors.As(err, &e):
		return e.Code
	}
	return err.Error()
}

// Write writes a file in pieces, several at once.
func Write(t testing.TB, s drives.Storage, name string, data []byte, mtime int64, expect *drives.Expect) drives.Entry {
	t.Helper()
	w, err := s.Create(t.Context(), name, int64(len(data)), mtime, expect)
	require.NoError(t, err)
	Fill(t, w, data)
	e, err := w.Commit(t.Context())
	require.NoError(t, err)
	return e
}

// Fill writes all of a file's data, but doesn't end it.
func Fill(t testing.TB, w drives.Writer, data []byte) {
	t.Helper()
	const piece = 256 << 10
	slots := make(chan struct{}, 16) // as much as the engine writes at once
	var wg sync.WaitGroup
	for off := 0; off < len(data); off += piece {
		slots <- struct{}{}
		wg.Go(func() {
			p := data[off:min(off+piece, len(data))]
			n, err := w.WriteAt(p, int64(off))
			assert.NoError(t, err)
			assert.Equal(t, len(p), n)
			<-slots
		})
	}
	wg.Wait()
	require.False(t, t.Failed())
}

// Read reads a file in pieces, several at once.
func Read(t testing.TB, s drives.Storage, name string) ([]byte, drives.Entry) {
	t.Helper()
	const piece = 1 << 20
	f, e, err := s.Open(t.Context(), name)
	require.NoError(t, err)
	data := make([]byte, e.Size)
	slots := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for off := 0; off < len(data); off += piece {
		slots <- struct{}{}
		wg.Go(func() {
			p := data[off:min(off+piece, len(data))]
			n, err := f.ReadAt(p, int64(off))
			if !errors.Is(err, io.EOF) {
				assert.NoError(t, err)
			}
			assert.Equal(t, len(p), n)
			<-slots
		})
	}
	wg.Wait()
	n, err := f.ReadAt(make([]byte, 10), e.Size)
	assert.Zero(t, n)
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, f.Close())
	return data, e
}

// Names lists a folder, sorted.
func Names(t testing.TB, s drives.Storage, dir string) []string {
	t.Helper()
	names := []string{}
	require.NoError(t, s.List(t.Context(), dir, func(entries []drives.Entry) error {
		for _, e := range entries {
			names = append(names, e.Name)
		}
		return nil
	}))
	slices.Sort(names)
	return names
}

// Random returns bytes that are the same for the same n.
func Random(n int) []byte {
	var seed [32]byte
	copy(seed[:], strconv.Itoa(n))
	b := make([]byte, n)
	_, _ = rand.NewChaCha8(seed).Read(b)
	return b
}

// CheckStorage checks what every storage must do. s is empty, and exact is how exact its times are.
func CheckStorage(t *testing.T, s drives.Storage, exact time.Duration) {
	ctx := t.Context()
	at := time.Date(2026, 3, 4, 5, 6, 7, 123456789, time.UTC)
	rounded := func(at time.Time) int64 { return at.Truncate(exact).UnixNano() }
	missing := func(t *testing.T, name string) {
		t.Helper()
		_, err := s.Stat(ctx, name)
		require.Equal(t, drives.CodeNotFound, Code(err))
	}
	folder := func(t *testing.T) string {
		t.Helper()
		name := strings.NewReplacer("/", "-", "#", "-").Replace(t.Name())
		require.NoError(t, s.Mkdir(ctx, name))
		return name
	}

	t.Run("empty", func(t *testing.T) {
		assert.Empty(t, Names(t, s, ""))
		e, err := s.Stat(ctx, "")
		require.NoError(t, err)
		assert.True(t, e.Dir)
	})

	t.Run("write", func(t *testing.T) {
		dir := folder(t)
		name := dir + "/a b ü 文.bin"
		for i, size := range []int{1, 5 << 20, 0, 3<<20 + 17, 10, 2 << 20} { // longer and shorter than before
			data := Random(size)
			mtime := at.Add(time.Duration(i) * time.Hour)
			e := Write(t, s, name, data, mtime.UnixNano(), nil)
			want := drives.Entry{Name: "a b ü 文.bin", Size: int64(size), MTime: rounded(mtime)}
			assert.Equal(t, want, e)
			now, err := s.Stat(ctx, name)
			require.NoError(t, err)
			assert.Equal(t, want, now)
			got, opened := Read(t, s, name)
			assert.Equal(t, want, opened)
			assert.True(t, bytes.Equal(data, got), "%d bytes", size)
			assert.Equal(t, []string{"a b ü 文.bin"}, Names(t, s, dir))
			require.NoError(t, s.List(ctx, dir, func(entries []drives.Entry) error {
				assert.Equal(t, []drives.Entry{want}, entries)
				return nil
			}))
		}
	})

	t.Run("time of now", func(t *testing.T) {
		dir := folder(t)
		for range 2 {
			before := time.Now().Add(-5 * time.Second) // clocks differ
			e := Write(t, s, dir+"/a", []byte("a"), 0, nil)
			assert.WithinRange(t, time.Unix(0, e.MTime), before, time.Now().Add(5*time.Second))
			now, err := s.Stat(ctx, dir+"/a")
			require.NoError(t, err)
			assert.Equal(t, e, now)
		}
	})

	t.Run("expect", func(t *testing.T) {
		dir := folder(t)
		name := dir + "/a"
		_, err := s.Create(ctx, name, 1, 0, &drives.Expect{Size: 1, MTime: 5})
		assert.Equal(t, drives.CodeChanged, Code(err), "there is none")
		e := Write(t, s, name, []byte("first"), at.UnixNano(), &drives.Expect{Absent: true})
		for _, expect := range []drives.Expect{{Absent: true}, {Size: 4, MTime: e.MTime}, {Size: 5, MTime: e.MTime + int64(exact)}} {
			_, err = s.Create(ctx, name, 1, 0, &expect)
			assert.Equal(t, drives.CodeChanged, Code(err), "%+v", expect)
		}
		e = Write(t, s, name, []byte("second"), 0, &drives.Expect{Size: 5, MTime: e.MTime})
		got, opened := Read(t, s, name)
		assert.Equal(t, "second", string(got))
		assert.Equal(t, e, opened)

		// Two write the same new file.
		first, err := s.Create(ctx, dir+"/b", 1, 0, &drives.Expect{Absent: true})
		require.NoError(t, err)
		second, err := s.Create(ctx, dir+"/b", 2, 0, &drives.Expect{Absent: true})
		require.NoError(t, err)
		Fill(t, first, []byte("1"))
		Fill(t, second, []byte("22"))
		_, err = first.Commit(ctx)
		require.NoError(t, err)
		_, err = second.Commit(ctx)
		assert.Equal(t, drives.CodeChanged, Code(err))
		got, _ = Read(t, s, dir+"/b")
		assert.Equal(t, "1", string(got))
		assert.Equal(t, []string{"a", "b"}, Names(t, s, dir))
	})

	t.Run("abort", func(t *testing.T) {
		dir := folder(t)
		for _, size := range []int{10, 2 << 20} {
			w, err := s.Create(ctx, dir+"/new", int64(size), 0, nil)
			require.NoError(t, err)
			missing(t, dir+"/new")
			Fill(t, w, Random(size)[:size/2])
			missing(t, dir+"/new")
			require.NoError(t, w.Abort())
			assert.Empty(t, Names(t, s, dir))
		}
		e := Write(t, s, dir+"/old", []byte("old"), at.UnixNano(), nil)
		w, err := s.Create(ctx, dir+"/old", 10, 0, nil)
		require.NoError(t, err)
		require.NoError(t, w.Abort(), "nothing was written")
		got, opened := Read(t, s, dir+"/old")
		assert.Equal(t, "old", string(got))
		assert.Equal(t, e, opened)
		assert.Equal(t, []string{"old"}, Names(t, s, dir))
	})

	t.Run("wrong", func(t *testing.T) {
		dir := folder(t)
		Write(t, s, dir+"/a", []byte("a"), 0, nil)
		for what, err := range map[string][2]error{
			drives.CodeNotFound: {s.Remove(ctx, dir+"/none", false), s.Rename(ctx, dir+"/none", dir+"/b", false)},
			drives.CodeExists:   {s.Mkdir(ctx, dir), s.Mkdir(ctx, dir+"/a")},
			drives.CodeIsDir:    {s.Remove(ctx, dir, false), second(s.Create(ctx, dir, 1, 0, nil))},
			drives.CodeNotDir:   {s.Remove(ctx, dir+"/a", true), s.List(ctx, dir+"/a", nil)},
			drives.CodeNotEmpty: {s.Remove(ctx, dir, true), nil},
		} {
			assert.Equal(t, what, Code(err[0]), "%v", err[0])
			if err[1] != nil || what != drives.CodeNotEmpty {
				assert.Equal(t, what, Code(err[1]), "%v", err[1])
			}
		}
		_, _, err := s.Open(ctx, dir)
		assert.Equal(t, drives.CodeIsDir, Code(err))
		_, _, err = s.Open(ctx, dir+"/none")
		assert.Equal(t, drives.CodeNotFound, Code(err))
		_, err = s.Create(ctx, dir+"/none/b", 1, 0, nil)
		assert.Equal(t, drives.CodeNotFound, Code(err))
		assert.Equal(t, drives.CodeNotFound, Code(s.Mkdir(ctx, dir+"/none/b")))
		assert.Equal(t, drives.CodeNotFound, Code(s.List(ctx, dir+"/none", nil)))
		assert.Equal(t, drives.CodeNotFound, Code(s.SetTime(ctx, dir+"/none", 1)))
		assert.Equal(t, []string{"a"}, Names(t, s, dir))
	})

	t.Run("rename", func(t *testing.T) {
		dir := folder(t)
		Write(t, s, dir+"/a", []byte("a"), at.UnixNano(), nil)
		Write(t, s, dir+"/b", []byte("b"), 0, nil)
		require.NoError(t, s.Mkdir(ctx, dir+"/sub"))
		require.NoError(t, s.Mkdir(ctx, dir+"/sub2"))
		for _, to := range []string{"b", "sub"} {
			assert.Equal(t, drives.CodeExists, Code(s.Rename(ctx, dir+"/a", dir+"/"+to, false)), to)
		}
		assert.Equal(t, drives.CodeExists, Code(s.Rename(ctx, dir+"/a", dir+"/sub", true)))
		assert.Equal(t, drives.CodeExists, Code(s.Rename(ctx, dir+"/sub", dir+"/a", true)))
		assert.Equal(t, drives.CodeExists, Code(s.Rename(ctx, dir+"/sub", dir+"/sub2", true)))
		require.NoError(t, s.Rename(ctx, dir+"/a", dir+"/b", true))
		got, e := Read(t, s, dir+"/b")
		assert.Equal(t, "a", string(got))
		assert.Equal(t, rounded(at), e.MTime)
		require.NoError(t, s.Rename(ctx, dir+"/b", dir+"/sub/c", false))
		require.NoError(t, s.Rename(ctx, dir+"/sub", dir+"/moved", false))
		assert.Equal(t, []string{"moved", "sub2"}, Names(t, s, dir))
		assert.Equal(t, []string{"c"}, Names(t, s, dir+"/moved"))
		require.NoError(t, s.Rename(ctx, dir+"/moved/c", dir+"/moved/C", false), "only the case differs")
		assert.Equal(t, []string{"C"}, Names(t, s, dir+"/moved"))
	})

	t.Run("remove", func(t *testing.T) {
		dir := folder(t)
		Write(t, s, dir+"/a", []byte("a"), 0, nil)
		require.NoError(t, s.Remove(ctx, dir+"/a", false))
		missing(t, dir+"/a")
		require.NoError(t, s.Remove(ctx, dir, true))
		missing(t, dir)
	})

	t.Run("time", func(t *testing.T) {
		dir := folder(t)
		Write(t, s, dir+"/a", []byte("a"), 0, nil)
		require.NoError(t, s.SetTime(ctx, dir+"/a", at.UnixNano()))
		require.NoError(t, s.SetTime(ctx, dir, at.Add(time.Hour).UnixNano()))
		e, err := s.Stat(ctx, dir+"/a")
		require.NoError(t, err)
		assert.Equal(t, rounded(at), e.MTime)
		e, err = s.Stat(ctx, dir)
		require.NoError(t, err)
		assert.Equal(t, rounded(at.Add(time.Hour)), e.MTime)
	})

	t.Run("many", func(t *testing.T) {
		dir := folder(t)
		const n = 2500
		var wg sync.WaitGroup
		slots := make(chan struct{}, 32)
		for i := range n {
			slots <- struct{}{}
			wg.Go(func() {
				Write(t, s, fmt.Sprintf("%s/file %04d.txt", dir, i), []byte{1}, 0, &drives.Expect{Absent: true})
				<-slots
			})
		}
		wg.Wait()
		names := Names(t, s, dir)
		require.Len(t, names, n)
		assert.Equal(t, "file 0000.txt", names[0])
		assert.Equal(t, "file 2499.txt", names[n-1])
		stop := errors.New("stop")
		require.ErrorIs(t, s.List(ctx, dir, func([]drives.Entry) error { return stop }), stop)
	})

	t.Run("canceled", func(t *testing.T) {
		dir := folder(t)
		gone, cancel := context.WithCancel(ctx)
		cancel()
		_, err := s.Stat(gone, dir)
		require.ErrorIs(t, err, context.Canceled)
		require.ErrorIs(t, s.List(gone, dir, func([]drives.Entry) error { return nil }), context.Canceled)
		_, err = s.Create(gone, dir+"/a", 1, 0, nil)
		require.ErrorIs(t, err, context.Canceled)
		time.Sleep(200 * time.Millisecond) // what was under way is undone
		assert.Empty(t, Names(t, s, dir))
	})

	t.Run("space", func(t *testing.T) {
		total, free, err := s.Space(ctx)
		require.NoError(t, err)
		assert.Positive(t, total)
		assert.Positive(t, free)
		assert.GreaterOrEqual(t, total, free)
		_, err = s.Create(ctx, "too-large", 1<<60, 0, nil)
		assert.Equal(t, drives.CodeNoSpace, Code(err))
		assert.NotContains(t, Names(t, s, ""), "too-large")
	})
}

func second(_ drives.Writer, err error) error { return err }
