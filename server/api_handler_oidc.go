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
	// oidcCookie binds a pending sign-in to the browser that started it (login CSRF): over https oidcHostCookie,
	// which only this host can set (no Domain, Path /, Secure), so that a sibling subdomain can't plant or shadow
	// it; over plain http (tests, servers without TLS) oidcCookie. Releases before several providers used
	// oidcCookie over https too: it is read only for an ordinary sign-in of the legacy provider (oidcLogin.binding),
	// and can go once every node runs this release (see oidc.md, "Upgrading and rolling back a cluster").
	oidcCookie     = "procy_oidc"
	oidcHostCookie = "__Host-procy_oidc"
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
	// the provider doesn't vouch for the email, and this server can't send the code that would confirm it
	oidcErrConfirmUnavailable = "email_confirmation_unavailable"
	// the provider sent no email address, and this server can't send the code that would confirm a typed one
	oidcErrEmailRequired = "email_required"
	// too many confirmation codes for the address, the identity or from the address of the request
	oidcErrConfirmLimited = "confirmation_limited"
	// the confirmation code could not be sent
	oidcErrConfirmFailed = "confirmation_failed"
	// the email is an account's that signs in through another provider: connect this one from a session
	oidcErrOtherProvider = "other_provider"
	// an address the provider sent that this server can't use (not plain ASCII)
	oidcErrInvalidEmail = "invalid_email"
)

// oidcLogin is the OIDC sign-in of an API listener; nil without [oidc] enabled.
type oidcLogin struct {
	cfg chconfig.OIDCConfig
	// providers are those of [oidc], in its order; the first is the one older web UIs and CLIs know
	providers []*oidc.Provider
	store     oidc.Store
	now       func() time.Time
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

// provider returns the provider id; "" is the legacy one (a sign-in, ticket or session of an earlier release),
// false when there is none.
func (o *oidcLogin) provider(id string) (*oidc.Provider, bool) {
	if id == "" {
		id = o.legacyID()
		if id == "" {
			return nil, false
		}
	}
	for _, p := range o.providers {
		if p.ID() == id {
			return p, true
		}
	}
	return nil, false
}

// legacyID is the id of the legacy provider (chconfig.OIDCConfig.LegacyProvider), "" when there is none: sessions,
// codes and approvals naming no provider are of earlier releases, which had only it. Its sessions and codes keep the
// forms of those releases; every other provider's have forms they refuse.
func (o *oidcLogin) legacyID() string {
	if p, ok := o.cfg.LegacyProvider(); ok {
		for _, q := range o.providers {
			if q.ID() == p.ID {
				return p.ID
			}
		}
	}
	return ""
}

// legacy reports whether id ("" included) is the legacy provider.
func (o *oidcLogin) legacy(id string) bool {
	l := o.legacyID()
	return l != "" && (id == "" || id == l)
}

// groups are the issuer groups of the configured providers (oidc.Store.Resolve).
func (o *oidcLogin) groups() []string {
	out := make([]string, 0, len(o.providers))
	for _, p := range o.providers {
		out = append(out, p.Config().IssuerGroup())
	}
	return out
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
func (o *oidcLogin) names(only func(chconfig.OIDCProvider) bool, none ...string) string {
	var out []string
	for _, p := range o.providers {
		if only == nil || only(p.Config()) {
			out = append(out, providerName(p.Config()))
		}
	}
	switch len(out) {
	case 0:
		if len(none) > 0 {
			return none[0]
		}
		return "single sign-on"
	case 1:
		return out[0]
	}
	return strings.Join(out[:len(out)-1], ", ") + " or " + out[len(out)-1]
}

// operatorAllowed reports whether platform operators may sign in through the provider id ("" is the legacy one).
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
	if o != nil {
		al.initOIDCMail()
	}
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
		if _, ok := al.oidcLogin.provider(claims.IDP); !ok {
			// the provider was removed from [oidc]: its sessions end
			return false, nil
		}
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

// oidcAllowedVia reports whether a membership of policy p may sign in through the provider id ("" is the legacy one):
// platform operators only through the providers of [oidc] with operators = true.
func (al *APIListener) oidcAllowedVia(p oidc.Policy, provider string) bool {
	if !p.OIDCAllowed() || al.oidcLogin == nil {
		return false
	}
	if _, ok := al.oidcLogin.provider(provider); !ok {
		// a removed provider, or none named and no legacy provider: never allowed
		return false
	}
	return !p.System || al.oidcLogin.operatorAllowed(provider)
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
	// %q: who and detail hold text of the provider and of the request
	al.Infof("oidc: %s failed (%s) for %q from %s: %q", what, reason, who, chshare.RemoteIP(req), detail)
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
	if org, ok := req.Context().Value(oidcSignupOrg{}).(string); ok {
		// the signup page keeps what the person entered
		params.Set("organization_name", org)
	}
	if v, _ := req.Context().Value(oidcConnectTarget{}).(bool); v {
		params.Set("connect", "1")
	}
	al.oidcRedirect(w, req, params)
}

// oidcConnectTarget marks a request of a connection (Connect in the profile), whose errors the web UI shows there.
type oidcConnectTarget struct{}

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
	al.oidcLogin.setCookie(w, value, maxAge)
}

// secure reports whether the server is reached over https (from redirect_url).
func (o *oidcLogin) secure() bool { return strings.HasPrefix(o.cfg.RedirectURL, "https://") }

// setCookie sets the browser binding cookie (value "" with maxAge -1 clears it, and the one of the previous release).
func (o *oidcLogin) setCookie(w http.ResponseWriter, value string, maxAge int) {
	// Path /: the connection steps under /me need it too
	c := &http.Cookie{
		Name:     oidcCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		// the callback is a top-level navigation from the provider: Lax cookies are sent with it
		SameSite: http.SameSiteLaxMode,
	}
	if o.secure() {
		c.Name, c.Secure = oidcHostCookie, true
	}
	if maxAge < 0 && o.cookiePath != "/" {
		// the previous release's cookie (on the OIDC routes' path) goes too
		//nolint:gosec // G124: clears a cookie; HttpOnly, and Secure over https
		http.SetCookie(w, &http.Cookie{Name: oidcCookie, Path: o.cookiePath, MaxAge: -1, HttpOnly: true, Secure: o.secure(),
			SameSite: http.SameSiteLaxMode})
	}
	//nolint:gosec // G124: HttpOnly and SameSite are set; Secure (and the __Host- prefix) whenever the server is reached over https
	http.SetCookie(w, c)
}

// binding returns the browser binding of req: false when it has none, or more than one cookie of the name (one may
// have been planted). legacyOK: the step may have started on a node of the previous release (an ordinary sign-in
// of the legacy provider), so over https the cookie of that release counts when there is no other (legacy true).
// Never for a confirmation or a connection, which that release doesn't have.
func (o *oidcLogin) binding(req *http.Request, legacyOK bool) (value string, legacy, ok bool) {
	named := func(name string) []string {
		var out []string
		for _, c := range req.Cookies() {
			if c.Name == name {
				out = append(out, c.Value)
			}
		}
		return out
	}
	name := oidcCookie
	if o.secure() {
		name = oidcHostCookie
	}
	if v := named(name); len(v) > 0 {
		return v[0], false, len(v) == 1 && v[0] != ""
	}
	if o.secure() && legacyOK {
		if v := named(oidcCookie); len(v) == 1 && v[0] != "" {
			return v[0], true, true
		}
	}
	return "", false, false
}

// handleOIDCLogin handles GET /oidc/login?provider=…&return_to=/path: it starts a sign-in and redirects to the
// provider (without provider, the first one).
func (al *APIListener) handleOIDCLogin(w http.ResponseWriter, req *http.Request) {
	if c := req.URL.Query().Get("connect"); c != "" {
		al.startOIDCConnect(w, req, c)
		return
	}
	al.startOIDC(w, req, safeReturnTo(req.URL.Query().Get("return_to")))
}

// requestedProvider returns the provider GET /oidc/login or /oidc/signup names; it answers the web UI itself when
// there is no such provider.
func (al *APIListener) requestedProvider(w http.ResponseWriter, req *http.Request) (*oidc.Provider, bool) {
	id := req.URL.Query().Get("provider")
	if id == "" {
		// an earlier web UI, which shows the first provider's button (AuthProviderResponse): a start, not a session
		id = al.oidcLogin.providers[0].ID()
	}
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
	provider, ok := al.requestedProvider(w, req)
	if !ok {
		return
	}
	al.beginOIDC(w, req, provider, oidc.Login{ReturnTo: returnTo})
}

// beginOIDC stores the pending sign-in l (its secrets filled in here) with provider and redirects to it.
func (al *APIListener) beginOIDC(w http.ResponseWriter, req *http.Request, provider *oidc.Provider, l oidc.Login) {
	o := al.oidcLogin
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
	l.StateHash, l.Nonce, l.Verifier, l.BindingHash = oidc.Hash(state), nonce, verifier, oidc.Hash(binding)
	l.ExpiresAt, l.Provider = o.now().Add(oidc.LoginTTL), provider.ID()
	err = o.store.SaveLogin(req.Context(), l)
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
	// the cookie is cleared unless the sign-in succeeds (then it binds the code until POST /oidc/token)
	al.oidcSetCookie(w, "", -1)
	if login != nil && al.signup != nil {
		if org, ok := signupOrganization(login.ReturnTo); ok {
			// a signup: its outcome goes to the signup page
			req = withOIDCSignupTarget(req, org)
		}
	}
	if login != nil && login.ConnectUser != "" {
		req = req.WithContext(context.WithValue(req.Context(), oidcConnectTarget{}, true))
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
	// the cookie of the previous release only for an ordinary sign-in of the legacy provider it may have started
	binding, legacyCookie, ok := o.binding(req, login.ConnectUser == "" && o.legacy(login.Provider))
	if !ok || subtle.ConstantTimeCompare([]byte(oidc.Hash(binding)), []byte(login.BindingHash)) != 1 {
		al.oidcFail(w, req, oidcErrInvalidState, "The sign-in was started in another browser. Start again.", "", "browser binding cookie missing, repeated or wrong")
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
	if login.ConnectUser != "" {
		al.oidcConnected(w, req, provider, id, login, binding)
		return
	}
	al.oidcVerified(w, req, provider, id, oidcPending{returnTo: login.ReturnTo, bindingHash: login.BindingHash, binding: binding,
		legacyCookie: legacyCookie})
}

// oidcPending is what the end of a sign-in needs of its start (the pending sign-in, or a confirmation).
type oidcPending struct {
	returnTo string
	// bindingHash and binding: the browser binding, as stored and as the cookie has it
	bindingHash, binding string
	// legacyCookie: the binding came in the cookie of the previous release (a sign-in started on such a node): fine
	// for an ordinary sign-in, never for a confirmation
	legacyCookie bool
}

// oidcWho names the person of id in logs and audit entries.
func oidcWho(p *oidc.Provider, id *oidc.Identity) string {
	if p.Config().Type == chconfig.OIDCTypeMicrosoft {
		// the tenant and object id name the person; the email is the tenant's to set
		return id.Email + " (tenant " + id.TenantID + ", object " + id.Subject + ")"
	}
	return id.Email
}

// oidcVerified goes on with a verified identity of provider: an email the provider doesn't vouch for (or none) is
// confirmed by a code first (oidcConfirm), unless the identity is pinned already; Google's rules are unchanged (an
// unverified or unmanaged address is refused).
func (al *APIListener) oidcVerified(w http.ResponseWriter, req *http.Request, provider *oidc.Provider, id *oidc.Identity, p oidcPending) {
	who := oidcWho(provider, id)
	google := provider.Config().Type == chconfig.OIDCTypeGoogle
	if google && (!id.EmailVerified || id.Email == "") {
		al.oidcFail(w, req, oidcErrEmailUnverified, "The email address of this account is not verified at the provider.", id.Email, "email not verified")
		return
	}
	if id.Email != "" && !provider.DomainAllowed(*id) {
		al.oidcFail(w, req, oidcErrDomainNotAllowed, "Accounts of this domain can't sign in here.", who,
			fmt.Sprintf("domain not allowed, hd=%s, domain verified=%t", id.HostedDomain, id.DomainVerified))
		return
	}
	if !id.Linkable && !google {
		r, err := al.oidcLogin.store.Resolve(req.Context(), *id, false, al.oidcLogin.groups())
		switch {
		case err == nil && r.Pinned:
			// signed in before: the pinned identity needs no proof of the address
			if _, ok := signupOrganization(p.returnTo); ok && al.signup != nil {
				al.oidcFail(w, req, oidcErrAccountExists, "There is already an account for "+r.Username+". Sign in instead.", who,
					"signup of an identity pinned to an account")
				return
			}
		case err == nil, errors.Is(err, oidc.ErrNotLinkable):
			al.oidcConfirm(w, req, provider, id, p)
			return
		default:
			al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", who, err.Error())
			return
		}
	}
	al.oidcFinish(w, req, provider, id, p)
}

// oidcFinish ends a sign-in (or a signup) of an identity whose email the provider vouched for, a code confirmed, or
// that is pinned already: the sign-in policy is checked before anything is pinned, then the browser gets a one-time
// sign-in code.
func (al *APIListener) oidcFinish(w http.ResponseWriter, req *http.Request, provider *oidc.Provider, id *oidc.Identity, p oidcPending) {
	o := al.oidcLogin
	ctx := req.Context()
	who := oidcWho(provider, id)
	if org, ok := signupOrganization(p.returnTo); ok && al.signup != nil {
		al.oidcSignupFinish(w, req, provider, id, org)
		return
	}
	r, err := o.store.Resolve(ctx, *id, false, o.groups())
	if errors.Is(err, oidc.ErrConfirmFirst) && !id.Confirmed {
		// the account's only identities are of providers no longer configured: the address is confirmed first
		al.oidcConfirm(w, req, provider, id, p)
		return
	}
	if err != nil {
		al.oidcResolveFailed(w, req, provider, id, r, err)
		return
	}
	username := r.Username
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
	if !r.Pinned {
		// allowed: now the identity is pinned (Resolve checks again, atomically)
		if r, err = o.store.Resolve(ctx, *id, true, o.groups()); err != nil {
			al.oidcResolveFailed(w, req, provider, id, r, err)
			return
		}
		if r.Username != username {
			al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again.", who, "the account changed during the sign-in")
			return
		}
		if r.Linked {
			al.oidcLinked(req, provider, id, username, "linked")
		}
	}
	// a provider other than the legacy one gets a code that nodes of the previous release don't find
	code, err := oidc.RandomToken()
	if !o.legacy(provider.ID()) {
		code, err = oidc.LaterCode()
	}
	if err == nil {
		err = o.store.SaveTicket(ctx, oidc.Ticket{CodeHash: oidc.TicketHash(code), Username: username, BindingHash: p.bindingHash,
			ExpiresAt: o.now().Add(oidc.TicketTTL), Provider: provider.ID()})
	}
	if err != nil {
		al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", username, err.Error())
		return
	}
	// the same browser trades the code: the binding cookie stays until then
	al.oidcSetCookie(w, p.binding, int(oidc.TicketTTL/time.Second))
	params := url.Values{"code": {code}, "provider": {provider.ID()}}
	if p.returnTo != "" {
		params.Set("return_to", p.returnTo)
	}
	al.oidcRedirect(w, req, params)
}

// oidcResolveFailed ends a sign-in whose identity Resolve refused (r: what it found).
func (al *APIListener) oidcResolveFailed(w http.ResponseWriter, req *http.Request, provider *oidc.Provider, id *oidc.Identity, r oidc.Resolution,
	err error) {
	o := al.oidcLogin
	who := oidcWho(provider, id)
	name := o.name(provider.ID())
	switch {
	case errors.Is(err, oidc.ErrNotLinkable) && provider.Config().Type == chconfig.OIDCTypeGoogle:
		al.oidcFail(w, req, oidcErrUnmanagedEmail, "Google doesn't manage the address "+id.Email+
			" of this Google account, so it can't be linked. Sign in with your password, or use a Gmail or Google Workspace account.", id.Email, "not linkable")
	case errors.Is(err, oidc.ErrNotLinkable):
		al.oidcFail(w, req, oidcErrUnverifiedDomain, unverifiedDomainText(id), who, "not linkable")
	case errors.Is(err, oidc.ErrOtherProvider):
		// shown only once the address is vouched for or confirmed: it says the account exists
		way := al.signInWays(req.Context(), r.Username)
		al.oidcFail(w, req, oidcErrOtherProvider, "The account "+r.Username+" signs in with "+way+". Sign in with "+way+", then connect "+name+
			" in your profile.", who, "the account has an identity of another provider")
	case errors.Is(err, oidc.ErrUnknownAccount):
		al.oidcFail(w, req, oidcErrUnknownAccount, "There is no account for "+id.Email+". Ask your administrator to add you, or sign up.", who, "no account")
	case errors.Is(err, oidc.ErrAmbiguous):
		al.oidcFail(w, req, oidcErrAmbiguous, "Several accounts match "+id.Email+". Ask your administrator.", who, "ambiguous")
	case errors.Is(err, oidc.ErrMismatch):
		al.oidcFail(w, req, oidcErrAccountMismatch, "The account "+id.Email+" is linked to a different "+name+" account.", who,
			"pinned to another identity; this one is "+id.Issuer+" "+id.Subject)
	default:
		al.oidcFail(w, req, oidcErrServer, "The sign-in failed. Try again later.", who, err.Error())
	}
}

// signInWays names the providers the account of username signs in with ("Google", "Google or Microsoft"), or "your
// password" when none of them is offered any more.
func (al *APIListener) signInWays(ctx context.Context, username string) string {
	ids, err := al.oidcLogin.store.Identities(ctx, username)
	if err != nil {
		return "the way you use now"
	}
	seen := map[string]bool{}
	return al.oidcLogin.names(func(c chconfig.OIDCProvider) bool {
		for _, id := range ids {
			if id.Group == c.IssuerGroup() && !seen[c.ID] {
				seen[c.ID] = true
				return true
			}
		}
		return false
	}, "your password")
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
	codeHash := oidc.TicketHash(in.Code)
	t, err := o.store.GetTicket(ctx, codeHash, o.now())
	if err == nil && t.Purpose != oidc.PurposeSignIn {
		// a connection's code signs nobody in
		err = oidc.ErrNotFound
	}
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
	if _, ok := o.provider(t.Provider); !ok {
		al.jsonErrorResponseWithTitle(w, http.StatusUnauthorized, "this sign-in option isn't offered here any more: sign in again")
		return
	}
	// login CSRF: a code is traded only by the browser that started its sign-in (the cookie of the previous release
	// only for an ordinary sign-in of the legacy provider, which a node of that release may have started)
	if c, _, ok := o.binding(req, t.Purpose == "" && o.legacy(t.Provider)); !ok ||
		subtle.ConstantTimeCompare([]byte(oidc.Hash(c)), []byte(t.BindingHash)) != 1 {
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
		providerID = o.legacyID()
	}
	tctx := al.oidcSessionContext(tenant.WithID(ctx, tid), providerID)
	user, err := al.userService.GetByUsername(tctx, t.Username)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if user == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusForbidden, "the account is no longer a member there")
		return
	}
	tokenStr, err := bearer.CreateAuthToken(bearer.WithWeb(tctx), al.apiSessions, al.config.API.JWTSecret, lifetime, t.Username,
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
	var operators []string
	for _, p := range al.oidcLogin.providers {
		c := p.Config()
		al.Logf(logger.LogLevelInfo, "OIDC sign-in enabled: provider %s (%s), issuer %s, operators %t, callback %s", c.ID, c.Type, c.Issuer,
			c.OperatorsAllowed(), al.oidcLogin.cfg.RedirectURL)
		if c.OperatorsAllowed() {
			operators = append(operators, c.ID)
		}
	}
	al.Logf(logger.LogLevelInfo, "OIDC: platform operators may sign in through %s only", strings.Join(operators, ", "))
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

// unverifiedDomainText is the text of oidcErrUnverifiedDomain: a Microsoft identity that can't be linked to an
// account.
func unverifiedDomainText(id *oidc.Identity) string {
	if id.Email == "" {
		return "Microsoft didn't send an email address for this account, so it can't be matched with an account here. " +
			"Ask your IT administrator to give it one, or sign in with your password."
	}
	return "Microsoft can't confirm that your organization owns the domain of " + id.Email +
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
	state := oidcAdminConsentState + p.ID()
	if req.URL.Query().Get("signup") == "1" {
		// back to the signup page, where the person continues their signup
		state += oidcAdminConsentSignup
	}
	u := p.AdminConsentURL(state)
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

// oidcAdminConsentSignup ends the state of an approval asked for from the signup page (GET /oidc/admin-consent?signup=1).
const oidcAdminConsentSignup = ":signup"

// oidcAdminConsentDone ends an administrator's approval at the web UI. Nothing is trusted from the request (not the
// tenant Microsoft names): it only says whether to sign in now.
func (al *APIListener) oidcAdminConsentDone(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	params := url.Values{"admin_consent": {"granted"}}
	if q.Get("error") != "" || !strings.EqualFold(q.Get("admin_consent"), "true") {
		params.Set("admin_consent", "failed")
	}
	if id, ok := strings.CutPrefix(q.Get("state"), oidcAdminConsentState); ok {
		var signup bool
		if id, signup = strings.CutSuffix(id, oidcAdminConsentSignup); signup && al.signup != nil {
			req = withOIDCSignupTarget(req, "")
		}
		if p, ok := al.oidcLogin.provider(id); ok && id != "" {
			params.Set("provider", p.ID())
		}
	}
	al.Infof("oidc: administrator approval ended (%s) from %s: %q %q", params.Get("admin_consent"), chshare.RemoteIP(req), q.Get("error"),
		q.Get("error_description"))
	al.oidcRedirect(w, req, params)
}

// oidcSecretParams are the query parameters of sign-in URLs that the access log never keeps: a connection's
// one-time start, the provider's authorization code and state.
var oidcSecretParams = []string{"connect", "code", "state"}

// redactForAccessLog wraps the access log handler next: the request URI it logs has the one-time values of sign-in
// URLs left out (handlers read req.URL, which keeps them).
func redactForAccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.Contains(req.URL.Path, oidcRoutePrefix+"/") && req.URL.RawQuery != "" {
			q := req.URL.Query()
			changed := false
			for _, k := range oidcSecretParams {
				if q.Has(k) {
					q.Set(k, "-")
					changed = true
				}
			}
			if changed {
				r2 := req.Clone(req.Context())
				r2.RequestURI = req.URL.EscapedPath() + "?" + q.Encode()
				req = r2
			}
		}
		next.ServeHTTP(w, req)
	})
}
