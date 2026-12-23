package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/notifications/channels/rmailer"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/signup"
	chshare "github.com/pohcee/procy-server/share"
)

// Confirming an address the provider doesn't vouch for (docs: oidc.md, "When the provider doesn't vouch for the
// address"). A Microsoft account whose tenant didn't verify its email's domain, a guest, a generic provider without
// email_verified, or an account without an email address: instead of refusing, the callback mails a short-lived
// code to the address (or to one the person types, POST /oidc/confirm/email) and the web UI asks for it in the same
// browser (POST /oidc/confirm). The right code ends the sign-in or the signup as a vouched-for address would; the
// identity is pinned, so later sign-ins need no code. Google's rules are unchanged: it never gets here.
//
// Connecting a provider from a session (Connect in the profile): POST /me/oidc-connect starts it for the session's
// account, GET /oidc/login?connect=… goes to the provider, the callback hands the web UI a connection code, and POST
// /me/oidc-connect/finish (the same session) pins the identity, whatever its email.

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
func (al *APIListener) serviceName() string {
	if u, err := url.Parse(al.oidcLogin.cfg.UIURL); err == nil && u.Host != "" {
		return "Procy at " + u.Host
	}
	return "Procy"
}

// providerAccount describes the provider account of id in an email.
func providerAccount(p *oidc.Provider, id *oidc.Identity) string {
	name := p.Config().Name()
	switch {
	case p.Config().Type == chconfig.OIDCTypeMicrosoft && id.Email != "":
		return fmt.Sprintf("the %s account %s (Microsoft Entra tenant %s)", name, id.Email, id.TenantID)
	case p.Config().Type == chconfig.OIDCTypeMicrosoft:
		return fmt.Sprintf("a %s account without an email address (Microsoft Entra tenant %s, object %s)", name, id.TenantID, id.Subject)
	case id.Email != "":
		return fmt.Sprintf("the %s account %s", name, id.Email)
	}
	return fmt.Sprintf("a %s account without an email address", name)
}

// confirmMail is the email with a confirmation code.
func (al *APIListener) confirmMail(p *oidc.Provider, id *oidc.Identity, code string) (subject, body string) {
	service := al.serviceName()
	subject = "Your code for " + service
	body = fmt.Sprintf(`Someone signing in to %s with %s asked to use this email address.

Your code: %s

Enter it on the page that asked for it, in the same browser. It works for %d minutes.

Never give this code to anyone and never enter it on a page you didn't open yourself: %s never asks for it by
email, phone or chat. If you didn't just sign in, ignore this email: nothing changes without the code.
`, service, providerAccount(p, id), code, int(oidc.ConfirmationTTL/time.Minute), service)
	return subject, body
}

// confirmationLimited reports whether too many codes were asked for the address, the identity or from ip.
func (al *APIListener) confirmationLimited(ctx context.Context, email, issuer, subject, ip string) (bool, error) {
	c, err := al.oidcLogin.store.CountConfirmations(ctx, al.oidcLogin.now().Add(-oidc.ConfirmationWindow), email, issuer, subject, ip)
	if err != nil {
		return false, err
	}
	return email != "" && c.Email >= confirmLimitEmail || issuer != "" && c.Identity >= confirmLimitIdentity || c.IP >= confirmLimitIP, nil
}

// oidcConfirm starts the confirmation of the address of id (none: the person types one): the same answer whether
// or not an account has the address.
func (al *APIListener) oidcConfirm(w http.ResponseWriter, req *http.Request, provider *oidc.Provider, id *oidc.Identity, p oidcPending) {
	o := al.oidcLogin
	ctx := req.Context()
	who := oidcWho(provider, id)
	name := o.name(provider.ID())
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
	ip := chshare.RemoteIP(req)
	if limited, err := al.confirmationLimited(ctx, email, id.Issuer, id.Subject, ip); err != nil || limited {
		if err != nil {
			al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", who, err.Error())
			return
		}
		al.oidcFail(w, req, oidcErrConfirmLimited, "Too many codes were asked for. Wait an hour, then try again.", who, "confirmation codes limited")
		return
	}
	token, err := oidc.RandomToken()
	code := ""
	if err == nil && email != "" {
		code, err = oidc.RandomDigits(confirmCodeDigits)
	}
	if err != nil {
		al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", who, err.Error())
		return
	}
	now := o.now()
	c := oidc.Confirmation{TokenHash: oidc.Hash(token), BindingHash: p.bindingHash, Provider: provider.ID(), Issuer: id.Issuer,
		Subject: id.Subject, Email: email, Group: id.Group, TenantID: id.TenantID, ReturnTo: p.returnTo, IP: ip, CreatedAt: now,
		ExpiresAt: now.Add(oidc.ConfirmationTTL)}
	if code != "" {
		c.CodeHash = oidc.ConfirmationCode(token, code)
	}
	if err := o.store.SaveConfirmation(ctx, c); err != nil {
		al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", who, err.Error())
		return
	}
	if code != "" {
		subject, body := al.confirmMail(provider, id, code)
		if err := mailer.Send(ctx, email, subject, body); err != nil {
			al.oidcFail(w, req, oidcErrConfirmFailed, "The code could not be sent. Try again later.", who, "send the code: "+err.Error())
			return
		}
	}
	al.auditOIDCAs(req, who, "confirmation_sent", email)
	al.Infof("oidc: %s sign-in of %q: the address isn't vouched for, a code was sent to %q", provider.ID(), who, email)
	al.oidcSetCookie(w, p.binding, int(oidc.ConfirmationTTL/time.Second))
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

// confirmationCookie returns the browser binding of req (the cookie of the sign-in), "" without one.
func confirmationCookie(req *http.Request) string {
	c, err := req.Cookie(oidcCookie)
	if err != nil {
		return ""
	}
	return c.Value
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
	binding := confirmationCookie(req)
	code := strings.NewReplacer(" ", "", "-", "").Replace(in.Code)
	c, left, err := o.store.TryConfirmation(ctx, oidc.Hash(in.Token), oidc.Hash(binding), oidc.ConfirmationCode(in.Token, code), o.now())
	switch {
	case errors.Is(err, oidc.ErrWrongCode):
		al.auditOIDCAs(req, "", "confirmation_wrong_code", oidc.Hash(in.Token)[:12])
		al.jsonErrorResponseWithErrCode(w, http.StatusBadRequest, errCodeInvalidCode, fmt.Sprintf("%d attempts left.", left))
		return
	case errors.Is(err, oidc.ErrNotFound):
		// a made-up token (or another browser's): it counts for the IP ban
		al.handleBannedIPs(req, false)
		fallthrough
	case errors.Is(err, oidc.ErrExpired):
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
	al.oidcFinish(lw, req, provider, &id, oidcPending{returnTo: c.ReturnTo, bindingHash: c.BindingHash, binding: binding})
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
	ip := chshare.RemoteIP(req)
	if limited, err := al.confirmationLimited(ctx, email, "", "", ip); err != nil || limited {
		if err != nil {
			al.jsonError(w, err)
			return
		}
		al.jsonErrorResponseWithErrCode(w, http.StatusTooManyRequests, errCodeConfirmationLimited, "Too many codes were asked for. Wait an hour.")
		return
	}
	code, err := oidc.RandomDigits(confirmCodeDigits)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	c, err := o.store.SetConfirmationEmail(ctx, oidc.Hash(in.Token), oidc.Hash(confirmationCookie(req)), email,
		oidc.ConfirmationCode(in.Token, code), o.now())
	if errors.Is(err, oidc.ErrNotFound) {
		al.handleBannedIPs(req, false)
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
	id := c.Identity()
	if !provider.DomainAllowed(id) {
		// the confirmation has an address now and no code was sent: it can't be used any more
		al.jsonErrorResponseWithErrCode(w, http.StatusBadRequest, errCodeDomainNotAllowed, "Accounts of this domain can't sign in here.")
		return
	}
	id.Email = "" // the email says which account asked: the provider sent none
	subject, body := al.confirmMail(provider, &id, code)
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
func (al *APIListener) oidcLinked(req *http.Request, provider *oidc.Provider, id *oidc.Identity, username, action string) {
	al.auditOIDCAs(withOIDCProvider(req, provider.ID()), username, action, id.Issuer+" "+id.Subject)
	mailer := al.oidcMail()
	if mailer == nil {
		return
	}
	service := al.serviceName()
	subject := provider.Config().Name() + " sign-in added to your " + service + " account"
	body := fmt.Sprintf(`%s was connected to your account %s at %s. You can sign in with %s from now on.

If you didn't do this, remove it under Profile, "Sign-in accounts", and tell an administrator of your organization.
`, providerAccount(provider, id), username, service, provider.Config().Name())
	ctx, cancel := afterRequest(req.Context())
	go func() {
		defer cancel()
		if err := mailer.Send(ctx, username, subject, body); err != nil {
			al.Errorf("oidc: mail the new %s link of %q: %v", provider.ID(), username, err)
		}
	}()
}

// oidcSessionContext is ctx for a session that signed in through the provider id: one of a provider other than the
// first has the later form, which nodes of the previous release refuse (bearer.WithLaterForm).
func (al *APIListener) oidcSessionContext(ctx context.Context, id string) context.Context {
	ctx = bearer.WithAuthProvider(bearer.WithAuthMethod(ctx, bearer.AuthMethodOIDC), id)
	if al.oidcLogin != nil && id != "" && id != al.oidcLogin.firstID() {
		ctx = bearer.WithLaterForm(ctx)
	}
	return ctx
}

type oidcConnectRequest struct {
	Provider string `json:"provider"`
	ReturnTo string `json:"return_to"`
	Code     string `json:"code"`
}

// handlePostMeOIDCConnect handles POST /me/oidc-connect {provider, return_to}: it starts connecting a provider to
// the account of the session, which must have signed in recently. The answer is the address the browser goes to
// ({url}: GET /oidc/login?connect=…, good once for connectStartTTL).
func (al *APIListener) handlePostMeOIDCConnect(w http.ResponseWriter, req *http.Request) {
	o := al.oidcLogin
	ctx := req.Context()
	var in oidcConnectRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	s := al.loginSession(req)
	if s == nil {
		al.jsonErrorResponseWithErrCode(w, http.StatusForbidden, errCodeReauthRequired, "Connect from a signed-in session, not with an API token.")
		return
	}
	if s.SignedInAt == 0 || o.now().Sub(time.UnixMilli(s.SignedInAt)) > connectRecent {
		al.jsonErrorResponseWithErrCode(w, http.StatusForbidden, errCodeReauthRequired, "Sign in again, then connect the account.")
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
	if err == nil {
		err = o.store.SaveTicket(ctx, oidc.Ticket{CodeHash: oidc.TicketHash(token), Username: s.Username, ExpiresAt: o.now().Add(connectStartTTL),
			Provider: provider.ID(), Purpose: oidc.PurposeConnectStart, SessionID: s.SessionID, ReturnTo: safeReturnTo(in.ReturnTo)})
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditOIDCAs(withOIDCProvider(req, provider.ID()), s.Username, "connect_started", s.Username)
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]string{
		"url": "/api/v1" + oidcRoutePrefix + "/login?connect=" + url.QueryEscape(token)}))
}

// startOIDCConnect handles GET /oidc/login?connect=…: the browser of a session that started a connection goes to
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

// oidcConnected ends a connection at the provider: the web UI gets a connection code that only the session that
// started it can use (POST /me/oidc-connect/finish).
func (al *APIListener) oidcConnected(w http.ResponseWriter, req *http.Request, provider *oidc.Provider, id *oidc.Identity, login *oidc.Login) {
	o := al.oidcLogin
	code, err := oidc.LaterCode()
	if err == nil {
		err = o.store.SaveTicket(req.Context(), oidc.Ticket{CodeHash: oidc.TicketHash(code), Username: login.ConnectUser,
			BindingHash: login.BindingHash, ExpiresAt: o.now().Add(oidc.ConnectTTL), Provider: provider.ID(), Purpose: oidc.PurposeConnect,
			SessionID: login.ConnectSession, ReturnTo: login.ReturnTo, IDIssuer: id.Issuer, IDSubject: id.Subject, IDEmail: id.Email,
			IDGroup: id.Group, IDTenant: id.TenantID})
	}
	if err != nil {
		al.oidcFail(w, req, oidcErrServer, "Connecting the account failed. Try again later.", login.ConnectUser, err.Error())
		return
	}
	params := url.Values{"connect": {code}, "provider": {provider.ID()}}
	if login.ReturnTo != "" {
		params.Set("return_to", login.ReturnTo)
	}
	al.oidcRedirect(w, req, params)
}

// handlePostMeOIDCConnectFinish handles POST /me/oidc-connect/finish {code}: the session that started a connection
// pins the provider identity to its account. The answer is the identity, as GET /me/oidc-identities shows it.
func (al *APIListener) handlePostMeOIDCConnectFinish(w http.ResponseWriter, req *http.Request) {
	o := al.oidcLogin
	ctx := req.Context()
	var in oidcConnectRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	s := al.loginSession(req)
	hash := oidc.TicketHash(in.Code)
	t, err := o.store.GetTicket(ctx, hash, o.now())
	if err == nil && t.Purpose != oidc.PurposeConnect {
		err = oidc.ErrNotFound
	}
	switch {
	case errors.Is(err, oidc.ErrNotFound), errors.Is(err, oidc.ErrExpired):
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConnectExpired, "The connection expired. Start again from your profile.")
		return
	case err != nil:
		al.jsonError(w, err)
		return
	}
	if s == nil || s.Username != t.Username || s.SessionID != t.SessionID {
		// another session or account than the one that started it (login CSRF): nothing is linked
		who := ""
		if s != nil {
			who = s.Username
		}
		al.auditOIDCAs(withOIDCProvider(req, t.Provider), who, "connect_mismatch", t.Username)
		al.jsonErrorResponseWithErrCode(w, http.StatusForbidden, errCodeConnectMismatch, "This connection was started by another session.")
		return
	}
	if err := o.store.UseTicket(ctx, hash, o.now()); err != nil {
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, errCodeConnectExpired, "The connection expired. Start again from your profile.")
		return
	}
	provider, ok := o.provider(t.Provider)
	if !ok {
		al.jsonErrorResponseWithErrCode(w, http.StatusNotFound, oidcErrUnknownProvider, "This sign-in option isn't offered here any more.")
		return
	}
	id := oidc.Identity{Issuer: t.IDIssuer, Subject: t.IDSubject, Email: t.IDEmail, Group: t.IDGroup, TenantID: t.IDTenant, Provider: provider.ID()}
	err = o.store.Link(ctx, s.Username, id)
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
	al.oidcLinked(req, provider, &id, s.Username, "connected")
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(oidcIdentityInfo{Provider: provider.ID(), ProviderLabel: provider.Config().Name(),
		Email: id.Email, LinkedAt: o.now().UTC()}))
}
