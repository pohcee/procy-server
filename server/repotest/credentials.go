package repotest

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/share/tenant"
)

// CredentialRepos is a credential store and the client store on the same storage, which holds the devices the
// credentials belong to.
type CredentialRepos struct {
	Clients     clients.ClientStore
	Credentials credentials.Store
}

// CredentialsFactory returns empty stores in which TenantA and TenantB exist. keep is the client store's
// keepDisconnectedClients (see ClientStoreFactory). The stores must allow concurrent use.
type CredentialsFactory func(t *testing.T, keep *time.Duration) CredentialRepos

var credentialT0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func credentialRecord(clientID string, typ credentials.Type, username string) *credentials.Record {
	return &credentials.Record{
		Credential: credentials.Credential{
			ClientID: clientID, Type: typ, Username: username, SecretKind: credentials.SecretPassword,
			CreatedAt: credentialT0, CreatedBy: "alice", UpdatedAt: credentialT0, UpdatedBy: "alice",
		},
		Secret: "encrypted-" + username,
	}
}

func assertSameCredential(t *testing.T, want, got *credentials.Record) {
	t.Helper()
	require.NotNil(t, got)
	assert.True(t, want.CreatedAt.Equal(got.CreatedAt), "created at %s, want %s", got.CreatedAt, want.CreatedAt)
	assert.True(t, want.UpdatedAt.Equal(got.UpdatedAt), "updated at %s, want %s", got.UpdatedAt, want.UpdatedAt)
	w, g := *want, *got
	w.CreatedAt, w.UpdatedAt, g.CreatedAt, g.UpdatedAt = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	assert.Equal(t, w, g)
}

// Credentials checks a credentials.Store.
func Credentials(t *testing.T, newRepos CredentialsFactory) {
	a, b := Ctx(TenantA), Ctx(TenantB)

	// setup returns the stores with clients c1 and c2 in both tenants.
	setup := func(t *testing.T, keep *time.Duration) CredentialRepos {
		r := newRepos(t, keep)
		for _, ctx := range []context.Context{a, b} {
			for _, id := range []string{"c1", "c2"} {
				require.NoError(t, r.Clients.Save(ctx, StoreClient(id, nil)))
			}
		}
		return r
	}
	insert := func(ctx context.Context, t *testing.T, s credentials.Store, r *credentials.Record) {
		t.Helper()
		require.NoError(t, s.Insert(ctx, r))
		require.NotZero(t, r.ID)
	}
	// names lists the usernames of a device, the defaults marked with *.
	names := func(ctx context.Context, t *testing.T, s credentials.Store, clientID string) []string {
		t.Helper()
		all, err := s.List(ctx, clientID)
		require.NoError(t, err)
		out := []string{}
		for _, c := range all {
			n := c.Username
			if c.Default {
				n += "*"
			}
			out = append(out, n)
		}
		return out
	}

	t.Run("requires tenant", func(t *testing.T) {
		s := setup(t, nil).Credentials
		ctx := context.Background()
		_, err := s.List(ctx, "c1")
		assert.ErrorIs(t, err, tenant.ErrMissing)
		_, err = s.Get(ctx, "c1", 1)
		assert.ErrorIs(t, err, tenant.ErrMissing)
		assert.ErrorIs(t, s.Insert(ctx, credentialRecord("c1", credentials.TypeSSH, "x")), tenant.ErrMissing)
		_, err = s.InsertFirst(ctx, credentialRecord("c1", credentials.TypeSSH, "x"))
		assert.ErrorIs(t, err, tenant.ErrMissing)
		_, err = s.Update(ctx, credentialRecord("c1", credentials.TypeSSH, "x"), true)
		assert.ErrorIs(t, err, tenant.ErrMissing)
		_, err = s.Delete(ctx, "c1", 1)
		assert.ErrorIs(t, err, tenant.ErrMissing)
	})

	t.Run("round trip of every field", func(t *testing.T) {
		s := setup(t, nil).Credentials
		full := credentialRecord("c1", credentials.TypeSSH, "deploy")
		full.Domain, full.Label, full.SecretKind, full.HasPassphrase = "CORP", "Deployments", credentials.SecretPrivateKey, true
		full.Fingerprint, full.RequiredGroup = "SHA256:abc", "ops"
		full.Settings = credentials.Settings{Host: "db.example.com", Port: 2222, FirstCommand: "tmux attach || tmux"}
		insert(a, t, s, full)
		assert.True(t, full.Default)
		bare := credentialRecord("c1", credentials.TypeRDP, "")
		bare.SecretKind, bare.Secret = credentials.SecretNone, ""
		insert(a, t, s, bare)
		assert.NotEqual(t, full.ID, bare.ID)

		share := credentialRecord("c1", credentials.TypeSMB, "jane")
		share.Settings = credentials.Settings{Host: "nas", Share: "projects", ReadOnly: true}
		insert(a, t, s, share)
		assert.True(t, share.Default)

		for _, want := range []*credentials.Record{full, bare, share} {
			got, err := s.Get(a, "c1", want.ID)
			require.NoError(t, err)
			assertSameCredential(t, want, got)
		}
		all, err := s.List(a, "c1")
		require.NoError(t, err)
		require.Len(t, all, 3)
		assertSameCredential(t, full, &all[0])

		// found by device and id
		for _, id := range []string{"c2", "unknown"} {
			got, err := s.Get(a, id, full.ID)
			require.NoError(t, err)
			assert.Nil(t, got)
			all, err := s.List(a, id)
			require.NoError(t, err)
			assert.NotNil(t, all)
			assert.Empty(t, all)
		}
	})

	t.Run("unknown device", func(t *testing.T) {
		s := setup(t, nil).Credentials
		assert.ErrorIs(t, s.Insert(a, credentialRecord("gone", credentials.TypeSSH, "x")), credentials.ErrClientNotFound)
		ok, err := s.InsertFirst(a, credentialRecord("gone", credentials.TypeSSH, "x"))
		assert.ErrorIs(t, err, credentials.ErrClientNotFound)
		assert.False(t, ok)
		assert.Empty(t, names(a, t, s, "gone"))
	})

	t.Run("update", func(t *testing.T) {
		s := setup(t, nil).Credentials
		orig := credentialRecord("c1", credentials.TypeSSH, "deploy")
		insert(a, t, s, orig)

		ch := *orig
		ch.Type, ch.CreatedBy, ch.CreatedAt = credentials.TypeRDP, "mallory", credentialT0.Add(-time.Hour) // never changed
		ch.Username, ch.Domain, ch.Label, ch.RequiredGroup = "root", "D", "L", "ops"
		ch.Settings = credentials.Settings{Port: 23}
		ch.UpdatedAt, ch.UpdatedBy = credentialT0.Add(time.Hour), "bob"
		ch.Secret, ch.SecretKind, ch.HasPassphrase, ch.Fingerprint = "new", credentials.SecretPrivateKey, true, "SHA256:x"
		ch.Default = false // leaves the default where it is
		ok, err := s.Update(a, &ch, false)
		require.NoError(t, err)
		assert.True(t, ok)

		want := ch
		want.Type, want.CreatedBy, want.CreatedAt, want.Default = orig.Type, orig.CreatedBy, orig.CreatedAt, true
		want.Secret, want.SecretKind, want.HasPassphrase, want.Fingerprint = orig.Secret, orig.SecretKind, false, ""
		got, err := s.Get(a, "c1", orig.ID)
		require.NoError(t, err)
		assertSameCredential(t, &want, got)

		ok, err = s.Update(a, &ch, true)
		require.NoError(t, err)
		assert.True(t, ok)
		want.Secret, want.SecretKind, want.HasPassphrase, want.Fingerprint = "new", credentials.SecretPrivateKey, true, "SHA256:x"
		got, err = s.Get(a, "c1", orig.ID)
		require.NoError(t, err)
		assertSameCredential(t, &want, got)

		for _, miss := range []struct {
			client string
			id     int64
		}{{"c2", orig.ID}, {"c1", orig.ID + 100}, {"gone", orig.ID}} {
			m := ch
			m.ClientID, m.ID, m.Default = miss.client, miss.id, true
			ok, err = s.Update(a, &m, true)
			require.NoError(t, err)
			assert.False(t, ok)
		}
		assert.Equal(t, []string{"root*"}, names(a, t, s, "c1"))
	})

	t.Run("one default per type and device", func(t *testing.T) {
		s := setup(t, nil).Credentials
		insert(a, t, s, credentialRecord("c1", credentials.TypeSSH, "one"))
		two := credentialRecord("c1", credentials.TypeSSH, "two")
		insert(a, t, s, two)
		assert.False(t, two.Default)
		insert(a, t, s, credentialRecord("c1", credentials.TypeRDP, "rdp"))
		insert(a, t, s, credentialRecord("c2", credentials.TypeSSH, "other device"))
		assert.Equal(t, []string{"one*", "rdp*", "two"}, names(a, t, s, "c1"))
		assert.Equal(t, []string{"other device*"}, names(a, t, s, "c2"))

		three := credentialRecord("c1", credentials.TypeSSH, "three")
		three.Default = true
		insert(a, t, s, three)
		assert.True(t, three.Default)
		assert.Equal(t, []string{"rdp*", "three*", "one", "two"}, names(a, t, s, "c1"))

		two.Default = true
		_, err := s.Update(a, two, false)
		require.NoError(t, err)
		assert.Equal(t, []string{"two*", "rdp*", "one", "three"}, names(a, t, s, "c1"))

		// deleting another leaves it; deleting the default makes the oldest one left of its type the default
		ok, err := s.Delete(a, "c1", three.ID)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, []string{"two*", "rdp*", "one"}, names(a, t, s, "c1"))
		insert(a, t, s, credentialRecord("c1", credentials.TypeSSH, "four"))
		_, err = s.Delete(a, "c1", two.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"one*", "rdp*", "four"}, names(a, t, s, "c1"))
		assert.Equal(t, []string{"other device*"}, names(a, t, s, "c2"))

		for _, client := range []string{"c1", "c2", "gone"} {
			ok, err = s.Delete(a, client, two.ID)
			require.NoError(t, err)
			assert.False(t, ok)
		}
	})

	t.Run("insert first", func(t *testing.T) {
		s := setup(t, nil).Credentials
		insert(a, t, s, credentialRecord("c1", credentials.TypeRDP, "rdp"))
		one := credentialRecord("c1", credentials.TypeSSH, "one")
		ok, err := s.InsertFirst(a, one)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.NotZero(t, one.ID)
		assert.True(t, one.Default)
		two := credentialRecord("c1", credentials.TypeSSH, "two")
		ok, err = s.InsertFirst(a, two)
		require.NoError(t, err)
		assert.False(t, ok)
		assert.Zero(t, two.ID)
		assert.Equal(t, []string{"rdp*", "one*"}, names(a, t, s, "c1"))
	})

	t.Run("concurrent creates", func(t *testing.T) {
		s := setup(t, nil).Credentials
		const n = 12
		var wg sync.WaitGroup
		errs := make(chan error, 2*n)
		firsts := make(chan bool, n)
		for i := 0; i < n; i++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				r := credentialRecord("c1", credentials.TypeSSH, fmt.Sprintf("u%d", i))
				r.Default = i%2 == 0
				errs <- s.Insert(a, r)
			}()
			go func() {
				defer wg.Done()
				ok, err := s.InsertFirst(a, credentialRecord("c2", credentials.TypeSSH, fmt.Sprintf("u%d", i)))
				errs <- err
				firsts <- ok
			}()
		}
		wg.Wait()
		close(errs)
		close(firsts)
		for err := range errs {
			require.NoError(t, err)
		}
		all, err := s.List(a, "c1")
		require.NoError(t, err)
		require.Len(t, all, n)
		defaults := 0
		for _, c := range all {
			if c.Default {
				defaults++
			}
		}
		assert.Equal(t, 1, defaults)
		stored := 0
		for ok := range firsts {
			if ok {
				stored++
			}
		}
		assert.Equal(t, 1, stored)
		assert.Len(t, names(a, t, s, "c2"), 1)
	})

	t.Run("isolates tenants", func(t *testing.T) {
		s := setup(t, nil).Credentials
		ra, rb := credentialRecord("c1", credentials.TypeSSH, "of a"), credentialRecord("c1", credentials.TypeSSH, "of b")
		insert(a, t, s, ra)
		insert(b, t, s, rb)
		assert.Equal(t, []string{"of a*"}, names(a, t, s, "c1"))
		assert.Equal(t, []string{"of b*"}, names(b, t, s, "c1"))

		got, err := s.Get(a, "c1", rb.ID)
		require.NoError(t, err)
		if got != nil { // ids may repeat in another tenant
			assert.Equal(t, "of a", got.Username)
		} else {
			steal := *rb
			steal.Username = "changed by a"
			ok, err := s.Update(a, &steal, true)
			require.NoError(t, err)
			assert.False(t, ok)
			ok, err = s.Delete(a, "c1", rb.ID)
			require.NoError(t, err)
			assert.False(t, ok)
		}
		assert.Equal(t, []string{"of b*"}, names(b, t, s, "c1"))
	})

	t.Run("live and die with the device", func(t *testing.T) {
		keep := time.Hour
		r := setup(t, &keep)
		s := r.Credentials
		for _, ctx := range []context.Context{a, b} {
			insert(ctx, t, s, credentialRecord("c1", credentials.TypeSSH, "one"))
			insert(ctx, t, s, credentialRecord("c2", credentials.TypeSSH, "two"))
		}
		// saving the device again keeps them
		again := StoreClient("c1", nil)
		again.Name = "renamed"
		require.NoError(t, r.Clients.Save(a, again))
		assert.Equal(t, []string{"one*"}, names(a, t, s, "c1"))

		require.NoError(t, r.Clients.Delete(a, "c1", testLogger))
		assert.Empty(t, names(a, t, s, "c1"))
		assert.Equal(t, []string{"two*"}, names(a, t, s, "c2"))
		assert.Equal(t, []string{"one*"}, names(b, t, s, "c1"))

		// purged
		old := time.Now().Add(-2 * keep)
		require.NoError(t, r.Clients.Save(a, StoreClient("c2", &old)))
		assert.Equal(t, []string{"two*"}, names(a, t, s, "c2"))
		require.NoError(t, r.Clients.DeleteObsolete(a, testLogger))
		assert.Empty(t, names(a, t, s, "c2"))
		assert.Equal(t, []string{"two*"}, names(b, t, s, "c2"))

		// a new device of the same id starts without them
		require.NoError(t, r.Clients.Save(a, StoreClient("c1", nil)))
		assert.Empty(t, names(a, t, s, "c1"))
	})
}
