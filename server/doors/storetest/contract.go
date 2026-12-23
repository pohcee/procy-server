// Package storetest checks a doors.Store: the SQLite store runs it, and the Postgres store of phase 3b runs the same
// (after the pattern of repotest.SSHKeys).
package storetest

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/logger"
)

// MaxPerClient is the most doors per entry client the stores under test must allow (the default of [doors]).
const MaxPerClient = 50

// Repos is a doors store and the client store on the same storage.
type Repos struct {
	Clients clients.ClientStore
	Doors   doors.Store
}

var t0 = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

var quiet = logger.NewLogger("storetest", logger.LogOutput{}, logger.LogLevelError)

// NewDoor returns a valid door from entry to exit, listening on port.
func NewDoor(name, entry, exit string, port int) *doors.Door {
	return &doors.Door{Name: name, EntryClientID: entry, Listen: fmt.Sprintf("192.0.2.20:%d", port),
		Sources: []string{"192.0.2.0/28"}, ExitClientID: exit, Target: "127.0.0.1:11112", Enabled: true,
		CreatedAt: t0, UpdatedAt: t0, CreatedBy: "root", UpdatedBy: "root"}
}

// Contract checks the store of newRepos, made with MaxPerClient. The devices c1, c2 and c3 exist in TenantA and
// TenantB of each.
func Contract(t *testing.T, newRepos func(t *testing.T) Repos) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	setup := func(t *testing.T) Repos {
		t.Helper()
		r := newRepos(t)
		for _, ctx := range []context.Context{a, b} {
			for _, id := range []string{"c1", "c2", "c3"} {
				require.NoError(t, r.Clients.Save(ctx, repotest.StoreClient(id, nil)))
			}
		}
		return r
	}
	ids := func(t *testing.T, list []doors.Door) []string {
		t.Helper()
		out := []string{}
		for _, d := range list {
			out = append(out, d.Name)
		}
		return out
	}

	t.Run("requires tenant", func(t *testing.T) {
		s, ctx := setup(t).Doors, context.Background()
		for name, call := range map[string]func() error{
			"list":   func() error { _, err := s.List(ctx); return err },
			"client": func() error { _, err := s.ListByClient(ctx, "c1"); return err },
			"get":    func() error { _, err := s.Get(ctx, "x"); return err },
			"insert": func() error { return s.Insert(ctx, NewDoor("d", "c1", "c2", 104)) },
			"update": func() error { _, err := s.Update(ctx, NewDoor("d", "c1", "c2", 104)); return err },
			"delete": func() error { _, err := s.Delete(ctx, "x"); return err },
		} {
			assert.Error(t, call(), name)
		}
	})

	t.Run("round trip", func(t *testing.T) {
		s := setup(t).Doors
		d := NewDoor("Warehouse to ERP", "c1", "c2", 11112)
		d.Sources = []string{"192.0.2.31", "2001:db8::/32"}
		require.NoError(t, s.Insert(a, d))
		require.NotEmpty(t, d.ID)
		assert.Equal(t, []string{"192.0.2.31/32", "2001:db8::/32"}, d.Sources, "normalized on insert")

		got, err := s.Get(a, d.ID)
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, repotest.TenantA, got.TenantID)
		assert.Equal(t, d.ID, got.ID)
		assert.True(t, got.CreatedAt.Equal(t0))
		got.CreatedAt, got.UpdatedAt = d.CreatedAt, d.UpdatedAt
		assert.Equal(t, *d, *got)

		missing, err := s.Get(a, "unknown")
		require.NoError(t, err)
		assert.Nil(t, missing)

		got.Name, got.Enabled, got.Sources, got.Target = "renamed", false, []string{"192.0.2.64/26"}, "[::1]:104"
		got.UpdatedAt, got.UpdatedBy = t0.Add(time.Hour), "jane"
		found, err := s.Update(a, got)
		require.NoError(t, err)
		assert.True(t, found)
		again, err := s.Get(a, d.ID)
		require.NoError(t, err)
		assert.Equal(t, "renamed", again.Name)
		assert.False(t, again.Enabled)
		assert.Equal(t, []string{"192.0.2.64/26"}, again.Sources)
		assert.Equal(t, "[::1]:104", again.Target)
		assert.Equal(t, "jane", again.UpdatedBy)
		assert.Equal(t, "root", again.CreatedBy)
		assert.True(t, again.CreatedAt.Equal(t0), "created stays")
		assert.True(t, again.UpdatedAt.Equal(t0.Add(time.Hour)))

		list, err := s.List(a)
		require.NoError(t, err)
		assert.Equal(t, []string{"renamed"}, ids(t, list))

		found, err = s.Delete(a, d.ID)
		require.NoError(t, err)
		assert.True(t, found)
		found, err = s.Delete(a, d.ID)
		require.NoError(t, err)
		assert.False(t, found)
		found, err = s.Update(a, got)
		require.NoError(t, err)
		assert.False(t, found)
		list, err = s.List(a)
		require.NoError(t, err)
		assert.Empty(t, list)
	})

	t.Run("insert validates", func(t *testing.T) {
		s := setup(t).Doors
		d := NewDoor("same", "c1", "c1", 104)
		assert.Error(t, s.Insert(a, d))
		list, err := s.List(a)
		require.NoError(t, err)
		assert.Empty(t, list)
	})

	t.Run("tenants", func(t *testing.T) {
		s := setup(t).Doors
		d := NewDoor("of a", "c1", "c2", 104)
		require.NoError(t, s.Insert(a, d))
		got, err := s.Get(b, d.ID)
		require.NoError(t, err)
		assert.Nil(t, got)
		list, err := s.List(b)
		require.NoError(t, err)
		assert.Empty(t, list)
		list, err = s.ListByClient(b, "c1")
		require.NoError(t, err)
		assert.Empty(t, list)
		other := *d
		other.Name = "changed by b"
		found, err := s.Update(b, &other)
		require.NoError(t, err)
		assert.False(t, found)
		found, err = s.Delete(b, d.ID)
		require.NoError(t, err)
		assert.False(t, found)
		// the same address on b's device of the same id is b's own
		require.NoError(t, s.Insert(b, NewDoor("of b", "c1", "c2", 104)))
		got, err = s.Get(a, d.ID)
		require.NoError(t, err)
		assert.Equal(t, "of a", got.Name)
	})

	t.Run("listen taken", func(t *testing.T) {
		s := setup(t).Doors
		d := NewDoor("v6", "c1", "c2", 104)
		d.Listen = "[::1]:104"
		require.NoError(t, s.Insert(a, d))
		same := NewDoor("v6 again", "c1", "c3", 104)
		same.Listen = "[0:0:0:0:0:0:0:1]:104"
		assert.ErrorIs(t, s.Insert(a, same), doors.ErrListenTaken)
		// on another entry client it is fine
		other := NewDoor("v6 on c3", "c3", "c2", 104)
		other.Listen = "[::1]:104"
		require.NoError(t, s.Insert(a, other))
		// and an update can't take it either
		moved := *other
		moved.EntryClientID, moved.ExitClientID = "c1", "c3"
		_, err := s.Update(a, &moved)
		assert.ErrorIs(t, err, doors.ErrListenTaken)
		// a door keeps its own address
		d.Name = "v6 renamed"
		found, err := s.Update(a, d)
		require.NoError(t, err)
		assert.True(t, found)
	})

	t.Run("too many", func(t *testing.T) {
		s := setup(t).Doors
		for i := range MaxPerClient {
			require.NoError(t, s.Insert(a, NewDoor(fmt.Sprint("d", i), "c1", "c2", 1000+i)))
		}
		assert.ErrorIs(t, s.Insert(a, NewDoor("one more", "c1", "c2", 2000)), doors.ErrTooMany)
		// as the exit, and on another device, it is fine
		require.NoError(t, s.Insert(a, NewDoor("from c2", "c2", "c1", 2000)))
		moved := NewDoor("from c3", "c3", "c2", 2001)
		require.NoError(t, s.Insert(a, moved))
		moved.EntryClientID, moved.ExitClientID = "c1", "c3"
		_, err := s.Update(a, moved)
		assert.ErrorIs(t, err, doors.ErrTooMany)
		// another organization counts its own
		require.NoError(t, s.Insert(b, NewDoor("of b", "c1", "c2", 1000)))
	})

	t.Run("by client and deleted with either device", func(t *testing.T) {
		r := setup(t)
		s := r.Doors
		require.NoError(t, s.Insert(a, NewDoor("1 to 2", "c1", "c2", 104)))
		require.NoError(t, s.Insert(a, NewDoor("2 to 3", "c2", "c3", 104)))
		require.NoError(t, s.Insert(a, NewDoor("3 to 1", "c3", "c1", 105)))
		require.NoError(t, s.Insert(b, NewDoor("b: 1 to 2", "c1", "c2", 104)))
		list, err := s.ListByClient(a, "c2")
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"1 to 2", "2 to 3"}, ids(t, list))

		require.NoError(t, r.Clients.Delete(a, "c1", quiet)) // the entry of one, the exit of another
		list, err = s.List(a)
		require.NoError(t, err)
		assert.Equal(t, []string{"2 to 3"}, ids(t, list))
		list, err = s.List(b)
		require.NoError(t, err)
		assert.Equal(t, []string{"b: 1 to 2"}, ids(t, list), "another organization's device of the same id stays")

		require.NoError(t, r.Clients.Delete(a, "c3", quiet)) // the exit
		list, err = s.List(a)
		require.NoError(t, err)
		assert.Empty(t, list)
	})
}
