package chserver

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/membership"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/operator"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// OpenID Connect sign-in ([oidc]; docs: oidc.md), through one of several providers (Google, Microsoft, others):
//   - GET /oidc/login?provider=… starts it: a pending sign-in (provider, state, nonce, PKCE verifier, browser
//     binding) is stored and the browser goes to the provider;
//   - GET /oidc/callback ends it at the provider: the state is taken once, the provider is the one the pending
//     sign-in names (never one the request names), the code exchanged, the ID token verified and mapped to an account, and the browser goes to the web UI with a one-time sign-in code in the
//     fragment (or an error);
//   - POST /oidc/token trades the code for a session, as POST /login does (organization picker included). No TOTP
//     is asked: the provider enforces its own second factor.
//
// Every step reads and writes the shared store, so any node of a cluster handles any step.

const (
	oidcRoutePrefix = "/oidc"
	// oidcCookie binds a pending sign-in to the browser that started it (login CSRF).
	oidcCookie = "procy_oidc"
	// maxReturnTo bounds the path a sign-in returns to.
	maxReturnTo = 512
	// signInPolicyTTL is how long a membership's sign-in policy is cached for sessions.
	signInPolicyTTL = 15 * time.Second
	// errCodeOIDCRequired is the error code of a password sign-in that is not allowed.
	errCodeOIDCRequired = "oidc_required"
	// errCodeServiceAccount is the error code of a sign-in of a service account.
	errCodeServiceAccount = "service_account"
	// auditApplicationOIDC is the audit log application of OIDC sign-ins.
	auditApplicationOIDC = "auth.oidc"
)

// Reasons the callback sends the web UI (#error=…).
const (
	oidcErrAccessDenied     = "access_denied"
	oidcErrInvalidState     = "invalid_state"
	oidcErrEmailUnverified  = "email_unverified"
	oidcErrDomainNotAllowed = "domain_not_allowed"
	oidcErrUnknownAccount   = "unknown_account"
	oidcErrAccountMismatch  = "account_mismatch"
	oidcErrAmbiguous        = "ambiguous_account"
	oidcErrUnmanagedEmail   = "unmanaged_email"
	oidcErrNotAllowed       = "oidc_not_allowed"
	oidcErrServer           = "server_error"
	// Microsoft: the tenant hasn't verified the domain of the account's email (xms_edov), or sent none
	oidcErrUnverifiedDomain = "unverified_domain"
	// Microsoft: a personal account (only work and school accounts)
	oidcErrPersonalAccount = "personal_account"
	// Microsoft: an administrator of the tenant must approve the app first
	oidcErrAdminConsent = "admin_consent_required"
	// a platform operator signed in through a provider operators may not use
	oidcErrOperatorProvider = "operator_provider"
	// Microsoft: an account of another tenant than the one the server allows ([[oidc.providers]] tenant)
	oidcErrWrongTenant = "wrong_tenant"
	// an unknown provider in GET /oidc/login or /oidc/signup
	oidcErrUnknownProvider = "unknown_provider"
)

// oidcLogin is the OIDC sign-in of an API listener; nil without [oidc] enabled.
type oidcLogin struct {
	cfg chconfig.OIDCConfig
	// providers are those of [oidc], in its order; the first is the one older web UIs and CLIs know
	providers []*oidc.Provider
	store     oidc.Store
	now      func() time.Time
	// cookiePath is the path of the OIDC routes as the browser sees them (from redirect_url: a proxy may add a
	// prefix), where the binding cookie is sent
	cookiePath string
}

func newOIDCLogin(cfg chconfig.OIDCConfig, store oidc.Store, client *http.Client) (*oidcLogin, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	if store == nil {
		return nil, errors.New("[oidc] is enabled but the storage has no OIDC store")
	}
	cookiePath := oidcRoutePrefix
	if u, err := url.Parse(cfg.RedirectURL); err == nil {
		cookiePath = strings.TrimSuffix(u.Path, "/callback")
	}
	o := &oidcLogin{cfg: cfg, store: store, now: time.Now, cookiePath: cookiePath}
	for _, p := range cfg.List() {
		o.providers = append(o.providers, oidc.NewProvider(p, cfg.RedirectURL, client))
	}
	if len(o.providers) == 0 {
		return nil, errors.New("[oidc] is enabled but lists no provider")
	}
	return o, nil
}

// provider returns the provider id; "" is the first one (a sign-in, ticket or session of an earlier release).
func (o *oidcLogin) provider(id string) (*oidc.Provider, bool) {
	if len(o.providers) == 0 {
		return nil, false
	}
	if id == "" {
		return o.providers[0], true
	}
	for _, p := range o.providers {
		if p.ID() == id {
			return p, true
		}
	}
	return nil, false
}

// firstID is the id of the first provider.
func (o *oidcLogin) firstID() string {
	if len(o.providers) == 0 {
		return ""
	}
	return o.providers[0].ID()
}

// label returns the button label of the provider id, or a neutral name for one that is no longer configured.
func (o *oidcLogin) label(id string) string {
	if p, ok := o.provider(id); ok {
		return p.Config().ButtonLabel
	}
	return "single sign-on"
}

// name returns the short name of the provider id for texts ("Google", "Microsoft", else its button label).
func (o *oidcLogin) name(id string) string {
	if o == nil {
		return "single sign-on"
	}
	p, ok := o.provider(id)
	if !ok {
		return "single sign-on"
	}
	return providerName(p.Config())
}

func providerName(p chconfig.OIDCProvider) string { return p.Name() }

// names returns the names of the providers for texts: "Google", "Google or Microsoft", "Google, Microsoft or Okta".
func (o *oidcLogin) names(only func(chconfig.OIDCProvider) bool) string {
	var out []string
	for _, p := range o.providers {
		if only == nil || only(p.Config()) {
			out = append(out, providerName(p.Config()))
		}
	}
	switch len(out) {
	case 0:
		return "single sign-on"
	case 1:
		return out[0]
	}
	return strings.Join(out[:len(out)-1], ", ") + " or " + out[len(out)-1]
}

// operatorAllowed reports whether platform operators may sign in through the provider id ("" is the first).
func (o *oidcLogin) operatorAllowed(id string) bool {
	if o == nil {
		return false
	}
	p, ok := o.provider(id)
	return ok && p.Config().OperatorsAllowed()
}

// providerOfGroup returns the provider whose identities are pinned under group, if it is still configured.
func (o *oidcLogin) providerOfGroup(group string) (*oidc.Provider, bool) {
	for _, p := range o.providers {
		if p.Config().IssuerGroup() == group {
			return p, true
		}
	}
	return nil, false
}

// initOIDC sets up OIDC sign-in ([oidc]) on the listener's storage; standalone, the email of a sign-in is matched
// against the API users.
func (al *APIListener) initOIDC(repos *Repositories, client *http.Client) error {
	o, err := newOIDCLogin(al.config.OIDC, repos.OIDC, client)
	if err != nil {
		return err
	}
	al.oidcLogin = o
	al.cliLogin = newCLILogin(repos.OIDC)
	if s, ok := repos.OIDC.(interface {
		SetLogins(func(context.Context) ([]string, error))
	}); ok {
		s.SetLogins(func(ctx context.Context) ([]string, error) {
			all, err := al.userService.GetAll(ctx)
			if err != nil {
				return nil, err
			}
			names := make([]string, 0, len(all))
			for _, u := range all {
				names = append(names, u.Username)
			}
			return names, nil
		})
	}
	al.logOIDC()
	return nil
}

// signInPolicyCache caches the sign-in policy of memberships for password sessions (bearer tokens are checked on
// every request).
type signInPolicyCache struct {
	mu sync.Mutex
	m  map[string]cachedPolicy
}

type cachedPolicy struct {
	p   oidc.Policy
	exp time.Time
}

func (c *signInPolicyCache) get(key string, now time.Time) (oidc.Policy, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || now.After(e.exp) {
		return oidc.Policy{}, false
	}
	return e.p, true
}

func (c *signInPolicyCache) put(key string, p oidc.Policy, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) > 10000 {
		c.m = map[string]cachedPolicy{}
	}
	c.m[key] = cachedPolicy{p: p, exp: now.Add(signInPolicyTTL)}
}

func (c *signInPolicyCache) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m = nil
}

// signInPolicy returns the sign-in policy of username in the tenant of ctx. Without [oidc] only service accounts
// are enforced (otherwise the zero policy allows both); standalone servers (no policy store) enforce nothing but
// [oidc] itself.
func (al *APIListener) signInPolicy(ctx context.Context, username string) (oidc.Policy, error) {
	if al.oidcLogin == nil {
		if al.signInPolicies == nil {
			return oidc.Policy{}, nil
		}
		p, err := al.signInPolicies.Policy(ctx, username)
		if err != nil || !p.Service() {
			return oidc.Policy{}, err
		}
		return oidc.Policy{Method: oidc.MethodService}, nil
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return oidc.Policy{}, err
	}
	p := oidc.Policy{}
	if al.signInPolicies != nil {
		if p, err = al.signInPolicies.Policy(ctx, username); err != nil {
			return oidc.Policy{}, err
		}
	}
	p.System = tid == operator.SystemTenant
	return p, nil
}

// cachedSignInPolicy is signInPolicy, cached for signInPolicyTTL.
func (al *APIListener) cachedSignInPolicy(ctx context.Context, username string) (oidc.Policy, error) {
	if al.oidcLogin == nil && al.signInPolicies == nil {
		return oidc.Policy{}, nil
	}
	now := time.Now()
	key := userBanKey(ctx, username)
	if p, ok := al.policyCache.get(key, now); ok {
		return p, nil
	}
	p, err := al.signInPolicy(ctx, username)
	if err != nil {
		return p, err
	}
	al.policyCache.put(key, p, now)
	return p, nil
}

// errOIDCRequired answers a password sign-in that the membership's policy refuses.
func (al *APIListener) errOIDCRequired() error {
	label := "your organization's single sign-on"
	if al.oidcLogin != nil {
		var labels []string
		for _, p := range al.oidcLogin.providers {
			labels = append(labels, "“"+p.Config().ButtonLabel+"”")
		}
		label = strings.Join(labels, " or ")
	}
	return errors2.APIError{HTTPStatus: http.StatusForbidden, ErrCode: errCodeOIDCRequired,
		Message: "Password sign-in is turned off for this account: use " + label + "."}
}

// respondSignInError answers err, keeping its error code (oidc_required) in the payload.
func (al *APIListener) respondSignInError(w http.ResponseWriter, err error) {
	var ae errors2.APIError
	if errors.As(err, &ae) && ae.ErrCode != "" {
		al.jsonErrorResponseWithErrCode(w, ae.HTTPStatus, ae.ErrCode, ae.Message)
		return
	}
	al.jsonError(w, err)
}

// errServiceAccount answers a sign-in of a service account.
var errServiceAccount = errors2.APIError{HTTPStatus: http.StatusForbidden, ErrCode: errCodeServiceAccount,
	Message: "This is a service account: it doesn't sign in, it uses API tokens that an administrator creates."}

// passwordAllowed checks that username may sign in with a password in the tenant of ctx.
func (al *APIListener) passwordAllowed(ctx context.Context, username string) error {
	p, err := al.signInPolicy(ctx, username)
	if err != nil {
		return err
	}
	if p.Service() {
		return errServiceAccount
	}
	if !p.PasswordAllowed() {
		return al.errOIDCRequired()
	}
	return nil
}

// sessionAllowed reports whether a session (bearer token) of username that signed in as claims says may still be
// used in the tenant of ctx: a password session stops when its organization (or the member) requires OIDC, and
// every session of a member that became a service account stops.
func (al *APIListener) sessionAllowed(ctx context.Context, claims *bearer.AppTokenClaims) (bool, error) {
	p, err := al.cachedSignInPolicy(ctx, claims.Username)
	if err != nil {
		return false, err
	}
	if p.Service() {
		return false, nil
	}
	if al.oidcLogin == nil {
		return true, nil
	}
	if claims.IsOIDC() {
		// an operator session of a provider that operators may no longer use ends
		return !p.System || al.oidcLogin.operatorAllowed(claims.IDP), nil
	}
	return p.PasswordAllowed(), nil
}

// otherSignIn tells someone whose OIDC sign-in a membership of policy p refuses how to sign in instead.
func (al *APIListener) otherSignIn(p oidc.Policy) string {
	if p.System && al.oidcLogin != nil {
		return "platform operators sign in with " + al.oidcLogin.names(chconfig.OIDCProvider.OperatorsAllowed)
	}
	return "sign in with your password"
}

// oidcAllowedVia reports whether a membership of policy p may sign in through the provider id ("" is the first):
// platform operators only through the providers of [oidc] with operators = true.
func (al *APIListener) oidcAllowedVia(p oidc.Policy, provider string) bool {
	if !p.OIDCAllowed() {
		return false
	}
	return !p.System || al.oidcLogin != nil && al.oidcLogin.operatorAllowed(provider)
}

// safeReturnTo keeps a path of the web UI only: absolute, not to another host ("//host", "/\host").
func safeReturnTo(s string) string {
	if s == "" || len(s) > maxReturnTo || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") ||
		strings.HasPrefix(s, "/\\") || strings.ContainsAny(s, "\r\n") {
		return ""
	}
	return s
}

// oidcRedirect sends the browser to the web UI's sign-in page with params in the fragment.
func (al *APIListener) oidcRedirect(w http.ResponseWriter, req *http.Request, params url.Values) {
	http.Redirect(w, req, al.oidcUIURL(req)+"#"+params.Encode(), http.StatusFound)
}

// oidcFail ends a sign-in at the web UI with reason; who and detail go to the log and the audit log.
func (al *APIListener) oidcFail(w http.ResponseWriter, req *http.Request, reason, description, who, detail string) {
	what, action := "sign-in", "failed"
	if v, _ := req.Context().Value(oidcSignupTarget{}).(bool); v {
		what, action = "signup", "signup_failed"
	}
	provider, _ := req.Context().Value(oidcProviderTarget{}).(string)
	if provider != "" {
		what += " with " + provider
	}
	al.Infof("oidc: %s failed (%s) for %q from %s: %s", what, reason, who, chshare.RemoteIP(req), detail)
	ctx := req.Context()
	if al.memberships != nil {
		// a failed sign-in belongs to no organization yet: the platform operators' audit log has it
		ctx = tenant.WithID(ctx, operator.SystemTenant)
	}
	al.auditOIDC(req.WithContext(api.WithUser(ctx, who)), action, reason)
	params := url.Values{"error": {reason}, "error_description": {description}}
	if provider != "" {
		params.Set("provider", provider)
	}
	al.oidcRedirect(w, req, params)
}

// oidcProviderTarget carries the id of the provider of a sign-in, for oidcFail.
type oidcProviderTarget struct{}

func withOIDCProvider(req *http.Request, id string) *http.Request {
	return req.WithContext(context.WithValue(req.Context(), oidcProviderTarget{}, id))
}

// auditOIDC writes action to the audit log, with the provider of the sign-in when the request carries it.
func (al *APIListener) auditOIDC(req *http.Request, action, id string) {
	e := al.auditLog.Entry(auditApplicationOIDC, action).WithHTTPRequest(req).WithID(id)
	if p, _ := req.Context().Value(oidcProviderTarget{}).(string); p != "" {
		e = e.WithRequest(map[string]string{"provider": p})
	}
	e.Save()
}

func (al *APIListener) oidcSetCookie(w http.ResponseWriter, value string, maxAge int) {
	//nolint:gosec // G124: HttpOnly and SameSite are set; Secure is set whenever the server is reached over https
	http.SetCookie(w, &http.Cookie{
		Name:     oidcCookie,
		Value:    value,
		Path:     al.oidcLogin.cookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   strings.HasPrefix(al.oidcLogin.cfg.RedirectURL, "https://"),
		// the callback is a top-level navigation from the provider: Lax cookies are sent with it
		SameSite: http.SameSiteLaxMode,
	})
}

// handleOIDCLogin handles GET /oidc/login?provider=…&return_to=/path: it starts a sign-in and redirects to the
// provider (without provider, the first one).
func (al *APIListener) handleOIDCLogin(w http.ResponseWriter, req *http.Request) {
	al.startOIDC(w, req, safeReturnTo(req.URL.Query().Get("return_to")))
}

// requestedProvider returns the provider GET /oidc/login or /oidc/signup names; it answers the web UI itself when
// there is no such provider.
func (al *APIListener) requestedProvider(w http.ResponseWriter, req *http.Request) (*oidc.Provider, bool) {
	id := req.URL.Query().Get("provider")
	p, ok := al.oidcLogin.provider(id)
	if !ok {
		w.Header().Set("Cache-Control", "no-store")
		al.oidcRedirect(w, req, url.Values{"error": {oidcErrUnknownProvider},
			"error_description": {"This sign-in option isn't offered here (any more). Reload the page."}})
		return nil, false
	}
	return p, true
}

// startOIDC stores a pending sign-in with the provider the request names that ends at returnTo (or a signup, see
// oidcSignupReturn) and redirects to the provider.
func (al *APIListener) startOIDC(w http.ResponseWriter, req *http.Request, returnTo string) {
	o := al.oidcLogin
	provider, ok := al.requestedProvider(w, req)
	if !ok {
		return
	}
	req = withOIDCProvider(req, provider.ID())
	state, err1 := oidc.RandomToken()
	nonce, err2 := oidc.RandomToken()
	binding, err3 := oidc.RandomToken()
	if err := errors.Join(err1, err2, err3); err != nil {
		al.jsonError(w, err)
		return
	}
	verifier := oauth2.GenerateVerifier()
	authURL, err := provider.AuthURL(state, nonce, verifier)
	if err != nil {
		al.oidcFail(w, req, oidcErrServer, "The sign-in provider can't be reached. Try again later.", "", err.Error())
		return
	}
	err = o.store.SaveLogin(req.Context(), oidc.Login{
		StateHash:   oidc.Hash(state),
		Nonce:       nonce,
		Verifier:    verifier,
		BindingHash: oidc.Hash(binding),
		ReturnTo:    returnTo,
		ExpiresAt:   o.now().Add(oidc.LoginTTL),
		Provider:    provider.ID(),
	})
	if err != nil {
		al.oidcFail(w, req, oidcErrServer, "The sign-in could not be started. Try again later.", "", err.Error())
		return
	}
	al.oidcSetCookie(w, binding, int(oidc.LoginTTL/time.Second))
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, req, authURL, http.StatusFound)
}

// handleOIDCCallback handles GET /oidc/callback: the provider's redirect at the end of a sign-in. It never feeds
// the password ban: a failed callback is not a guessed password.
func (al *APIListener) handleOIDCCallback(w http.ResponseWriter, req *http.Request) {
	o := al.oidcLogin
	ctx := req.Context()
	q := req.URL.Query()
	w.Header().Set("Cache-Control", "no-store")

	if q.Get("code") == "" && (q.Get("admin_consent") != "" || strings.HasPrefix(q.Get("state"), oidcAdminConsentState)) {
		// the end of a Microsoft administrator's approval (GET /oidc/admin-consent), granted or not: nobody signs
		// in
		al.oidcAdminConsentDone(w, req)
		return
	}
	var login *oidc.Login
	var takeErr error = oidc.ErrNotFound
	if state := q.Get("state"); state != "" {
		login, takeErr = o.store.TakeLogin(ctx, oidc.Hash(state), o.now())
	}
	cookie, cookieErr := req.Cookie(oidcCookie)
	// the cookie is cleared unless the sign-in succeeds (then it binds the code until POST /oidc/token)
	al.oidcSetCookie(w, "", -1)
	if login != nil && al.signup != nil {
		if _, ok := signupOrganization(login.ReturnTo); ok {
			// a signup: its outcome goes to the signup page
			req = withOIDCSignupTarget(req)
		}
	}
	// the provider of the pending sign-in, never one the request names
	var provider *oidc.Provider
	if login != nil {
		var ok bool
		if provider, ok = o.provider(login.Provider); !ok {
			al.oidcFail(w, req, oidcErrUnknownProvider, "This sign-in option isn't offered here any more. Start again.", "",
				"provider "+login.Provider+" is no longer configured")
			return
		}
		req = withOIDCProvider(req, provider.ID())
	}

	if e := q.Get("error"); e != "" {
		reason, description := providerErrorReason(provider, e, q.Get("error_description"))
		al.oidcFail(w, req, reason, description, "", e+": "+q.Get("error_description"))
		return
	}
	if takeErr != nil {
		if !errors.Is(takeErr, oidc.ErrNotFound) {
			al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", "", takeErr.Error())
			return
		}
		// no audit entry: anyone can send made-up states; the IP ban counts them
		al.handleBannedIPs(req, false)
		al.Infof("oidc: callback with an unknown, expired or replayed state from %s", chshare.RemoteIP(req))
		al.oidcRedirect(w, req, url.Values{"error": {oidcErrInvalidState}, "error_description": {"The sign-in expired or was used already. Start again."}})
		return
	}
	if cookieErr != nil || subtle.ConstantTimeCompare([]byte(oidc.Hash(cookie.Value)), []byte(login.BindingHash)) != 1 {
		al.oidcFail(w, req, oidcErrInvalidState, "The sign-in was started in another browser. Start again.", "", "browser binding cookie missing or wrong")
		return
	}

	id, err := provider.Exchange(ctx, q.Get("code"), login.Verifier, login.Nonce)
	switch {
	case errors.Is(err, oidc.ErrNonce):
		al.oidcFail(w, req, oidcErrInvalidState, "The sign-in could not be verified. Start again.", "", err.Error())
		return
	case errors.Is(err, oidc.ErrOtherTenant):
		al.oidcFail(w, req, oidcErrWrongTenant, "This server accepts the Microsoft accounts of one organization only: sign in with an account of that organization.",
			"", err.Error())
		return
	case errors.Is(err, oidc.ErrPersonalAccount):
		al.oidcFail(w, req, oidcErrPersonalAccount, "Personal Microsoft accounts can't sign in here: use your work or school account.", "", err.Error())
		return
	case err != nil:
		al.oidcFail(w, req, oidcErrServer, "The sign-in could not be verified. Try again later.", "", err.Error())
		return
	}
	microsoft := provider.Config().Type == chconfig.OIDCTypeMicrosoft
	who := id.Email
	if microsoft {
		// the tenant and object id name the person; the email is the tenant's to set
		who = id.Email + " (tenant " + id.TenantID + ", object " + id.Subject + ")"
	}
	if !microsoft && (!id.EmailVerified || id.Email == "") {
		al.oidcFail(w, req, oidcErrEmailUnverified, "The email address of this account is not verified at the provider.", id.Email, "email not verified")
		return
	}
	if !provider.DomainAllowed(*id) {
		al.oidcFail(w, req, oidcErrDomainNotAllowed, "Accounts of this domain can't sign in here.", who,
			fmt.Sprintf("domain not allowed, hd=%s, domain verified=%t", id.HostedDomain, id.DomainVerified))
		return
	}
	if org, ok := signupOrganization(login.ReturnTo); ok && al.signup != nil {
		al.oidcSignupFinish(w, req, provider, id, org)
		return
	}
	username, err := o.store.Resolve(ctx, *id)
	switch {
	case errors.Is(err, oidc.ErrNotLinkable) && microsoft:
		reason, description := unverifiedDomainFailure(id)
		al.oidcFail(w, req, reason, description, who, "not linkable: domain not verified by the tenant")
		return
	case errors.Is(err, oidc.ErrNotLinkable):
		al.oidcFail(w, req, oidcErrUnmanagedEmail, "Google doesn't manage the address "+id.Email+
			" of this Google account, so it can't be linked. Sign in with your password, or use a Gmail or Google Workspace account.", id.Email, "not linkable")
		return
	case errors.Is(err, oidc.ErrUnknownAccount):
		al.oidcFail(w, req, oidcErrUnknownAccount, "There is no account for "+id.Email+". Ask your administrator to add you, or sign up.", who, "no account")
		return
	case errors.Is(err, oidc.ErrAmbiguous):
		al.oidcFail(w, req, oidcErrAmbiguous, "Several accounts match "+id.Email+". Ask your administrator.", who, "ambiguous")
		return
	case errors.Is(err, oidc.ErrMismatch):
		al.oidcFail(w, req, oidcErrAccountMismatch, "The account "+id.Email+" is linked to a different "+o.name(provider.ID())+" account.", who,
			"pinned to another identity; this one is "+id.Issuer+" "+id.Subject)
		return
	case err != nil:
		al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", who, err.Error())
		return
	}
	all, orgs, err := al.oidcOrganizations(ctx, username, provider.ID())
	if err != nil {
		al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", username, err.Error())
		return
	}
	if len(orgs) == 0 {
		if all > 0 {
			al.oidcFail(w, req, oidcErrOperatorProvider, "Platform operators sign in with "+o.names(chconfig.OIDCProvider.OperatorsAllowed)+
				", not with "+o.name(provider.ID())+".", username, "operators may not use provider "+provider.ID())
			return
		}
		al.oidcFail(w, req, oidcErrNotAllowed, "This account doesn't sign in with "+o.name(provider.ID())+" here: use your password.", username,
			"no organization allows it")
		return
	}
	code, err := oidc.RandomToken()
	if err == nil {
		err = o.store.SaveTicket(ctx, oidc.Ticket{CodeHash: oidc.Hash(code), Username: username, BindingHash: login.BindingHash,
			ExpiresAt: o.now().Add(oidc.TicketTTL), Provider: provider.ID()})
	}
	if err != nil {
		al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", username, err.Error())
		return
	}
	// the same browser trades the code: the binding cookie stays until then
	al.oidcSetCookie(w, cookie.Value, int(oidc.TicketTTL/time.Second))
	params := url.Values{"code": {code}, "provider": {provider.ID()}}
	if login.ReturnTo != "" {
		params.Set("return_to", login.ReturnTo)
	}
	al.oidcRedirect(w, req, params)
}

// oidcOrganizations returns the organizations username may sign in to through the OIDC provider (id, "" the
// first), and how many would allow an OIDC sign-in through any provider. Standalone: the server's own tenant (the
// store matched the email against its users).
func (al *APIListener) oidcOrganizations(ctx context.Context, username, provider string) (int, []membership.Organization, error) {
	if al.memberships == nil {
		tid, err := tenant.FromContext(ctx)
		if err != nil {
			return 0, nil, err
		}
		u, err := al.userService.GetByUsername(ctx, username)
		if err != nil || u == nil {
			return 0, nil, err
		}
		return 1, []membership.Organization{{ID: string(tid)}}, nil
	}
	orgs, err := al.memberships.Organizations(ctx, username)
	if err != nil {
		return 0, nil, err
	}
	all := 0
	out := []membership.Organization{}
	for _, org := range orgs {
		p, err := al.signInPolicy(tenant.WithID(ctx, tenant.ID(org.ID)), username)
		if err != nil {
			return 0, nil, err
		}
		if p.OIDCAllowed() {
			all++
		}
		if al.oidcAllowedVia(p, provider) {
			out = append(out, org)
		}
	}
	return all, out, nil
}

type oidcTokenRequest struct {
	Code         string `json:"code"`
	Organization string `json:"organization"`
}

// handleOIDCToken handles POST /oidc/token: the web UI trades the sign-in code of the callback for a session. The
// answer is the one of POST /login; a login of several organizations naming none gets their list and no token, and
// the code stays valid for the call that names one.
func (al *APIListener) handleOIDCToken(w http.ResponseWriter, req *http.Request) {
	o := al.oidcLogin
	ctx := req.Context()
	var in oidcTokenRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if in.Organization == "" {
		in.Organization = req.URL.Query().Get(organizationParam)
	}
	codeHash := oidc.Hash(in.Code)
	t, err := o.store.GetTicket(ctx, codeHash, o.now())
	switch {
	case errors.Is(err, oidc.ErrNotFound):
		// a code that never existed is guessed: it counts for the IP ban
		al.handleBannedIPs(req, false)
		al.jsonErrorResponseWithTitle(w, http.StatusUnauthorized, "invalid sign-in code")
		return
	case errors.Is(err, oidc.ErrExpired):
		al.jsonErrorResponseWithTitle(w, http.StatusUnauthorized, "the sign-in code expired or was used already: sign in again")
		return
	case err != nil:
		al.jsonError(w, err)
		return
	}
	// login CSRF: a code is traded only by the browser that started its sign-in
	if c, err := req.Cookie(oidcCookie); err != nil || subtle.ConstantTimeCompare([]byte(oidc.Hash(c.Value)), []byte(t.BindingHash)) != 1 {
		al.jsonErrorResponseWithTitle(w, http.StatusUnauthorized, "the sign-in was started in another browser: sign in again")
		return
	}
	_, orgs, err := al.oidcOrganizations(ctx, t.Username, t.Provider)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	providerName := o.name(t.Provider)
	if len(orgs) == 0 {
		al.jsonErrorResponseWithTitle(w, http.StatusForbidden, "this account doesn't sign in with "+providerName+" here")
		return
	}
	var tid tenant.ID
	switch {
	case al.memberships == nil:
		tid = tenant.ID(orgs[0].ID)
	case in.Organization == "" && len(orgs) > 1:
		al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(loginResponse{Organizations: orgs}))
		return
	case in.Organization == "":
		tid = tenant.ID(orgs[0].ID)
	default:
		for _, org := range orgs {
			if org.ID == in.Organization {
				tid = tenant.ID(org.ID)
			}
		}
		if tid == "" {
			al.jsonErrorResponseWithTitle(w, http.StatusForbidden, fmt.Sprintf("you can't sign in to %q with %s", in.Organization, providerName))
			return
		}
	}
	lifetime, err := parseTokenLifetime(req)
	if err != nil {
		al.jsonErrorResponse(w, http.StatusBadRequest, err)
		return
	}
	providerID := t.Provider
	if providerID == "" {
		providerID = o.firstID()
	}
	tctx := bearer.WithAuthProvider(bearer.WithAuthMethod(tenant.WithID(ctx, tid), bearer.AuthMethodOIDC), providerID)
	user, err := al.userService.GetByUsername(tctx, t.Username)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if user == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusForbidden, "the account is no longer a member there")
		return
	}
	tokenStr, err := bearer.CreateAuthToken(tctx, al.apiSessions, al.config.API.JWTSecret, lifetime, t.Username,
		bearer.ScopesAllExcluding2FaCheck, req.UserAgent(), chshare.RemoteIP(req))
	if err != nil {
		al.jsonErrorResponse(w, http.StatusInternalServerError, err)
		return
	}
	// Using the code comes last: one session only is given out, and none after endSessions, which either finds the
	// session or ends the code.
	if err := o.store.UseTicket(ctx, codeHash, o.now()); err != nil {
		if err := al.dropSession(tctx, tokenStr); err != nil {
			al.jsonError(w, err)
			return
		}
		al.jsonErrorResponseWithTitle(w, http.StatusUnauthorized, "the sign-in code expired or was used already: sign in again")
		return
	}
	al.auditOIDC(withOIDCProvider(req.WithContext(api.WithUser(tctx, t.Username)), providerID), "success", t.Username)
	al.loginSucceeded(tctx, t.Username)
	al.oidcSetCookie(w, "", -1)
	resp := loginResponse{Token: &tokenStr}
	if al.memberships != nil && len(orgs) > 1 {
		current := string(tid)
		resp.Organization = &current
		resp.Organizations = orgs
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(resp))
}

// oidcProviderInfo is what the login page needs to show the OIDC buttons (no secrets). Its own fields describe the
// first provider, for web UIs and CLIs of earlier releases; Providers lists them all.
type oidcProviderInfo struct {
	Enabled     bool               `json:"enabled"`
	ButtonLabel string             `json:"button_label"`
	LoginURL    string             `json:"login_url"`
	Providers   []oidcProviderLink `json:"providers"`
}

// oidcProviderLink is one sign-in provider of the login page.
type oidcProviderLink struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	ButtonLabel string `json:"button_label"`
	LoginURL    string `json:"login_url"`
}

func (al *APIListener) oidcInfo() *oidcProviderInfo {
	if al.oidcLogin == nil {
		return nil
	}
	first := al.oidcLogin.providers[0].Config()
	info := &oidcProviderInfo{Enabled: true, ButtonLabel: first.ButtonLabel, LoginURL: "/api/v1" + oidcRoutePrefix + "/login"}
	for _, p := range al.oidcLogin.providers {
		c := p.Config()
		info.Providers = append(info.Providers, oidcProviderLink{ID: c.ID, Type: c.Type, ButtonLabel: c.ButtonLabel,
			LoginURL: "/api/v1" + oidcRoutePrefix + "/login?provider=" + url.QueryEscape(c.ID)})
	}
	return info
}

// logOIDC logs the providers at startup.
func (al *APIListener) logOIDC() {
	if al.oidcLogin == nil {
		return
	}
	for _, p := range al.oidcLogin.providers {
		c := p.Config()
		al.Logf(logger.LogLevelInfo, "OIDC sign-in enabled: provider %s (%s), issuer %s, operators %t, callback %s", c.ID, c.Type, c.Issuer,
			c.OperatorsAllowed(), al.oidcLogin.cfg.RedirectURL)
	}
}

// providerErrorReason maps an error the provider sent the callback to a reason for the web UI. Microsoft reports
// that an administrator must approve the app with AADSTS codes in the description.
func providerErrorReason(p *oidc.Provider, e, description string) (reason, text string) {
	if p != nil && p.Config().Type == chconfig.OIDCTypeMicrosoft {
		for _, code := range []string{"AADSTS65001", "AADSTS90094", "AADSTS90095", "AADSTS900941", "AADSTS90008"} {
			if strings.Contains(description, code) {
				return oidcErrAdminConsent, "An administrator of your organization must approve this app in Microsoft Entra first."
			}
		}
		if e == "consent_required" {
			return oidcErrAdminConsent, "An administrator of your organization must approve this app in Microsoft Entra first."
		}
	}
	if e == "access_denied" {
		return oidcErrAccessDenied, "The sign-in was canceled or refused at the provider."
	}
	return oidcErrServer, "The sign-in was canceled or refused at the provider."
}

// unverifiedDomainFailure is the reason and text of a Microsoft identity that can't be linked to an account.
func unverifiedDomainFailure(id *oidc.Identity) (reason, text string) {
	if id.Email == "" {
		return oidcErrUnverifiedDomain, "Microsoft didn't send an email address for this account, so it can't be matched with an account here. " +
			"Ask your IT administrator to give it one, or sign in with your password."
	}
	return oidcErrUnverifiedDomain, "Microsoft can't confirm that your organization owns the domain of " + id.Email +
		", so the address can't be matched with an account here. Your IT administrator can verify the domain in Microsoft Entra; " +
		"until then, sign in with your password."
}

// handleOIDCAdminConsent handles GET /oidc/admin-consent?provider=…: it sends an administrator of a Microsoft
// tenant to approve the app for the whole organization. Microsoft returns to the callback (oidcAdminConsentDone).
func (al *APIListener) handleOIDCAdminConsent(w http.ResponseWriter, req *http.Request) {
	p, ok := al.requestedProvider(w, req)
	if !ok {
		return
	}
	u := p.AdminConsentURL(oidcAdminConsentState + p.ID())
	w.Header().Set("Cache-Control", "no-store")
	if u == "" {
		al.oidcRedirect(w, req, url.Values{"error": {oidcErrUnknownProvider}, "error_description": {"This provider has no administrator approval."},
			"provider": {p.ID()}})
		return
	}
	http.Redirect(w, req, u, http.StatusFound)
}

// oidcAdminConsentState starts the state of an administrator's approval; the provider's id follows. It proves
// nothing: the outcome only tells the web UI what to show.
const oidcAdminConsentState = "admin-consent:"

// oidcAdminConsentDone ends an administrator's approval at the web UI. Nothing is trusted from the request (not the
// tenant Microsoft names): it only says whether to sign in now.
func (al *APIListener) oidcAdminConsentDone(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	params := url.Values{"admin_consent": {"granted"}}
	if q.Get("error") != "" || !strings.EqualFold(q.Get("admin_consent"), "true") {
		params.Set("admin_consent", "failed")
	}
	if id, ok := strings.CutPrefix(q.Get("state"), oidcAdminConsentState); ok {
		if p, ok := al.oidcLogin.provider(id); ok && id != "" {
			params.Set("provider", p.ID())
		}
	}
	al.Infof("oidc: administrator approval ended (%s) from %s: %q %q", params.Get("admin_consent"), chshare.RemoteIP(req), q.Get("error"),
		q.Get("error_description"))
	al.oidcRedirect(w, req, params)
}
