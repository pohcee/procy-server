package chserver

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	"github.com/pohcee/procy-server/share/files"
	"github.com/pohcee/procy-server/share/logger"
)

const (
	contosoTenant  = "11111111-2222-3333-4444-555555555555"
	fabrikamTenant = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	annOID         = "00000000-0000-0000-0000-0000000000a1"
)

// providersFixture is a standalone server (SQLite, one static user) with two providers: a Google-like generic one
// first (Google's own issuer can't be faked) and Microsoft second.
type providersFixture struct {
	base              string
	google, microsoft *oidcfake.Server
	srv               *Server
}

func startProvidersServer(t *testing.T, tenant string) *providersFixture {
	t.Helper()
	google := oidcfake.New(t, "google-client", "google-secret")
	microsoft := oidcfake.NewMicrosoft(t, "ms-client", "ms-secret")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	base := "http://" + l.Addr().String()

	cfg := storageTestConfig(t)
	cfg.API.Auth = oidcTestUser + ":" + oidcTestPassword
	cfg.Logging.LogLevel = logger.LogLevelError
	cfg.API.MaxRequestBytes = 1 << 20
	cfg.API.JWTSecret = "a-jwt-secret-for-the-oidc-tests"
	cfg.OIDC.Enabled = true
	cfg.OIDC.RedirectURL = base + "/api/v1/oidc/callback"
	cfg.OIDC.UIURL = base
	yes, no := true, false
	issuer := microsoft.Authority()
	if tenant != "" {
		issuer = microsoft.TenantAuthority(tenant)
	}
	cfg.OIDC.Providers = []chconfig.OIDCProvider{
		{ID: "google", Type: chconfig.OIDCTypeGeneric, Issuer: google.URL, ClientID: google.ClientID, ClientSecret: google.ClientSecret,
			ButtonLabel: "Sign in with Google", Operators: &yes, Legacy: true},
		{ID: "microsoft", Type: chconfig.OIDCTypeMicrosoft, Issuer: issuer, ClientID: microsoft.ClientID, ClientSecret: microsoft.ClientSecret,
			ButtonLabel: chconfig.DefaultMicrosoftButtonLabel, Operators: &no, Tenant: tenant},
	}
	if tenant != "" {
		// one company's server: its members' addresses of these domains count as vouched for without xms_edov
		cfg.OIDC.Providers[1].AllowedDomains = []string{"example.com"}
	}

	s, err := NewServer(context.Background(), cfg, &ServerOpts{FilesAPI: files.NewFileSystem()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	hs := &httptest.Server{Listener: l, Config: &http.Server{Handler: s.apiListener.router, ReadHeaderTimeout: time.Minute}}
	hs.Start()
	t.Cleanup(hs.Close)
	return &providersFixture{base: base, google: google, microsoft: microsoft, srv: s}
}

// signIn runs a sign-in through provider and returns the fragment the web UI gets and the browser.
func (f *providersFixture) signIn(t *testing.T, provider string) (url.Values, *oidcfake.Browser) {
	t.Helper()
	b := oidcfake.NewBrowser(t)
	return b.SignIn(t, f.base+"/api/v1/oidc/login?provider="+provider), b
}

// session signs in through provider and returns the session token.
func (f *providersFixture) session(t *testing.T, provider string) string {
	t.Helper()
	frag, b := f.signIn(t, provider)
	require.NotEmpty(t, frag.Get("code"), frag)
	assert.Equal(t, provider, frag.Get("provider"))
	code, out := oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/oidc/token", "", map[string]string{"code": frag.Get("code")})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	return dataOf(out)["token"].(string)
}

func (f *providersFixture) me(t *testing.T, token string) map[string]any {
	t.Helper()
	code, out := oidcCall(t, http.MethodGet, f.base+"/api/v1/me", token, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	return dataOf(out)
}

func (f *providersFixture) linked(t *testing.T, token string) []string {
	t.Helper()
	code, out := oidcCall(t, http.MethodGet, f.base+"/api/v1/me/oidc-identities", token, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	var ids []string
	for _, i := range out["data"].([]any) {
		ids = append(ids, i.(map[string]any)["provider"].(string))
	}
	return ids
}

func annAtMicrosoft(tid string) oidcfake.User {
	return oidcfake.User{TenantID: tid, ObjectID: annOID, Email: oidcTestUser, EDOV: true, Extra: map[string]any{"acct": 0}}
}

// One account signs in with Google and with Microsoft; each session knows its provider, the CLI too.
func TestSignInProvidersStandalone(t *testing.T) {
	f := startProvidersServer(t, "")

	code, out := oidcCall(t, http.MethodGet, f.base+"/api/v1/auth/provider", "", nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	info := out["data"].(map[string]any)["oidc"].(map[string]any)
	// the fields earlier UIs read are the first provider's
	assert.Equal(t, "Sign in with Google", info["button_label"])
	assert.Equal(t, "/api/v1/oidc/login", info["login_url"])
	assert.Equal(t, []any{
		map[string]any{"id": "google", "type": "generic", "button_label": "Sign in with Google", "login_url": "/api/v1/oidc/login?provider=google"},
		map[string]any{"id": "microsoft", "type": "microsoft", "button_label": "Sign in with Microsoft", "login_url": "/api/v1/oidc/login?provider=microsoft"},
	}, info["providers"])
	assert.NotContains(t, out["_raw"], "secret")

	// an earlier UI's link (no provider) is the first provider
	f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})
	frag := oidcfake.NewBrowser(t).SignIn(t, f.base+"/api/v1/oidc/login")
	require.NotEmpty(t, frag.Get("code"), frag)
	assert.Equal(t, "google", frag.Get("provider"))

	gs := f.session(t, "google")
	assert.Equal(t, "google", f.me(t, gs)["auth_provider"])

	// ann signs in with Google: Microsoft isn't linked by email, she connects it from her session
	f.microsoft.SignInAs(annAtMicrosoft(contosoTenant))
	frag, _ = f.signIn(t, "microsoft")
	assert.Equal(t, "other_provider", frag.Get("error"), frag)
	code, out = f.connect(t, gs, "microsoft")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	ms := f.session(t, "microsoft")
	me := f.me(t, ms)
	assert.Equal(t, oidcTestUser, me["username"])
	assert.Equal(t, "oidc", me["auth_method"], "the stored method values don't change")
	assert.Equal(t, "microsoft", me["auth_provider"])
	assert.ElementsMatch(t, []string{"google", "microsoft"}, f.linked(t, ms))
	assert.Equal(t, []any{"google", "microsoft"}, me["oidc_providers"])
	assert.Equal(t, "select_account", f.microsoft.LastAuthorize.Get("prompt"))
	assert.Equal(t, "S256", f.microsoft.LastAuthorize.Get("code_challenge_method"))

	// procy login approved by either session signs in through that provider
	for tok, provider := range map[string]string{gs: "google", ms: "microsoft"} {
		st := startCLILogin(t, f.base, "build box")
		code, out = oidcCall(t, http.MethodPost, f.base+"/api/v1/cli-login/"+st.UserCode+"/approve", tok, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		code, ec, data := pollCLI(t, f.base, st.DeviceCode, 0)
		require.Equal(t, http.StatusOK, code, ec)
		assert.Equal(t, provider, f.me(t, data["token"].(string))["auth_provider"])
	}
}

func TestSignInProvidersStandaloneRefusals(t *testing.T) {
	f := startProvidersServer(t, "")
	f.microsoft.SignInAs(annAtMicrosoft(contosoTenant))
	f.session(t, "microsoft")

	t.Run("the same email at another tenant", func(t *testing.T) {
		f.microsoft.SignInAs(oidcfake.User{TenantID: fabrikamTenant, ObjectID: annOID, Email: oidcTestUser, EDOV: true, Extra: map[string]any{"acct": 0}})
		frag, _ := f.signIn(t, "microsoft")
		assert.Equal(t, "account_mismatch", frag.Get("error"), "the same oid in another tenant is another person")
		assert.Equal(t, "microsoft", frag.Get("provider"))
	})
	t.Run("a domain the tenant didn't verify, without a mailer", func(t *testing.T) {
		u := annAtMicrosoft(fabrikamTenant)
		u.ObjectID, u.EDOV, u.Email = "00000000-0000-0000-0000-0000000000b1", nil, "nobody@example.com"
		f.microsoft.SignInAs(u)
		frag, _ := f.signIn(t, "microsoft")
		assert.Equal(t, "email_confirmation_unavailable", frag.Get("error"), "the address would need a code")
	})
	t.Run("a personal account", func(t *testing.T) {
		f.microsoft.SignInAs(oidcfake.User{TenantID: oidcfake.PersonalTenant, ObjectID: "00000000-0000-0000-0000-0000000000c1", Email: "x@example.com"})
		frag, _ := f.signIn(t, "microsoft")
		assert.Equal(t, "personal_account", frag.Get("error"))
	})
	t.Run("an unknown provider", func(t *testing.T) {
		loc, err := url.Parse(oidcfake.NewBrowser(t).Start(t, f.base+"/api/v1/oidc/login?provider=nope"))
		require.NoError(t, err)
		assert.Equal(t, "/auth/oidc", loc.Path, "straight back to the web UI")
		frag, err := url.ParseQuery(loc.EscapedFragment())
		require.NoError(t, err)
		assert.Equal(t, "unknown_provider", frag.Get("error"))
	})
	t.Run("the callback's provider is the one the sign-in started with", func(t *testing.T) {
		f.microsoft.SignInAs(annAtMicrosoft(contosoTenant))
		b := oidcfake.NewBrowser(t)
		cb := b.Authorize(t, b.Start(t, f.base+"/api/v1/oidc/login?provider=microsoft"))
		_, frag := b.Callback(t, cb+"&provider=google")
		require.NotEmpty(t, frag.Get("code"), frag)
		assert.Equal(t, "microsoft", frag.Get("provider"))
	})
	t.Run("an administrator must approve the app first", func(t *testing.T) {
		f.microsoft.DenyWith = [2]string{"consent_required", "AADSTS65001: The user or administrator has not consented to use the application."}
		t.Cleanup(func() { f.microsoft.DenyWith = [2]string{} })
		frag, _ := f.signIn(t, "microsoft")
		assert.Equal(t, "admin_consent_required", frag.Get("error"))
		assert.Equal(t, "microsoft", frag.Get("provider"))
		f.microsoft.DenyWith = [2]string{"access_denied", "AADSTS50105: not assigned"}
		frag, _ = f.signIn(t, "microsoft")
		assert.Equal(t, "access_denied", frag.Get("error"))
	})
	t.Run("not an operator provider", func(t *testing.T) {
		// standalone has no operators; the provider's flag only matters for platform operators (Postgres tests)
		assert.True(t, f.srv.apiListener.oidcLogin.operatorAllowed("google"))
		assert.False(t, f.srv.apiListener.oidcLogin.operatorAllowed("microsoft"))
		assert.True(t, f.srv.apiListener.oidcLogin.operatorAllowed(""), "a session of an earlier release: the first provider")
	})
}

// The administrator's approval link goes through the server to Microsoft, and back to the web UI with no sign-in.
func TestSignInProvidersAdminConsent(t *testing.T) {
	f := startProvidersServer(t, "")
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(u string) *url.URL {
		resp, err := noRedirect.Get(u)
		require.NoError(t, err)
		resp.Body.Close()
		require.Equal(t, http.StatusFound, resp.StatusCode)
		loc, err := url.Parse(resp.Header.Get("Location"))
		require.NoError(t, err)
		return loc
	}
	loc := get(f.base + "/api/v1/oidc/admin-consent?provider=microsoft")
	assert.Equal(t, strings.TrimRight(f.microsoft.Authority(), "/")+"/adminconsent", loc.Scheme+"://"+loc.Host+loc.Path)
	assert.Equal(t, "ms-client", loc.Query().Get("client_id"))
	assert.Equal(t, f.base+"/api/v1/oidc/callback", loc.Query().Get("redirect_uri"))
	state := loc.Query().Get("state")

	loc = get(f.base + "/api/v1/oidc/admin-consent?provider=google")
	frag, err := url.ParseQuery(loc.EscapedFragment())
	require.NoError(t, err)
	assert.Equal(t, "unknown_provider", frag.Get("error"), "only Microsoft has an administrator approval")

	for q, want := range map[string]string{
		"admin_consent=True&tenant=" + contosoTenant + "&state=" + url.QueryEscape(state):   "granted",
		"error=access_denied&error_description=AADSTS65004&state=" + url.QueryEscape(state): "failed",
		"admin_consent=False&state=" + url.QueryEscape(state):                               "failed",
	} {
		loc = get(f.base + "/api/v1/oidc/callback?" + q)
		frag, err = url.ParseQuery(loc.EscapedFragment())
		require.NoError(t, err)
		assert.Equal(t, want, frag.Get("admin_consent"), q)
		assert.Equal(t, "microsoft", frag.Get("provider"), q)
		assert.Empty(t, frag.Get("code"), q)
	}
}

// A server of one Microsoft tenant: only that tenant signs in, and its members' addresses of allowed_domains match
// without xms_edov; a guest's never does (a code would confirm it).
func TestSignInProvidersOneTenant(t *testing.T) {
	f := startProvidersServer(t, contosoTenant)

	f.microsoft.SignInAs(annAtMicrosoft(fabrikamTenant))
	frag, _ := f.signIn(t, "microsoft")
	assert.Equal(t, "wrong_tenant", frag.Get("error"))

	guest := oidcfake.User{TenantID: contosoTenant, ObjectID: annOID, Email: oidcTestUser, Extra: map[string]any{"acct": 1}}
	f.microsoft.SignInAs(guest)
	frag, _ = f.signIn(t, "microsoft")
	assert.Equal(t, "email_confirmation_unavailable", frag.Get("error"), "a guest: the address needs a code")

	noAcct := oidcfake.User{TenantID: contosoTenant, ObjectID: annOID, Email: oidcTestUser}
	f.microsoft.SignInAs(noAcct)
	frag, _ = f.signIn(t, "microsoft")
	assert.Equal(t, "email_confirmation_unavailable", frag.Get("error"), "no acct claim: member or guest can't be told")

	member := oidcfake.User{TenantID: contosoTenant, ObjectID: annOID, Email: oidcTestUser, Extra: map[string]any{"acct": 0}}
	f.microsoft.SignInAs(member)
	assert.Equal(t, "microsoft", f.me(t, f.session(t, "microsoft"))["auth_provider"])
}

// cliToken signs in with procy login, approved by the session token, and returns the CLI's token.
func (f *providersFixture) cliToken(t *testing.T, token string) string {
	t.Helper()
	st := startCLILogin(t, f.base, "build box")
	code, out := oidcCall(t, http.MethodPost, f.base+"/api/v1/cli-login/"+st.UserCode+"/approve", token, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, ec, data := pollCLI(t, f.base, st.DeviceCode, 0)
	require.Equal(t, http.StatusOK, code, ec)
	return data["token"].(string)
}
