package repotest

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/share/tenant"
)

// SSHKeyRepos is a store of SSH keys and the client store on the same storage.
type SSHKeyRepos struct {
	Clients clients.ClientStore
	SSHKeys sshkeys.Store
}

// SSHKeyRecord returns a record whose fingerprint and secret are made from name.
func SSHKeyRecord(name string, locked bool) *sshkeys.Record {
	return &sshkeys.Record{Key: sshkeys.Key{Name: name, Login: "jane", PublicKey: "ssh-ed25519 " + name, Fingerprint: "SHA256:" + name,
		HasPassphrase: locked, CreatedAt: credentialT0, UpdatedAt: credentialT0}, Secret: "encrypted-" + name}
}

// SSHKeys checks a sshkeys.Store. The users alice and bob must exist in both tenants of the stores newRepos returns,
// which must allow concurrent use.
func SSHKeys(t *testing.T, newRepos func(t *testing.T, keep *time.Duration) SSHKeyRepos) {
	a, b := Ctx(TenantA), Ctx(TenantB)
	newStore := func(t *testing.T) sshkeys.Store { return newRepos(t, nil).SSHKeys }
	add := func(ctx context.Context, t *testing.T, s sshkeys.Store, user, name string, locked bool) int64 {
		t.Helper()
		r := SSHKeyRecord(name, locked)
		require.NoError(t, s.Insert(ctx, user, r))
		require.NotZero(t, r.ID)
		return r.ID
	}
	// names lists the names of a user's keys, the default marked with *.
	names := func(ctx context.Context, t *testing.T, s sshkeys.Store, user string) []string {
		t.Helper()
		all, err := s.List(ctx, user)
		require.NoError(t, err)
		out := []string{}
		for _, k := range all {
			n := k.Name
			if k.Default {
				n += "*"
			}
			out = append(out, n)
		}
		return out
	}
	namesOf := func(keys []sshkeys.Key) []string {
		out := []string{}
		for _, k := range keys {
			out = append(out, k.Name)
		}
		return out
	}

	t.Run("requires tenant", func(t *testing.T) {
		s, ctx := newStore(t), context.Background()
		target := sshkeys.Target{ClientID: "c1", Host: "127.0.0.1", Port: 22}
		for name, call := range map[string]func() error{
			"list":      func() error { _, err := s.List(ctx, "alice"); return err },
			"get":       func() error { _, err := s.Get(ctx, "alice", 1); return err },
			"insert":    func() error { return s.Insert(ctx, "alice", SSHKeyRecord("k", false)) },
			"update":    func() error { _, err := s.Update(ctx, "alice", &sshkeys.Key{ID: 1}); return err },
			"delete":    func() error { _, err := s.Delete(ctx, "alice", 1); return err },
			"deleteall": func() error { _, err := s.DeleteAll(ctx, "alice"); return err },
			"deleteold": func() error { _, err := s.DeleteUnlocked(ctx, "alice", ""); return err },
			"touch":     func() error { _, err := s.Touch(ctx, "alice", 1, credentialT0); return err },
			"rename":    func() error { return s.Rename(ctx, "alice", "bob") },
			"last":      func() error { _, err := s.LastLogin(ctx, "alice", target); return err },
			"setlast":   func() error { return s.SetLastLogin(ctx, "alice", target, "x") },
			"mark":      func() error { _, err := s.ForeignPassword(ctx, "alice"); return err },
			"swapmark":  func() error { _, err := s.SwapForeignPassword(ctx, "alice", "", "x"); return err },
			"setmark":   func() error { return s.SetForeignPassword(ctx, "alice", "x") },
		} {
			assert.ErrorIs(t, call(), tenant.ErrMissing, name)
		}
	})

	t.Run("round trip", func(t *testing.T) {
		s := newStore(t)
		want := SSHKeyRecord("laptop", true)
		require.NoError(t, s.Insert(a, "alice", want))
		assert.True(t, want.Default, "the first key is the default")
		got, err := s.Get(a, "alice", want.ID)
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.True(t, want.CreatedAt.Equal(got.CreatedAt))
		assert.True(t, want.UpdatedAt.Equal(got.UpdatedAt))
		assert.Nil(t, got.LastUsedAt)
		got.CreatedAt, got.UpdatedAt = want.CreatedAt, want.UpdatedAt
		assert.Equal(t, want, got)

		used := credentialT0.Add(time.Hour)
		ok, err := s.Touch(a, "alice", want.ID, used)
		require.NoError(t, err)
		assert.True(t, ok)
		list, err := s.List(a, "alice")
		require.NoError(t, err)
		require.Len(t, list, 1)
		require.NotNil(t, list[0].LastUsedAt)
		assert.True(t, used.Equal(*list[0].LastUsedAt))
	})

	t.Run("for the command line", func(t *testing.T) {
		s := newStore(t)
		r := SSHKeyRecord("cli", false)
		r.CLI = true
		require.NoError(t, s.Insert(a, "alice", r))
		off := add(a, t, s, "alice", "off", false)
		cli := func(id int64) bool {
			got, err := s.Get(a, "alice", id)
			require.NoError(t, err)
			require.NotNil(t, got)
			return got.CLI
		}
		assert.True(t, cli(r.ID))
		assert.False(t, cli(off), "not unless asked")
		ok, err := s.Update(a, "alice", &sshkeys.Key{ID: r.ID, Name: "cli", UpdatedAt: credentialT0})
		require.NoError(t, err)
		assert.True(t, ok)
		assert.False(t, cli(r.ID))
		_, err = s.Update(a, "alice", &sshkeys.Key{ID: off, Name: "off", CLI: true, UpdatedAt: credentialT0})
		require.NoError(t, err)
		assert.True(t, cli(off))
		list, err := s.List(a, "alice")
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, []bool{false, true}, []bool{list[0].CLI, list[1].CLI})
	})

	t.Run("no key of another user or tenant", func(t *testing.T) {
		s := newStore(t)
		id := add(a, t, s, "alice", "k", false)
		for name, as := range map[string]struct {
			ctx  context.Context
			user string
		}{"another user": {a, "bob"}, "another tenant": {b, "alice"}} {
			r, err := s.Get(as.ctx, as.user, id)
			require.NoError(t, err, name)
			assert.Nil(t, r, name)
			assert.Empty(t, names(as.ctx, t, s, as.user), name)
			ok, err := s.Update(as.ctx, as.user, &sshkeys.Key{ID: id, Name: "stolen", Default: true, UpdatedAt: credentialT0})
			require.NoError(t, err, name)
			assert.False(t, ok, name)
			ok, err = s.Touch(as.ctx, as.user, id, credentialT0)
			require.NoError(t, err, name)
			assert.False(t, ok, name)
			ok, err = s.Delete(as.ctx, as.user, id)
			require.NoError(t, err, name)
			assert.False(t, ok, name)
			gone, err := s.DeleteAll(as.ctx, as.user)
			require.NoError(t, err, name)
			assert.Empty(t, gone, name)
			gone, err = s.DeleteUnlocked(as.ctx, as.user, "")
			require.NoError(t, err, name)
			assert.Empty(t, gone, name)
		}
		assert.Equal(t, []string{"k*"}, names(a, t, s, "alice"))
	})

	t.Run("default", func(t *testing.T) {
		s := newStore(t)
		one, two := add(a, t, s, "alice", "one", false), add(a, t, s, "alice", "two", false)
		other := SSHKeyRecord("three", false)
		other.Default = true
		require.NoError(t, s.Insert(a, "alice", other))
		assert.Equal(t, []string{"three*", "one", "two"}, names(a, t, s, "alice"))
		ok, err := s.Update(a, "alice", &sshkeys.Key{ID: two, Name: "second", Login: "root", Default: true, UpdatedAt: credentialT0})
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, []string{"second*", "one", "three"}, names(a, t, s, "alice"))
		// false leaves the default where it is
		_, err = s.Update(a, "alice", &sshkeys.Key{ID: two, Name: "two", UpdatedAt: credentialT0})
		require.NoError(t, err)
		assert.Equal(t, []string{"two*", "one", "three"}, names(a, t, s, "alice"))
		ok, err = s.Delete(a, "alice", two)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, []string{"one*", "three"}, names(a, t, s, "alice"))
		ok, err = s.Delete(a, "alice", two)
		require.NoError(t, err)
		assert.False(t, ok)
		_ = one
	})

	t.Run("twice and too many", func(t *testing.T) {
		s := newStore(t)
		add(a, t, s, "alice", "k0", false)
		assert.ErrorIs(t, s.Insert(a, "alice", SSHKeyRecord("k0", false)), sshkeys.ErrExists)
		add(a, t, s, "bob", "k0", false) // another user may have the same key
		var wg sync.WaitGroup
		errs := make(chan error, 2*sshkeys.MaxPerUser)
		for i := 1; i <= 2*sshkeys.MaxPerUser; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r := SSHKeyRecord(fmt.Sprintf("k%d", i), false)
				r.Default = true
				errs <- s.Insert(a, "alice", r)
			}()
		}
		wg.Wait()
		close(errs)
		refused := 0
		for err := range errs {
			if err != nil {
				require.ErrorIs(t, err, sshkeys.ErrTooMany)
				refused++
			}
		}
		assert.Equal(t, sshkeys.MaxPerUser+1, refused)
		all, err := s.List(a, "alice")
		require.NoError(t, err)
		assert.Len(t, all, sshkeys.MaxPerUser)
		defaults := 0
		for _, k := range all {
			if k.Default {
				defaults++
			}
		}
		assert.Equal(t, 1, defaults)
	})

	t.Run("delete all", func(t *testing.T) {
		s := newStore(t)
		add(a, t, s, "alice", "open", false)
		add(a, t, s, "alice", "locked", true)
		add(a, t, s, "bob", "bobs", false)
		add(b, t, s, "alice", "elsewhere", false)
		gone, err := s.DeleteUnlocked(a, "alice", "")
		require.NoError(t, err)
		assert.Equal(t, []string{"open"}, namesOf(gone))
		assert.Equal(t, []string{"locked*"}, names(a, t, s, "alice"))
		gone, err = s.DeleteAll(a, "alice")
		require.NoError(t, err)
		assert.Equal(t, []string{"locked"}, namesOf(gone))
		assert.Empty(t, names(a, t, s, "alice"))
		assert.Equal(t, []string{"bobs*"}, names(a, t, s, "bob"))
		assert.Equal(t, []string{"elsewhere*"}, names(b, t, s, "alice"))
	})

	t.Run("delete those of another choice", func(t *testing.T) {
		s := newStore(t)
		for name, choice := range map[string]string{"old": "one", "new": "two", "none": ""} {
			r := SSHKeyRecord(name, false)
			r.Choice = choice
			require.NoError(t, s.Insert(a, "alice", r))
			got, err := s.Get(a, "alice", r.ID)
			require.NoError(t, err)
			assert.Equal(t, choice, got.Choice)
		}
		add(a, t, s, "alice", "locked", true)
		gone, err := s.DeleteUnlocked(a, "alice", "two")
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"old", "none"}, namesOf(gone))
		list, err := s.List(a, "alice")
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"new", "locked"}, namesOf(list))
		assert.True(t, list[0].Default)
	})

	t.Run("last login", func(t *testing.T) {
		keep := time.Duration(0)
		r := newRepos(t, &keep)
		s := r.SSHKeys
		for _, ctx := range []context.Context{a, b} {
			require.NoError(t, r.Clients.Save(ctx, StoreClient("c1", nil)))
		}
		local, behind := sshkeys.Target{ClientID: "c1", Host: "127.0.0.1", Port: 22}, sshkeys.Target{ClientID: "c1", Host: "10.0.0.5", Port: 22}
		last := func(ctx context.Context, user string, target sshkeys.Target) string {
			t.Helper()
			got, err := s.LastLogin(ctx, user, target)
			require.NoError(t, err)
			return got
		}
		assert.Empty(t, last(a, "alice", local))
		require.NoError(t, s.SetLastLogin(a, "alice", local, "root"))
		require.NoError(t, s.SetLastLogin(a, "alice", local, "jane"))
		require.NoError(t, s.SetLastLogin(a, "alice", behind, "admin"))
		assert.Equal(t, "jane", last(a, "alice", local))
		assert.Equal(t, "admin", last(a, "alice", behind))
		assert.Empty(t, last(a, "bob", local))
		assert.Empty(t, last(b, "alice", local))
		// of a device or a user that doesn't exist nothing is stored
		require.NoError(t, s.SetLastLogin(a, "alice", sshkeys.Target{ClientID: "none", Host: "h", Port: 1}, "x"))
		assert.Empty(t, last(a, "alice", sshkeys.Target{ClientID: "none", Host: "h", Port: 1}))

		require.NoError(t, r.Clients.Delete(a, "c1", nil))
		assert.Empty(t, last(a, "alice", local), "goes with the device")

		require.NoError(t, s.SetLastLogin(b, "alice", local, "jane"))
		_, err := s.DeleteUnlocked(b, "alice", "")
		require.NoError(t, err)
		assert.Equal(t, "jane", last(b, "alice", local))
		_, err = s.DeleteAll(b, "alice")
		require.NoError(t, err)
		assert.Empty(t, last(b, "alice", local))
	})

	t.Run("foreign password", func(t *testing.T) {
		s := newStore(t)
		got, err := s.ForeignPassword(a, "alice")
		require.NoError(t, err)
		assert.Empty(t, got)
		for _, mark := range []string{"one", "two"} {
			require.NoError(t, s.SetForeignPassword(a, "alice", mark))
			got, err = s.ForeignPassword(a, "alice")
			require.NoError(t, err)
			assert.Equal(t, mark, got)
		}
		got, err = s.ForeignPassword(a, "bob")
		require.NoError(t, err)
		assert.Empty(t, got)
		for _, tc := range []struct {
			user, was, mark string
			done            bool
		}{{"alice", "one", "x", false}, {"alice", "", "x", false}, {"alice", "two", "three", true}, {"bob", "x", "y", false},
			{"bob", "", "one", true}, {"bob", "", "two", false}, {"bob", "one", "two", true}} {
			before, err := s.ForeignPassword(a, tc.user)
			require.NoError(t, err)
			done, err := s.SwapForeignPassword(a, tc.user, tc.was, tc.mark)
			require.NoError(t, err)
			assert.Equal(t, tc.done, done, tc)
			if tc.done {
				before = tc.mark
			}
			got, err = s.ForeignPassword(a, tc.user)
			require.NoError(t, err)
			assert.Equal(t, before, got, tc)
		}
		// of many at a time, one
		var won atomic.Int32
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() {
				done, err := s.SwapForeignPassword(a, "alice", "three", fmt.Sprint("by ", i))
				assert.NoError(t, err)
				if done {
					won.Add(1)
				}
			})
		}
		wg.Wait()
		assert.Equal(t, int32(1), won.Load())
		got, err = s.ForeignPassword(a, "nobody")
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}
