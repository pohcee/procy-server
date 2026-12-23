package oidcfake

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/share/tenant"
)

// StoreContract runs the behavior every oidc.Store must have on s. addAccount creates a login (an account) that
// the email of a sign-in can match; ctx is the context the store is used with (the tenant of the accounts on
// Postgres).
func StoreContract(ctx context.Context, t *testing.T, s oidc.Store, addAccount func(t *testing.T, username string)) {
	now := time.Now()

	t.Run("logins are taken once", func(t *testing.T) {
		l := oidc.Login{StateHash: oidc.Hash("state-1"), Nonce: "n", Verifier: "v", BindingHash: oidc.Hash("b"), ReturnTo: "/x",
			ExpiresAt: now.Add(oidc.LoginTTL), Provider: "microsoft"}
		require.NoError(t, s.SaveLogin(ctx, l))
		got, err := s.TakeLogin(ctx, l.StateHash, now)
		require.NoError(t, err)
		assert.Equal(t, l.Nonce, got.Nonce)
		assert.Equal(t, l.Verifier, got.Verifier)
		assert.Equal(t, l.BindingHash, got.BindingHash)
		assert.Equal(t, "/x", got.ReturnTo)
		assert.Equal(t, "microsoft", got.Provider, "the callback takes the provider from the stored sign-in")
		_, err = s.TakeLogin(ctx, l.StateHash, now)
		assert.ErrorIs(t, err, oidc.ErrNotFound, "replayed state")
		_, err = s.TakeLogin(ctx, oidc.Hash("never"), now)
		assert.ErrorIs(t, err, oidc.ErrNotFound)

		old := oidc.Login{StateHash: oidc.Hash("state-old"), Nonce: "n", Verifier: "v", BindingHash: "b", ExpiresAt: now.Add(time.Minute)}
		require.NoError(t, s.SaveLogin(ctx, old))
		_, err = s.TakeLogin(ctx, old.StateHash, now.Add(2*time.Minute))
		assert.ErrorIs(t, err, oidc.ErrNotFound, "expired")
	})

	t.Run("tickets are used once", func(t *testing.T) {
		tk := oidc.Ticket{CodeHash: oidc.Hash("code-1"), Username: "someone", BindingHash: "b", ExpiresAt: now.Add(oidc.TicketTTL), Provider: "microsoft"}
		require.NoError(t, s.SaveTicket(ctx, tk))
		got, err := s.GetTicket(ctx, tk.CodeHash, now)
		require.NoError(t, err)
		assert.Equal(t, "someone", got.Username)
		assert.Equal(t, "b", got.BindingHash)
		assert.Equal(t, "microsoft", got.Provider)
		require.NoError(t, s.UseTicket(ctx, tk.CodeHash, now))
		assert.ErrorIs(t, s.UseTicket(ctx, tk.CodeHash, now), oidc.ErrExpired)
		_, err = s.GetTicket(ctx, tk.CodeHash, now)
		assert.ErrorIs(t, err, oidc.ErrExpired)
		_, err = s.GetTicket(ctx, oidc.Hash("never"), now)
		assert.ErrorIs(t, err, oidc.ErrNotFound)

		late := oidc.Ticket{CodeHash: oidc.Hash("code-late"), Username: "someone", BindingHash: "b", ExpiresAt: now.Add(time.Minute)}
		require.NoError(t, s.SaveTicket(ctx, late))
		_, err = s.GetTicket(ctx, late.CodeHash, now.Add(2*time.Minute))
		assert.ErrorIs(t, err, oidc.ErrExpired)
		assert.ErrorIs(t, s.UseTicket(ctx, late.CodeHash, now.Add(2*time.Minute)), oidc.ErrExpired)
	})

	t.Run("identities", func(t *testing.T) {
		addAccount(t, "carol@example.com")
		addAccount(t, "dave@example.com")
		iss := "https://issuer.example"

		_, err := s.Resolve(ctx, oidc.Identity{Issuer: iss, Subject: "x", Email: "nobody@example.com", EmailVerified: true, Linkable: true})
		assert.ErrorIs(t, err, oidc.ErrUnknownAccount, "no account is created")

		linked, err := s.Linked(ctx, []string{"carol@example.com", "dave@example.com"})
		require.NoError(t, err)
		assert.Empty(t, linked)

		// first sign-in: matched by email ignoring case, and pinned
		u, err := s.Resolve(ctx, oidc.Identity{Issuer: iss, Subject: "sub-carol", Email: "Carol@Example.COM", EmailVerified: true, Linkable: true})
		require.NoError(t, err)
		assert.Equal(t, "carol@example.com", u)
		linked, err = s.Linked(ctx, []string{"carol@example.com", "dave@example.com"})
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"carol@example.com": {iss}}, linked, "no group: the issuer is the group")

		// the same Google account after its email changed: still carol
		u, err = s.Resolve(ctx, oidc.Identity{Issuer: iss, Subject: "sub-carol", Email: "carol.new@example.com", EmailVerified: true, Linkable: true})
		require.NoError(t, err)
		assert.Equal(t, "carol@example.com", u)

		// another Google account with carol's address can't take her over
		_, err = s.Resolve(ctx, oidc.Identity{Issuer: iss, Subject: "sub-impostor", Email: "carol@example.com", EmailVerified: true, Linkable: true})
		assert.ErrorIs(t, err, oidc.ErrMismatch)

		// an identity whose email the provider doesn't vouch for is not pinned, but a pinned one still signs in
		_, err = s.Resolve(ctx, oidc.Identity{Issuer: iss, Subject: "sub-dave", Email: "dave@example.com", EmailVerified: true})
		assert.ErrorIs(t, err, oidc.ErrNotLinkable)
		u, err = s.Resolve(ctx, oidc.Identity{Issuer: iss, Subject: "sub-carol", Email: "carol@example.com", EmailVerified: true})
		require.NoError(t, err)
		assert.Equal(t, "carol@example.com", u)

		// unlinking lets the next sign-in pin again
		require.NoError(t, s.Unlink(ctx, "carol@example.com", ""))
		u, err = s.Resolve(ctx, oidc.Identity{Issuer: iss, Subject: "sub-carol-2", Email: "carol@example.com", EmailVerified: true, Linkable: true})
		require.NoError(t, err)
		assert.Equal(t, "carol@example.com", u)

		// a pinned subject can't be pinned to a second account
		u, err = s.Resolve(ctx, oidc.Identity{Issuer: iss, Subject: "sub-carol-2", Email: "dave@example.com", EmailVerified: true, Linkable: true})
		require.NoError(t, err)
		assert.Equal(t, "carol@example.com", u, "the pinned subject names carol, not dave")
	})

	t.Run("several providers", func(t *testing.T) { providersContract(ctx, t, s, addAccount) })

	t.Run("CLI sign-ins", func(t *testing.T) { cliLoginContract(ctx, t, s) })
}

// cliLoginContract is the behavior of the CLI sign-ins of a store; the approvals name the tenant of ctx.
func cliLoginContract(ctx context.Context, t *testing.T, s oidc.Store) {
	tid := string(tenant.Default)
	if id, err := tenant.FromContext(ctx); err == nil {
		tid = string(id)
	}
	now := time.Now().Truncate(time.Millisecond)
	n := 0
	newLogin := func(t *testing.T, ttl time.Duration) oidc.CLILogin {
		t.Helper()
		n++
		l := oidc.CLILogin{DeviceCodeHash: oidc.Hash(fmt.Sprintf("device-%s-%d", t.Name(), n)), UserCodeHash: oidc.Hash(fmt.Sprintf("user-%s-%d", t.Name(), n)),
			ClientName: "laptop", IP: "192.0.2.1", UserAgent: "procy-cli/1", CreatedAt: now, ExpiresAt: now.Add(ttl), Interval: 1}
		require.NoError(t, s.SaveCLILogin(ctx, l))
		return l
	}

	t.Run("approve, poll, use once", func(t *testing.T) {
		l := newLogin(t, oidc.CLILoginTTL)
		got, err := s.CLILoginByUserCode(ctx, l.UserCodeHash)
		require.NoError(t, err)
		assert.Equal(t, l.DeviceCodeHash, got.DeviceCodeHash)
		assert.Equal(t, "laptop", got.ClientName)
		assert.Equal(t, "192.0.2.1", got.IP)
		assert.Equal(t, "procy-cli/1", got.UserAgent)
		assert.Equal(t, 1, got.Interval)
		assert.True(t, got.ExpiresAt.Equal(l.ExpiresAt), got.ExpiresAt)
		assert.Equal(t, oidc.CLIStatePending, got.State(now))
		assert.Nil(t, got.LastPollAt)

		// polled before the approval: pending, and the poll is recorded
		p, tooSoon, err := s.PollCLILogin(ctx, l.DeviceCodeHash)
		require.NoError(t, err)
		assert.False(t, tooSoon, "the first poll")
		assert.Nil(t, p.LastPollAt, "the record as it was before this poll")
		assert.Empty(t, p.ApprovedBy)
		assert.ErrorIs(t, s.UseCLILogin(ctx, l.DeviceCodeHash, now), oidc.ErrExpired, "not approved")
		p, tooSoon, err = s.PollCLILogin(ctx, l.DeviceCodeHash)
		require.NoError(t, err)
		assert.True(t, tooSoon, "polled again at once")
		require.NotNil(t, p.LastPollAt)
		first := *p.LastPollAt
		p, tooSoon, err = s.PollCLILogin(ctx, l.DeviceCodeHash)
		require.NoError(t, err)
		assert.True(t, tooSoon)
		assert.True(t, p.LastPollAt.Equal(first), "a poll too soon writes nothing")
		time.Sleep(time.Second)
		p, tooSoon, err = s.PollCLILogin(ctx, l.DeviceCodeHash)
		require.NoError(t, err)
		assert.False(t, tooSoon, "after the interval")
		assert.True(t, p.LastPollAt.Equal(first))

		require.NoError(t, s.DecideCLILogin(ctx, l.UserCodeHash, oidc.CLIDecision{ApprovedBy: "ann@example.com", TenantID: tid, AuthMethod: "oidc",
			AuthProvider: "microsoft", SessionID: 1 << 48, SignedInAt: now.UnixMilli()}, now))
		assert.ErrorIs(t, s.DecideCLILogin(ctx, l.UserCodeHash, oidc.CLIDecision{Denied: true}, now), oidc.ErrDecided)
		got, err = s.CLILoginByUserCode(ctx, l.UserCodeHash)
		require.NoError(t, err)
		assert.Equal(t, oidc.CLIStateApproved, got.State(now))
		assert.Equal(t, "ann@example.com", got.ApprovedBy)
		assert.Equal(t, tid, got.TenantID)
		assert.Equal(t, "oidc", got.AuthMethod)
		assert.Equal(t, "microsoft", got.AuthProvider)

		time.Sleep(time.Second)
		p, _, err = s.PollCLILogin(ctx, l.DeviceCodeHash)
		require.NoError(t, err)
		assert.Equal(t, "ann@example.com", p.ApprovedBy)
		assert.EqualValues(t, 1<<48, p.SessionID)
		assert.Equal(t, now.UnixMilli(), p.SignedInAt)
		require.NoError(t, s.UseCLILogin(ctx, l.DeviceCodeHash, now))
		assert.ErrorIs(t, s.UseCLILogin(ctx, l.DeviceCodeHash, now), oidc.ErrExpired, "used once")
		p, _, err = s.PollCLILogin(ctx, l.DeviceCodeHash)
		require.NoError(t, err)
		assert.True(t, p.Used)
	})

	t.Run("denied", func(t *testing.T) {
		l := newLogin(t, oidc.CLILoginTTL)
		require.NoError(t, s.DecideCLILogin(ctx, l.UserCodeHash, oidc.CLIDecision{Denied: true}, now))
		assert.ErrorIs(t, s.DecideCLILogin(ctx, l.UserCodeHash, oidc.CLIDecision{ApprovedBy: "ann@example.com", TenantID: tid}, now), oidc.ErrDecided)
		got, err := s.CLILoginByUserCode(ctx, l.UserCodeHash)
		require.NoError(t, err)
		assert.Equal(t, oidc.CLIStateDenied, got.State(now))
		assert.Empty(t, got.TenantID)
		assert.ErrorIs(t, s.UseCLILogin(ctx, l.DeviceCodeHash, now), oidc.ErrExpired)
	})

	t.Run("expired", func(t *testing.T) {
		l := newLogin(t, time.Minute)
		later := now.Add(2 * time.Minute)
		got, err := s.CLILoginByUserCode(ctx, l.UserCodeHash)
		require.NoError(t, err)
		assert.Equal(t, oidc.CLIStateExpired, got.State(later))
		assert.ErrorIs(t, s.DecideCLILogin(ctx, l.UserCodeHash, oidc.CLIDecision{ApprovedBy: "ann@example.com", TenantID: tid}, later), oidc.ErrExpired)

		// approved in time, fetched too late
		l = newLogin(t, time.Minute)
		require.NoError(t, s.DecideCLILogin(ctx, l.UserCodeHash, oidc.CLIDecision{ApprovedBy: "ann@example.com", TenantID: tid}, now))
		assert.ErrorIs(t, s.UseCLILogin(ctx, l.DeviceCodeHash, later), oidc.ErrExpired)
	})

	t.Run("ended", func(t *testing.T) {
		approve := func(who string) oidc.CLILogin {
			l := newLogin(t, oidc.CLILoginTTL)
			require.NoError(t, s.DecideCLILogin(ctx, l.UserCodeHash, oidc.CLIDecision{ApprovedBy: who, TenantID: tid}, now))
			return l
		}
		ticket := func(who, code string) {
			require.NoError(t, s.SaveTicket(ctx, oidc.Ticket{CodeHash: oidc.Hash(code), Username: who, BindingHash: "b", ExpiresAt: now.Add(time.Minute)}))
		}
		l, other, pending := approve("ann@example.com"), approve("bob@example.com"), newLogin(t, oidc.CLILoginTTL)
		ticket("ann@example.com", "ann's code")
		ticket("bob@example.com", "bob's code")
		require.NoError(t, s.EndSignIns(ctx, "ann@example.com", "another-organization"))
		p, _, err := s.PollCLILogin(ctx, l.DeviceCodeHash)
		require.NoError(t, err)
		assert.False(t, p.Used)
		require.NoError(t, s.EndSignIns(ctx, "ann@example.com", tid))
		assert.ErrorIs(t, s.UseCLILogin(ctx, l.DeviceCodeHash, now), oidc.ErrExpired)
		_, err = s.GetTicket(ctx, oidc.Hash("ann's code"), now)
		require.NoError(t, err)

		l = approve("ann@example.com")
		require.NoError(t, s.EndSignIns(ctx, "ann@example.com", ""))
		assert.ErrorIs(t, s.UseCLILogin(ctx, l.DeviceCodeHash, now), oidc.ErrExpired)
		_, err = s.GetTicket(ctx, oidc.Hash("ann's code"), now)
		assert.ErrorIs(t, err, oidc.ErrExpired)
		_, err = s.GetTicket(ctx, oidc.Hash("bob's code"), now)
		assert.NoError(t, err)
		assert.NoError(t, s.UseCLILogin(ctx, other.DeviceCodeHash, now))
		assert.NoError(t, s.DecideCLILogin(ctx, pending.UserCodeHash, oidc.CLIDecision{ApprovedBy: "ann@example.com", TenantID: tid}, now))
	})

	t.Run("unknown codes", func(t *testing.T) {
		_, err := s.CLILoginByUserCode(ctx, oidc.Hash("never"))
		assert.ErrorIs(t, err, oidc.ErrNotFound)
		_, _, err = s.PollCLILogin(ctx, oidc.Hash("never"))
		assert.ErrorIs(t, err, oidc.ErrNotFound)
		assert.ErrorIs(t, s.DecideCLILogin(ctx, oidc.Hash("never"), oidc.CLIDecision{Denied: true}, now), oidc.ErrNotFound)
		assert.ErrorIs(t, s.UseCLILogin(ctx, oidc.Hash("never"), now), oidc.ErrExpired)
	})

	t.Run("codes are unique", func(t *testing.T) {
		l := newLogin(t, oidc.CLILoginTTL)
		dup := l
		dup.DeviceCodeHash = oidc.Hash("another device code")
		assert.ErrorIs(t, s.SaveCLILogin(ctx, dup), oidc.ErrConflict, "same user code")
		dup = l
		dup.UserCodeHash = oidc.Hash("another user code")
		assert.ErrorIs(t, s.SaveCLILogin(ctx, dup), oidc.ErrConflict, "same device code")
	})

	t.Run("long expired ones are deleted on save", func(t *testing.T) {
		old := oidc.CLILogin{DeviceCodeHash: oidc.Hash("old-device"), UserCodeHash: oidc.Hash("old-user"), CreatedAt: now.Add(-3 * time.Hour),
			ExpiresAt: now.Add(-2 * time.Hour), Interval: 5}
		require.NoError(t, s.SaveCLILogin(ctx, old))
		recent := newLogin(t, -time.Minute)
		newLogin(t, oidc.CLILoginTTL)
		_, err := s.CLILoginByUserCode(ctx, old.UserCodeHash)
		assert.ErrorIs(t, err, oidc.ErrNotFound)
		_, err = s.CLILoginByUserCode(ctx, recent.UserCodeHash)
		assert.NoError(t, err, "expired within the grace period: kept, so a late poll learns it expired")
	})
}

// providersContract: identities of several providers, Microsoft's per-tenant issuers in one group.
func providersContract(ctx context.Context, t *testing.T, s oidc.Store, addAccount func(t *testing.T, username string)) {
	addAccount(t, "erin@example.com")
	addAccount(t, "frank@example.com")
	google := "https://accounts.google.example"
	msGroup := "https://login.microsoft.example/organizations/v2.0"
	tenantA := "https://login.microsoft.example/11111111-2222-3333-4444-555555555555/v2.0"
	tenantB := "https://login.microsoft.example/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee/v2.0"
	ms := func(issuer, oid, email string) oidc.Identity {
		return oidc.Identity{Issuer: issuer, Subject: oid, Email: email, EmailVerified: true, Linkable: true, Group: msGroup, Provider: "microsoft"}
	}

	// one account, two providers
	u, err := s.Resolve(ctx, oidc.Identity{Issuer: google, Subject: "g-erin", Email: "erin@example.com", EmailVerified: true, Linkable: true, Group: google})
	require.NoError(t, err)
	assert.Equal(t, "erin@example.com", u)
	u, err = s.Resolve(ctx, ms(tenantA, "oid-erin", "Erin@example.com"))
	require.NoError(t, err)
	assert.Equal(t, "erin@example.com", u)
	ids, err := s.Identities(ctx, "erin@example.com")
	require.NoError(t, err)
	require.Len(t, ids, 2)
	groups := []string{ids[0].Group, ids[1].Group}
	assert.ElementsMatch(t, []string{google, msGroup}, groups)
	linked, err := s.Linked(ctx, []string{"erin@example.com", "frank@example.com"})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"erin@example.com": {google, msGroup}}, linked, "each group once")

	// the same email in another tenant: Microsoft's group allows one identity, whatever the tenant
	_, err = s.Resolve(ctx, ms(tenantB, "oid-erin-elsewhere", "erin@example.com"))
	assert.ErrorIs(t, err, oidc.ErrMismatch)
	// the pinned tenant still signs in, with a changed email too
	u, err = s.Resolve(ctx, ms(tenantA, "oid-erin", "erin.renamed@example.com"))
	require.NoError(t, err)
	assert.Equal(t, "erin@example.com", u)
	// the same object id in another tenant is another person
	_, err = s.Resolve(ctx, ms(tenantB, "oid-erin", "frank@example.com"))
	require.NoError(t, err, "frank's first sign-in")

	// unlinking Microsoft keeps Google
	require.NoError(t, s.Unlink(ctx, "erin@example.com", msGroup))
	ids, err = s.Identities(ctx, "erin@example.com")
	require.NoError(t, err)
	require.Len(t, ids, 1)
	assert.Equal(t, google, ids[0].Group)
	assert.Equal(t, "erin@example.com", ids[0].Email)
	assert.False(t, ids[0].LinkedAt.IsZero())
	// and the account may be linked to the other tenant now (an administrator moved it)
	u, err = s.Resolve(ctx, ms(tenantB, "oid-erin-elsewhere", "erin@example.com"))
	require.NoError(t, err)
	assert.Equal(t, "erin@example.com", u)

	// another identity of the same issuer can't link the account either
	_, err = s.Resolve(ctx, oidc.Identity{Issuer: google, Subject: "g-impostor", Email: "erin@example.com", EmailVerified: true, Linkable: true})
	assert.ErrorIs(t, err, oidc.ErrMismatch)

	ids, err = s.Identities(ctx, "nobody@example.com")
	require.NoError(t, err)
	assert.Empty(t, ids)
}
