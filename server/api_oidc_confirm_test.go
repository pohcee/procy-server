package chserver

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	"github.com/pohcee/procy-server/share/tenant"
)

// testMailer records the emails of OIDC sign-in (oidcMailOverride).
type testMailer struct {
	mu   sync.Mutex
	sent []testMail
}

type testMail struct{ to, subject, body string }

func (m *testMailer) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, testMail{to, subject, body})
	return nil
}

// last returns the newest email to to whose body has about, waiting for it (notices are sent in the background).
func (m *testMailer) last(t *testing.T, to, about string) testMail {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		m.mu.Lock()
		all := append([]testMail(nil), m.sent...)
		m.mu.Unlock()
		for i := len(all) - 1; i >= 0; i-- {
			if all[i].to == to && strings.Contains(all[i].body, about) {
				return all[i]
			}
		}
	}
	t.Fatalf("no email to %s about %q", to, about)
	return testMail{}
}

func (m *testMailer) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

var codeInMail = regexp.MustCompile(`Your code: ([0-9]+)`)

// code returns the newest confirmation code mailed to to.
func (m *testMailer) code(t *testing.T, to string) string {
	t.Helper()
	g := codeInMail.FindStringSubmatch(m.last(t, to, "Your code:").body)
	require.NotNil(t, g)
	return g[1]
}

func useTestMailer(t *testing.T) *testMailer {
	t.Helper()
	m := &testMailer{}
	oidcMailOverride = m
	t.Cleanup(func() { oidcMailOverride = nil })
	return m
}

// confirm sends the code of the confirmation token from the browser b and returns the status and, on success, the
// fragment of the location it answers with.
func confirm(t *testing.T, base string, b *oidcfake.Browser, token, code string) (int, url.Values, map[string]any) {
	t.Helper()
	status, out := oidcCallWith(t, b.Client, http.MethodPost, base+"/api/v1/oidc/confirm", "", map[string]string{"token": token, "code": code})
	if status != http.StatusOK {
		return status, nil, out
	}
	loc, err := url.Parse(dataOf(out)["location"].(string))
	require.NoError(t, err)
	frag, err := url.ParseQuery(loc.EscapedFragment())
	require.NoError(t, err)
	return status, frag, out
}

// tokenOf trades the sign-in code of frag in the browser b for a session.
func tokenOf(t *testing.T, base string, b *oidcfake.Browser, frag url.Values) string {
	t.Helper()
	require.NotEmpty(t, frag.Get("code"), frag)
	code, out := oidcCallWith(t, b.Client, http.MethodPost, base+"/api/v1/oidc/token", "", map[string]string{"code": frag.Get("code")})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	return dataOf(out)["token"].(string)
}

// connect connects provider to the account of the session token (Connect in the profile) from one browser: the start,
// the provider, the review of the pending connection, the finish. It returns the answer of the finish.
func (f *providersFixture) connect(t *testing.T, token, provider string) (int, map[string]any) {
	t.Helper()
	b := oidcfake.NewBrowser(t)
	code, out := oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/me/oidc-connect", token,
		map[string]string{"provider": provider, "return_to": "/profile"})
	if code != http.StatusOK {
		return code, out
	}
	start := dataOf(out)["url"].(string)
	require.True(t, strings.HasPrefix(start, "/api/v1/oidc/login?connect="), start)
	frag := b.SignIn(t, f.base+start)
	require.NotEmpty(t, frag.Get("connect"), frag)
	assert.Equal(t, provider, frag.Get("provider"))
	assert.Equal(t, "/profile", frag.Get("return_to"))
	code, out = oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/me/oidc-connect/pending", token, map[string]string{"code": frag.Get("connect")})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, provider, dataOf(out)["provider"])
	return oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/me/oidc-connect/finish", token, map[string]string{"code": frag.Get("connect")})
}

func msMember(tid, oid, email string) oidcfake.User {
	return oidcfake.User{TenantID: tid, ObjectID: oid, Email: email, Extra: map[string]any{"acct": 0}}
}

// Without a mailer the server can't confirm an address: a clear refusal.
func TestEmailCodeNeedsAMailer(t *testing.T) {
	f := startProvidersServer(t, "")
	f.microsoft.SignInAs(msMember(fabrikamTenant, annOID, oidcTestUser))
	frag, _ := f.signIn(t, "microsoft")
	assert.Equal(t, "email_confirmation_unavailable", frag.Get("error"), frag)
	assert.Contains(t, frag.Get("error_description"), "can't send email")
	f.microsoft.SignInAs(msMember(fabrikamTenant, annOID, ""))
	frag, _ = f.signIn(t, "microsoft")
	assert.Equal(t, "email_required", frag.Get("error"), frag)
}

// An address Microsoft doesn't vouch for is confirmed with a code mailed to it, in the browser that started the
// sign-in; the identity is pinned, so the next sign-in needs no code.
func TestEmailCodeConfirmsTheAddress(t *testing.T) {
	f := startProvidersServer(t, "")
	mail := useTestMailer(t)

	// a member of a tenant that didn't verify the domain (no xms_edov)
	f.microsoft.SignInAs(msMember(fabrikamTenant, annOID, "Ann@Example.com"))
	frag, b := f.signIn(t, "microsoft")
	require.NotEmpty(t, frag.Get("confirm"), frag)
	assert.Empty(t, frag.Get("code"))
	assert.Equal(t, oidcTestUser, frag.Get("email"))
	assert.Equal(t, "microsoft", frag.Get("provider"))
	m := mail.last(t, oidcTestUser, "Your code:")
	assert.Contains(t, m.body, "Microsoft")
	assert.Contains(t, m.body, fabrikamTenant, "which account asked")
	assert.Contains(t, m.body, "Never give this code to anyone")
	code := mail.code(t, oidcTestUser)
	token := frag.Get("confirm")

	// another browser: as if there were no such confirmation
	status, _, out := confirm(t, f.base, oidcfake.NewBrowser(t), token, code)
	assert.Equal(t, http.StatusGone, status, out["_raw"])
	// a wrong code: attempts left
	status, _, out = confirm(t, f.base, b, token, "000000")
	assert.Equal(t, http.StatusBadRequest, status, out["_raw"])
	assert.Contains(t, out["_raw"], "invalid_code")
	assert.Contains(t, out["_raw"], "4 attempts left")
	// the right one: the sign-in goes on
	status, frag, out = confirm(t, f.base, b, token, code[:3]+" "+code[3:])
	require.Equal(t, http.StatusOK, status, out["_raw"])
	assert.True(t, strings.HasPrefix(dataOf(out)["location"].(string), f.base+"/auth/oidc#"), out["_raw"])
	ms := tokenOf(t, f.base, b, frag)
	assert.Equal(t, "microsoft", f.me(t, ms)["auth_provider"])
	assert.Equal(t, []string{"microsoft"}, f.linked(t, ms))
	mail.last(t, oidcTestUser, "was connected to your account")
	status, _, _ = confirm(t, f.base, b, token, code)
	assert.Equal(t, http.StatusGone, status, "used once")

	// pinned: no code any more, whatever the address is now
	sent := mail.count()
	f.microsoft.SignInAs(msMember(fabrikamTenant, annOID, "ann.renamed@example.com"))
	frag, b = f.signIn(t, "microsoft")
	tokenOf(t, f.base, b, frag)
	assert.Equal(t, sent, mail.count(), "no code")

	// a code doesn't override a pin: another Microsoft account with ann's address
	f.microsoft.SignInAs(msMember(contosoTenant, "00000000-0000-0000-0000-0000000000a2", oidcTestUser))
	frag, b = f.signIn(t, "microsoft")
	_, frag, _ = confirm(t, f.base, b, frag.Get("confirm"), mail.code(t, oidcTestUser))
	assert.Equal(t, "account_mismatch", frag.Get("error"), frag)

	// the same answer whether or not the address has an account; after the code, it says so
	f.microsoft.SignInAs(msMember(contosoTenant, "00000000-0000-0000-0000-0000000000a3", "nobody@example.com"))
	frag, b = f.signIn(t, "microsoft")
	require.NotEmpty(t, frag.Get("confirm"), frag)
	_, frag, _ = confirm(t, f.base, b, frag.Get("confirm"), mail.code(t, "nobody@example.com"))
	assert.Equal(t, "unknown_account", frag.Get("error"), frag)

	// a guest of a hostile tenant, xms_edov true and ann's address: a code, never a sign-in
	f.microsoft.SignInAs(oidcfake.User{TenantID: contosoTenant, ObjectID: "00000000-0000-0000-0000-0000000000a4", Email: oidcTestUser, EDOV: true,
		Extra: map[string]any{"acct": 1}})
	frag, _ = f.signIn(t, "microsoft")
	assert.NotEmpty(t, frag.Get("confirm"), frag)
	assert.Empty(t, frag.Get("code"))

	// five wrong codes end it
	f.microsoft.SignInAs(msMember(contosoTenant, "00000000-0000-0000-0000-0000000000a5", "zed@example.com"))
	frag, b = f.signIn(t, "microsoft")
	code = mail.code(t, "zed@example.com")
	for i := 0; i < oidc.ConfirmationAttempts; i++ {
		confirm(t, f.base, b, frag.Get("confirm"), "000000")
	}
	status, _, _ = confirm(t, f.base, b, frag.Get("confirm"), code)
	assert.Equal(t, http.StatusGone, status)

	// few codes per address
	for i := 0; i < confirmLimitEmail; i++ {
		f.signIn(t, "microsoft")
	}
	frag, _ = f.signIn(t, "microsoft")
	assert.Equal(t, "confirmation_limited", frag.Get("error"), frag)
}

// An account whose provider sends no email address: the person types a work address, which is trusted only once the
// code mailed to it comes back.
func TestEmailCodeForATypedAddress(t *testing.T) {
	f := startProvidersServer(t, "")
	mail := useTestMailer(t)
	f.microsoft.SignInAs(msMember(contosoTenant, annOID, ""))
	frag, b := f.signIn(t, "microsoft")
	require.Equal(t, "1", frag.Get("needs_email"), frag)
	assert.Empty(t, frag.Get("email"))
	token := frag.Get("confirm")
	assert.Equal(t, 0, mail.count(), "no address, no email")

	typed := func(b *oidcfake.Browser, email string) (int, map[string]any) {
		return oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/oidc/confirm/email", "", map[string]string{"token": token, "email": email})
	}
	// before an address, no code is right
	status, _, _ := confirm(t, f.base, b, token, "000000")
	assert.Equal(t, http.StatusGone, status)
	status, out := typed(b, "Ann <ann@example.com>")
	assert.Equal(t, http.StatusBadRequest, status, out["_raw"])
	assert.Contains(t, out["_raw"], "invalid_email")
	status, _ = typed(oidcfake.NewBrowser(t), oidcTestUser)
	assert.Equal(t, http.StatusGone, status, "another browser")
	status, out = typed(b, "ANN@example.com")
	require.Equal(t, http.StatusOK, status, out["_raw"])
	assert.Equal(t, oidcTestUser, dataOf(out)["email"])
	assert.Contains(t, mail.last(t, oidcTestUser, "Your code:").body, "without an email address")
	status, _ = typed(b, "eve@example.com")
	assert.Equal(t, http.StatusGone, status, "once")

	status, frag, out = confirm(t, f.base, b, token, mail.code(t, oidcTestUser))
	require.Equal(t, http.StatusOK, status, out["_raw"])
	ms := tokenOf(t, f.base, b, frag)
	assert.Equal(t, oidcTestUser, f.me(t, ms)["username"])

	// later sign-ins need neither an address nor a code
	frag, b = f.signIn(t, "microsoft")
	tokenOf(t, f.base, b, frag)
}

// An account that signs in with Google isn't linked to Microsoft by its email: the person connects Microsoft from a
// recent session, whatever its email.
func TestConnectAnotherProvider(t *testing.T) {
	f := startProvidersServer(t, "")
	mail := useTestMailer(t)
	f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})
	gs := f.session(t, "google")

	f.microsoft.SignInAs(annAtMicrosoft(contosoTenant))
	frag, _ := f.signIn(t, "microsoft")
	assert.Equal(t, "other_provider", frag.Get("error"), frag)
	assert.Contains(t, frag.Get("error_description"), "Sign in with Google, then add your Microsoft account under Ways to sign in in your profile")

	// another session (or account) can't finish a connection, nor review it
	b := oidcfake.NewBrowser(t)
	code, out := oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/me/oidc-connect", gs, map[string]string{"provider": "microsoft"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	cfrag := b.SignIn(t, f.base+dataOf(out)["url"].(string))
	other := f.session(t, "google")
	for _, step := range []string{"pending", "finish"} {
		code, out = oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/me/oidc-connect/"+step, other, map[string]string{"code": cfrag.Get("connect")})
		assert.Equal(t, http.StatusForbidden, code, out["_raw"])
		assert.Contains(t, out["_raw"], "connect_mismatch")
	}
	code, out = oidcCall(t, http.MethodPost, f.base+"/api/v1/oidc/token", "", map[string]string{"code": cfrag.Get("connect")})
	assert.Equal(t, http.StatusUnauthorized, code, "a connection's code signs nobody in: %s", out["_raw"])

	// a Microsoft account with another address
	f.microsoft.SignInAs(msMember(contosoTenant, annOID, "ann.work@contoso.example"))
	code, out = f.connect(t, gs, "microsoft")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "microsoft", dataOf(out)["provider"])
	assert.Equal(t, "ann.work@contoso.example", dataOf(out)["email"])
	assert.Contains(t, mail.last(t, oidcTestUser, "A Microsoft account was connected").body, "Microsoft")
	assert.ElementsMatch(t, []string{"google", "microsoft"}, f.linked(t, gs))
	ms := f.session(t, "microsoft")
	assert.Equal(t, oidcTestUser, f.me(t, ms)["username"])

	code, out = f.connect(t, gs, "microsoft")
	assert.Equal(t, http.StatusConflict, code, out["_raw"])
	assert.Contains(t, out["_raw"], "already_linked")
	code, out = oidcCall(t, http.MethodPost, f.base+"/api/v1/me/oidc-connect", gs, map[string]string{"provider": "okta"})
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])

	// only from a recent sign-in
	o := f.srv.apiListener.oidcLogin
	o.now = func() time.Time { return time.Now().Add(connectRecent + time.Minute) }
	t.Cleanup(func() { o.now = time.Now })
	code, out = oidcCall(t, http.MethodPost, f.base+"/api/v1/me/oidc-connect", gs, map[string]string{"provider": "google"})
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])
	assert.Contains(t, out["_raw"], "reauth_required")
}

// Sessions and sign-in codes of a provider other than the first have forms the previous release refuses; sessions
// of a provider removed from [oidc] end.
func TestLaterFormsAndRemovedProviders(t *testing.T) {
	f := startProvidersServer(t, "")
	f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})
	frag, b := f.signIn(t, "google")
	assert.False(t, strings.HasPrefix(frag.Get("code"), "l."), "the first provider's code as before")
	gs := tokenOf(t, f.base, b, frag)
	f.microsoft.SignInAs(msMember(contosoTenant, annOID, "ann.work@contoso.example"))
	code, out := f.connect(t, gs, "microsoft")
	require.Equal(t, http.StatusOK, code, out["_raw"])

	frag, b = f.signIn(t, "microsoft")
	require.True(t, strings.HasPrefix(frag.Get("code"), "l."), frag)
	_, err := f.srv.apiListener.oidcLogin.store.GetTicket(context.Background(), oidc.Hash(frag.Get("code")), time.Now())
	assert.ErrorIs(t, err, oidc.ErrNotFound, "a node of the previous release looks it up by Hash(code)")
	ms := tokenOf(t, f.base, b, frag)
	alg := func(tok string) string {
		parsed, _, err := jwt.NewParser().ParseUnverified(tok, &jwt.MapClaims{})
		require.NoError(t, err)
		return parsed.Method.Alg()
	}
	assert.Equal(t, "HS256", alg(gs))
	assert.Equal(t, "HS384", alg(ms), "nodes of the previous release accept HS256 only")

	// Microsoft is removed from [oidc]: its sessions end, Google's go on
	al := f.srv.apiListener
	al.oidcLogin.providers = al.oidcLogin.providers[:1]
	al.policyCache.forget()
	code, _ = oidcCall(t, http.MethodGet, f.base+"/api/v1/me", ms, nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	f.me(t, gs)
}

// A connection is bound to the browser that started it: its start URL works in no other browser, and the session
// can't review or finish it from another one. Nothing is connected without the finish (the web UI's click).
func TestConnectIsBoundToTheBrowser(t *testing.T) {
	f := startProvidersServer(t, "")
	useTestMailer(t)
	f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})
	gs := f.session(t, "google")
	f.microsoft.SignInAs(oidcfake.User{TenantID: contosoTenant, ObjectID: annOID, Email: "ann.work@contoso.example",
		Extra: map[string]any{"acct": 0, "preferred_username": "ann.work@contoso.example", "name": "Ann Work"}})

	// the attacker's start URL, opened in the victim's browser: refused, nothing happens
	b := oidcfake.NewBrowser(t)
	code, out := oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/me/oidc-connect", gs, map[string]string{"provider": "microsoft"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	start := f.base + dataOf(out)["url"].(string)
	victim := oidcfake.NewBrowser(t)
	loc := victim.Redirect(t, start)
	assert.Contains(t, loc, "error=invalid_state", "no provider without the cookie")

	// the right browser goes on; another browser of the same session can't review or finish
	frag := b.SignIn(t, start)
	require.NotEmpty(t, frag.Get("connect"), frag)
	for _, step := range []string{"pending", "finish"} {
		code, out = oidcCallWith(t, victim.Client, http.MethodPost, f.base+"/api/v1/me/oidc-connect/"+step, gs, map[string]string{"code": frag.Get("connect")})
		assert.Equal(t, http.StatusForbidden, code, out["_raw"])
		assert.Contains(t, out["_raw"], "connect_mismatch")
	}
	// the review shows the provider account from the server
	code, out = oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/me/oidc-connect/pending", gs, map[string]string{"code": frag.Get("connect")})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	d := dataOf(out)
	assert.Equal(t, "Microsoft", d["provider_label"])
	assert.Equal(t, "ann.work@contoso.example", d["account"])
	assert.Equal(t, "Ann Work", d["display_name"])
	assert.Equal(t, contosoTenant, d["tenant"])
	assert.Equal(t, []string{"google"}, f.linked(t, gs), "nothing connected before the finish")
	code, out = oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/me/oidc-connect/finish", gs, map[string]string{"code": frag.Get("connect")})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.ElementsMatch(t, []string{"google", "microsoft"}, f.linked(t, gs))
}

// Only a session signed in on the website connects a provider: not one of procy login, nor one from before the
// upgrade (no web claim).
func TestConnectNeedsAWebSession(t *testing.T) {
	f := startProvidersServer(t, "")
	f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})
	gs := f.session(t, "google")
	parsed, err := bearer.ParseToken(gs, f.srv.config.API.JWTSecret)
	require.NoError(t, err)
	assert.True(t, parsed.AppClaims.Web, "a website sign-in")

	cli := f.cliToken(t, gs)
	parsed, err = bearer.ParseToken(cli, f.srv.config.API.JWTSecret)
	require.NoError(t, err)
	assert.False(t, parsed.AppClaims.Web, "procy login")
	for _, step := range []string{"", "/pending", "/finish"} {
		code, out := oidcCall(t, http.MethodPost, f.base+"/api/v1/me/oidc-connect"+step, cli, map[string]string{"provider": "microsoft", "code": "l.x"})
		assert.Equal(t, http.StatusForbidden, code, out["_raw"])
		assert.Contains(t, out["_raw"], "reauth_required")
		assert.Contains(t, out["_raw"], "Sign in again on the website")
	}
}

// The code page and the email say, from what the provider sent (never from the URL), which provider account asks to
// sign in as which address, and that the code lets that account in; the email adds the request's time, address and
// browser.
func TestEmailCodeNamesTheAccountAsking(t *testing.T) {
	f := startProvidersServer(t, "")
	mail := useTestMailer(t)
	f.microsoft.SignInAs(oidcfake.User{TenantID: contosoTenant, ObjectID: "00000000-0000-0000-0000-0000000000e1", Email: oidcTestUser,
		Extra: map[string]any{"acct": 1, "preferred_username": "mallory_contoso#EXT#@contoso.example", "name": "Ann (really)"}})
	frag, b := f.signIn(t, "microsoft")
	token := frag.Get("confirm")
	require.NotEmpty(t, token, frag)

	info := func(c *http.Client, token string) (int, map[string]any) {
		return oidcCallWith(t, c, http.MethodPost, f.base+"/api/v1/oidc/confirm/info", "", map[string]string{"token": token})
	}
	code, out := info(b.Client, token)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	d := dataOf(out)
	assert.Equal(t, "microsoft", d["provider"])
	assert.Equal(t, "Microsoft", d["provider_label"])
	assert.Equal(t, "microsoft", d["provider_type"])
	assert.Equal(t, "mallory_contoso#EXT#@contoso.example", d["account"])
	assert.Equal(t, "Ann (really)", d["display_name"])
	assert.Equal(t, contosoTenant, d["tenant"])
	assert.Equal(t, oidcTestUser, d["email"])
	assert.NotContains(t, d, "needs_email")
	code, out = info(oidcfake.NewBrowser(t).Client, token)
	assert.Equal(t, http.StatusGone, code, "another browser learns nothing: %s", out["_raw"])

	m := mail.last(t, oidcTestUser, "Your code:")
	for _, want := range []string{
		"\n  Microsoft account: mallory_contoso#EXT#@contoso.example\n  Name: \"Ann (really)\"\n  Microsoft Entra tenant: " + contosoTenant + "\n",
		"Entering the code lets that Microsoft account sign in to",
		"as you, the owner of " + oidcTestUser,
		"from 127.0.0.1, browser: Go-http-client",
		time.Now().UTC().Format("2006-01-02"),
	} {
		assert.Contains(t, m.body, want)
	}
}

// The limits hold for requests in parallel: 12 sign-ins at once for one address mail no more than its limit.
func TestEmailCodeLimitsInParallel(t *testing.T) {
	f := startProvidersServer(t, "")
	mail := useTestMailer(t)
	f.microsoft.SignInAs(msMember(contosoTenant, annOID, "par@example.com"))
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.signIn(t, "microsoft")
		}()
	}
	wg.Wait()
	assert.Equal(t, confirmLimitEmail, mail.count())
}

// Identities pinned to an account by a provider no longer configured (here a generic provider replaced by another)
// don't lock the account out; but the email links it through the new provider only after an emailed code, and the
// link is mailed and audited.
func TestReplacedProviderNeedsTheCode(t *testing.T) {
	f := startProvidersServer(t, "")
	mail := useTestMailer(t)
	f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})
	f.session(t, "google")

	okta := oidcfake.New(t, "okta-client", "okta-secret")
	al := f.srv.apiListener
	al.oidcLogin.providers = []*oidc.Provider{oidc.NewProvider(chconfig.OIDCProvider{ID: "okta", Type: chconfig.OIDCTypeGeneric, Issuer: okta.URL,
		ClientID: okta.ClientID, ClientSecret: okta.ClientSecret, ButtonLabel: "Sign in with Okta", Operators: ptrTrue()},
		f.base+"/api/v1/oidc/callback", nil), al.oidcLogin.providers[1]}
	al.policyCache.forget()
	okta.SignInAs(oidcfake.User{Subject: "o-ann", Email: oidcTestUser, EmailVerified: true})

	frag, b := f.signIn(t, "okta")
	require.NotEmpty(t, frag.Get("confirm"), "not other_provider, not a sign-in: a code: %v", frag)
	status, frag, out := confirm(t, f.base, b, frag.Get("confirm"), mail.code(t, oidcTestUser))
	require.Equal(t, http.StatusOK, status, out["_raw"])
	ok := tokenOf(t, f.base, b, frag)
	assert.Equal(t, "okta", f.me(t, ok)["auth_provider"])
	mail.last(t, oidcTestUser, "was connected to your account")

	frag, b = f.signIn(t, "okta")
	tokenOf(t, f.base, b, frag)
}

func ptrTrue() *bool { v := true; return &v }

// The legacy provider is fixed (legacy = true here), not the first of the list: reordering gives no other provider
// the forms earlier releases accept; sessions naming no provider (of earlier releases) are the legacy provider's and
// end with it; without a legacy provider they end, and every session has the later form.
func TestLegacyProviderIsFixed(t *testing.T) {
	f := startProvidersServer(t, "")
	al := f.srv.apiListener
	google, microsoft := al.oidcLogin.providers[0], al.oidcLogin.providers[1]
	al.oidcLogin.providers = []*oidc.Provider{microsoft, google}
	f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})
	gs := f.session(t, "google")
	f.microsoft.SignInAs(msMember(contosoTenant, annOID, "ann.work@contoso.example"))
	code, out := f.connect(t, gs, "microsoft")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	frag, b := f.signIn(t, "microsoft")
	assert.True(t, strings.HasPrefix(frag.Get("code"), "l."), "Microsoft first in the list: still the later form: %v", frag)
	ms := tokenOf(t, f.base, b, frag)
	alg := func(tok string) string {
		parsed, _, err := jwt.NewParser().ParseUnverified(tok, &jwt.MapClaims{})
		require.NoError(t, err)
		return parsed.Method.Alg()
	}
	assert.Equal(t, "HS384", alg(ms))
	assert.Equal(t, "HS256", alg(gs))

	// a session of an earlier release: OIDC, no provider
	old, err := bearer.CreateAuthToken(bearer.WithAuthMethod(tenant.WithID(context.Background(), tenant.Default), bearer.AuthMethodOIDC),
		al.apiSessions, f.srv.config.API.JWTSecret, time.Hour, oidcTestUser, bearer.ScopesAllExcluding2FaCheck, "old", "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, "google", f.me(t, old)["auth_provider"], "the legacy provider's")
	assert.Equal(t, "google", al.cliProvider(""), "and so are CLI approvals naming none")

	// the legacy provider removed: its sessions and those naming none end; nothing else becomes legacy
	al.oidcLogin.providers = []*oidc.Provider{microsoft}
	al.policyCache.forget()
	for _, tok := range []string{old, gs} {
		code, _ = oidcCall(t, http.MethodGet, f.base+"/api/v1/me", tok, nil)
		assert.Equal(t, http.StatusUnauthorized, code)
	}
	f.me(t, ms)
	assert.Equal(t, "", al.cliProvider(""))
	frag, b = f.signIn(t, "microsoft")
	assert.True(t, strings.HasPrefix(frag.Get("code"), "l."), frag)
	assert.Equal(t, "HS384", alg(tokenOf(t, f.base, b, frag)))
}
