package chserver

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/notifications/channels/rmailer"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/signup"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/tenant"
)

// Confirming an address the provider doesn't vouch for (docs: oidc.md, "When the provider doesn't vouch for the
// address"). A Microsoft account whose tenant didn't verify its email's domain, a guest, a generic provider without
// email_verified, or an account without an email address: instead of refusing, the callback mails a short-lived
// code to the address (or to one the person types, POST /oidc/confirm/email) and the web UI asks for it in the same
// browser (POST /oidc/confirm). The right code ends the sign-in or the signup as a vouched-for address would; the
// identity is pinned, so later sign-ins need no code. Google's rules are unchanged: it never gets here.
//
// The code page (POST /oidc/confirm/info) and the email show, from what the provider sent and never from the URL,
// which provider account is asking, and say that the code lets that account sign in as the owner of the address:
// the mailbox is what proves the address.
//
// Connecting a provider from a session (Connect in the profile): POST /me/oidc-connect starts it for the session's
// account (a session signed in on the website, recently) and binds it to the browser (cookie), GET
// /oidc/login?connect=… from that browser goes to the provider, the callback hands the web UI a connection code,
// the web UI shows the provider account (POST /me/oidc-connect/pending) and, on a click, POST
// /me/oidc-connect/finish (the same session and browser) pins the identity, whatever its email.

const (
	// confirmCodeDigits is the length of an emailed confirmation code.
	confirmCodeDigits = 6
	// Confirmation codes within oidc.ConfirmationWindow: per address, per provider identity, per client address.
	confirmLimitEmail    = 5
	confirmLimitIdentity = 5
	confirmLimitIP       = 20
	// connectRecent is how recent the sign-in of a session that connects a provider must be.
	connectRecent = 15 * time.Minute
	// connectStartTTL is how long the start of a connection waits for the browser to go to the provider.
	connectStartTTL = 2 * time.Minute

	errCodeInvalidCode         = "invalid_code"
	errCodeConfirmationExpired = "confirmation_expired"
	errCodeConfirmationLimited = "confirmation_limited"
	errCodeInvalidEmail        = "invalid_email"
	errCodeDomainNotAllowed    = "domain_not_allowed"
	errCodeReauthRequired      = "reauth_required"
	errCodeAlreadyLinked       = "already_linked"
	errCodeConnectMismatch     = "connect_mismatch"
	errCodeConnectExpired      = "connect_expired"
	errCodeAccountMismatch     = "account_mismatch"

	// maxMailText bounds what a request or a provider supplies to an email (the browser, an account's name).
	maxMailText = 200
)

// oidcMailOverride replaces the mailer of confirmation codes and link notices (tests).
var oidcMailOverride signup.Mailer

// oidcMail returns the mailer of confirmation codes and link notices: the signup emails' ([signup] mail), else the
// server's [smtp]; nil when the server can't send email.
func (al *APIListener) oidcMail() signup.Mailer {
	if oidcMailOverride != nil {
		return oidcMailOverride
	}
	if al.signup != nil {
		if m := al.signup.Mailer(); m != nil {
			return m
		}
	}
	if al.oidcSMTP != nil {
		return al.oidcSMTP
	}
	return nil
}

// initOIDCMail sets up the [smtp] mailer of OIDC sign-in, when [smtp] is usable.
func (al *APIListener) initOIDCMail() {
	if c, err := rmailer.ConfigFromSMTPConfig(al.config.SMTP); err == nil {
		al.oidcSMTP = signup.SMTPMailer{M: rmailer.NewRMailer(c, al.Logger.Fork("smtp"))}
	}
}

// serviceName names this server in emails: the host of its web UI.
func (al *APIListener) serviceName(l i18n.Lang) string {
	if u, err := url.Parse(al.oidcLogin.cfg.UIURL); err == nil && u.Host != "" {
		return i18n.Sprintf(l, "Procy at %s", u.Host)
	}
	return "Procy"
}

// providerAccount describes the provider account of id in an email, from what the provider sent: one indented
// line each for its address (or sign-in name), the name it gives itself (quoted, at most oidc.MaxDisplayName
// characters, never mixed with the address or the tenant) and, for Microsoft, its tenant.
func providerAccount(l i18n.Lang, p *oidc.Provider, id *oidc.Identity) string {
	name := p.Config().Name()
	who := mailText(id.Account)
	if who == "" {
		who = mailText(id.Email)
	}
	var b strings.Builder
	if who != "" {
		b.WriteString(i18n.Sprintf(l, "  %s account: %s\n", name, who))
	} else {
		b.WriteString(i18n.Sprintf(l, "  %s account: one without an email address\n", name))
	}
	if n := shownName(id.DisplayName); n != "" {
		b.WriteString(i18n.Sprintf(l, "  Name: \"%s\"\n", n))
	}
	if p.Config().Type == chconfig.OIDCTypeMicrosoft {
		b.WriteString(i18n.Sprintf(l, "  Microsoft Entra tenant: %s\n", mailText(id.TenantID)))
		if who == "" {
			b.WriteString(i18n.Sprintf(l, "  Object id: %s\n", mailText(id.Subject)))
		}
	}
	return b.String()
}

// shownName is the name an account gives itself as an email quotes it: at most oidc.MaxDisplayName characters, no
// double quote of its own.
func shownName(s string) string {
	return oidc.ShownText(strings.ReplaceAll(s, `"`, "'"), oidc.MaxDisplayName)
}

// mailText makes s fit for one line of an email: control characters out, at most maxMailText characters.
func mailText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > maxMailText {
		s = string(r[:maxMailText]) + "…"
	}
	return strings.TrimSpace(s)
}

// confirmMail is the email with a confirmation code for email, asked for by the request req: it names the provider
// account asking and says what the code does, with the request's time, address and browser.
func (al *APIListener) confirmMail(l i18n.Lang, req *http.Request, p *oidc.Provider, id *oidc.Identity, email, code string) (subject, body string) {
	service := al.serviceName(l)
	browser := mailText(req.UserAgent())
	if browser == "" {
		browser = i18n.T(l, "unknown")
	}
	subject = i18n.Sprintf(l, "Your code for %s", service)
	body = i18n.Sprintf(l, `Someone is signing in to %s with this %s account and asked to use this email address, %s:

%s
Entering the code lets that %s account sign in to %s as you, the owner of %s. Enter it only if that account is
yours and you are signing in right now.

Your code: %s

It works for %d minutes, on the page that asked for it, in the same browser.

The request: %s, from %s, browser: %s.

Never give this code to anyone and never enter it on a page you didn't open yourself: %s never asks for it by
email, phone or chat. If you didn't just sign in, ignore this email: nothing changes without the code.
`, service, p.Config().Name(), email, providerAccount(l, p, id), p.Config().Name(), service, email, code, int(oidc.ConfirmationTTL/time.Minute),
		al.oidcLogin.now().UTC().Format("2006-01-02 15:04 MST"), chshare.RemoteIP(req), browser, service)
	return subject, body
}

// confirmLimits are the limits of confirmations: per address, per provider identity, per client address.
func (al *APIListener) confirmLimits() oidc.ConfirmationLimits {
	return oidc.ConfirmationLimits{Since: al.oidcLogin.now().Add(-oidc.ConfirmationWindow), Email: confirmLimitEmail,
		Identity: confirmLimitIdentity, IP: confirmLimitIP}
}

// oidcConfirm starts the confirmation of the address of id (none: the person types one): the same answer whether
// or not an account has the address.
func (al *APIListener) oidcConfirm(w http.ResponseWriter, req *http.Request, provider *oidc.Provider, id *oidc.Identity, p oidcPending) {
	o := al.oidcLogin
	ctx := req.Context()
	who := oidcWho(provider, id)
	name := o.name(provider.ID())
	if p.legacyCookie {
		// started on a node of the previous release, whose cookie isn't good enough to bind a confirmation
		al.oidcFail(w, req, oidcErrInvalidState, "The sign-in was interrupted by an update of the server. Start again.", who,
			"confirmation of a sign-in bound by the previous release's cookie")
		return
	}
	mailer := al.oidcMail()
	if mailer == nil {
		if id.Email == "" {
			al.oidcFail(w, req, oidcErrEmailRequired, name+" didn't send an email address for this account, and this server can't send email to confirm one. "+
				"Sign in with your password, or ask an administrator of this server.", who, "no email claim and no mailer")
			return
		}
		al.oidcFail(w, req, oidcErrConfirmUnavailable, name+" doesn't confirm that "+id.Email+" is yours, and this server can't send email to confirm it. "+
			"Sign in with your password, or ask an administrator of this server.", who, "email not vouched for and no mailer")
		return
	}
	email := ""
	if id.Email != "" {
		var ok bool
		if email, ok = oidc.NormalizeEmail(id.Email); !ok || !plainAddress(email) {
			al.oidcFail(w, req, oidcErrInvalidEmail, "The address "+id.Email+" can't be used here.", who, "email not plain ASCII")
			return
		}
	}
	token, err := oidc.RandomToken()
	binding := ""
	if err == nil {
		// the confirmation's own cookie (oidcFlow): a second confirmation in another tab keeps it
		binding, err = o.bind(w, req, flowConfirm)
	}
	code := ""
	if err == nil && email != "" {
		code, err = oidc.RandomDigits(confirmCodeDigits)
	}
	if err != nil {
		al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", who, err.Error())
		return
	}
	now := o.now()
	c := oidc.Confirmation{TokenHash: oidc.Hash(token), BindingHash: oidc.Hash(binding), Provider: provider.ID(), Issuer: id.Issuer,
		Subject: id.Subject, Email: email, Group: id.Group, TenantID: id.TenantID, ReturnTo: p.returnTo,
		IP: oidc.ConfirmationIP(chshare.RemoteIP(req)), Account: id.Account, DisplayName: id.DisplayName, CreatedAt: now,
		ExpiresAt: now.Add(oidc.ConfirmationTTL)}
	if code != "" {
		c.CodeHash = oidc.ConfirmationCode(token, code)
	}
	switch err := o.store.ReserveConfirmation(ctx, c, al.confirmLimits()); {
	case errors.Is(err, oidc.ErrLimited):
		al.oidcFail(w, req, oidcErrConfirmLimited, "Too many codes were asked for. Wait an hour, then try again.", who, "confirmation codes limited")
		return
	case err != nil:
		al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", who, err.Error())
		return
	}
	if code != "" {
		subject, body := al.confirmMail(al.oidcEmailLanguage(req, p.returnTo), req, provider, id, email, code)
		if err := mailer.Send(ctx, email, subject, body); err != nil {
			al.oidcFail(w, req, oidcErrConfirmFailed, "The code could not be sent. Try again later.", who, "send the code: "+err.Error())
			return
		}
	}
	al.auditOIDCAs(req, who, "confirmation_sent", email)
	al.Infof("oidc: %s sign-in of %q: the address isn't vouched for, a code was sent to %q", provider.ID(), who, email)
	params := url.Values{"confirm": {token}, "provider": {provider.ID()}}
	if email != "" {
		params.Set("email", email)
	} else {
		params.Set("needs_email", "1")
	}
	if org, ok := req.Context().Value(oidcSignupOrg{}).(string); ok {
		params.Set("organization_name", org)
	}
	al.oidcRedirect(w, req, params)
}

// plainAddress reports whether email is one plain address (no name, no comments).
func plainAddress(email string) bool {
	a, err := mail.ParseAddress(email)
	return err == nil && a.Address == email && a.Name == "" && strings.Count(email, "@") == 1 &&
		strings.Contains(email[strings.Index(email, "@"):], ".")
}

// auditOIDCAs writes action to the audit log as who.
func (al *APIListener) auditOIDCAs(req *http.Request, who, action, id string) {
	al.auditOIDC(req.WithContext(api.WithUser(req.Context(), who)), action, id)
}

// locationWriter keeps the redirect a handler answers with, for an API call that answers with its location.
type locationWriter struct {
	http.ResponseWriter
	redirected bool
}

func (l *locationWriter) WriteHeader(code int) {
	if code >= 300 && code < 400 {
		l.redirected = true
		return
	}
	l.ResponseWriter.WriteHeader(code)
}

func (l *locationWriter) Write(b []byte) (int, error) {
	if l.redirected {
		return len(b), nil
	}
	return l.ResponseWriter.Write(b)
}

type oidcConfirmRequest struct {
	Token string `json:"token"`
	Code  string `json:"code"`
	Email string `json:"email"`
}

// oidcAccountInfo is the provider account a code page or a pending connection shows: from what the provider sent,
// never from the URL.
type oidcAccountInfo struct {
	Provider      string     `json:"provider"`
	ProviderLabel string     `json:"provider_label"`
	ProviderType  string     `json:"provider_type"`
	Account       string     `json:"account"`
	DisplayName   string     `json:"display_name"`
	Tenant        string     `json:"tenant"`
	Email         string     `json:"email"`
	NeedsEmail    bool       `json:"needs_email,omitempty"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
}

// handleOIDCConfirmInfo handles POST /oidc/confirm/info {token}: what the code page shows of a confirmation, for
// the browser that started it: which provider account asks to sign in as which address.
func (al *APIListener) handleOIDCConfirmInfo(w http.ResponseWriter, req *http.Request) {
	o := al.oidcLogin
	w.Header().Set("Cache-Control", "no-store")
	var in oidcConfirmRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	binding := al.browserBinding(req, flowConfirm)
	var c *oidc.Confirmation
	err := oidc.ErrNotFound
	if binding != "" {
		c, err = o.store.GetConfirmation(req.Context(), oidc.Hash(in.Token), oidc.Hash(binding), o.now())
	}
	if errors.Is(err, oidc.ErrNotFound) || errors.Is(err, oidc.ErrOtherBrowser) {
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConfirmationExpired, "The sign-in expired: start again.")
		return
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	provider, ok := o.provider(c.Provider)
	if !ok {
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConfirmationExpired, "This sign-in option isn't offered here any more.")
		return
	}
	exp := c.ExpiresAt.UTC()
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(oidcAccountInfo{Provider: provider.ID(), ProviderLabel: provider.Config().Name(),
		ProviderType: provider.Config().Type, Account: c.Account, DisplayName: oidc.ShownText(c.DisplayName, oidc.MaxDisplayName), Tenant: c.TenantID, Email: c.Email,
		NeedsEmail: c.Email == "", ExpiresAt: &exp}))
}

// handleOIDCConfirm handles POST /oidc/confirm {token, code}: the code mailed for a confirmation, from the browser
// that started its sign-in. The right code ends the sign-in or signup: the answer is where the browser goes next
// ({location}: the web UI with a sign-in code, a signup's outcome, or an error in the fragment).
func (al *APIListener) handleOIDCConfirm(w http.ResponseWriter, req *http.Request) {
	o := al.oidcLogin
	ctx := req.Context()
	w.Header().Set("Cache-Control", "no-store")
	var in oidcConfirmRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	binding := al.browserBinding(req, flowConfirm)
	if binding == "" {
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConfirmationExpired, "The code expired or was used up: start again.")
		return
	}
	code := strings.NewReplacer(" ", "", "-", "").Replace(in.Code)
	c, left, err := o.store.TryConfirmation(ctx, oidc.Hash(in.Token), oidc.Hash(binding), oidc.ConfirmationCode(in.Token, code), o.now())
	switch {
	case errors.Is(err, oidc.ErrWrongCode):
		al.auditOIDCAs(req, "", "confirmation_wrong_code", oidc.Hash(in.Token)[:12])
		al.jsonErrorResponseWithErrCode(w, http.StatusBadRequest, errCodeInvalidCode, fmt.Sprintf("%d attempts left.", left))
		return
	case errors.Is(err, oidc.ErrNotFound):
		// a made-up token: it counts for the IP ban
		al.handleBannedIPs(req, false)
		fallthrough
	case errors.Is(err, oidc.ErrOtherBrowser), errors.Is(err, oidc.ErrExpired):
		// another browser's (or this one's cookie expired): refused, but no guess
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConfirmationExpired, "The code expired or was used up: start again.")
		return
	case err != nil:
		al.jsonError(w, err)
		return
	}
	provider, ok := o.provider(c.Provider)
	if !ok {
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConfirmationExpired, "This sign-in option isn't offered here any more.")
		return
	}
	req = withOIDCProvider(req, provider.ID())
	if org, ok := signupOrganization(c.ReturnTo); ok && al.signup != nil {
		req = withOIDCSignupTarget(req, org)
	}
	id := c.Identity()
	al.auditOIDCAs(req, oidcWho(provider, &id), "confirmation_confirmed", c.Email)
	lw := &locationWriter{ResponseWriter: w}
	al.oidcFinish(lw, req, provider, &id, oidcPending{returnTo: c.ReturnTo})
	location := w.Header().Get("Location")
	w.Header().Del("Location")
	if !lw.redirected || location == "" {
		al.jsonErrorResponseWithTitle(w, http.StatusInternalServerError, "the sign-in could not be finished")
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]string{"location": location}))
}

// handleOIDCConfirmEmail handles POST /oidc/confirm/email {token, email}: the work address the person typed for a
// confirmation whose provider sent none. A code is mailed to it; the address is trusted only once the code comes
// back (POST /oidc/confirm). Once per confirmation.
func (al *APIListener) handleOIDCConfirmEmail(w http.ResponseWriter, req *http.Request) {
	o := al.oidcLogin
	ctx := req.Context()
	w.Header().Set("Cache-Control", "no-store")
	var in oidcConfirmRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	email, ok := oidc.NormalizeEmail(in.Email)
	if !ok || !plainAddress(email) {
		al.jsonErrorResponseWithErrCode(w, http.StatusBadRequest, errCodeInvalidEmail, "Enter one email address, like name@example.com.")
		return
	}
	mailer := al.oidcMail()
	if mailer == nil {
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConfirmationExpired, "This server can't send email.")
		return
	}
	code, err := oidc.RandomDigits(confirmCodeDigits)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	c, err := o.store.SetConfirmationEmail(ctx, oidc.Hash(in.Token), oidc.Hash(al.browserBinding(req, flowConfirm)), email,
		oidc.ConfirmationCode(in.Token, code), oidc.ConfirmationIP(chshare.RemoteIP(req)), o.now(), al.confirmLimits())
	switch {
	case errors.Is(err, oidc.ErrNotFound):
		al.handleBannedIPs(req, false)
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConfirmationExpired, "The sign-in expired: start again.")
		return
	case errors.Is(err, oidc.ErrOtherBrowser):
		// another browser's (or this one's cookie expired): refused, but no guess
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConfirmationExpired, "The sign-in expired: start again.")
		return
	case errors.Is(err, oidc.ErrLimited):
		al.jsonErrorResponseWithErrCode(w, http.StatusTooManyRequests, errCodeConfirmationLimited, "Too many codes were asked for. Wait an hour.")
		return
	case err != nil:
		al.jsonError(w, err)
		return
	}
	provider, ok := o.provider(c.Provider)
	if !ok {
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConfirmationExpired, "This sign-in option isn't offered here any more.")
		return
	}
	id := c.Identity()
	if !provider.DomainAllowed(id) {
		// the confirmation has an address now and no code was sent: it can't be used any more
		al.jsonErrorResponseWithErrCode(w, http.StatusBadRequest, errCodeDomainNotAllowed, "Accounts of this domain can't sign in here.")
		return
	}
	id.Email = "" // the email says which account asked: the provider sent none
	subject, body := al.confirmMail(al.oidcEmailLanguage(req, c.ReturnTo), req, provider, &id, email, code)
	if err := mailer.Send(ctx, email, subject, body); err != nil {
		al.Errorf("oidc: send the confirmation code to %q: %v", email, err)
		al.jsonErrorResponseWithTitle(w, http.StatusBadGateway, "The code could not be sent. Try again later.")
		return
	}
	req = withOIDCProvider(req, provider.ID())
	al.auditOIDCAs(req, oidcWho(provider, &id), "confirmation_sent", email)
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]string{"email": email}))
}

// oidcLinked writes the audit entry of a new link of id to username and mails the account about it.
// The email is in the language of the account in org ("": the organization of the request), see languages.Resolver.
func (al *APIListener) oidcLinked(req *http.Request, provider *oidc.Provider, id *oidc.Identity, username, action, org string) {
	al.auditOIDCAs(withOIDCProvider(req, provider.ID()), username, action, id.Issuer+" "+id.Subject)
	mailer := al.oidcMail()
	if mailer == nil {
		return
	}
	lctx := req.Context()
	if org != "" {
		lctx = tenant.WithID(lctx, tenant.ID(org))
	}
	l := al.languages.User(lctx, username)
	service := al.serviceName(l)
	subject := i18n.Sprintf(l, "%s sign-in added to your %s account", provider.Config().Name(), service)
	body := i18n.Sprintf(l, `A %s account was connected to your account %s at %s. You can sign in with %s from now on:

%s
If you didn't do this, remove it under Profile, "Ways to sign in", and tell an administrator of your organization.
`, provider.Config().Name(), username, service, provider.Config().Name(), providerAccount(l, provider, id))
	ctx, cancel := afterRequest(req.Context())
	go func() {
		defer cancel()
		if err := mailer.Send(ctx, username, subject, body); err != nil {
			al.Errorf("oidc: mail the new %s link of %q: %v", provider.ID(), username, err)
		}
	}()
}

// oidcSessionContext is ctx for a session that signed in through the provider id: one of a provider other than the
// legacy one (chconfig.OIDCConfig.LegacyProvider: fixed, never the first by position) has the later form, which
// nodes of the previous release refuse (bearer.WithLaterForm); without a legacy provider every session has it.
func (al *APIListener) oidcSessionContext(ctx context.Context, id string) context.Context {
	ctx = bearer.WithAuthProvider(bearer.WithAuthMethod(ctx, bearer.AuthMethodOIDC), id)
	if al.oidcLogin != nil && (id == "" || !al.oidcLogin.legacy(id)) {
		ctx = bearer.WithLaterForm(ctx)
	}
	return ctx
}

type oidcConnectRequest struct {
	Provider string `json:"provider"`
	ReturnTo string `json:"return_to"`
	Code     string `json:"code"`
}

// connectSession returns the session of req if it may connect a provider: signed in on the website
// (bearer.AppTokenClaims.Web; not procy login, nor a session from before the upgrade), recently when recent. It
// answers the request itself otherwise.
func (al *APIListener) connectSession(w http.ResponseWriter, req *http.Request, recent bool) *bearer.AppTokenClaims {
	s := al.loginSession(req)
	if s == nil {
		al.jsonErrorResponseWithErrCode(w, http.StatusForbidden, errCodeReauthRequired, "Connect from a signed-in session, not with an API token.")
		return nil
	}
	if !s.Web {
		al.jsonErrorResponseWithErrCode(w, http.StatusForbidden, errCodeReauthRequired,
			"Sign in again on the website, then connect the account from your profile.")
		return nil
	}
	if recent && (s.SignedInAt == 0 || al.oidcLogin.now().Sub(time.UnixMilli(s.SignedInAt)) > connectRecent) {
		al.jsonErrorResponseWithErrCode(w, http.StatusForbidden, errCodeReauthRequired, "Sign in again, then connect the account.")
		return nil
	}
	return s
}

// handlePostMeOIDCConnect handles POST /me/oidc-connect {provider, return_to}: it starts connecting a provider to
// the account of the session, which must have signed in on the website recently, and binds it to this browser (the
// cookie). The answer is the address the browser goes to ({url}: GET /oidc/login?connect=…, good once for
// connectStartTTL and only with the cookie).
func (al *APIListener) handlePostMeOIDCConnect(w http.ResponseWriter, req *http.Request) {
	o := al.oidcLogin
	ctx := req.Context()
	var in oidcConnectRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	s := al.connectSession(w, req, true)
	if s == nil {
		return
	}
	provider, ok := o.provider(in.Provider)
	if !ok || in.Provider == "" {
		al.jsonErrorResponseWithErrCode(w, http.StatusNotFound, oidcErrUnknownProvider, "This sign-in option isn't offered here.")
		return
	}
	ids, err := o.store.Identities(ctx, s.Username)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	for _, id := range ids {
		if id.Group == provider.Config().IssuerGroup() {
			al.jsonErrorResponseWithErrCode(w, http.StatusConflict, errCodeAlreadyLinked, "Your account has a "+provider.Config().Name()+" account already.")
			return
		}
	}
	token, err := oidc.LaterCode()
	binding := ""
	if err == nil {
		// the connection's own cookie (oidcFlow): a connection or sign-in in another tab keeps it
		binding, err = o.bind(w, req, flowConnect)
	}
	if err == nil {
		err = o.store.SaveTicket(ctx, oidc.Ticket{CodeHash: oidc.TicketHash(token), Username: s.Username, BindingHash: oidc.Hash(binding),
			ExpiresAt: o.now().Add(connectStartTTL), Provider: provider.ID(), Purpose: oidc.PurposeConnectStart, SessionID: s.SessionID,
			ReturnTo: safeReturnTo(in.ReturnTo)})
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditOIDCAs(withOIDCProvider(req, provider.ID()), s.Username, "connect_started", s.Username)
	w.Header().Set("Cache-Control", "no-store")
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]string{
		"url": "/api/v1" + oidcRoutePrefix + "/login?connect=" + url.QueryEscape(token)}))
}

// startOIDCConnect handles GET /oidc/login?connect=…: the browser that started a connection (its cookie) goes to
// the provider (the start is used once).
func (al *APIListener) startOIDCConnect(w http.ResponseWriter, req *http.Request, token string) {
	o := al.oidcLogin
	ctx := req.Context()
	req = req.WithContext(context.WithValue(ctx, oidcConnectTarget{}, true))
	w.Header().Set("Cache-Control", "no-store")
	hash := oidc.TicketHash(token)
	t, err := o.store.GetTicket(ctx, hash, o.now())
	if err == nil && t.Purpose != oidc.PurposeConnectStart {
		err = oidc.ErrNotFound
	}
	if err == nil && subtle.ConstantTimeCompare([]byte(oidc.Hash(al.browserBinding(req, flowConnect))), []byte(t.BindingHash)) != 1 {
		// another browser than the one whose session started it (a newer connection in the same browser keeps the
		// binding: oidcLogin.bind): nothing happens
		al.auditOIDCAs(withOIDCProvider(req, t.Provider), "", "connect_other_browser", t.Username)
		al.oidcRedirect(w, req, url.Values{"error": {oidcErrInvalidState}, "error_description": {"This connection was started in another browser. Start again from your profile."},
			"connect": {"1"}})
		return
	}
	if err == nil {
		err = o.store.UseTicket(ctx, hash, o.now())
	}
	if err != nil {
		if errors.Is(err, oidc.ErrNotFound) {
			al.handleBannedIPs(req, false)
		}
		al.oidcRedirect(w, req, url.Values{"error": {oidcErrInvalidState}, "error_description": {"The connection expired. Start again from your profile."},
			"connect": {"1"}})
		return
	}
	provider, ok := o.provider(t.Provider)
	if !ok {
		al.oidcRedirect(w, req, url.Values{"error": {oidcErrUnknownProvider}, "error_description": {"This sign-in option isn't offered here any more."},
			"connect": {"1"}})
		return
	}
	al.beginOIDC(w, req, provider, oidc.Login{ReturnTo: t.ReturnTo, ConnectUser: t.Username, ConnectSession: t.SessionID})
}

// oidcConnected ends a connection at the provider: the web UI gets a connection code that only the session and the
// browser (binding) that started it can use (POST /me/oidc-connect/pending and /finish).
func (al *APIListener) oidcConnected(w http.ResponseWriter, req *http.Request, provider *oidc.Provider, id *oidc.Identity, login *oidc.Login,
	binding string) {
	o := al.oidcLogin
	code, err := oidc.LaterCode()
	if err == nil {
		err = o.store.SaveTicket(req.Context(), oidc.Ticket{CodeHash: oidc.TicketHash(code), Username: login.ConnectUser,
			BindingHash: login.BindingHash, ExpiresAt: o.now().Add(oidc.ConnectTTL), Provider: provider.ID(), Purpose: oidc.PurposeConnect,
			SessionID: login.ConnectSession, ReturnTo: login.ReturnTo, IDIssuer: id.Issuer, IDSubject: id.Subject, IDEmail: id.Email,
			IDGroup: id.Group, IDTenant: id.TenantID, IDAccount: id.Account, IDName: id.DisplayName})
	}
	if err != nil {
		al.oidcFail(w, req, oidcErrServer, "Connecting the account failed. Try again later.", login.ConnectUser, err.Error())
		return
	}
	o.setCookie(w, flowConnect, binding)
	params := url.Values{"connect": {code}, "provider": {provider.ID()}}
	if login.ReturnTo != "" {
		params.Set("return_to", login.ReturnTo)
	}
	al.oidcRedirect(w, req, params)
}

// connectTicket returns the finished connection code of req for its session, or answers the request itself: the
// session must be the website session and the browser the ones that started it.
func (al *APIListener) connectTicket(w http.ResponseWriter, req *http.Request, code string) (*oidc.Ticket, *bearer.AppTokenClaims, *oidc.Provider) {
	o := al.oidcLogin
	s := al.connectSession(w, req, false)
	if s == nil {
		return nil, nil, nil
	}
	t, err := o.store.GetTicket(req.Context(), oidc.TicketHash(code), o.now())
	if err == nil && t.Purpose != oidc.PurposeConnect {
		err = oidc.ErrNotFound
	}
	switch {
	case errors.Is(err, oidc.ErrNotFound), errors.Is(err, oidc.ErrExpired):
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConnectExpired, "The connection expired. Start again from your profile.")
		return nil, nil, nil
	case err != nil:
		al.jsonError(w, err)
		return nil, nil, nil
	}
	if s.Username != t.Username || s.SessionID != t.SessionID ||
		subtle.ConstantTimeCompare([]byte(oidc.Hash(al.browserBinding(req, flowConnect))), []byte(t.BindingHash)) != 1 {
		// another session, account or browser than the one that started it (login CSRF): nothing is linked
		al.auditOIDCAs(withOIDCProvider(req, t.Provider), s.Username, "connect_mismatch", t.Username)
		al.jsonErrorResponseWithErrCode(w, http.StatusForbidden, errCodeConnectMismatch, "This connection was started by another session.")
		return nil, nil, nil
	}
	provider, ok := o.provider(t.Provider)
	if !ok {
		al.jsonErrorResponseWithErrCode(w, http.StatusNotFound, oidcErrUnknownProvider, "This sign-in option isn't offered here any more.")
		return nil, nil, nil
	}
	return t, s, provider
}

// handlePostMeOIDCConnectPending handles POST /me/oidc-connect/pending {code}: the provider account a finished
// connection would connect, for the web UI to show before the person clicks Connect.
func (al *APIListener) handlePostMeOIDCConnectPending(w http.ResponseWriter, req *http.Request) {
	var in oidcConnectRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	t, _, provider := al.connectTicket(w, req, in.Code)
	if t == nil {
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(oidcAccountInfo{Provider: provider.ID(), ProviderLabel: provider.Config().Name(),
		ProviderType: provider.Config().Type, Account: t.IDAccount, DisplayName: oidc.ShownText(t.IDName, oidc.MaxDisplayName), Tenant: t.IDTenant, Email: t.IDEmail}))
}

// handlePostMeOIDCConnectFinish handles POST /me/oidc-connect/finish {code}: the session and browser that started a
// connection pin the provider identity to its account (after the person saw it and clicked Connect). The answer is
// the identity, as GET /me/oidc-identities shows it.
func (al *APIListener) handlePostMeOIDCConnectFinish(w http.ResponseWriter, req *http.Request) {
	o := al.oidcLogin
	ctx := req.Context()
	var in oidcConnectRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	t, s, provider := al.connectTicket(w, req, in.Code)
	if t == nil {
		return
	}
	if err := o.store.UseTicket(ctx, oidc.TicketHash(in.Code), o.now()); err != nil {
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConnectExpired, "The connection expired. Start again from your profile.")
		return
	}
	id := oidc.Identity{Issuer: t.IDIssuer, Subject: t.IDSubject, Email: t.IDEmail, Group: t.IDGroup, TenantID: t.IDTenant, Provider: provider.ID(),
		Account: t.IDAccount, DisplayName: t.IDName}
	err := o.store.Link(ctx, s.Username, id)
	if errors.Is(err, oidc.ErrMismatch) {
		al.auditOIDCAs(withOIDCProvider(req, provider.ID()), s.Username, "connect_refused", id.Issuer+" "+id.Subject)
		al.jsonErrorResponseWithErrCode(w, http.StatusConflict, errCodeAccountMismatch, "This "+provider.Config().Name()+
			" account is connected to another account here, or yours has another one.")
		return
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.oidcLinked(req, provider, &id, s.Username, "connected", "")
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(oidcIdentityInfo{Provider: provider.ID(), ProviderLabel: provider.Config().Name(),
		Email: id.Email, LinkedAt: o.now().UTC()}))
}
