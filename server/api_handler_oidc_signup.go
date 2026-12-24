package chserver

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/signup"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/i18n"
)

// Signup with Google, Microsoft or another provider ([signup] and [oidc]; operator console design, Part 3): the
// account's email, verified by the provider, replaces the emailed link. GET /oidc/signup?provider=…&organization=…
// starts an ordinary OIDC sign-in whose return_to is
// oidcSignupReturn with the organization's name; the callback, seeing it, hands the verified email to the signup
// service instead of signing in (no account is created before an operator approves) and sends the browser to the
// web UI's oidcSignupUIPath with the outcome in the fragment.

const (
	// oidcSignupReturn marks a pending sign-in as a signup; the organization name follows, query-escaped.
	oidcSignupReturn = "/auth/signup/google?organization="
	// oidcSignupUIPath is the page of the web UI a signup through a provider ends on (named after the first one).
	oidcSignupUIPath = "/auth/signup/google"
)

// Reasons a signup through a provider ends with (#error=…), besides the sign-in's own.
const (
	oidcErrAccountExists = "account_exists"
	oidcErrRateLimited   = "rate_limited"
	oidcErrInvalid       = "invalid"
	oidcErrDomainRefused = "domain_refused"
)

// oidcSignupTarget marks a request whose outcome goes to the signup page (oidcRedirect); oidcSignupOrg carries the
// organization name the person entered, which every outcome hands back.
type (
	oidcSignupTarget struct{}
	oidcSignupOrg    struct{}
)

func withOIDCSignupTarget(req *http.Request, org string) *http.Request {
	ctx := context.WithValue(req.Context(), oidcSignupTarget{}, true)
	if org != "" {
		ctx = context.WithValue(ctx, oidcSignupOrg{}, org)
	}
	return req.WithContext(ctx)
}

// oidcUIURL is the page of the web UI the outcome of req goes to: the sign-in callback page, or the signup page.
func (al *APIListener) oidcUIURL(req *http.Request) string {
	if v, _ := req.Context().Value(oidcSignupTarget{}).(bool); v {
		return strings.TrimRight(al.oidcLogin.cfg.UIURL, "/") + oidcSignupUIPath
	}
	return al.oidcLogin.cfg.UIReturnURL()
}

// signupOrganization returns the organization name of a pending sign-in that is a signup.
func signupOrganization(returnTo string) (string, bool) {
	rest, ok := strings.CutPrefix(returnTo, oidcSignupReturn)
	if !ok {
		return "", false
	}
	org, err := url.QueryUnescape(rest)
	if err != nil {
		return "", false
	}
	return org, true
}

// oidcSignupLanguageCookie keeps the language a signup through a provider asked for (?language=) until the signup is
// recorded, and for the emailed code on the way. Not in the return_to: nodes of the previous release finish the flow
// (in English).
const oidcSignupLanguageCookie = "procy_signup_language"

// oidcSignupLanguageTTL is how long the language cookie lives: a sign-in, then perhaps an emailed code.
const oidcSignupLanguageTTL = oidc.LoginTTL + oidc.ConfirmationTTL

func (al *APIListener) signupLanguageCookieName() string {
	if al.oidcLogin.secure() {
		return oidcHostPrefix + oidcSignupLanguageCookie
	}
	return oidcSignupLanguageCookie
}

// setSignupLanguage keeps the language of ?language= in the cookie, or clears one an earlier signup left.
func (al *APIListener) setSignupLanguage(w http.ResponseWriter, req *http.Request) {
	l := i18n.Parse(req.URL.Query().Get("language"))
	//nolint:gosec // G124: HttpOnly and SameSite are set; Secure (and the __Host- prefix) whenever the server is reached over https
	c := &http.Cookie{Name: al.signupLanguageCookieName(), Value: string(l), Path: "/", MaxAge: int(oidcSignupLanguageTTL / time.Second),
		HttpOnly: true, Secure: al.oidcLogin.secure(), SameSite: http.SameSiteLaxMode}
	if l == "" {
		if _, err := req.Cookie(c.Name); err != nil {
			return
		}
		c.Value, c.MaxAge = "", -1
	}
	http.SetCookie(w, c)
}

// oidcEmailLanguage is the language of an email during a sign-in that returns to returnTo: for a signup the one it
// asked for (the cookie), else the browser's (Accept-Language), else English.
func (al *APIListener) oidcEmailLanguage(req *http.Request, returnTo string) i18n.Lang {
	if _, ok := signupOrganization(returnTo); ok {
		if c, err := req.Cookie(al.signupLanguageCookieName()); err == nil {
			if l := i18n.Parse(c.Value); l != "" {
				return l
			}
		}
	}
	return i18n.FromAcceptLanguage(req.Header.Get("Accept-Language")).OrEnglish()
}

// handleOIDCSignup handles GET /oidc/signup?provider=…&organization=…&language=…: it starts a signup through the
// provider (without provider, the first one).
func (al *APIListener) handleOIDCSignup(w http.ResponseWriter, req *http.Request) {
	req = withOIDCSignupTarget(req, "")
	al.setSignupLanguage(w, req)
	org, err := signup.CheckOrganizationName(req.URL.Query().Get("organization"))
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		al.oidcRedirect(w, req, url.Values{"error": {oidcErrInvalid}, "error_description": {"Enter the name of your organization (1 to 100 characters, no control characters)."}})
		return
	}
	al.startOIDC(w, withOIDCSignupTarget(req, org), oidcSignupReturn+url.QueryEscape(org))
}

// signupMethod is how a signup through the provider proved its email (the signup queue shows it).
func signupMethod(p chconfig.OIDCProvider) string {
	switch p.Type {
	case chconfig.OIDCTypeGoogle:
		return signup.MethodGoogle
	case chconfig.OIDCTypeMicrosoft:
		return signup.MethodMicrosoft
	}
	return signup.MethodOIDC
}

// oidcSignupFinish hands the identity of a signup's sign-in, whose email the provider vouched for or a code
// confirmed, to the signup service: a Microsoft signup is a Google signup with, at most, that code.
func (al *APIListener) oidcSignupFinish(w http.ResponseWriter, req *http.Request, p *oidc.Provider, id *oidc.Identity, org string) {
	switch {
	case !id.Linkable && p.Config().Type != chconfig.OIDCTypeGoogle:
		// not reached: an address that isn't vouched for is confirmed first (oidcVerified)
		al.oidcFail(w, req, oidcErrUnverifiedDomain, unverifiedDomainText(al.oidcLogin.name(p.ID()), p.Config().Type == chconfig.OIDCTypeMicrosoft, id), oidcWho(p, id), "not linkable (signup)")
		return
	case !id.Linkable:
		// the account could never sign in with Google (see oidc.LinkableEmail)
		al.oidcFail(w, req, oidcErrUnmanagedEmail, "Google doesn't manage the address "+id.Email+
			" of this Google account, so it can't sign in with Google. Sign up with the email form instead, or use a Gmail or Google Workspace account.",
			id.Email, "not linkable (signup)")
		return
	}
	// the audit names a Microsoft account by its tenant and object id, as sign-ins do
	who := oidcWho(p, id)
	res, err := al.signup.RequestVerified(req.Context(), id.Email, org, signupMethod(p.Config()), chshare.RemoteIP(req),
		signup.ProviderIdentity{Issuer: id.Issuer, Subject: id.Subject, Group: id.Group, TenantID: id.TenantID, Confirmed: id.Confirmed},
		al.oidcEmailLanguage(req, oidcSignupReturn))
	switch {
	case errors.Is(err, signup.ErrAccountExists), errors.Is(err, signup.ErrConflict):
		al.oidcFail(w, req, oidcErrAccountExists, "There is already an account for "+id.Email+". Sign in instead.", who, "signup: "+err.Error())
		return
	case errors.Is(err, signup.ErrRateLimited):
		al.oidcFail(w, req, oidcErrRateLimited, "Too many signups from here today. Try again tomorrow.", who, "signup: rate limited")
		return
	case errors.Is(err, signup.ErrDomain):
		al.oidcFail(w, req, oidcErrDomainRefused, "Signups from this email domain aren't accepted.", who, "signup: domain refused")
		return
	case errors.Is(err, signup.ErrInvalid):
		al.oidcFail(w, req, oidcErrInvalid, "The signup is not valid: "+strings.TrimPrefix(err.Error(), signup.ErrInvalid.Error()+": ")+".", who, "signup: "+err.Error())
		return
	case err != nil:
		al.oidcFail(w, req, oidcErrServer, "The signup failed. Try again later.", who, "signup: "+err.Error())
		return
	}
	params := url.Values{"status": {res.Status}, "organization_name": {res.OrganizationName}, "email": {res.Username}, "provider": {p.ID()}}
	if res.Organization != "" {
		params.Set("organization", res.Organization)
	}
	al.oidcRedirect(w, req, params)
}
