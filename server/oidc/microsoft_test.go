package oidc_test

import (
	"context"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/oidc/oidcfake"
)

const (
	tenantA = "11111111-2222-3333-4444-555555555555"
	tenantB = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	objAnn  = "0f0f0f0f-0000-1111-2222-333333333333"
)

func microsoftFor(fake *oidcfake.Server, domains ...string) *oidc.Provider {
	return oidc.NewProvider(chconfig.OIDCProvider{ID: "microsoft", Type: chconfig.OIDCTypeMicrosoft, Issuer: fake.Authority(),
		ClientID: fake.ClientID, ClientSecret: fake.ClientSecret, AllowedDomains: domains}, redirect, nil)
}

// signInMicrosoft runs a sign-in of u at the fake Microsoft and returns the identity (or the error) of Exchange.
func signInMicrosoft(t *testing.T, fake *oidcfake.Server, p *oidc.Provider, u oidcfake.User) (*oidc.Identity, error) {
	t.Helper()
	fake.SignInAs(u)
	verifier := oauth2.GenerateVerifier()
	authURL, err := p.AuthURL("s", "n", verifier)
	require.NoError(t, err)
	code, _ := authorize(t, authURL)
	return p.Exchange(context.Background(), code, verifier, "n")
}

func TestMicrosoftExchange(t *testing.T) {
	fake := oidcfake.NewMicrosoft(t, "client-1", "secret-1")
	p := microsoftFor(fake, "example.com")

	verifier := oauth2.GenerateVerifier()
	authURL, err := p.AuthURL("state-1", "nonce-1", verifier)
	require.NoError(t, err)
	u, err := url.Parse(authURL)
	require.NoError(t, err)
	assert.Equal(t, "S256", u.Query().Get("code_challenge_method"))
	assert.Equal(t, "openid email profile", u.Query().Get("scope"))
	assert.Equal(t, "select_account", u.Query().Get("prompt"))
	assert.Equal(t, "example.com", u.Query().Get("domain_hint"))
	assert.Empty(t, u.Query().Get("hd"), "Google's hint only for Google")

	id, err := signInMicrosoft(t, fake, p, oidcfake.User{TenantID: tenantA, ObjectID: objAnn, Email: "Ann@Example.com", EDOV: true,
		Extra: map[string]any{"acct": 0}})
	require.NoError(t, err)
	assert.Equal(t, fake.TenantIssuer(tenantA), id.Issuer)
	assert.Equal(t, objAnn, id.Subject, "the object id, not the pairwise sub")
	assert.Equal(t, tenantA, id.TenantID)
	assert.Equal(t, "Ann@Example.com", id.Email)
	assert.True(t, id.EmailVerified)
	assert.True(t, id.DomainVerified)
	assert.True(t, id.Linkable)
	assert.Equal(t, "microsoft", id.Provider)
	assert.Equal(t, chconfig.MicrosoftGroup, id.Group)
	assert.True(t, p.DomainAllowed(*id))
}

func TestMicrosoftRefusesWrongIssuerOrTenant(t *testing.T) {
	fake := oidcfake.NewMicrosoft(t, "client-1", "secret-1")
	p := microsoftFor(fake)
	ann := oidcfake.User{TenantID: tenantA, ObjectID: objAnn, Email: "ann@example.com", EDOV: true}

	for name, mutate := range map[string]func(u *oidcfake.User){
		"iss of another tenant":     func(u *oidcfake.User) { u.Issuer = fake.TenantIssuer(tenantB) },
		"iss of the template":       func(u *oidcfake.User) { u.Issuer = fake.URL + "/{tenantid}/v2.0" },
		"iss of another host":       func(u *oidcfake.User) { u.Issuer = "https://login.example.com/" + tenantA + "/v2.0" },
		"iss v1":                    func(u *oidcfake.User) { u.Issuer = fake.URL + "/" + tenantA + "/" },
		"tid not a GUID":            func(u *oidcfake.User) { u.TenantID = "organizations" },
		"tid with a path":           func(u *oidcfake.User) { u.TenantID = tenantA + "/x" },
		"no tid":                    func(u *oidcfake.User) { u.Extra = map[string]any{"tid": nil} },
		"tid and iss of a stranger": func(u *oidcfake.User) { u.Extra = map[string]any{"tid": tenantB} },
		"no oid":                    func(u *oidcfake.User) { u.ObjectID = "" },
		"oid not a GUID":            func(u *oidcfake.User) { u.ObjectID = "ann" },
	} {
		t.Run(name, func(t *testing.T) {
			u := ann
			mutate(&u)
			_, err := signInMicrosoft(t, fake, p, u)
			assert.Error(t, err)
		})
	}

	t.Run("personal account", func(t *testing.T) {
		u := ann
		u.TenantID = oidcfake.PersonalTenant
		_, err := signInMicrosoft(t, fake, p, u)
		assert.ErrorIs(t, err, oidc.ErrPersonalAccount)
	})
	t.Run("upper-case tid", func(t *testing.T) {
		// the issuer is the template with the token's own tid, whatever its case
		u := ann
		u.TenantID = "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"
		id, err := signInMicrosoft(t, fake, p, u)
		require.NoError(t, err)
		assert.Equal(t, fake.TenantIssuer(u.TenantID), id.Issuer)
	})
}

// Microsoft vouches for the email of a member of the token's tenant (acct 0, idp absent or the issuer) with
// xms_edov true. For a guest, xms_edov describes how the guest authenticated, not who owns the address (and the
// tenant's administrator sets a guest's mail): never vouched for. Without acct nobody is known to be a member.
func TestMicrosoftDomainVerified(t *testing.T) {
	fake := oidcfake.NewMicrosoft(t, "client-1", "secret-1")
	p := microsoftFor(fake)
	member := map[string]any{"acct": 0}
	for _, tc := range []struct {
		edov     any
		verified bool
	}{
		{true, true}, {"true", true}, {"True", true}, {"1", true}, {1, true},
		{nil, false}, {false, false}, {"false", false}, {"0", false}, {0, false}, {"yes", false}, {map[string]any{}, false},
	} {
		id, err := signInMicrosoft(t, fake, p, oidcfake.User{TenantID: tenantA, ObjectID: objAnn, Email: "ann@example.com", EDOV: tc.edov, Extra: member})
		require.NoError(t, err, "%v", tc.edov)
		assert.Equal(t, tc.verified, id.DomainVerified, "%#v", tc.edov)
		assert.Equal(t, tc.verified, id.Linkable, "%#v", tc.edov)
		assert.True(t, id.EmailVerified == id.Linkable, "Microsoft vouches for nothing else")
	}
	for what, extra := range map[string]map[string]any{
		"guest":                   {"acct": 1},
		"guest as a string":       {"acct": "1"},
		"no acct":                 {},
		"acct not a number":       {"acct": "member"},
		"idp of another tenant":   {"acct": 0, "idp": fake.TenantIssuer(tenantB)},
		"idp of personal account": {"acct": 0, "idp": "live.com"},
	} {
		id, err := signInMicrosoft(t, fake, p, oidcfake.User{TenantID: tenantA, ObjectID: objGuest, Email: "victim@example.com", EDOV: true, Extra: extra})
		require.NoError(t, err, what)
		assert.False(t, id.Linkable, "%s with xms_edov: not vouched for", what)
		assert.False(t, id.EmailVerified, what)
	}
	u := oidcfake.User{TenantID: tenantA, ObjectID: objAnn, Email: "ann@example.com", EDOV: true, Extra: map[string]any{"acct": 0, "idp": fake.TenantIssuer(tenantA)}}
	id, err := signInMicrosoft(t, fake, p, u)
	require.NoError(t, err)
	assert.True(t, id.Linkable, "idp is the issuer: a member")

	// no email: nothing to link, but a pinned identity may still sign in
	id, err = signInMicrosoft(t, fake, p, oidcfake.User{TenantID: tenantA, ObjectID: objAnn, EDOV: true, Extra: member})
	require.NoError(t, err)
	assert.False(t, id.Linkable)
	assert.Empty(t, id.Email)

	// allowed_domains looks at the email's domain; the address is proven apart
	pd := microsoftFor(fake, "example.com")
	id, err = signInMicrosoft(t, fake, pd, oidcfake.User{TenantID: tenantA, ObjectID: objAnn, Email: "ann@example.com"})
	require.NoError(t, err)
	assert.True(t, pd.DomainAllowed(*id))
	assert.False(t, id.Linkable)
}

func TestMicrosoftDiscoveryMustBeATemplate(t *testing.T) {
	// a provider whose discovery document names a fixed issuer is not configured as microsoft
	fake := oidcfake.New(t, "client-1", "secret-1")
	p := oidc.NewProvider(chconfig.OIDCProvider{ID: "microsoft", Type: chconfig.OIDCTypeMicrosoft, Issuer: fake.URL,
		ClientID: fake.ClientID, ClientSecret: fake.ClientSecret}, redirect, nil)
	_, err := p.AuthURL("s", "n", oauth2.GenerateVerifier())
	assert.Error(t, err)
}

func TestAdminConsentURL(t *testing.T) {
	fake := oidcfake.NewMicrosoft(t, "client-1", "secret-1")
	u, err := url.Parse(microsoftFor(fake).AdminConsentURL("st"))
	require.NoError(t, err)
	assert.Equal(t, fake.URL+"/organizations/v2.0/adminconsent", u.Scheme+"://"+u.Host+u.Path)
	assert.Equal(t, "client-1", u.Query().Get("client_id"))
	assert.Equal(t, redirect, u.Query().Get("redirect_uri"))
	assert.Equal(t, "openid email profile", u.Query().Get("scope"))
	assert.Equal(t, "st", u.Query().Get("state"))
	assert.Empty(t, providerFor(oidcfake.New(t, "c", "s")).AdminConsentURL("st"), "only Microsoft")
}

const objGuest = "0e0e0e0e-0000-1111-2222-444444444444"

func tenantProvider(fake *oidcfake.Server, authority string, domains ...string) *oidc.Provider {
	return oidc.NewProvider(chconfig.OIDCProvider{ID: "microsoft", Type: chconfig.OIDCTypeMicrosoft, Issuer: authority,
		ClientID: fake.ClientID, ClientSecret: fake.ClientSecret, Tenant: tenantA, AllowedDomains: domains}, redirect, nil)
}

// A server of one company (tenant): only that tenant signs in. A member's email is vouched for with xms_edov, or
// when its domain is one of the provider's allowed_domains; a guest's never, nor anyone's whose token doesn't say
// member.
func TestMicrosoftOneTenant(t *testing.T) {
	fake := oidcfake.NewMicrosoft(t, "client-1", "secret-1")
	for name, authority := range map[string]string{"tenant authority": fake.TenantAuthority(tenantA), "organizations authority": fake.Authority()} {
		t.Run(name, func(t *testing.T) {
			p := tenantProvider(fake, authority, "example.com")
			member := oidcfake.User{TenantID: tenantA, ObjectID: objAnn, Email: "ann@example.com", Extra: map[string]any{"acct": 0}}

			id, err := signInMicrosoft(t, fake, p, member)
			require.NoError(t, err)
			assert.True(t, id.Linkable, "a member of the trusted tenant, of an allowed domain")
			assert.Equal(t, fake.TenantIssuer(tenantA), id.Issuer)

			other := member
			other.Email = "ann@other.example"
			id, err = signInMicrosoft(t, fake, p, other)
			require.NoError(t, err)
			assert.False(t, id.Linkable, "a member's address of a domain not listed, without xms_edov")
			other.EDOV = true
			id, err = signInMicrosoft(t, fake, p, other)
			require.NoError(t, err)
			assert.True(t, id.Linkable, "with xms_edov")

			for what, extra := range map[string]map[string]any{
				"guest":                   {"acct": 1},
				"no acct":                 {},
				"idp of another tenant":   {"acct": 0, "idp": fake.TenantIssuer(tenantB)},
				"idp of personal account": {"acct": 0, "idp": "live.com"},
			} {
				u := member
				u.ObjectID = objGuest
				u.Extra = extra
				u.EDOV = true
				guest, err := signInMicrosoft(t, fake, p, u)
				require.NoError(t, err, what)
				assert.False(t, guest.Linkable, "%s, even with xms_edov and an allowed domain", what)
			}

			u := member
			u.TenantID = tenantB
			_, err = signInMicrosoft(t, fake, p, u)
			assert.ErrorIs(t, err, oidc.ErrOtherTenant)
		})
	}
	// without tenant, allowed_domains vouches for nothing: a member needs xms_edov
	id, err := signInMicrosoft(t, fake, microsoftFor(fake, "example.com"), oidcfake.User{TenantID: tenantA, ObjectID: objAnn, Email: "ann@example.com",
		Extra: map[string]any{"acct": 0}})
	require.NoError(t, err)
	assert.False(t, id.Linkable)
}

// The account's sign-in name and name are kept to show which account asks (never to decide anything), cleaned of
// control characters and cut.
func TestMicrosoftAccountShown(t *testing.T) {
	fake := oidcfake.NewMicrosoft(t, "client-1", "secret-1")
	p := microsoftFor(fake)
	id, err := signInMicrosoft(t, fake, p, oidcfake.User{TenantID: tenantA, ObjectID: objAnn, Email: "ann@example.com",
		Extra: map[string]any{"acct": 0, "preferred_username": "ann@contoso.example", "name": "Ann\u202e Lee\n"}})
	require.NoError(t, err)
	assert.Equal(t, "ann@contoso.example", id.Account)
	assert.Equal(t, "Ann Lee", id.DisplayName)

	id, err = signInMicrosoft(t, fake, p, oidcfake.User{TenantID: tenantA, ObjectID: objAnn, Email: "ann@example.com",
		Extra: map[string]any{"acct": 1, "name": string(make([]byte, 500))}})
	require.NoError(t, err)
	assert.Equal(t, "ann@example.com", id.Account, "without preferred_username, the email")
	assert.LessOrEqual(t, len([]rune(id.DisplayName)), 201)
}
