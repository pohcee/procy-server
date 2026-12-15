package repotest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/preferences"
	"github.com/pohcee/procy-server/share/tenant"
)

// Preferences checks a preferences.Store. The users alice and bob must exist in both tenants of the stores newRepo
// returns, which must allow concurrent use.
func Preferences(t *testing.T, newRepo Factory[preferences.Store]) {
	a, b := Ctx(TenantA), Ctx(TenantB)
	get := func(ctx context.Context, t *testing.T, s preferences.Store, user string) string {
		t.Helper()
		doc, err := s.Get(ctx, user)
		require.NoError(t, err)
		return string(doc)
	}

	t.Run("requires tenant", func(t *testing.T) {
		s := newRepo(t)
		_, err := s.Get(context.Background(), "alice")
		assert.ErrorIs(t, err, tenant.ErrMissing)
		_, err = s.Merge(context.Background(), "alice", json.RawMessage(`{"a":1}`))
		assert.ErrorIs(t, err, tenant.ErrMissing)
	})

	t.Run("merge", func(t *testing.T) {
		s := newRepo(t)
		assert.Equal(t, "{}", get(a, t, s, "alice"))
		for _, step := range []struct{ patch, want string }{
			{`{"theme": "dark", "terminal": {"font_size": 14, "cursor": null}}`, `{"theme":"dark","terminal":{"font_size":14,"cursor":null}}`},
			// a member is replaced as a whole
			{`{"terminal": {"colors": "match <b>é"}, "command_history": 50}`, `{"theme":"dark","terminal":{"colors":"match <b>é"},"command_history":50}`},
			{`{"theme": null, "unknown": null}`, `{"terminal":{"colors":"match <b>é"},"command_history":50}`},
			{`{}`, `{"terminal":{"colors":"match <b>é"},"command_history":50}`},
		} {
			got, err := s.Merge(a, "alice", json.RawMessage(step.patch))
			require.NoError(t, err)
			assert.JSONEq(t, step.want, string(got))
			assert.JSONEq(t, step.want, get(a, t, s, "alice"))
		}
		// another user, another tenant
		assert.Equal(t, "{}", get(a, t, s, "bob"))
		assert.Equal(t, "{}", get(b, t, s, "alice"))
		_, err := s.Merge(b, "alice", json.RawMessage(`{"theme":"light"}`))
		require.NoError(t, err)
		assert.JSONEq(t, `{"theme":"light"}`, get(b, t, s, "alice"))
		assert.NotContains(t, get(a, t, s, "alice"), "light")
	})

	t.Run("delete", func(t *testing.T) {
		s := newRepo(t)
		assert.ErrorIs(t, s.Delete(context.Background(), "alice"), tenant.ErrMissing)
		require.NoError(t, s.Delete(a, "alice")) // nothing there
		for _, ctx := range []context.Context{a, b} {
			for _, user := range []string{"alice", "bob"} {
				_, err := s.Merge(ctx, user, json.RawMessage(`{"x":1}`))
				require.NoError(t, err)
			}
		}
		require.NoError(t, s.Delete(a, "alice"))
		assert.Equal(t, "{}", get(a, t, s, "alice"))
		assert.Equal(t, `{"x":1}`, get(a, t, s, "bob"))
		assert.Equal(t, `{"x":1}`, get(b, t, s, "alice"))
	})

	t.Run("refuses what is not an object", func(t *testing.T) {
		s := newRepo(t)
		for _, patch := range []string{``, `null`, `[]`, `"x"`, `{"a":`, `{"a":1} x`, "{\"a\":\"\xff\"}"} {
			_, err := s.Merge(a, "alice", json.RawMessage(patch))
			assert.ErrorIs(t, err, preferences.ErrInvalid, patch)
		}
		assert.Equal(t, "{}", get(a, t, s, "alice"))
	})

	t.Run("limit", func(t *testing.T) {
		s := newRepo(t)
		// {"a":"…"} of exactly the limit
		full := fmt.Sprintf(`{"a":"%s"}`, strings.Repeat("x", preferences.MaxBytes-len(`{"a":""}`)))
		_, err := s.Merge(a, "alice", json.RawMessage(full))
		require.NoError(t, err)
		_, err = s.Merge(a, "alice", json.RawMessage(`{"b":1}`))
		assert.ErrorIs(t, err, preferences.ErrTooLarge)
		assert.Equal(t, full, get(a, t, s, "alice"))
		_, err = s.Merge(a, "alice", json.RawMessage(`{"a":null,"b":1}`))
		require.NoError(t, err)
		assert.JSONEq(t, `{"b":1}`, get(a, t, s, "alice"))
	})

	t.Run("concurrent merges are all kept", func(t *testing.T) {
		s := newRepo(t)
		const n = 10
		var wg sync.WaitGroup
		errs := make(chan error, n)
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := s.Merge(a, "alice", json.RawMessage(fmt.Sprintf(`{"k%d":%d}`, i, i)))
				errs <- err
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err)
		}
		var doc map[string]int
		require.NoError(t, json.Unmarshal([]byte(get(a, t, s, "alice")), &doc))
		assert.Len(t, doc, n)
	})
}
