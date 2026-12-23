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

	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/oidc/oidcfake"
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

// connect connects provider to the account of the session token (Connect in the profile) and returns the answer of
// the finish.
func (f *providersFixture) connect(t *testing.T, token, provider string) (int, map[string]any) {
	t.Helper()
	code, out := oidcCall(t, http.MethodPost, f.base+"/api/v1/me/oidc-connect", token, map[string]string{"provider": provider, "return_to": "/profile"})
	if code != http.StatusOK {
		return code, out
	}
	start := dataOf(out)["url"].(string)
	require.True(t, strings.HasPrefix(start, "/api/v1/oidc/login?connect="), start)
	frag := oidcfake.NewBrowser(t).SignIn(t, f.base+start)
	require.NotEmpty(t, frag.Get("connect"), frag)
	assert.Equal(t, provider, frag.Get("provider"))
	assert.Equal(t, "/profile", frag.Get("return_to"))
	return oidcCall(t, http.MethodPost, f.base+"/api/v1/me/oidc-connect/finish", token, map[string]string{"code": frag.Get("connect")})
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
	assert.Contains(t, frag.Get("error_description"), "Sign in with Google, then connect Microsoft in your profile")

	// another session (or account) can't finish a connection
	code, out := oidcCall(t, http.MethodPost, f.base+"/api/v1/me/oidc-connect", gs, map[string]string{"provider": "microsoft"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	cfrag := oidcfake.NewBrowser(t).SignIn(t, f.base+dataOf(out)["url"].(string))
	other := f.session(t, "google")
	code, out = oidcCall(t, http.MethodPost, f.base+"/api/v1/me/oidc-connect/finish", other, map[string]string{"code": cfrag.Get("connect")})
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])
	assert.Contains(t, out["_raw"], "connect_mismatch")
	code, out = oidcCall(t, http.MethodPost, f.base+"/api/v1/oidc/token", "", map[string]string{"code": cfrag.Get("connect")})
	assert.Equal(t, http.StatusUnauthorized, code, "a connection's code signs nobody in: %s", out["_raw"])

	// a Microsoft account with another address
	f.microsoft.SignInAs(msMember(contosoTenant, annOID, "ann.work@contoso.example"))
	code, out = f.connect(t, gs, "microsoft")
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "microsoft", dataOf(out)["provider"])
	assert.Equal(t, "ann.work@contoso.example", dataOf(out)["email"])
	assert.Contains(t, mail.last(t, oidcTestUser, "was connected").body, "Microsoft")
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
