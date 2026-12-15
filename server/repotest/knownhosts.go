package repotest

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/knownhosts"
	"github.com/pohcee/procy-server/share/tenant"
)

// KnownHostRepos is a known host store and the client store on the same storage, which holds the devices the hosts
// are reached through.
type KnownHostRepos struct {
	Clients    clients.ClientStore
	KnownHosts knownhosts.Store
}

// KnownHostsFactory returns empty stores in which TenantA and TenantB exist. keep is the client store's
// keepDisconnectedClients (see ClientStoreFactory).
type KnownHostsFactory func(t *testing.T, keep *time.Duration) KnownHostRepos

// KnownHosts checks a knownhosts.Store.
func KnownHosts(t *testing.T, newRepos KnownHostsFactory) {
	a, b := Ctx(TenantA), Ctx(TenantB)
	key := func(name string) knownhosts.Key {
		return knownhosts.Key{Algorithm: "ssh-ed25519", Fingerprint: "SHA256:" + name, PublicKey: []byte{0, 1, 0xff, name[0]},
			AddedBy: "alice", AddedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	}
	setup := func(t *testing.T, keep *time.Duration) KnownHostRepos {
		r := newRepos(t, keep)
		for _, ctx := range []context.Context{a, b} {
			for _, id := range []string{"c1", "c2"} {
				require.NoError(t, r.Clients.Save(ctx, StoreClient(id, nil)))
			}
		}
		return r
	}
	want := func(ctx context.Context, t *testing.T, s knownhosts.Store, client, host string, port int, want *knownhosts.Key) {
		t.Helper()
		got, err := s.Get(ctx, client, host, port)
		require.NoError(t, err)
		if want == nil {
			assert.Nil(t, got)
			return
		}
		require.NotNil(t, got)
		assert.True(t, want.AddedAt.Equal(got.AddedAt), "added at %s, want %s", got.AddedAt, want.AddedAt)
		g := *got
		g.AddedAt = want.AddedAt
		assert.Equal(t, *want, g)
	}

	t.Run("requires tenant", func(t *testing.T) {
		s := setup(t, nil).KnownHosts
		_, err := s.Get(context.Background(), "c1", "127.0.0.1", 22)
		assert.ErrorIs(t, err, tenant.ErrMissing)
		assert.ErrorIs(t, s.Put(context.Background(), "c1", "127.0.0.1", 22, key("x"), ""), tenant.ErrMissing)
	})

	t.Run("put and get", func(t *testing.T) {
		s := setup(t, nil).KnownHosts
		one, two := key("one"), key("two")
		want(a, t, s, "c1", "127.0.0.1", 22, nil)
		require.NoError(t, s.Put(a, "c1", "127.0.0.1", 22, one, ""))
		want(a, t, s, "c1", "127.0.0.1", 22, &one)
		for _, other := range []struct {
			ctx          context.Context
			client, host string
			port         int
		}{{a, "c2", "127.0.0.1", 22}, {a, "c1", "10.0.0.1", 22}, {a, "c1", "127.0.0.1", 23}, {b, "c1", "127.0.0.1", 22}} {
			want(other.ctx, t, s, other.client, other.host, other.port, nil)
		}
		require.NoError(t, s.Put(a, "c1", "127.0.0.1", 23, two, ""))
		require.NoError(t, s.Put(b, "c1", "127.0.0.1", 22, two, ""))

		// replaced
		changed := key("changed")
		changed.Algorithm, changed.AddedBy, changed.AddedAt = "ssh-rsa", "bob", one.AddedAt.Add(time.Hour)
		for _, old := range []string{"", two.Fingerprint} {
			assert.ErrorIs(t, s.Put(a, "c1", "127.0.0.1", 22, changed, old), knownhosts.ErrChanged)
			want(a, t, s, "c1", "127.0.0.1", 22, &one)
		}
		assert.ErrorIs(t, s.Put(a, "c1", "10.0.0.1", 22, changed, one.Fingerprint), knownhosts.ErrChanged)
		want(a, t, s, "c1", "10.0.0.1", 22, nil)
		require.NoError(t, s.Put(a, "c1", "127.0.0.1", 22, changed, one.Fingerprint))
		want(a, t, s, "c1", "127.0.0.1", 22, &changed)
		want(a, t, s, "c1", "127.0.0.1", 23, &two)
		want(b, t, s, "c1", "127.0.0.1", 22, &two)
	})

	t.Run("unknown device", func(t *testing.T) {
		s := setup(t, nil).KnownHosts
		assert.ErrorIs(t, s.Put(a, "gone", "127.0.0.1", 22, key("x"), ""), knownhosts.ErrClientNotFound)
		want(a, t, s, "gone", "127.0.0.1", 22, nil)
	})

	t.Run("live and die with the device", func(t *testing.T) {
		keep := time.Hour
		r := setup(t, &keep)
		s := r.KnownHosts
		k := key("x")
		for _, ctx := range []context.Context{a, b} {
			require.NoError(t, s.Put(ctx, "c1", "127.0.0.1", 22, k, ""))
			require.NoError(t, s.Put(ctx, "c2", "127.0.0.1", 22, k, ""))
		}
		require.NoError(t, r.Clients.Save(a, StoreClient("c1", nil)))
		want(a, t, s, "c1", "127.0.0.1", 22, &k)
		require.NoError(t, r.Clients.Delete(a, "c1", testLogger))
		want(a, t, s, "c1", "127.0.0.1", 22, nil)

		old := time.Now().Add(-2 * keep)
		require.NoError(t, r.Clients.Save(a, StoreClient("c2", &old)))
		want(a, t, s, "c2", "127.0.0.1", 22, &k)
		require.NoError(t, r.Clients.DeleteObsolete(a, testLogger))
		want(a, t, s, "c2", "127.0.0.1", 22, nil)
		want(b, t, s, "c1", "127.0.0.1", 22, &k)
		want(b, t, s, "c2", "127.0.0.1", 22, &k)
	})
}
