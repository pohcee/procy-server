package oidcfake

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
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

		_, err := resolve(ctx, s, oidc.Identity{Issuer: iss, Subject: "x", Email: "nobody@example.com", EmailVerified: true, Linkable: true})
		assert.ErrorIs(t, err, oidc.ErrUnknownAccount, "no account is created")

		linked, err := s.Linked(ctx, []string{"carol@example.com", "dave@example.com"})
		require.NoError(t, err)
		assert.Empty(t, linked)

		// first sign-in: matched by email ignoring case, and pinned
		u, err := resolve(ctx, s, oidc.Identity{Issuer: iss, Subject: "sub-carol", Email: "Carol@Example.COM", EmailVerified: true, Linkable: true})
		require.NoError(t, err)
		assert.Equal(t, "carol@example.com", u)
		linked, err = s.Linked(ctx, []string{"carol@example.com", "dave@example.com"})
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"carol@example.com": {iss}}, linked, "no group: the issuer is the group")

		// the same Google account after its email changed: still carol
		u, err = resolve(ctx, s, oidc.Identity{Issuer: iss, Subject: "sub-carol", Email: "carol.new@example.com", EmailVerified: true, Linkable: true})
		require.NoError(t, err)
		assert.Equal(t, "carol@example.com", u)

		// another Google account with carol's address can't take her over
		_, err = resolve(ctx, s, oidc.Identity{Issuer: iss, Subject: "sub-impostor", Email: "carol@example.com", EmailVerified: true, Linkable: true})
		assert.ErrorIs(t, err, oidc.ErrMismatch)

		// an identity whose email the provider doesn't vouch for is not pinned, but a pinned one still signs in
		_, err = resolve(ctx, s, oidc.Identity{Issuer: iss, Subject: "sub-dave", Email: "dave@example.com", EmailVerified: true})
		assert.ErrorIs(t, err, oidc.ErrNotLinkable)
		u, err = resolve(ctx, s, oidc.Identity{Issuer: iss, Subject: "sub-carol", Email: "carol@example.com", EmailVerified: true})
		require.NoError(t, err)
		assert.Equal(t, "carol@example.com", u)

		// unlinking lets the next sign-in pin again
		require.NoError(t, s.Unlink(ctx, "carol@example.com", ""))
		u, err = resolve(ctx, s, oidc.Identity{Issuer: iss, Subject: "sub-carol-2", Email: "carol@example.com", EmailVerified: true, Linkable: true})
		require.NoError(t, err)
		assert.Equal(t, "carol@example.com", u)

		// a pinned subject can't be pinned to a second account
		u, err = resolve(ctx, s, oidc.Identity{Issuer: iss, Subject: "sub-carol-2", Email: "dave@example.com", EmailVerified: true, Linkable: true})
		require.NoError(t, err)
		assert.Equal(t, "carol@example.com", u, "the pinned subject names carol, not dave")
	})

	t.Run("several providers", func(t *testing.T) { providersContract(ctx, t, s, addAccount) })
	t.Run("confirmations", func(t *testing.T) { confirmationsContract(ctx, t, s) })
	t.Run("connections", func(t *testing.T) { connectTicketsContract(ctx, t, s) })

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

// providersContract: identities of several providers, Microsoft's per-tenant issuers in one group, and the rule
// that an email links an account only while it has no identity of another provider.
func providersContract(ctx context.Context, t *testing.T, s oidc.Store, addAccount func(t *testing.T, username string)) {
	addAccount(t, "erin@example.com")
	addAccount(t, "frank@example.com")
	addAccount(t, "george@example.com")
	addAccount(t, "kelvin@example.com")
	google := "https://accounts.google.example"
	msGroup := "microsoft"
	tenantA := "https://login.microsoft.example/11111111-2222-3333-4444-555555555555/v2.0"
	tenantB := "https://login.microsoft.example/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee/v2.0"
	ms := func(issuer, oid, email string) oidc.Identity {
		return oidc.Identity{Issuer: issuer, Subject: oid, Email: email, EmailVerified: true, Linkable: true, Group: msGroup, Provider: "microsoft"}
	}
	gg := func(sub, email string) oidc.Identity {
		return oidc.Identity{Issuer: google, Subject: sub, Email: email, EmailVerified: true, Linkable: true, Group: google}
	}
	groups := []string{google, msGroup}

	// erin signs in with Google: linked by email
	r, err := s.Resolve(ctx, gg("g-erin", "erin@example.com"), true, groups)
	require.NoError(t, err)
	assert.Equal(t, oidc.Resolution{Username: "erin@example.com", Linked: true}, r)

	// a second provider is never linked by email: erin connects it from a session
	r, err = s.Resolve(ctx, ms(tenantA, "oid-erin", "Erin@example.com"), true, groups)
	assert.ErrorIs(t, err, oidc.ErrOtherProvider)
	assert.Equal(t, "erin@example.com", r.Username, "named for the refusal")
	ids, err := s.Identities(ctx, "erin@example.com")
	require.NoError(t, err)
	assert.Len(t, ids, 1, "nothing pinned")
	require.NoError(t, s.Link(ctx, "erin@example.com", ms(tenantA, "oid-erin", "erin.other@example.org")), "the emails need not match")
	require.NoError(t, s.Link(ctx, "erin@example.com", ms(tenantA, "oid-erin", "erin.other@example.org")), "again: no error")
	ids, err = s.Identities(ctx, "erin@example.com")
	require.NoError(t, err)
	require.Len(t, ids, 2)
	assert.ElementsMatch(t, []string{google, msGroup}, []string{ids[0].Group, ids[1].Group})
	linked, err := s.Linked(ctx, []string{"erin@example.com", "frank@example.com"})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{google, msGroup}, linked["erin@example.com"], "each group once")
	assert.Empty(t, linked["frank@example.com"])
	r, err = s.Resolve(ctx, ms(tenantA, "oid-erin", "erin.renamed@example.com"), true, groups)
	require.NoError(t, err)
	assert.Equal(t, oidc.Resolution{Username: "erin@example.com", Pinned: true}, r, "the pinned identity, whatever its email now")

	// one identity per group: another tenant's account with erin's email, by email or by a connection
	_, err = s.Resolve(ctx, ms(tenantB, "oid-erin-elsewhere", "erin@example.com"), true, groups)
	assert.ErrorIs(t, err, oidc.ErrMismatch)
	assert.ErrorIs(t, s.Link(ctx, "erin@example.com", ms(tenantB, "oid-erin-elsewhere", "erin@example.com")), oidc.ErrMismatch)
	// an identity pinned to erin can't be connected to frank
	assert.ErrorIs(t, s.Link(ctx, "frank@example.com", ms(tenantA, "oid-erin", "frank@example.com")), oidc.ErrMismatch)
	// the same object id in another tenant is another person
	r, err = s.Resolve(ctx, ms(tenantB, "oid-erin", "frank@example.com"), true, groups)
	require.NoError(t, err, "frank's first sign-in")
	assert.Equal(t, "frank@example.com", r.Username)

	// without pin nothing is pinned, so a sign-in refused afterwards leaves no link
	r, err = s.Resolve(ctx, ms(tenantA, "oid-george", "george@example.com"), false, groups)
	require.NoError(t, err)
	assert.Equal(t, oidc.Resolution{Username: "george@example.com"}, r)
	ids, err = s.Identities(ctx, "george@example.com")
	require.NoError(t, err)
	assert.Empty(t, ids)
	r, err = s.Resolve(ctx, ms(tenantA, "oid-george", "george@example.com"), true, groups)
	require.NoError(t, err)
	assert.True(t, r.Linked)

	// unlinking Microsoft keeps Google; the email still can't link Microsoft while Google is there
	require.NoError(t, s.Unlink(ctx, "erin@example.com", msGroup))
	ids, err = s.Identities(ctx, "erin@example.com")
	require.NoError(t, err)
	require.Len(t, ids, 1)
	assert.Equal(t, google, ids[0].Group)
	assert.Equal(t, "erin@example.com", ids[0].Email)
	assert.False(t, ids[0].LinkedAt.IsZero())
	_, err = s.Resolve(ctx, ms(tenantB, "oid-erin-elsewhere", "erin@example.com"), true, groups)
	assert.ErrorIs(t, err, oidc.ErrOtherProvider)
	// another identity of the issuer erin uses can't link the account either
	_, err = s.Resolve(ctx, gg("g-impostor", "erin@example.com"), true, groups)
	assert.ErrorIs(t, err, oidc.ErrMismatch)
	// with no identity left, the email links again
	require.NoError(t, s.Unlink(ctx, "erin@example.com", ""))
	r, err = s.Resolve(ctx, ms(tenantB, "oid-erin-elsewhere", "erin@example.com"), true, groups)
	require.NoError(t, err)
	assert.True(t, r.Linked)

	// frank has Microsoft: Google can't take his account by email
	r, err = s.Resolve(ctx, gg("g-frank", "frank@example.com"), true, groups)
	assert.ErrorIs(t, err, oidc.ErrOtherProvider)
	assert.Equal(t, "frank@example.com", r.Username)

	// emails compare in ASCII lower case; look-alike letters match nothing
	_, err = s.Resolve(ctx, gg("g-kelvin", "\u212Aelvin@example.com"), true, groups)
	assert.ErrorIs(t, err, oidc.ErrUnknownAccount, "the Kelvin sign is not K")
	r, err = s.Resolve(ctx, gg("g-kelvin", "KELVIN@Example.COM"), true, groups)
	require.NoError(t, err)
	assert.Equal(t, "kelvin@example.com", r.Username)

	// not linkable: only a pinned identity signs in
	_, err = s.Resolve(ctx, oidc.Identity{Issuer: google, Subject: "g-unvouched", Email: "george@example.com", Group: google}, true, groups)
	assert.ErrorIs(t, err, oidc.ErrNotLinkable)

	ids, err = s.Identities(ctx, "nobody@example.com")
	require.NoError(t, err)
	assert.Empty(t, ids)

	// pins of a provider no longer configured don't count as "another provider", but the address must be confirmed
	// by an emailed code before the email links the account
	addAccount(t, "hana@example.com")
	oldProvider := oidc.Identity{Issuer: "https://old-idp.example", Subject: "h-1", Email: "hana@example.com", EmailVerified: true, Linkable: true,
		Group: "https://old-idp.example"}
	_, err = s.Resolve(ctx, oldProvider, true, []string{"https://old-idp.example"})
	require.NoError(t, err)
	newProvider := oidc.Identity{Issuer: "https://new-idp.example", Subject: "h-2", Email: "hana@example.com", EmailVerified: true, Linkable: true,
		Group: "https://new-idp.example"}
	_, err = s.Resolve(ctx, newProvider, true, []string{"https://old-idp.example", "https://new-idp.example"})
	assert.ErrorIs(t, err, oidc.ErrOtherProvider, "both configured: connect from the profile")
	r, err = s.Resolve(ctx, newProvider, true, []string{"https://new-idp.example"})
	assert.ErrorIs(t, err, oidc.ErrConfirmFirst, "the old provider was replaced: the address is confirmed first")
	assert.Equal(t, "hana@example.com", r.Username)
	ids, err = s.Identities(ctx, "hana@example.com")
	require.NoError(t, err)
	assert.Len(t, ids, 1, "nothing pinned")
	confirmed := newProvider
	confirmed.Confirmed = true
	r, err = s.Resolve(ctx, confirmed, false, []string{"https://new-idp.example"})
	require.NoError(t, err)
	assert.Equal(t, oidc.Resolution{Username: "hana@example.com"}, r)
	r, err = s.Resolve(ctx, confirmed, true, []string{"https://new-idp.example"})
	require.NoError(t, err)
	assert.Equal(t, oidc.Resolution{Username: "hana@example.com", Linked: true}, r)
	r, err = s.Resolve(ctx, newProvider, true, []string{"https://new-idp.example"})
	require.NoError(t, err)
	assert.True(t, r.Pinned, "pinned now: no code next time")
}

// confirmationsContract: codes confirming an address the provider didn't vouch for.
func confirmationsContract(ctx context.Context, t *testing.T, s oidc.Store) {
	now := time.Now()
	limits := oidc.ConfirmationLimits{Since: now.Add(-time.Minute), Email: 2, Identity: 3, IP: 3}
	conf := func(token, code, binding, email, subject, ip string) oidc.Confirmation {
		c := oidc.Confirmation{TokenHash: oidc.Hash(token), BindingHash: oidc.Hash(binding), Provider: "microsoft",
			Issuer: "https://iss.example", Subject: subject, Email: email, Group: "microsoft", TenantID: "t", ReturnTo: "/x", IP: ip,
			Account: "acct-" + subject, DisplayName: "Name " + subject, CreatedAt: now, ExpiresAt: now.Add(oidc.ConfirmationTTL)}
		if code != "" {
			c.CodeHash = oidc.ConfirmationCode(token, code)
		}
		return c
	}
	unlimited := oidc.ConfirmationLimits{Since: now.Add(-time.Minute), Email: 1000, Identity: 1000, IP: 1000}
	save := func(token, code, binding, email, subject, ip string) {
		t.Helper()
		require.NoError(t, s.ReserveConfirmation(ctx, conf(token, code, binding, email, subject, ip), unlimited))
	}
	save("tok-1", "123456", "browser-1", "ann@example.com", "oid-ann", "192.0.2.1")
	save("tok-2", "654321", "browser-2", "ann@example.com", "oid-other", "192.0.2.1")
	save("tok-3", "111111", "browser-3", "bob@example.com", "oid-ann", "192.0.2.2")
	// the limits: per address, per identity, per client address
	assert.ErrorIs(t, s.ReserveConfirmation(ctx, conf("tok-x1", "1", "b", "ann@example.com", "oid-new", "192.0.2.9"), limits), oidc.ErrLimited,
		"two for ann already")
	assert.ErrorIs(t, s.ReserveConfirmation(ctx, conf("tok-x2", "1", "b", "x@example.com", "oid-ann", "192.0.2.9"), oidc.ConfirmationLimits{
		Since: limits.Since, Email: 9, Identity: 2, IP: 9}), oidc.ErrLimited, "two for the identity")
	assert.ErrorIs(t, s.ReserveConfirmation(ctx, conf("tok-x3", "1", "b", "y@example.com", "oid-y", "192.0.2.1"), oidc.ConfirmationLimits{
		Since: limits.Since, Email: 9, Identity: 9, IP: 2}), oidc.ErrLimited, "two from the client address")
	require.NoError(t, s.ReserveConfirmation(ctx, conf("tok-x4", "1", "b", "ann@example.com", "oid-z", "192.0.2.9"), oidc.ConfirmationLimits{
		Since: now.Add(time.Minute), Email: 2, Identity: 2, IP: 2}), "outside the window")
	_, err := s.GetConfirmation(ctx, oidc.Hash("tok-x1"), oidc.Hash("b"), now)
	assert.ErrorIs(t, err, oidc.ErrNotFound, "a refused one isn't stored")

	// in parallel too: never more than the limit (a count and its insert are one step)
	var wg sync.WaitGroup
	var stored atomic.Int32
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c := conf(fmt.Sprintf("tok-p%d", i), "1", "b", "par@example.com", fmt.Sprintf("oid-p%d", i), fmt.Sprintf("198.51.100.%d", i))
			err := s.ReserveConfirmation(ctx, c, oidc.ConfirmationLimits{Since: limits.Since, Email: 5, Identity: 5, IP: 5})
			if err == nil {
				stored.Add(1)
			} else {
				assert.ErrorIs(t, err, oidc.ErrLimited)
			}
		}(i)
	}
	wg.Wait()
	assert.EqualValues(t, 5, stored.Load(), "12 at once, 5 stored")

	// what the code page shows comes from here
	shown, err := s.GetConfirmation(ctx, oidc.Hash("tok-1"), oidc.Hash("browser-1"), now)
	require.NoError(t, err)
	assert.Equal(t, "acct-oid-ann", shown.Account)
	assert.Equal(t, "Name oid-ann", shown.DisplayName)
	assert.Equal(t, "t", shown.TenantID)
	assert.Equal(t, "ann@example.com", shown.Email)
	_, err = s.GetConfirmation(ctx, oidc.Hash("tok-1"), oidc.Hash("browser-2"), now)
	assert.ErrorIs(t, err, oidc.ErrOtherBrowser, "another browser")
	_, err = s.GetConfirmation(ctx, oidc.Hash("tok-1"), oidc.Hash("browser-1"), now.Add(oidc.ConfirmationTTL+time.Second))
	assert.ErrorIs(t, err, oidc.ErrNotFound, "expired")

	try := func(token, binding, code string) (*oidc.Confirmation, int, error) {
		return s.TryConfirmation(ctx, oidc.Hash(token), oidc.Hash(binding), oidc.ConfirmationCode(token, code), now)
	}
	// another browser: refused (not a guess), and no attempt counted
	_, _, err = try("tok-1", "browser-2", "123456")
	assert.ErrorIs(t, err, oidc.ErrOtherBrowser)
	_, _, err = try("tok-never", "browser-1", "123456")
	assert.ErrorIs(t, err, oidc.ErrNotFound)
	_, left, err := try("tok-1", "browser-1", "000000")
	assert.ErrorIs(t, err, oidc.ErrWrongCode)
	assert.Equal(t, oidc.ConfirmationAttempts-1, left)
	got, _, err := try("tok-1", "browser-1", "123456")
	require.NoError(t, err)
	assert.Equal(t, "oid-ann", got.Subject)
	assert.Equal(t, "ann@example.com", got.Email)
	assert.Equal(t, "/x", got.ReturnTo)
	id := got.Identity()
	assert.True(t, id.Linkable)
	assert.Equal(t, "microsoft", id.Group)
	_, _, err = try("tok-1", "browser-1", "123456")
	assert.ErrorIs(t, err, oidc.ErrExpired, "used once")

	// few attempts
	for i := 1; i < oidc.ConfirmationAttempts; i++ {
		_, left, err := try("tok-2", "browser-2", "000000")
		assert.ErrorIs(t, err, oidc.ErrWrongCode)
		assert.Equal(t, oidc.ConfirmationAttempts-i, left)
	}
	_, _, err = try("tok-2", "browser-2", "000000")
	assert.ErrorIs(t, err, oidc.ErrExpired, "the last attempt ends it")
	_, _, err = try("tok-2", "browser-2", "654321")
	assert.ErrorIs(t, err, oidc.ErrExpired, "even with the right code")

	_, _, err = s.TryConfirmation(ctx, oidc.Hash("tok-3"), oidc.Hash("browser-3"), oidc.ConfirmationCode("tok-3", "111111"),
		now.Add(oidc.ConfirmationTTL+time.Second))
	assert.ErrorIs(t, err, oidc.ErrExpired)
	_, _, err = try("nope", "browser-1", "123456")
	assert.ErrorIs(t, err, oidc.ErrNotFound)
	// a code is no code of another confirmation
	save("tok-4", "222222", "browser-4", "cy@example.com", "oid-cy", "192.0.2.3")
	_, _, err = try("tok-4", "browser-4", "111111")
	assert.ErrorIs(t, err, oidc.ErrWrongCode)

	// no email from the provider: the person types one, once; before that no code is right and none is counted
	save("tok-5", "", "browser-5", "", "oid-dee", "192.0.2.4")
	_, _, err = try("tok-5", "browser-5", "")
	assert.ErrorIs(t, err, oidc.ErrNotFound, "no code yet")
	setEmail := func(token, binding, email, code string, at time.Time) (*oidc.Confirmation, error) {
		return s.SetConfirmationEmail(ctx, oidc.Hash(token), oidc.Hash(binding), email, oidc.ConfirmationCode(token, code), "192.0.2.4", at, unlimited)
	}
	save("tok-6", "", "browser-6", "", "oid-late", "192.0.2.4")
	_, err = setEmail("tok-6", "browser-6", "late@example.com", "555555", now.Add(oidc.ConfirmationTTL+time.Second))
	assert.ErrorIs(t, err, oidc.ErrNotFound, "expired")
	_, err = setEmail("tok-5", "browser-1", "dee@example.com", "333333", now)
	assert.ErrorIs(t, err, oidc.ErrOtherBrowser, "another browser")
	set, err := setEmail("tok-5", "browser-5", "dee@example.com", "333333", now)
	require.NoError(t, err)
	assert.Equal(t, "dee@example.com", set.Email)
	assert.Equal(t, "oid-dee", set.Subject)
	assert.Equal(t, "microsoft", set.Provider)
	_, err = setEmail("tok-5", "browser-5", "eve@example.com", "444444", now)
	assert.ErrorIs(t, err, oidc.ErrNotFound, "once")
	_, err = setEmail("tok-4", "browser-4", "eve@example.com", "444444", now)
	assert.ErrorIs(t, err, oidc.ErrNotFound, "never over the provider's email")
	// the typed address counts for its limit, and the identity and client address count too
	save("tok-7", "", "browser-7", "", "oid-fay", "192.0.2.5")
	_, err = s.SetConfirmationEmail(ctx, oidc.Hash("tok-7"), oidc.Hash("browser-7"), "dee@example.com", oidc.ConfirmationCode("tok-7", "1"),
		"192.0.2.5", now, oidc.ConfirmationLimits{Since: limits.Since, Email: 1, Identity: 9, IP: 9})
	assert.ErrorIs(t, err, oidc.ErrLimited, "dee had one already")
	save("tok-8", "", "browser-8", "", "oid-fay", "192.0.2.6")
	_, err = s.SetConfirmationEmail(ctx, oidc.Hash("tok-8"), oidc.Hash("browser-8"), "gil@example.com", oidc.ConfirmationCode("tok-8", "1"),
		"192.0.2.6", now, oidc.ConfirmationLimits{Since: limits.Since, Email: 9, Identity: 1, IP: 9})
	assert.ErrorIs(t, err, oidc.ErrLimited, "the identity has another confirmation (tok-7)")
	_, err = s.SetConfirmationEmail(ctx, oidc.Hash("tok-8"), oidc.Hash("browser-8"), "gil@example.com", oidc.ConfirmationCode("tok-8", "1"),
		"192.0.2.5", now, oidc.ConfirmationLimits{Since: limits.Since, Email: 9, Identity: 9, IP: 1})
	assert.ErrorIs(t, err, oidc.ErrLimited, "the typing browser's address had one (tok-7)")
	_, err = s.SetConfirmationEmail(ctx, oidc.Hash("tok-8"), oidc.Hash("browser-8"), "gil@example.com", oidc.ConfirmationCode("tok-8", "1"),
		"192.0.2.6", now, oidc.ConfirmationLimits{Since: limits.Since, Email: 1, Identity: 2, IP: 1})
	require.NoError(t, err, "its own confirmation doesn't count against it")
	got, _, err = try("tok-5", "browser-5", "333333")
	require.NoError(t, err)
	assert.Equal(t, "dee@example.com", got.Email)
}

// connectTicketsContract: the tickets and pending sign-ins of a connection keep what it needs.
func connectTicketsContract(ctx context.Context, t *testing.T, s oidc.Store) {
	now := time.Now()
	tk := oidc.Ticket{CodeHash: oidc.Hash("connect-1"), Username: "ann@example.com", BindingHash: "b", ExpiresAt: now.Add(oidc.ConnectTTL),
		Provider: "microsoft", Purpose: oidc.PurposeConnect, SessionID: 42, ReturnTo: "/profile", IDIssuer: "https://iss.example",
		IDSubject: "oid", IDEmail: "a@b.example", IDGroup: "microsoft", IDTenant: "t", IDAccount: "ann@tenant.example", IDName: "Ann"}
	require.NoError(t, s.SaveTicket(ctx, tk))
	got, err := s.GetTicket(ctx, tk.CodeHash, now)
	require.NoError(t, err)
	assert.Equal(t, tk.ExpiresAt.Unix(), got.ExpiresAt.Unix())
	got.ExpiresAt = tk.ExpiresAt
	assert.Equal(t, tk, *got)

	l := oidc.Login{StateHash: oidc.Hash("connect-state"), Nonce: "n", Verifier: "v", BindingHash: "b", ExpiresAt: now.Add(time.Minute),
		Provider: "microsoft", ConnectUser: "ann@example.com", ConnectSession: 42}
	require.NoError(t, s.SaveLogin(ctx, l))
	taken, err := s.TakeLogin(ctx, l.StateHash, now)
	require.NoError(t, err)
	assert.Equal(t, "ann@example.com", taken.ConnectUser)
	assert.EqualValues(t, 42, taken.ConnectSession)
}

// resolve is Resolve with pinning, for the cases that only need the login.
func resolve(ctx context.Context, s oidc.Store, id oidc.Identity) (string, error) {
	r, err := s.Resolve(ctx, id, true, nil)
	return r.Username, err
}

// ReleasedPinsContract: pins written by the released version (no issuer group) of an issuer no longer configured
// let the legacy provider link the account by its email, as the released version did (Identity.ReleasedLink); a pin
// of this version, or another provider, doesn't. Google's issuer is one whether or not a pin has "https://". pin
// writes a pinned identity as the released version did (issuer, subject, login; no group).
func ReleasedPinsContract(ctx context.Context, t *testing.T, s oidc.Store, addAccount func(t *testing.T, username string),
	pin func(t *testing.T, issuer, subject, username string)) {
	const google = "https://accounts.google.com"
	groups := []string{google, "https://login.microsoftonline.com"}
	vouched := func(sub, email string) oidc.Identity {
		return oidc.Identity{Issuer: google, Subject: sub, Email: email, EmailVerified: true, Linkable: true, Group: google}
	}

	t.Run("released pins of a replaced issuer", func(t *testing.T) {
		addAccount(t, "rita@example.com")
		pin(t, "https://replaced-idp.example", "r-1", "rita@example.com")
		id := vouched("g-rita", "rita@example.com")
		_, err := s.Resolve(ctx, id, true, groups)
		assert.ErrorIs(t, err, oidc.ErrConfirmFirst, "not the legacy provider: confirmed first")
		id.ReleasedLink = true
		r, err := s.Resolve(ctx, id, false, groups)
		require.NoError(t, err)
		assert.Equal(t, oidc.Resolution{Username: "rita@example.com"}, r)
		r, err = s.Resolve(ctx, id, true, groups)
		require.NoError(t, err)
		assert.Equal(t, oidc.Resolution{Username: "rita@example.com", Linked: true}, r)
	})

	t.Run("a pin of this version never qualifies", func(t *testing.T) {
		addAccount(t, "theo@example.com")
		pin(t, "https://replaced-idp.example", "t-1", "theo@example.com")
		old := oidc.Identity{Issuer: "https://removed-idp.example", Subject: "t-2", Email: "theo@example.com", EmailVerified: true, Linkable: true,
			Group: "https://removed-idp.example", Confirmed: true}
		_, err := s.Resolve(ctx, old, true, []string{"https://removed-idp.example"})
		require.NoError(t, err, "pinned by this version, with its group")
		id := vouched("g-theo", "theo@example.com")
		id.ReleasedLink = true
		_, err = s.Resolve(ctx, id, true, groups)
		assert.ErrorIs(t, err, oidc.ErrConfirmFirst)
	})

	t.Run("Google's issuer with and without https", func(t *testing.T) {
		addAccount(t, "gwen@example.com")
		pin(t, "accounts.google.com", "g-gwen", "gwen@example.com")
		r, err := s.Resolve(ctx, vouched("g-gwen", "gwen@example.com"), true, groups)
		require.NoError(t, err)
		assert.Equal(t, oidc.Resolution{Username: "gwen@example.com", Pinned: true}, r, "the same Google identity")
		_, err = s.Resolve(ctx, vouched("g-other", "gwen@example.com"), true, groups)
		assert.ErrorIs(t, err, oidc.ErrMismatch, "another Google identity of the same account")
		ids, err := s.Identities(ctx, "gwen@example.com")
		require.NoError(t, err)
		require.Len(t, ids, 1)
		assert.Equal(t, google, ids[0].Group)
	})
}
