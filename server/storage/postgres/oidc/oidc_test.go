package oidc_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	pgoidc "github.com/pohcee/procy-server/server/storage/postgres/oidc"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	pgusers "github.com/pohcee/procy-server/server/storage/postgres/users"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

const tenantA, tenantB tenant.ID = "a", "b"

func addUser(t *testing.T, d *pgtest.DB, tid tenant.ID, username string) {
	t.Helper()
	err := pgusers.New(d.App).Add(tenant.WithID(context.Background(), tid), &users.User{Username: username, Password: "x", Groups: []string{users.Administrators}})
	require.NoError(t, err)
}

func TestStoreContract(t *testing.T) {
	d := pgtest.New(t, tenantA)
	ctx := tenant.WithID(context.Background(), tenantA)
	oidcfake.StoreContract(ctx, t, pgoidc.New(d.App), func(t *testing.T, u string) { addUser(t, d, tenantA, u) })
}

func TestReleasedPinsContract(t *testing.T) {
	d := pgtest.New(t, tenantA)
	ctx := tenant.WithID(context.Background(), tenantA)
	oidcfake.ReleasedPinsContract(ctx, t, pgoidc.New(d.App), func(t *testing.T, u string) { addUser(t, d, tenantA, u) },
		func(t *testing.T, issuer, subject, username string) {
			// as the released version pinned: no issuer group
			_, err := d.Owner.Exec("INSERT INTO account_identities (issuer, subject, username, email) VALUES ($1, $2, $3, $3)",
				issuer, subject, username)
			require.NoError(t, err)
		})
}

func TestResolveVerifiesEmailAndUnpinsOnRename(t *testing.T) {
	d := pgtest.New(t, tenantA)
	ctx := tenant.WithID(context.Background(), tenantA)
	s := pgoidc.New(d.App)
	addUser(t, d, tenantA, "erin@example.com")

	r, err := s.Resolve(ctx, oidc.Identity{Issuer: "i", Subject: "erin", Email: "ERIN@example.com", EmailVerified: true, Linkable: true}, true, nil)
	require.NoError(t, err)
	assert.Equal(t, "erin@example.com", r.Username)
	var verified bool
	require.NoError(t, d.Owner.Get(&verified, "SELECT email_verified_at IS NOT NULL FROM accounts WHERE username = 'erin@example.com'"))
	assert.True(t, verified, "a Google sign-in proves the mailbox")

	// the application role can't write identities directly
	_, err = d.App.Exec("INSERT INTO account_identities (issuer, subject, username) VALUES ('i', 'other', 'erin@example.com')")
	assert.Error(t, err)

	// renaming the account drops the pin
	require.NoError(t, pgusers.New(d.App).Update(ctx, &users.User{Username: "erin2@example.com"}, "erin@example.com"))
	linked, err := s.Linked(ctx, []string{"erin2@example.com"})
	require.NoError(t, err)
	assert.Empty(t, linked)
}

func TestAmbiguousEmail(t *testing.T) {
	d := pgtest.New(t, tenantA)
	ctx := tenant.WithID(context.Background(), tenantA)
	addUser(t, d, tenantA, "Frank@example.com")
	addUser(t, d, tenantA, "frank@example.com")
	_, err := pgoidc.New(d.App).Resolve(ctx, oidc.Identity{Issuer: "i", Subject: "f", Email: "frank@example.com", EmailVerified: true, Linkable: true}, true, nil)
	assert.ErrorIs(t, err, oidc.ErrAmbiguous)
}

func TestPolicies(t *testing.T) {
	d := pgtest.New(t, tenantA, tenantB)
	ctxA := tenant.WithID(context.Background(), tenantA)
	ctxB := tenant.WithID(context.Background(), tenantB)
	s := pgoidc.New(d.App)
	addUser(t, d, tenantA, "gina@example.com")

	p, err := s.Policy(ctxA, "gina@example.com")
	require.NoError(t, err)
	assert.Equal(t, oidc.Policy{Method: oidc.MethodBoth}, p)

	require.NoError(t, s.SetMethod(ctxA, "gina@example.com", oidc.MethodOIDC))
	assert.ErrorIs(t, s.SetMethod(ctxB, "gina@example.com", oidc.MethodOIDC), oidc.ErrNoSuchUser, "not a member of b")
	require.NoError(t, s.SetRequireOIDC(ctxA, true))
	p, err = s.Policy(ctxA, "gina@example.com")
	require.NoError(t, err)
	assert.Equal(t, oidc.Policy{RequireOIDC: true, Method: oidc.MethodOIDC}, p)
	req, err := s.RequireOIDC(ctxB)
	require.NoError(t, err)
	assert.False(t, req, "b is unchanged")
	methods, err := s.Methods(ctxA)
	require.NoError(t, err)
	assert.Equal(t, map[string]oidc.Method{"gina@example.com": oidc.MethodOIDC}, methods)

	// a transaction of b can't set a's policy
	_, err = d.App.Exec("SELECT set_config('rport.tenant_id', 'b', false); SELECT rport_set_require_oidc('a', false)")
	assert.Error(t, err)
	// the system tenant can't be changed
	err = s.SetRequireOIDC(tenant.WithID(context.Background(), "_system"), false)
	assert.Error(t, err)

	// unlinking needs the login to be a member of the tenant
	assert.ErrorIs(t, s.Unlink(ctxB, "gina@example.com", ""), oidc.ErrNoSuchUser)
	require.NoError(t, s.Unlink(ctxA, "gina@example.com", ""))
}

// Pending confirmations come before any organization, so they aren't tenant data; the device role reaches neither
// them nor the functions that pin identities.
func TestConfirmationsAndLinkAreOutOfDeviceReach(t *testing.T) {
	d := pgtest.New(t, tenantA)
	addUser(t, d, tenantA, "hal@example.com")
	_, err := d.Device.Exec("SELECT count(*) FROM oidc_confirmations")
	assert.Error(t, err)
	_, err = d.Device.Exec("SELECT rport_oidc_link('hal@example.com', 'i', 's', 'e', 'g')")
	assert.Error(t, err)
	_, err = d.Device.Exec("SELECT * FROM rport_oidc_resolve('i', 's', 'hal@example.com', true, 'g', true, NULL, false)")
	assert.Error(t, err)
	// the application role links through the function only
	_, err = d.App.Exec("SELECT count(*) FROM oidc_confirmations")
	assert.NoError(t, err)
	var outcome string
	require.NoError(t, d.App.Get(&outcome, "SELECT rport_oidc_link('hal@example.com', 'i', 's', 'e', 'g')"))
	assert.Equal(t, "linked", outcome)
	require.NoError(t, d.App.Get(&outcome, "SELECT rport_oidc_link('nobody@example.com', 'i', 's2', 'e', 'g2')"))
	assert.Equal(t, "unknown", outcome)
}
