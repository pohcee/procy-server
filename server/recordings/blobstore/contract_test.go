package blobstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runContract checks what every Store must do. newStore returns an empty store.
func runContract(t *testing.T, newStore func(t *testing.T) Store) {
	ctx := context.Background()
	names := func(t *testing.T, s Store, prefix string) []string {
		var got []string
		require.NoError(t, s.List(ctx, prefix, func(i Info) error {
			got = append(got, i.Name)
			return nil
		}))
		slices.Sort(got)
		return got
	}

	t.Run("put get delete", func(t *testing.T) {
		s := newStore(t)
		require.NoError(t, s.Put(ctx, "a/b/c", []byte("hello")))
		got, err := s.Get(ctx, "a/b/c")
		require.NoError(t, err)
		assert.Equal(t, "hello", string(got))
		require.NoError(t, s.Delete(ctx, "a/b/c"))
		_, err = s.Get(ctx, "a/b/c")
		assert.ErrorIs(t, err, ErrNotFound)
		assert.NoError(t, s.Delete(ctx, "a/b/c"), "deleting what is gone")
		// a name can be written again after it was deleted
		require.NoError(t, s.Put(ctx, "a/b/c", []byte("again")))
		got, err = s.Get(ctx, "a/b/c")
		require.NoError(t, err)
		assert.Equal(t, "again", string(got))
	})

	t.Run("empty and large blobs", func(t *testing.T) {
		s := newStore(t)
		require.NoError(t, s.Put(ctx, "empty", nil))
		got, err := s.Get(ctx, "empty")
		require.NoError(t, err)
		assert.Empty(t, got)
		big := bytes.Repeat([]byte("0123456789abcdef"), 1<<16) // 1 MiB
		require.NoError(t, s.Put(ctx, "big", big))
		got, err = s.Get(ctx, "big")
		require.NoError(t, err)
		assert.Equal(t, big, got)
		assert.ErrorIs(t, s.Put(ctx, "huge", make([]byte, MaxBlobBytes+1)), ErrTooLarge)
		_, err = s.Get(ctx, "huge")
		assert.ErrorIs(t, err, ErrNotFound)
	})

	t.Run("never replaces", func(t *testing.T) {
		s := newStore(t)
		require.NoError(t, s.Put(ctx, "x/1", []byte("first")))
		assert.ErrorIs(t, s.Put(ctx, "x/1", []byte("second")), ErrExists)
		assert.ErrorIs(t, s.Put(ctx, "x/1", []byte("first")), ErrExists, "even with the same bytes")
		got, err := s.Get(ctx, "x/1")
		require.NoError(t, err)
		assert.Equal(t, "first", string(got))
	})

	t.Run("one of concurrent writers wins", func(t *testing.T) {
		s := newStore(t)
		var wg sync.WaitGroup
		errs := make([]error, 8)
		for i := range errs {
			wg.Go(func() { errs[i] = s.Put(ctx, "race/1", fmt.Appendf(nil, "writer %d", i)) })
		}
		wg.Wait()
		won := -1
		for i, err := range errs {
			if err == nil {
				require.Equal(t, -1, won, "two writers won")
				won = i
			} else {
				require.ErrorIs(t, err, ErrExists)
			}
		}
		require.NotEqual(t, -1, won)
		got, err := s.Get(ctx, "race/1")
		require.NoError(t, err)
		assert.Equal(t, fmt.Sprintf("writer %d", won), string(got))
	})

	t.Run("list by prefix", func(t *testing.T) {
		s := newStore(t)
		for _, n := range []string{"d/t1/r1/0", "d/t1/r1/1", "d/t1/r2/0", "d/t10/r1/0", "d/t2/r1/0", "e/0", "d0"} {
			require.NoError(t, s.Put(ctx, n, []byte(n)))
		}
		assert.Equal(t, []string{"d/t1/r1/0", "d/t1/r1/1", "d/t1/r2/0"}, names(t, s, "d/t1/"))
		assert.Equal(t, []string{"d/t1/r1/0", "d/t1/r1/1", "d/t1/r2/0", "d/t10/r1/0"}, names(t, s, "d/t1"))
		assert.Equal(t, []string{"d/t1/r1/0", "d/t1/r1/1"}, names(t, s, "d/t1/r1/"))
		assert.Equal(t, []string{"d/t1/r1/1"}, names(t, s, "d/t1/r1/1"))
		assert.Empty(t, names(t, s, "d/t3/"))
		assert.Equal(t, []string{"d0"}, names(t, s, "d0"))
		assert.Len(t, names(t, s, ""), 7)

		var sizes []int64
		require.NoError(t, s.List(ctx, "e/", func(i Info) error {
			sizes = append(sizes, i.Size)
			assert.False(t, i.Modified.IsZero())
			return nil
		}))
		assert.Equal(t, []int64{3}, sizes)

		stop := errors.New("stop")
		calls := 0
		err := s.List(ctx, "d/", func(Info) error {
			calls++
			return stop
		})
		assert.ErrorIs(t, err, stop)
		assert.Equal(t, 1, calls)

		for _, n := range names(t, s, "") {
			require.NoError(t, s.Delete(ctx, n))
		}
		assert.Empty(t, names(t, s, ""))
	})

	t.Run("names that could escape are refused", func(t *testing.T) {
		s := newStore(t)
		bad := []string{"", "/a", "a/", "a//b", "../a", "a/../b", "a/./b", ".", "..", ".tmp-1", "a/.tmp-1", "A",
			"a\\b", "a b", "a\x00b", "é", "a:b", "a/~", strings.Repeat("a", maxSegmentBytes+1),
			strings.Repeat("a/", maxNameBytes/2) + "a"}
		for _, n := range bad {
			assert.ErrorIs(t, s.Put(ctx, n, []byte("x")), ErrInvalidName, "%q", n)
			_, err := s.Get(ctx, n)
			assert.ErrorIs(t, err, ErrInvalidName, "%q", n)
			assert.ErrorIs(t, s.Delete(ctx, n), ErrInvalidName, "%q", n)
		}
		for _, p := range []string{"/", "..", "../", "a//", "A/"} {
			assert.ErrorIs(t, s.List(ctx, p, func(Info) error { return nil }), ErrInvalidName, "%q", p)
		}
		assert.Empty(t, names(t, s, ""))
	})

	t.Run("check", func(t *testing.T) {
		s := newStore(t)
		require.NoError(t, Check(ctx, s))
		assert.Empty(t, names(t, s, ""), "the check leaves nothing")
	})

	t.Run("canceled", func(t *testing.T) {
		s := newStore(t)
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		assert.Error(t, s.Put(cctx, "c/1", []byte("x")))
		_, err := s.Get(ctx, "c/1")
		assert.ErrorIs(t, err, ErrNotFound)
	})
}
