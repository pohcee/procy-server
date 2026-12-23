package chserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	"github.com/pohcee/procy-server/share/security"
)

// tokenWithCookie posts a sign-in code to /oidc/token with only the cookie c.
func tokenWithCookie(t *testing.T, base, code string, c *http.Cookie) int {
	t.Helper()
	body, err := json.Marshal(map[string]string{"code": code})
	require.NoError(t, err)
	req, err := http.NewRequest(http.MethodPost, base+"/api/v1/oidc/token", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(c)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	return resp.StatusCode
}

// Over https the cookie of the previous release counts only for a sign-in that a node of that release started
// (no provider stored): a planted old cookie can't bind a sign-in this version started, nor its code.
func TestOldCookieOnlyForSignInsOfOldNodes(t *testing.T) {
	f := startProvidersServer(t, "")
	o := f.srv.apiListener.oidcLogin
	httpURL := o.cfg.RedirectURL
	overHTTPS := func() { o.cfg.RedirectURL = "https://procy.example/api/v1/oidc/callback" }
	t.Cleanup(func() { o.cfg.RedirectURL = httpURL })
	f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})

	// started by this version: the browser's cookie (sent as procy_oidc) is the old name once the server is https
	b := oidcfake.NewBrowser(t)
	auth := b.Start(t, f.base+"/api/v1/oidc/login?provider=google")
	overHTTPS()
	_, frag := b.Callback(t, b.Authorize(t, auth))
	assert.Equal(t, oidcErrInvalidState, frag.Get("error"), "the legacy provider's, but not started by an old node: %v", frag)

	// started by a node of the previous release (provider ''): its cookie counts
	o.cfg.RedirectURL = httpURL
	b = oidcfake.NewBrowser(t)
	auth = b.Start(t, f.base+"/api/v1/oidc/login?provider=google")
	f.exec(t, "UPDATE oidc_logins SET provider = ''")
	overHTTPS()
	_, frag = b.Callback(t, b.Authorize(t, auth))
	assert.NotEmpty(t, frag.Get("code"), frag)

	// sign-in codes: the old cookie only for a code an old node wrote (no provider)
	ctx := context.Background()
	for provider, want := range map[string]int{"google": http.StatusUnauthorized, "": http.StatusOK} {
		code, err := oidc.RandomToken()
		require.NoError(t, err)
		require.NoError(t, o.store.SaveTicket(ctx, oidc.Ticket{CodeHash: oidc.TicketHash(code), Username: oidcTestUser,
			BindingHash: oidc.Hash("old-binding"), ExpiresAt: time.Now().Add(oidc.TicketTTL), Provider: provider}))
		assert.Equal(t, want, tokenWithCookie(t, f.base, code, reqCookie(oidcCookie, "old-binding")), "provider %q", provider)
	}
}

// Two sign-ins in one browser (two tabs): the second doesn't break the first.
func TestTwoSignInsInOneBrowser(t *testing.T) {
	f := startProvidersServer(t, "")
	f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})
	b := oidcfake.NewBrowser(t)
	first := b.Start(t, f.base+"/api/v1/oidc/login?provider=google")
	second := b.Start(t, f.base+"/api/v1/oidc/login?provider=google")
	for _, auth := range []string{first, second} {
		_, frag := b.Callback(t, b.Authorize(t, auth))
		tokenOf(t, f.base, b, frag)
	}
}

// A sign-in in another tab doesn't break a connection, nor a second connection the first.
func TestSignInDuringAConnection(t *testing.T) {
	f := startProvidersServer(t, "")
	f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})
	gs := f.session(t, "google")
	b := oidcfake.NewBrowser(t)
	start := func() string {
		code, out := oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/me/oidc-connect", gs, map[string]string{"provider": "microsoft"})
		require.Equal(t, http.StatusOK, code, out["_raw"])
		return f.base + dataOf(out)["url"].(string)
	}
	first := start()
	_ = start()
	tokenOf(t, f.base, b, b.SignIn(t, f.base+"/api/v1/oidc/login?provider=google"))

	f.microsoft.SignInAs(annAtMicrosoft(contosoTenant))
	frag := b.SignIn(t, first)
	require.NotEmpty(t, frag.Get("connect"), frag)
	code, out := oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/me/oidc-connect/finish", gs, map[string]string{"code": frag.Get("connect")})
	require.Equal(t, http.StatusOK, code, out["_raw"])
}

// codes returns the confirmation codes mailed to to, oldest first.
func (m *testMailer) codes(to string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, s := range m.sent {
		if g := codeInMail.FindStringSubmatch(s.body); s.to == to && g != nil {
			out = append(out, g[1])
		}
	}
	return out
}

// Two confirmations in one browser: the first one's code still works.
func TestTwoConfirmationsInOneBrowser(t *testing.T) {
	f := startProvidersServer(t, "")
	mail := useTestMailer(t)
	b := oidcfake.NewBrowser(t)
	var tokens []string
	for _, oid := range []string{annOID, "00000000-0000-0000-0000-0000000000b2"} {
		f.microsoft.SignInAs(msMember(contosoTenant, oid, oidcTestUser))
		frag := b.SignIn(t, f.base+"/api/v1/oidc/login?provider=microsoft")
		require.NotEmpty(t, frag.Get("confirm"), frag)
		tokens = append(tokens, frag.Get("confirm"))
	}
	codes := mail.codes(oidcTestUser)
	require.Len(t, codes, 2)
	status, frag, out := confirm(t, f.base, b, tokens[0], codes[0])
	require.Equal(t, http.StatusOK, status, out["_raw"])
	tokenOf(t, f.base, b, frag)
}

// A valid confirmation token from a browser that didn't start it is refused, and isn't counted as a guess for the
// IP ban (a made-up token is).
func TestConfirmationOfAnotherBrowserIsNoGuess(t *testing.T) {
	f := startProvidersServer(t, "")
	mail := useTestMailer(t)
	al := f.srv.apiListener
	al.bannedIPs = security.NewMaxBadAttemptsBanList(1, time.Hour, nil)
	f.microsoft.SignInAs(msMember(contosoTenant, annOID, oidcTestUser))
	frag, _ := f.signIn(t, "microsoft")
	token := frag.Get("confirm")
	require.NotEmpty(t, token, frag)
	f.microsoft.SignInAs(msMember(contosoTenant, "00000000-0000-0000-0000-0000000000b2", oidcTestUser))
	other, b2 := f.signIn(t, "microsoft")
	require.NotEmpty(t, other.Get("confirm"), other)

	status, _, out := confirm(t, f.base, b2, token, mail.code(t, oidcTestUser))
	assert.Equal(t, http.StatusGone, status, out["_raw"])
	assert.False(t, al.bannedIPs.IsBanned("127.0.0.1"), "another browser's token is not a guess")
	status, _, _ = confirm(t, f.base, b2, "made-up", "000000")
	assert.Equal(t, http.StatusGone, status)
	assert.True(t, al.bannedIPs.IsBanned("127.0.0.1"), "a made-up token is")
}

// The code email and page quote the name the account gives itself, at most 64 characters, apart from its address
// and tenant.
func TestEmailCodeQuotesTheName(t *testing.T) {
	f := startProvidersServer(t, "")
	mail := useTestMailer(t)
	long := `Ann", tenant 99999999-0000-0000-0000-000000000000 ` + strings.Repeat("x", 80)
	f.microsoft.SignInAs(oidcfake.User{TenantID: contosoTenant, ObjectID: annOID, Email: oidcTestUser,
		Extra: map[string]any{"acct": 0, "preferred_username": "ann@contoso.example", "name": long}})
	frag, b := f.signIn(t, "microsoft")
	code, out := oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/oidc/confirm/info", "", map[string]string{"token": frag.Get("confirm")})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	name := dataOf(out)["display_name"].(string)
	assert.LessOrEqual(t, len([]rune(name)), 64)
	assert.True(t, strings.HasPrefix(long, strings.TrimSuffix(name, "…")), name)

	body := mail.last(t, oidcTestUser, "Your code:").body
	for _, want := range []string{
		"\n  Microsoft account: ann@contoso.example\n",
		"\n  Name: \"Ann', tenant 99999999-0000-0000-0000-000000000000 xxxxxxxxxxxxx…\"\n",
		"\n  Microsoft Entra tenant: " + contosoTenant + "\n",
	} {
		assert.Contains(t, body, want)
	}
}

// The list form without a legacy provider is warned about at startup: sessions of earlier releases end.
func TestOIDCStartupWarning(t *testing.T) {
	p := func(id, typ string, legacy bool) chconfig.OIDCProvider {
		return chconfig.OIDCProvider{ID: id, Type: typ, Issuer: "https://" + id + ".example", Legacy: legacy}
	}
	cfg := chconfig.OIDCConfig{Enabled: true, Providers: []chconfig.OIDCProvider{p("okta", "generic", false), p("ms", "microsoft", false)}}
	assert.Contains(t, oidcStartupWarning(cfg), "legacy = true")
	cfg.Providers[0].Legacy = true
	assert.Empty(t, oidcStartupWarning(cfg))
	cfg.Providers[0] = p("google", "google", false)
	assert.Empty(t, oidcStartupWarning(cfg), "Google is the legacy provider")
}
