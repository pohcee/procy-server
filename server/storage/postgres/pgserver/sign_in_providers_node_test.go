package pgserver

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	pgusers "github.com/pohcee/procy-server/server/storage/postgres/users"
	"github.com/pohcee/procy-server/share/tenant"
)

const (
	tenantContoso  = "11111111-2222-3333-4444-555555555555"
	tenantFabrikam = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
)

// twoProviders is [oidc] with a Google-like provider first (a generic one on a fake: Google's own issuer can't be
// faked) and Microsoft second.
func twoProviders(t *testing.T, google, microsoft *oidcfake.Server) string {
	t.Helper()
	return fmt.Sprintf(`[oidc]
  enabled = true
  redirect_url = %q
[[oidc.providers]]
  id = "google"
  type = "generic"
  issuer = %q
  button_label = "Sign in with Google"
  client_id = %q
  client_secret_file = %q
  operators = true
  legacy = true
[[oidc.providers]]
  id = "microsoft"
  type = "microsoft"
  issuer = %q
  client_id = %q
  client_secret_file = %q
  operators = false
`, oidcRedirect, google.URL, google.ClientID, google.SecretFile(t), microsoft.Authority(), microsoft.ClientID, microsoft.SecretFile(t))
}

// providerSignIn runs a sign-in through provider at h and returns the fragment and the browser.
func (h *nodeFixture) providerSignIn(t *testing.T, provider string) (url.Values, *oidcfake.Browser) {
	t.Helper()
	b := oidcfake.NewBrowser(t)
	cb, err := url.Parse(b.Authorize(t, b.Start(t, h.base+"/oidc/login?provider="+provider)))
	require.NoError(t, err)
	target, err := url.Parse(h.base)
	require.NoError(t, err)
	cb.Host = target.Host
	_, frag := b.Callback(t, cb.String())
	return frag, b
}

// providerLogin signs in through provider (organization org, "" for the only one) and returns the session.
func (h *nodeFixture) providerLogin(t *testing.T, provider, org string) string {
	t.Helper()
	frag, b := h.providerSignIn(t, provider)
	require.NotEmpty(t, frag.Get("code"), frag)
	assert.Equal(t, provider, frag.Get("provider"))
	code, data := h.oidcToken(t, b, frag.Get("code"), org)
	require.Equal(t, http.StatusOK, code, data)
	tok, _ := data["token"].(string)
	require.NotEmpty(t, tok, data)
	return tok
}

func microsoftUser(tid, oid, email string) oidcfake.User {
	return oidcfake.User{TenantID: tid, ObjectID: oid, Email: email, EDOV: true, Extra: map[string]any{"acct": 0}}
}

func googleUser(sub, email string) oidcfake.User {
	return oidcfake.User{Subject: sub, Email: email, EmailVerified: true}
}

func (h *nodeFixture) me(t *testing.T, tok string) map[string]any {
	t.Helper()
	code, out := h.do(t, http.MethodGet, "/me", tok, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	return out["data"].(map[string]any)
}

func (h *nodeFixture) identities(t *testing.T, path, tok string) []string {
	t.Helper()
	code, out := h.do(t, http.MethodGet, path, tok, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	var labels []string
	for _, i := range out["data"].([]any) {
		labels = append(labels, i.(map[string]any)["provider"].(string)+":"+i.(map[string]any)["provider_label"].(string))
	}
	return labels
}

// cliLogin runs "procy login" approved by the session tok and returns the CLI's session.
func (h *nodeFixture) cliLogin(t *testing.T, tok string) string {
	t.Helper()
	code, out := h.do(t, http.MethodPost, "/cli-login", "", map[string]string{"client_name": "laptop"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	data := out["data"].(map[string]any)
	code, out = h.do(t, http.MethodPost, "/cli-login/"+data["user_code"].(string)+"/approve", tok, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/cli-login/token", "", map[string]string{"device_code": data["device_code"].(string)})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	return out["data"].(map[string]any)["token"].(string)
}

// One organization with Google and Microsoft members: added without naming a provider, both sign in (on the web and
// with procy login), either may require single sign-on, one person may use both, and the email of a second tenant
// can't take over an account.
func TestNodeMixedProviders(t *testing.T) {
	google := oidcfake.New(t, "google-client", "google-secret")
	microsoft := oidcfake.NewMicrosoft(t, "ms-client", "ms-secret")
	d := pgtest.New(t)
	seedTenants(t, d)
	ctx := context.Background()
	h := startNodeOn(t, d, nodeSettings{extra: twoProviders(t, google, microsoft)})

	// the login page lists both
	code, out := h.do(t, http.MethodGet, "/auth/provider", "", nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	info := out["data"].(map[string]any)["oidc"].(map[string]any)
	assert.Equal(t, "Sign in with Google", info["button_label"], "older UIs: the first provider")
	assert.Equal(t, "/api/v1/oidc/login", info["login_url"])
	require.Len(t, info["providers"], 2)
	assert.Equal(t, "microsoft", info["providers"].([]any)[1].(map[string]any)["type"])

	// alice (a's administrator) adds gail and mike without saying which provider they will use
	alice := h.login(t, "alice")
	for _, u := range []string{"gail@example.com", "mike@example.com"} {
		code, out = h.do(t, http.MethodPost, "/users", alice, map[string]any{"username": u, "sign_in": "oidc", "groups": []string{"Administrators"}})
		require.Equal(t, http.StatusCreated, code, out["_raw"])
	}
	google.SignInAs(googleUser("g-gail", "gail@example.com"))
	gail := h.providerLogin(t, "google", "")
	microsoft.SignInAs(microsoftUser(tenantContoso, "00000000-0000-0000-0000-00000000a001", "Mike@Example.com"))
	mike := h.providerLogin(t, "microsoft", "")
	assert.Equal(t, "google", h.me(t, gail)["auth_provider"])
	m := h.me(t, mike)
	assert.Equal(t, "microsoft", m["auth_provider"])
	assert.Equal(t, "oidc", m["auth_method"])
	assert.Equal(t, "oidc", m["sign_in"], "the stored method values stay")
	assert.Equal(t, []string{"google:Google"}, h.identities(t, "/users/gail@example.com/oidc-identities", alice))
	assert.Equal(t, []string{"microsoft:Microsoft"}, h.identities(t, "/me/oidc-identities", mike))

	// a Microsoft administrator requires single sign-on: the Google member keeps signing in
	code, out = h.do(t, http.MethodPut, "/organization/sign-in", mike, map[string]bool{"require_oidc": true})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, []any{"Google", "Microsoft"}, out["data"].(map[string]any)["providers"])
	code, out = h.do(t, http.MethodGet, "/clients", gail, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	google.SignInAs(googleUser("g-gail", "gail@example.com"))
	gail = h.providerLogin(t, "google", "")
	code, out = h.do(t, http.MethodPost, "/login", "", map[string]string{"username": "alice", "password": testPassword})
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])
	assert.Contains(t, out["_raw"], "Sign in with Google")
	assert.Contains(t, out["_raw"], "Sign in with Microsoft")
	// … and a Google administrator may turn it off and on again
	code, out = h.do(t, http.MethodPut, "/organization/sign-in", gail, map[string]bool{"require_oidc": false})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.do(t, http.MethodPut, "/organization/sign-in", gail, map[string]bool{"require_oidc": true})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	microsoft.SignInAs(microsoftUser(tenantContoso, "00000000-0000-0000-0000-00000000a001", "mike@example.com"))
	mike = h.providerLogin(t, "microsoft", "")

	// procy login for both
	for tok, provider := range map[string]string{gail: "google", mike: "microsoft"} {
		cli := h.cliLogin(t, tok)
		assert.Equal(t, provider, h.me(t, cli)["auth_provider"], "the CLI session signed in as its approver did")
	}

	// gail uses both providers for the same account: her email doesn't link Microsoft, she connects it
	microsoft.SignInAs(microsoftUser(tenantFabrikam, "00000000-0000-0000-0000-00000000b001", "gail@example.com"))
	frag, _ := h.providerSignIn(t, "microsoft")
	assert.Equal(t, "other_provider", frag.Get("error"), frag)
	h.connect(t, gail, "microsoft")
	gailMS := h.providerLogin(t, "microsoft", "")
	assert.Equal(t, "gail@example.com", h.me(t, gailMS)["username"])
	assert.ElementsMatch(t, []string{"google:Google", "microsoft:Microsoft"}, h.identities(t, "/me/oidc-identities", gailMS))
	// the users list names each member's providers: no request per member
	code, out = h.do(t, http.MethodGet, "/users", gailMS, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	providers := map[string]any{}
	for _, u := range out["data"].([]any) {
		m := u.(map[string]any)
		providers[m["username"].(string)] = m["oidc_providers"]
	}
	assert.Equal(t, []any{"google", "microsoft"}, providers["gail@example.com"])
	assert.Equal(t, []any{"microsoft"}, providers["mike@example.com"])

	// the same email in another tenant can't take mike over; his own sign-in still works after his email changed
	microsoft.SignInAs(microsoftUser(tenantFabrikam, "00000000-0000-0000-0000-00000000b002", "mike@example.com"))
	frag, _ = h.providerSignIn(t, "microsoft")
	assert.Equal(t, "account_mismatch", frag.Get("error"))
	assert.Equal(t, "microsoft", frag.Get("provider"))
	microsoft.SignInAs(microsoftUser(tenantContoso, "00000000-0000-0000-0000-00000000a001", "mike.renamed@example.com"))
	h.providerLogin(t, "microsoft", "")

	// an email whose domain the tenant didn't verify (no xms_edov) links nothing: a code would confirm it, and this
	// node can't send email
	code, out = h.do(t, http.MethodPost, "/users", gail, map[string]any{"username": "nora@example.com", "sign_in": "oidc", "groups": []string{"Viewers"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	microsoft.SignInAs(oidcfake.User{TenantID: tenantFabrikam, ObjectID: "00000000-0000-0000-0000-00000000b003", Email: "nora@example.com",
		Extra: map[string]any{"acct": 0}})
	frag, _ = h.providerSignIn(t, "microsoft")
	assert.Equal(t, "email_confirmation_unavailable", frag.Get("error"))
	assert.Empty(t, h.identities(t, "/users/nora@example.com/oidc-identities", gail))

	// an administrator unlinks gail's Microsoft account only
	code, out = h.do(t, http.MethodDelete, "/users/gail@example.com/oidc-identity?provider=microsoft", mike, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	assert.Equal(t, []string{"google:Google"}, h.identities(t, "/users/gail@example.com/oidc-identities", mike))
	code, out = h.do(t, http.MethodDelete, "/users/gail@example.com/oidc-identity?provider=okta", mike, nil)
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])

	// a person of several organizations with mixed members: mike in b too, picked after a Microsoft sign-in
	ctxB := tenant.WithID(ctx, "b")
	store := pgusers.New(d.App)
	require.NoError(t, store.Invite(ctxB, "mike@example.com", []string{"Viewers"}, "bob"))
	require.NoError(t, store.AcceptInvitation(ctxB, "mike@example.com"))
	microsoft.SignInAs(microsoftUser(tenantContoso, "00000000-0000-0000-0000-00000000a001", "mike@example.com"))
	frag, b := h.providerSignIn(t, "microsoft")
	require.NotEmpty(t, frag.Get("code"), frag)
	code, data := h.oidcToken(t, b, frag.Get("code"), "")
	require.Equal(t, http.StatusOK, code, data)
	assert.Len(t, data["organizations"], 2)
	code, data = h.oidcToken(t, b, frag.Get("code"), "b")
	require.Equal(t, http.StatusOK, code, data)
	mikeB := data["token"].(string)
	assert.Equal(t, "microsoft", h.me(t, mikeB)["auth_provider"])
	code, out = h.do(t, http.MethodPost, "/me/organization", mikeB, map[string]string{"organization": "a"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "microsoft", h.me(t, out["data"].(map[string]any)["token"].(string))["auth_provider"], "a switched session keeps its provider")
}

// Platform operators sign in only through providers with operators = true (by default the first): not through
// Microsoft, not by switching a Microsoft session to the system tenant, not through procy login.
func TestNodeOperatorsThroughTheirProviderOnly(t *testing.T) {
	google := oidcfake.New(t, "google-client", "google-secret")
	microsoft := oidcfake.NewMicrosoft(t, "ms-client", "ms-secret")
	d := pgtest.New(t)
	seedTenants(t, d)
	ctx := context.Background()
	require.NoError(t, AddUser(ctx, d.App, operator.SystemTenant, "root@example.com", testPassword, nil))
	h := startNodeOn(t, d, nodeSettings{extra: twoProviders(t, google, microsoft)})

	// root's email at a Microsoft tenant that verified the domain: not an operator sign-in
	microsoft.SignInAs(microsoftUser(tenantContoso, "00000000-0000-0000-0000-00000000c001", "root@example.com"))
	frag, _ := h.providerSignIn(t, "microsoft")
	assert.Equal(t, "operator_provider", frag.Get("error"))
	google.SignInAs(googleUser("g-root", "root@example.com"))
	root := h.providerLogin(t, "google", "")
	code, out := h.do(t, http.MethodGet, "/operator/organizations", root, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])

	// root is a member of a too: a Microsoft sign-in gets a only, and can't switch to the system tenant
	ctxA := tenant.WithID(ctx, "a")
	store := pgusers.New(d.App)
	require.NoError(t, store.Invite(ctxA, "root@example.com", []string{"Viewers"}, "alice"))
	require.NoError(t, store.AcceptInvitation(ctxA, "root@example.com"))
	microsoft.SignInAs(microsoftUser(tenantContoso, "00000000-0000-0000-0000-00000000c001", "root@example.com"))
	frag, _ = h.providerSignIn(t, "microsoft")
	assert.Equal(t, "other_provider", frag.Get("error"), "root signs in with Google: Microsoft is connected, not linked by email")
	h.connect(t, root, "microsoft")
	frag, b := h.providerSignIn(t, "microsoft")
	require.NotEmpty(t, frag.Get("code"), frag)
	code, data := h.oidcToken(t, b, frag.Get("code"), string(operator.SystemTenant))
	assert.Equal(t, http.StatusForbidden, code, data)
	code, data = h.oidcToken(t, b, frag.Get("code"), "")
	require.Equal(t, http.StatusOK, code, data)
	rootA := data["token"].(string)
	assert.Nil(t, data["organizations"], "only a: the system tenant isn't offered")
	code, out = h.do(t, http.MethodPost, "/me/organization", rootA, map[string]string{"organization": string(operator.SystemTenant)})
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])
	// nor through procy login approved by that session
	cli := h.cliLogin(t, rootA)
	code, out = h.do(t, http.MethodPost, "/me/organization", cli, map[string]string{"organization": string(operator.SystemTenant)})
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])
	// the Google session switches both ways
	code, out = h.do(t, http.MethodPost, "/me/organization", root, map[string]string{"organization": "a"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	rootGA := out["data"].(map[string]any)["token"].(string)
	code, out = h.do(t, http.MethodPost, "/me/organization", rootGA, map[string]string{"organization": string(operator.SystemTenant)})
	require.Equal(t, http.StatusOK, code, out["_raw"])

	var n int
	require.NoError(t, d.Owner.Get(&n, `SELECT count(*) FROM auditlog WHERE application = 'auth.oidc' AND action = 'success'
		AND request LIKE '%"provider":"microsoft"%'`))
	assert.Positive(t, n, "the audit log names the provider")
}

// Sign-ins of an earlier release: a pending sign-in and a sign-in code without a provider are the first provider's,
// and a pin of the previous release (no issuer group) still blocks another identity of its issuer.
func TestNodeSignInsOfAnEarlierRelease(t *testing.T) {
	google := oidcfake.New(t, "google-client", "google-secret")
	microsoft := oidcfake.NewMicrosoft(t, "ms-client", "ms-secret")
	d := pgtest.New(t)
	seedTenants(t, d)
	ctx := context.Background()
	require.NoError(t, AddUser(ctx, d.App, "a", "olga@example.com", testPassword, nil))
	h := startNodeOn(t, d, nodeSettings{extra: twoProviders(t, google, microsoft)})

	// a pin written by the previous release's function (four arguments, no group)
	var outcome string
	require.NoError(t, d.App.Get(&outcome, "SELECT outcome FROM rport_oidc_resolve($1, 'g-olga', 'olga@example.com', true)", google.URL))
	require.Equal(t, "linked", outcome)
	google.SignInAs(googleUser("g-impostor", "olga@example.com"))
	frag, _ := h.providerSignIn(t, "google")
	assert.Equal(t, "account_mismatch", frag.Get("error"))
	google.SignInAs(googleUser("g-olga", "olga@example.com"))
	h.providerLogin(t, "google", "")

	// a sign-in started by a node of the previous release (provider ''): the callback uses the first provider
	b := oidcfake.NewBrowser(t)
	authURL := b.Start(t, h.base+"/oidc/login?provider=google")
	_, err := d.Owner.Exec("UPDATE oidc_logins SET provider = ''")
	require.NoError(t, err)
	cb, err := url.Parse(b.Authorize(t, authURL))
	require.NoError(t, err)
	target, err := url.Parse(h.base)
	require.NoError(t, err)
	cb.Host = target.Host
	_, frag = b.Callback(t, cb.String())
	require.NotEmpty(t, frag.Get("code"), frag)
	assert.Equal(t, "google", frag.Get("provider"))
}

// A signup with Microsoft: the provider is named in the queue, the mails and the fragment, and an address whose
// domain the tenant didn't verify is confirmed by a code within the signup.
func TestNodeSignupWithMicrosoft(t *testing.T) {
	google := oidcfake.New(t, "google-client", "google-secret")
	microsoft := oidcfake.NewMicrosoft(t, "ms-client", "ms-secret")
	h, sink := startSignupNode(t, "require_approval = true\n  notify_email = \"ops@example.com\"\n"+twoProviders(t, google, microsoft))
	require.NoError(t, AddUser(context.Background(), h.db.App, operator.SystemTenant, "root@example.com", testPassword, nil))
	google.SignInAs(googleUser("g-root", "root@example.com"))
	op := h.providerLogin(t, "google", "")

	code, out := h.do(t, http.MethodGet, "/signup", "", nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	cfg := data(t, out)
	assert.Equal(t, true, cfg["google_signup"], "older UIs: the first provider")
	assert.Equal(t, "/api/v1/oidc/signup", cfg["google_signup_url"])
	var ids []string
	for _, p := range cfg["oidc_signup_providers"].([]any) {
		m := p.(map[string]any)
		ids = append(ids, m["id"].(string))
		assert.Equal(t, "/api/v1/oidc/signup?provider="+m["id"].(string), m["signup_url"])
	}
	assert.Equal(t, []string{"google", "microsoft"}, ids)

	signup := func(org string) url.Values {
		b := oidcfake.NewBrowser(t)
		cb, err := url.Parse(b.Authorize(t, b.Start(t, h.base+"/oidc/signup?provider=microsoft&organization="+url.QueryEscape(org))))
		require.NoError(t, err)
		target, err := url.Parse(h.base)
		require.NoError(t, err)
		cb.Host = target.Host
		_, frag := b.Callback(t, cb.String())
		return frag
	}

	microsoft.SignInAs(oidcfake.User{TenantID: tenantFabrikam, ObjectID: "00000000-0000-0000-0000-00000000d001", Email: "dana@fabrikam.example",
		Extra: map[string]any{"acct": 0}})
	frag := signup("Dana's Lab")
	assert.NotEmpty(t, frag.Get("confirm"), frag)
	assert.Equal(t, "Dana's Lab", frag.Get("organization_name"))
	assert.Empty(t, queueRows(t, h, op, "awaiting_approval")["dana@fabrikam.example"], "nothing before the code")

	microsoft.SignInAs(microsoftUser(tenantContoso, "00000000-0000-0000-0000-00000000d002", "Dana@Contoso.example"))
	frag = signup("Dana's Lab")
	require.Equal(t, "awaiting_approval", frag.Get("status"), frag)
	assert.Equal(t, "microsoft", frag.Get("provider"))
	assert.Contains(t, sink.last(t, "ops@example.com").body, "Microsoft")
	row := queueRows(t, h, op, "awaiting_approval")["dana@contoso.example"]
	require.NotNil(t, row)
	assert.Equal(t, "microsoft", row["method"])
	code, out = h.do(t, http.MethodPost, "/operator/signups/"+row["id"].(string)+"/approve", op, nil)
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.Contains(t, sink.lastAbout(t, "dana@contoso.example", "is ready").body, "Sign in with Microsoft")

	dana := h.providerLogin(t, "microsoft", "")
	assert.Equal(t, "microsoft", h.me(t, dana)["auth_provider"])
}

// connect connects provider to the account of the session tok (Connect in the profile), as the provider's current
// user.
func (h *nodeFixture) connect(t *testing.T, tok, provider string) {
	t.Helper()
	b := oidcfake.NewBrowser(t)
	code, out := h.browserPostAs(t, b, "/me/oidc-connect", tok, map[string]string{"provider": provider})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	start, err := url.Parse(out["data"].(map[string]any)["url"].(string))
	require.NoError(t, err)
	base, err := url.Parse(h.base)
	require.NoError(t, err)
	cb, err := url.Parse(b.Authorize(t, b.Start(t, base.Scheme+"://"+base.Host+start.RequestURI())))
	require.NoError(t, err)
	cb.Host = base.Host
	_, frag := b.Callback(t, cb.String())
	require.NotEmpty(t, frag.Get("connect"), frag)
	code, out = h.browserPostAs(t, b, "/me/oidc-connect/pending", tok, map[string]string{"code": frag.Get("connect")})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.browserPostAs(t, b, "/me/oidc-connect/finish", tok, map[string]string{"code": frag.Get("connect")})
	require.Equal(t, http.StatusOK, code, out["_raw"])
}

// Pins written by the released version of an issuer replaced before this release: the legacy provider links the
// account by email as the released version did, with or without mail (with mail, the link is emailed); Microsoft
// (not the legacy provider) needs the emailed code, refused without mail.
func TestNodeReleasedPinsKeepLinkingByEmail(t *testing.T) {
	for _, withMail := range []bool{false, true} {
		t.Run(map[bool]string{false: "without smtp", true: "with smtp"}[withMail], func(t *testing.T) {
			google := oidcfake.New(t, "google-client", "google-secret")
			microsoft := oidcfake.NewMicrosoft(t, "ms-client", "ms-secret")
			d := pgtest.New(t)
			seedTenants(t, d)
			ctx := context.Background()
			require.NoError(t, AddUser(ctx, d.App, "a", "olga@example.com", testPassword, nil))
			require.NoError(t, AddUser(ctx, d.App, "a", "mona@example.com", testPassword, nil))
			// pins of the released version's function (four arguments, no group), of an issuer since replaced
			for _, u := range []string{"olga", "mona"} {
				var outcome string
				require.NoError(t, d.App.Get(&outcome, "SELECT outcome FROM rport_oidc_resolve('https://replaced-idp.example', $1, $2, true)",
					"r-"+u, u+"@example.com"))
				require.Equal(t, "linked", outcome)
			}
			extra := twoProviders(t, google, microsoft)
			sink := &mailSink{}
			if withMail {
				signupOverrides.mailer = sink
				t.Cleanup(func() { signupOverrides.mailer = nil })
				extra += "[signup]\n  enabled = true\n  public_url = \"https://ui.example\"\n  mail = \"log\"\n"
			}
			h := startNodeOn(t, d, nodeSettings{extra: extra})

			google.SignInAs(googleUser("g-olga", "olga@example.com"))
			h.providerLogin(t, "google", "")
			if withMail {
				sink.lastAbout(t, "olga@example.com", "was connected to your account")
			}

			microsoft.SignInAs(microsoftUser(tenantContoso, "00000000-0000-0000-0000-00000000a0a0", "mona@example.com"))
			frag, _ := h.providerSignIn(t, "microsoft")
			assert.Empty(t, frag.Get("code"), frag)
			if withMail {
				assert.NotEmpty(t, frag.Get("confirm"), frag)
			} else {
				assert.Equal(t, "email_confirmation_unavailable", frag.Get("error"), frag)
			}
		})
	}
}
