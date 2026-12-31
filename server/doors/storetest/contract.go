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
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// MaxPerClient is the most doors per entry client the stores under test must allow (the default of [doors]).
const MaxPerClient = 50

// Repos is a doors store and the client store on the same storage.
type Repos struct {
	Clients clients.ClientStore
	Doors   doors.Store
	// DeleteClients deletes the devices ids of the tenant of ctx in one statement, as the purge of devices offline
	// too long does (clients.ClientStore DeleteObsolete).
	DeleteClients func(ctx context.Context, ids []string) error
	// DeleteTenant deletes an organization and everything of it at once, as its deletion does.
	DeleteTenant func(tid tenant.ID) error
	// KeepClients is a client store on the same storage that purges devices disconnected longer than keep.
	KeepClients func(keep time.Duration) clients.ClientStore
}

var t0 = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

var quiet = logger.NewLogger("storetest", logger.LogOutput{}, logger.LogLevelError)

// NewDoor returns a valid door from entry to exit, listening on port.
func NewDoor(name, entry, exit string, port int) *doors.Door {
	return &doors.Door{Name: name, EntryClientID: entry, Listen: fmt.Sprintf("192.0.2.20:%d", port),
		Sources: []string{"192.0.2.0/28"}, ExitClientID: exit, Target: "127.0.0.1:11112", Enabled: true,
		CreatedAt: t0, UpdatedAt: t0, CreatedBy: "root", UpdatedBy: "root"}
}

// Contract checks the store of newRepos, made with MaxPerClient. The devices c1 to c5 exist in TenantA and TenantB
// of each.
func Contract(t *testing.T, newRepos func(t *testing.T) Repos) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	setup := func(t *testing.T) Repos {
		t.Helper()
		r := newRepos(t)
		for _, ctx := range []context.Context{a, b} {
			for _, id := range []string{"c1", "c2", "c3", "c4", "c5"} {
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
		assert.Equal(t, session.PathRelay, d.Path)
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

		got.Path = session.PathDirectFirst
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

	t.Run("of a device profile", func(t *testing.T) {
		s := setup(t).Doors
		d := NewDoor("Site (c1)", "c1", "c2", 104)
		d.ProfileID, d.ProfileTunnelID, d.ProfileClientID = "p", "t", "c1"
		require.NoError(t, s.Insert(a, d))
		again := *d
		again.ID, again.Listen = "", "192.0.2.20:105"
		assert.Equal(t, doors.ErrProfileHas, s.Insert(a, &again))
		again.Listen = d.Listen
		assert.Equal(t, doors.ErrProfileHas, s.Insert(a, &again), "not that its address is taken")
		again.ProfileClientID, again.Listen = "c3", "192.0.2.20:105"
		require.NoError(t, s.Insert(a, &again))
		d.Name, d.ProfileID = "Office (c1)", ""
		stored, err := s.Get(a, d.ID)
		require.NoError(t, err)
		d.UpdatedAt = t0.Add(time.Hour + 1234*time.Microsecond)
		found, err := s.UpdateFrom(a, d, stored.UpdatedAt.Add(-time.Second))
		require.NoError(t, err)
		assert.False(t, found, "changed since")
		found, err = s.UpdateFrom(a, d, stored.UpdatedAt)
		require.NoError(t, err)
		assert.True(t, found)
		stored, err = s.Get(a, d.ID)
		require.NoError(t, err)
		found, err = s.UpdateFrom(a, d, stored.UpdatedAt)
		require.NoError(t, err)
		assert.True(t, found, "as it was read")
		got, err := s.Get(a, d.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"Office (c1)", "p", "t", "c1"}, []string{got.Name, got.ProfileID, got.ProfileTunnelID, got.ProfileClientID})
		require.NoError(t, s.Insert(a, NewDoor("one", "c4", "c2", 104)))
		require.NoError(t, s.Insert(a, NewDoor("two", "c4", "c2", 105)), "without a profile there can be many")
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

	t.Run("several entries and exits", func(t *testing.T) {
		r := setup(t)
		s := r.Doors
		d := NewDoor("group", "c1", "c2", 104)
		d.EntryClientIDs, d.ExitClientIDs = []string{"c1", "c4"}, []string{"c2", "c3"}
		require.NoError(t, s.Insert(a, d))
		got, err := s.Get(a, d.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"c1", "c4"}, got.EntryClientIDs)
		assert.Equal(t, []string{"c2", "c3"}, got.ExitClientIDs)
		for _, c := range []string{"c1", "c2", "c3", "c4"} {
			list, err := s.ListByClient(a, c)
			require.NoError(t, err)
			assert.Equal(t, []string{"group"}, ids(t, list), c)
			assert.Equal(t, []string{"c2", "c3"}, list[0].ExitClientIDs)
		}
		list, err := s.ListByClient(a, "c5")
		require.NoError(t, err)
		assert.Empty(t, list)
		list, err = s.ListByClient(b, "c4")
		require.NoError(t, err)
		assert.Empty(t, list, "another organization's device of the same id")

		// the order is kept, and a change replaces the members
		got.ExitClientIDs = []string{"c5", "c2"}
		got.ExitClientID = ""
		found, err := s.Update(a, got)
		require.NoError(t, err)
		require.True(t, found)
		again, err := s.Get(a, d.ID)
		require.NoError(t, err)
		assert.Equal(t, "c5", again.ExitClientID)
		assert.Equal(t, []string{"c5", "c2"}, again.ExitClientIDs)
		assert.Equal(t, []string{"c1", "c4"}, again.EntryClientIDs)
		list, err = s.List(a)
		require.NoError(t, err)
		assert.Equal(t, []string{"c5", "c2"}, list[0].ExitClientIDs)

		// a second entry has the address too, and counts the door
		taken := NewDoor("taken on c4", "c4", "c3", 104)
		assert.ErrorIs(t, s.Insert(a, taken), doors.ErrListenTaken)
		taken.EntryClientIDs = []string{"c3", "c4"}
		taken.EntryClientID, taken.ExitClientID, taken.ExitClientIDs = "", "c2", nil
		assert.ErrorIs(t, s.Insert(a, taken), doors.ErrListenTaken)
		require.NoError(t, s.Insert(a, NewDoor("c4 elsewhere", "c4", "c3", 105)))

		// a deleted device leaves the group; when it was the first of its role, the next one moves up; the door goes
		// with the last entry or exit
		require.NoError(t, r.Clients.Delete(a, "c4", quiet))
		again, err = s.Get(a, d.ID)
		require.NoError(t, err)
		require.NotNil(t, again)
		assert.Equal(t, []string{"c1"}, again.EntryClientIDs)
		require.NoError(t, r.Clients.Delete(a, "c5", quiet)) // the first exit
		again, err = s.Get(a, d.ID)
		require.NoError(t, err)
		require.NotNil(t, again, "the next exit moved up")
		assert.Equal(t, "c2", again.ExitClientID)
		assert.Equal(t, []string{"c2"}, again.ExitClientIDs)
		assert.Equal(t, []string{"c1"}, again.EntryClientIDs)
		list, err = s.ListByClient(a, "c2")
		require.NoError(t, err)
		assert.Contains(t, ids(t, list), "group")
		// still another organization's device of the same id changes nothing here
		require.NoError(t, r.Clients.Delete(b, "c2", quiet))
		again, err = s.Get(a, d.ID)
		require.NoError(t, err)
		require.NotNil(t, again)
		require.NoError(t, r.Clients.Delete(a, "c2", quiet)) // the last exit
		again, err = s.Get(a, d.ID)
		require.NoError(t, err)
		assert.Nil(t, again)
		require.NoError(t, r.Clients.Save(a, repotest.StoreClient("c2", nil)))

		// several extras: the one of the lowest position moves up, the others keep their order
		g := NewDoor("three", "c1", "c3", 107)
		g.EntryClientIDs = []string{"c1", "c5", "c2"}
		require.NoError(t, r.Clients.Save(a, repotest.StoreClient("c5", nil)))
		require.NoError(t, s.Insert(a, g))
		require.NoError(t, r.Clients.Delete(a, "c1", quiet))
		again, err = s.Get(a, g.ID)
		require.NoError(t, err)
		require.NotNil(t, again)
		assert.Equal(t, "c5", again.EntryClientID)
		assert.Equal(t, []string{"c5", "c2"}, again.EntryClientIDs)
		require.NoError(t, r.Clients.Save(a, repotest.StoreClient("c1", nil)))

		// deleting a door deletes its members: the same id again has only its own
		d2 := NewDoor("again", "c1", "c2", 106)
		d2.ExitClientIDs = []string{"c2", "c3"}
		require.NoError(t, s.Insert(a, d2))
		found, err = s.Delete(a, d2.ID)
		require.NoError(t, err)
		require.True(t, found)
		d3 := NewDoor("same id", "c1", "c2", 106)
		d3.ID = d2.ID
		require.NoError(t, s.Insert(a, d3))
		again, err = s.Get(a, d2.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"c2"}, again.ExitClientIDs)
	})

	t.Run("an extra entry counts against its limit", func(t *testing.T) {
		s := setup(t).Doors
		for i := range MaxPerClient - 1 {
			require.NoError(t, s.Insert(a, NewDoor(fmt.Sprint("d", i), "c5", "c2", 1000+i)))
		}
		g := NewDoor("group", "c1", "c2", 3000)
		g.EntryClientIDs = []string{"c1", "c5"}
		require.NoError(t, s.Insert(a, g))
		g2 := NewDoor("group 2", "c1", "c2", 3001)
		g2.EntryClientIDs = []string{"c1", "c5"}
		assert.ErrorIs(t, s.Insert(a, g2), doors.ErrTooMany)
	})

	// several devices deleted in one statement: each row's promotion must see the rows deleted before it (#41 H-1)
	t.Run("several devices deleted at once", func(t *testing.T) {
		for _, tc := range []struct {
			name             string
			entries, exits   []string
			deleted          []string
			wantEntry, wantX []string // nil: the door is gone
		}{
			{"both entries", []string{"c1", "c2"}, []string{"c3", "c4"}, []string{"c1", "c2"}, nil, nil},
			{"both entries, the other way", []string{"c2", "c1"}, []string{"c3", "c4"}, []string{"c1", "c2"}, nil, nil},
			{"both exits", []string{"c1", "c2"}, []string{"c4", "c3"}, []string{"c3", "c4"}, nil, nil},
			{"each first", []string{"c1", "c2"}, []string{"c3", "c4"}, []string{"c1", "c3"}, []string{"c2"}, []string{"c4"}},
			{"each first, ordered back", []string{"c4", "c3"}, []string{"c2", "c1"}, []string{"c4", "c2"}, []string{"c3"}, []string{"c1"}},
			{"each second", []string{"c1", "c2"}, []string{"c3", "c4"}, []string{"c2", "c4"}, []string{"c1"}, []string{"c3"}},
			{"first entry and both exits", []string{"c1", "c2"}, []string{"c3", "c4"}, []string{"c4", "c1", "c3"}, nil, nil},
			{"three entries, two go", []string{"c1", "c2", "c5"}, []string{"c3", "c4"}, []string{"c2", "c1"}, []string{"c5"}, []string{"c3", "c4"}},
			{"an unrelated device", []string{"c1", "c2"}, []string{"c3", "c4"}, []string{"c5"}, []string{"c1", "c2"}, []string{"c3", "c4"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := setup(t)
				if r.DeleteClients == nil {
					t.Skip("the store under test can't delete several devices at once")
				}
				d := NewDoor("group", tc.entries[0], tc.exits[0], 104)
				d.EntryClientIDs, d.ExitClientIDs = tc.entries, tc.exits
				require.NoError(t, r.Doors.Insert(a, d))
				other := NewDoor("group", tc.entries[0], tc.exits[0], 104) // the same in the other organization
				other.EntryClientIDs, other.ExitClientIDs = tc.entries, tc.exits
				require.NoError(t, r.Doors.Insert(b, other))

				require.NoError(t, r.DeleteClients(a, tc.deleted))
				got, err := r.Doors.Get(a, d.ID)
				require.NoError(t, err)
				if tc.wantEntry == nil {
					assert.Nil(t, got, "the door went with its last entry or exit")
				} else {
					require.NotNil(t, got)
					assert.Equal(t, tc.wantEntry, got.EntryClientIDs)
					assert.Equal(t, tc.wantX, got.ExitClientIDs)
					assert.Equal(t, tc.wantEntry[0], got.EntryClientID)
					assert.Equal(t, tc.wantX[0], got.ExitClientID)
				}
				kept, err := r.Doors.Get(b, other.ID)
				require.NoError(t, err)
				require.NotNil(t, kept, "the other organization's door")
				assert.Equal(t, tc.entries, kept.EntryClientIDs)
				assert.Equal(t, tc.exits, kept.ExitClientIDs)
			})
		}
	})

	// an organization deleted with doors of two entries and two exits, in several orders (#41 H-1)
	t.Run("organization deleted", func(t *testing.T) {
		for _, order := range [][2][]string{
			{{"c1", "c2"}, {"c3", "c4"}},
			{{"c4", "c3"}, {"c2", "c1"}},
			{{"c2", "c4"}, {"c1", "c3"}},
		} {
			t.Run(fmt.Sprint(order), func(t *testing.T) {
				r := setup(t)
				if r.DeleteTenant == nil {
					t.Skip("the store under test can't delete an organization")
				}
				for _, ctx := range []context.Context{a, b} {
					d := NewDoor("group", order[0][0], order[1][0], 104)
					d.EntryClientIDs, d.ExitClientIDs = order[0], order[1]
					require.NoError(t, r.Doors.Insert(ctx, d))
					d2 := NewDoor("reversed", order[1][1], order[0][1], 105)
					d2.EntryClientIDs, d2.ExitClientIDs = []string{order[1][1], order[1][0]}, []string{order[0][1], order[0][0]}
					require.NoError(t, r.Doors.Insert(ctx, d2))
				}
				require.NoError(t, r.DeleteTenant(repotest.TenantA))
				list, err := r.Doors.List(b)
				require.NoError(t, err)
				assert.Equal(t, []string{"group", "reversed"}, ids(t, list), "the other organization keeps its doors")
			})
		}
	})

	// the purge of devices offline too long leaves the devices of doors alone: they go only by a deliberate delete
	// (#41 M-c)
	t.Run("devices of doors aren't purged", func(t *testing.T) {
		r := setup(t)
		if r.KeepClients == nil {
			t.Skip("the store under test has no purge")
		}
		keep := time.Hour
		purging := r.KeepClients(keep)
		old := time.Now().UTC().Add(-keep - time.Hour).Truncate(time.Second)
		for _, ctx := range []context.Context{a, b} {
			for _, id := range []string{"c1", "c2", "c3", "c4", "c5"} {
				require.NoError(t, r.Clients.Save(ctx, repotest.StoreClient(id, &old)))
			}
		}
		d := NewDoor("group", "c1", "c2", 104)
		d.ExitClientIDs = []string{"c2", "c3"}
		require.NoError(t, r.Doors.Insert(a, d))
		d4 := NewDoor("by c4", "c4", "c2", 105)
		require.NoError(t, r.Doors.Insert(b, d4))

		listed := func(ctx context.Context) []string {
			all, err := purging.GetAll(ctx, quiet)
			require.NoError(t, err)
			out := []string{}
			for _, c := range all {
				out = append(out, c.GetID())
			}
			return out
		}
		assert.ElementsMatch(t, []string{"c1", "c2", "c3"}, listed(a), "the members of a door are listed")
		require.NoError(t, purging.DeleteObsolete(a, quiet))
		require.NoError(t, purging.DeleteObsolete(b, quiet))
		assert.ElementsMatch(t, []string{"c1", "c2", "c3"}, listed(a))
		assert.ElementsMatch(t, []string{"c2", "c4"}, listed(b))
		got, err := r.Doors.Get(a, d.ID)
		require.NoError(t, err)
		require.NotNil(t, got, "the door stays")
		assert.Equal(t, []string{"c2", "c3"}, got.ExitClientIDs)
		if k, ok := purging.(clients.PurgeKeeper); assert.True(t, ok, "the store says which devices it keeps") {
			kept, err := k.KeptIDs(a)
			require.NoError(t, err)
			assert.ElementsMatch(t, []string{"c1", "c2", "c3"}, kept)
		}

		// once the door is gone, the next purge takes them
		found, err := r.Doors.Delete(a, d.ID)
		require.NoError(t, err)
		require.True(t, found)
		require.NoError(t, purging.DeleteObsolete(a, quiet))
		assert.Empty(t, listed(a))
	})
}
