package pgserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	"github.com/pohcee/procy-server/server/operator"
)

// The signup and first sign-in scenarios run alike for a Google user and for a Microsoft work account (Entra ID).
// The one allowed difference: when Microsoft doesn't vouch for the address (or sends none), a code mailed to it is a
// step inside the same signup or sign-in.

// signupVariant is a kind of account the scenarios run with.
type signupVariant struct {
	name, provider string
	// vouched: the provider vouches for the address; noEmail: it sends none (the person types one)
	vouched, noEmail bool
}

var signupVariants = []signupVariant{
	{name: "google", provider: "google", vouched: true},
	{name: "microsoft", provider: "microsoft", vouched: true},
	{name: "microsoft-code", provider: "microsoft"},
	{name: "microsoft-typed", provider: "microsoft", noEmail: true},
}

var acctMember = map[string]any{"acct": 0}

// signInAs makes the person sub with email the current user of the variant's provider.
func (v signupVariant) signInAs(google, microsoft *oidcfake.Server, sub, email string) {
	switch {
	case v.provider == "google":
		google.SignInAs(googleUser(sub, email))
	case v.vouched:
		microsoft.SignInAs(microsoftUser(tenantContoso, sub, email))
	case v.noEmail:
		// a member without a mailbox, of a tenant that verified nothing
		microsoft.SignInAs(oidcfake.User{TenantID: tenantFabrikam, ObjectID: sub, Extra: acctMember})
	default:
		microsoft.SignInAs(oidcfake.User{TenantID: tenantFabrikam, ObjectID: sub, Email: email, Extra: acctMember})
	}
}

// oid returns an object id for person n of a variant.
func oid(n int) string { return fmt.Sprintf("00000000-0000-0000-0000-%012d", n) }

var mailedCode = regexp.MustCompile(`Your code: ([0-9]+)`)

// browserPost sends a JSON POST to h with the browser b's cookies.
func (h *nodeFixture) browserPost(t *testing.T, b *oidcfake.Browser, path string, body any) (int, map[string]any) {
	t.Helper()
	return h.browserPostAs(t, b, path, "", body)
}

// browserPostAs is browserPost with the session token.
func (h *nodeFixture) browserPostAs(t *testing.T, b *oidcfake.Browser, path, token string, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req, err := http.NewRequest(http.MethodPost, h.base+path, bytes.NewReader(raw))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := b.Client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	rb, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	out := map[string]any{"_raw": string(rb)}
	_ = json.Unmarshal(rb, &out)
	return resp.StatusCode, out
}

// through runs a sign-in or signup that starts at path of h as the provider's current user, answers the code step
// when there is one (email: the address the code goes to, typed when the provider sent none), and returns the
// final fragment, whether there was a code step, and the browser.
func (h *nodeFixture) through(t *testing.T, sink *mailSink, path, email string) (url.Values, bool, *oidcfake.Browser) {
	t.Helper()
	b := oidcfake.NewBrowser(t)
	cb, err := url.Parse(b.Authorize(t, b.Start(t, h.base+path)))
	require.NoError(t, err)
	target, err := url.Parse(h.base)
	require.NoError(t, err)
	cb.Host = target.Host
	_, frag := b.Callback(t, cb.String())
	token := frag.Get("confirm")
	if token == "" {
		return frag, false, b
	}
	if frag.Get("needs_email") == "1" {
		code, out := h.browserPost(t, b, "/oidc/confirm/email", map[string]string{"token": token, "email": email})
		require.Equal(t, http.StatusOK, code, out["_raw"])
	} else {
		require.Equal(t, email, frag.Get("email"))
	}
	g := mailedCode.FindStringSubmatch(sink.lastAbout(t, email, "Your code:").body)
	require.NotNil(t, g)
	code, out := h.browserPost(t, b, "/oidc/confirm", map[string]string{"token": token, "code": g[1]})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	loc, err := url.Parse(out["data"].(map[string]any)["location"].(string))
	require.NoError(t, err)
	final, err := url.ParseQuery(loc.EscapedFragment())
	require.NoError(t, err)
	assert.Equal(t, path[:len("/oidc/signup")] == "/oidc/signup", len(loc.Path) > 7 && loc.Path[len(loc.Path)-7:] == "/google",
		"a signup ends on the signup page, a sign-in on the sign-in page: %s", loc)
	return final, true, b
}

// session trades the sign-in code of frag for a session.
func (h *nodeFixture) sessionOf(t *testing.T, b *oidcfake.Browser, frag url.Values) string {
	t.Helper()
	require.NotEmpty(t, frag.Get("code"), frag)
	code, data := h.oidcToken(t, b, frag.Get("code"), "")
	require.Equal(t, http.StatusOK, code, data)
	tok, _ := data["token"].(string)
	require.NotEmpty(t, tok, data)
	return tok
}

const parityLimits = "max_per_ip_per_day = 100\n  max_per_domain_per_day = 100\n"

// startParityNode runs a node with [signup] (settings added), Google and Microsoft, and an operator who signs in
// with Google.
func startParityNode(t *testing.T, settings string) (*nodeFixture, *mailSink, *oidcfake.Server, *oidcfake.Server, string) {
	t.Helper()
	google := oidcfake.New(t, "google-client", "google-secret")
	microsoft := oidcfake.NewMicrosoft(t, "ms-client", "ms-secret")
	h, sink := startSignupNode(t, parityLimits+settings+twoProviders(t, google, microsoft))
	require.NoError(t, AddUser(context.Background(), h.db.App, operator.SystemTenant, "root@example.com", testPassword, nil))
	google.SignInAs(googleUser("g-root", "root@example.com"))
	op := h.providerLogin(t, "google", "")
	return h, sink, google, microsoft, op
}

// A new person and organization, without the signup queue: started from the signup page, signed in afterwards
// (with no further code), procy login, an invited colleague's first sign-in, a second signup of the address, and a
// newcomer at the sign-in page.
func TestNodeSignupParity(t *testing.T) {
	h, sink, google, microsoft, _ := startParityNode(t, "")
	for i, v := range signupVariants {
		t.Run(v.name, func(t *testing.T) {
			n := 100 * (i + 1)
			email := "owner." + v.name + "@corp.example"
			org := "Corp " + v.name

			// a newcomer at the sign-in page: no account (the web UI offers the signup)
			v.signInAs(google, microsoft, oid(n+9), "new."+v.name+"@corp.example")
			frag, coded, _ := h.through(t, sink, "/oidc/login?provider="+v.provider, "new."+v.name+"@corp.example")
			assert.Equal(t, "unknown_account", frag.Get("error"), frag)
			assert.Equal(t, !v.vouched, coded)

			// signup from the signup page
			v.signInAs(google, microsoft, oid(n), email)
			frag, coded, _ = h.through(t, sink, "/oidc/signup?provider="+v.provider+"&organization="+url.QueryEscape(org), email)
			require.Equal(t, "completed", frag.Get("status"), frag)
			assert.Equal(t, !v.vouched, coded, "a code only when the provider doesn't vouch")
			assert.Equal(t, org, frag.Get("organization_name"))
			assert.Equal(t, email, frag.Get("email"))
			assert.Equal(t, v.provider, frag.Get("provider"))
			orgID := frag.Get("organization")
			require.NotEmpty(t, orgID)

			// the first sign-in: no code (the identity was pinned with the account)
			frag, coded, b := h.through(t, sink, "/oidc/login?provider="+v.provider, email)
			assert.False(t, coded)
			tok := h.sessionOf(t, b, frag)
			me := h.me(t, tok)
			assert.Equal(t, email, me["username"])
			assert.Equal(t, v.provider, me["auth_provider"])

			// procy login
			cli := h.cliLogin(t, tok)
			assert.Equal(t, v.provider, h.me(t, cli)["auth_provider"])

			// an invited colleague's first sign-in
			colleague := "colleague." + v.name + "@corp.example"
			code, out := h.do(t, http.MethodPost, "/users", tok, map[string]any{"username": colleague, "sign_in": "oidc", "groups": []string{"Viewers"}})
			require.Equal(t, http.StatusCreated, code, out["_raw"])
			v.signInAs(google, microsoft, oid(n+1), colleague)
			frag, coded, b = h.through(t, sink, "/oidc/login?provider="+v.provider, colleague)
			assert.Equal(t, !v.vouched, coded)
			assert.Equal(t, colleague, h.me(t, h.sessionOf(t, b, frag))["username"])

			// the address has an account: sign in instead (another account of the provider with the address too)
			v.signInAs(google, microsoft, oid(n), email)
			frag, _, _ = h.through(t, sink, "/oidc/signup?provider="+v.provider+"&organization=Again", email)
			assert.Equal(t, "account_exists", frag.Get("error"), frag)
			assert.Equal(t, "Again", frag.Get("organization_name"), "the signup page keeps what was entered")
			v.signInAs(google, microsoft, oid(n+2), email)
			frag, _, _ = h.through(t, sink, "/oidc/signup?provider="+v.provider+"&organization=Again", email)
			assert.Equal(t, "account_exists", frag.Get("error"), frag)
		})
	}
}

// With the signup queue: the signup waits for an operator, who sees the provider and (Microsoft) the tenant and
// object id; once approved, the person signs in.
func TestNodeSignupParityQueue(t *testing.T) {
	h, sink, google, microsoft, op := startParityNode(t, "require_approval = true\n  notify_email = \"ops@example.com\"\n")
	for i, v := range signupVariants {
		t.Run(v.name, func(t *testing.T) {
			n := 1000 * (i + 1)
			email := "lead." + v.name + "@lab.example"
			v.signInAs(google, microsoft, oid(n), email)
			frag, coded, _ := h.through(t, sink, "/oidc/signup?provider="+v.provider+"&organization="+url.QueryEscape("Lab "+v.name), email)
			require.Equal(t, "awaiting_approval", frag.Get("status"), frag)
			assert.Equal(t, !v.vouched, coded)
			sink.lastAbout(t, email, "waiting for approval")

			// nothing exists before the approval
			frag, _, _ = h.through(t, sink, "/oidc/login?provider="+v.provider, email)
			assert.Equal(t, "unknown_account", frag.Get("error"), frag)

			row := queueRows(t, h, op, "awaiting_approval")[email]
			require.NotNil(t, row)
			if v.provider == "microsoft" {
				assert.Equal(t, "microsoft", row["method"])
				assert.Equal(t, oid(n), row["idp_subject"])
				assert.NotEmpty(t, row["idp_tenant"])
			}
			assert.Equal(t, !v.vouched, row["email_confirmed"], "the queue says a code confirmed the address")
			code, out := h.do(t, http.MethodPost, "/operator/signups/"+row["id"].(string)+"/approve", op, nil)
			require.Equal(t, http.StatusCreated, code, out["_raw"])

			frag, coded, b := h.through(t, sink, "/oidc/login?provider="+v.provider, email)
			assert.False(t, coded, "pinned when the organization was created")
			assert.Equal(t, v.provider, h.me(t, h.sessionOf(t, b, frag))["auth_provider"])
		})
	}
}

// A Microsoft tenant whose administrator must approve the app first: the signup ends with that, keeping the
// organization name; the administrator's approval returns to the signup page; the person finishes later.
func TestNodeSignupAfterAdminConsent(t *testing.T) {
	h, sink, google, microsoft, _ := startParityNode(t, "")
	v := signupVariants[2]
	v.signInAs(google, microsoft, oid(7), "ida@corp.example")
	microsoft.DenyWith = [2]string{"consent_required", "AADSTS65001: The user or administrator has not consented to use the application."}
	frag, _, _ := h.through(t, sink, "/oidc/signup?provider=microsoft&organization="+url.QueryEscape("Ida's Org"), "ida@corp.example")
	assert.Equal(t, "admin_consent_required", frag.Get("error"), frag)
	assert.Equal(t, "Ida's Org", frag.Get("organization_name"))
	assert.Equal(t, "microsoft", frag.Get("provider"))
	microsoft.DenyWith = [2]string{}

	// the administrator approves, from the signup page
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noRedirect.Get(h.base + "/oidc/admin-consent?provider=microsoft&signup=1")
	require.NoError(t, err)
	resp.Body.Close()
	loc, err := url.Parse(resp.Header.Get("Location"))
	require.NoError(t, err)
	resp, err = noRedirect.Get(h.base + "/oidc/callback?admin_consent=True&tenant=" + tenantFabrikam + "&state=" + url.QueryEscape(loc.Query().Get("state")))
	require.NoError(t, err)
	resp.Body.Close()
	back, err := url.Parse(resp.Header.Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/auth/signup/google", back.Path, "back to the signup page")
	f, err := url.ParseQuery(back.EscapedFragment())
	require.NoError(t, err)
	assert.Equal(t, "granted", f.Get("admin_consent"))

	// later: the same signup, finished
	frag, coded, _ := h.through(t, sink, "/oidc/signup?provider=microsoft&organization="+url.QueryEscape("Ida's Org"), "ida@corp.example")
	assert.True(t, coded)
	assert.Equal(t, "completed", frag.Get("status"), frag)
}

// One organization with people of both providers, both ways round: signed up with Microsoft then a Google member
// added, and signed up with Google then a Microsoft member added; each newcomer signs in with their own provider,
// and an account of another organization, invited, accepts and signs in to the organization with its provider.
func TestNodeOneOrganizationBothProviders(t *testing.T) {
	h, sink, google, microsoft, _ := startParityNode(t, "")
	byProvider := map[string]signupVariant{"google": signupVariants[0], "microsoft": signupVariants[1]}
	for i, dir := range [][2]string{{"microsoft", "google"}, {"google", "microsoft"}} {
		owner, member := byProvider[dir[0]], byProvider[dir[1]]
		t.Run(dir[0]+" then "+dir[1], func(t *testing.T) {
			n := 50000 * (i + 1)
			ownerEmail := "owner@" + dir[0] + "-first.example"
			org := "Both " + dir[0] + " first"
			owner.signInAs(google, microsoft, oid(n), ownerEmail)
			frag, _, _ := h.through(t, sink, "/oidc/signup?provider="+owner.provider+"&organization="+url.QueryEscape(org), ownerEmail)
			require.Equal(t, "completed", frag.Get("status"), frag)
			orgID := frag.Get("organization")
			frag, _, b := h.through(t, sink, "/oidc/login?provider="+owner.provider, ownerEmail)
			tok := h.sessionOf(t, b, frag)
			assert.Equal(t, owner.provider, h.me(t, tok)["auth_provider"])

			// a new member who signs in with the other provider
			newcomer := "new@" + dir[0] + "-first.example"
			code, out := h.do(t, http.MethodPost, "/users", tok, map[string]any{"username": newcomer, "sign_in": "oidc", "groups": []string{"Viewers"}})
			require.Equal(t, http.StatusCreated, code, out["_raw"])
			member.signInAs(google, microsoft, oid(n+1), newcomer)
			frag, _, b = h.through(t, sink, "/oidc/login?provider="+member.provider, newcomer)
			mt := h.sessionOf(t, b, frag)
			me := h.me(t, mt)
			assert.Equal(t, newcomer, me["username"])
			assert.Equal(t, member.provider, me["auth_provider"])

			// an account of another organization (signed up with the other provider) is invited and accepts
			guest := "guest@" + dir[1] + "-elsewhere.example"
			member.signInAs(google, microsoft, oid(n+2), guest)
			frag, _, _ = h.through(t, sink, "/oidc/signup?provider="+member.provider+"&organization="+url.QueryEscape("Elsewhere "+dir[1]), guest)
			require.Equal(t, "completed", frag.Get("status"), frag)
			code, out = h.do(t, http.MethodPost, "/organization/members", tok, map[string]any{"username": guest, "groups": []string{"Viewers"}})
			require.Equal(t, http.StatusCreated, code, out["_raw"])
			frag, _, b = h.through(t, sink, "/oidc/login?provider="+member.provider, guest)
			gt := h.sessionOf(t, b, frag)
			code, out = h.do(t, http.MethodPost, "/me/invitations/"+orgID, gt, nil)
			require.Equal(t, http.StatusOK, code, out["_raw"])
			frag, _, b = h.through(t, sink, "/oidc/login?provider="+member.provider, guest)
			code, data := h.oidcToken(t, b, frag.Get("code"), orgID)
			require.Equal(t, http.StatusOK, code, data)
			in := data["token"].(string)
			me = h.me(t, in)
			assert.Equal(t, guest, me["username"])
			assert.Equal(t, member.provider, me["auth_provider"])

			// the organization lists both providers
			code, out = h.do(t, http.MethodGet, "/users", tok, nil)
			require.Equal(t, http.StatusOK, code, out["_raw"])
			providers := map[string]any{}
			for _, u := range out["data"].([]any) {
				m := u.(map[string]any)
				providers[m["username"].(string)] = m["oidc_providers"]
			}
			assert.Equal(t, []any{owner.provider}, providers[ownerEmail])
			assert.Equal(t, []any{member.provider}, providers[newcomer])
			assert.Equal(t, []any{member.provider}, providers[guest])
		})
	}
}
