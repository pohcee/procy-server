package chserver

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/oidc"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/tenant"
)

// CLI sign-in ("procy login", device authorization in the style of RFC 8628; docs: api-doc paths/cli-login*):
//   - POST /cli-login (public) starts it: a device code for the CLI, a short user code for the person;
//   - GET /cli-login/{user_code} (session) shows it on the web UI's confirmation page;
//   - POST /cli-login/{user_code}/approve or /deny (session) decides it: an approval binds the approving login, the
//     organization of its session and how that session signed in, checked as POST /me/organization does;
//   - POST /cli-login/token (public) is polled by the CLI with the device code until it gets the session, once.
//
// It works with or without [oidc]: password sessions approve too. Every step reads and writes the shared store.

const (
	cliLoginRoute = "/cli-login"
	// cliLoginUIPath is the confirmation page of the web UI (below its address).
	cliLoginUIPath = "/cli-login"
	// cliLoginDefaultLifetime is the lifetime of a CLI session when the CLI asks for none.
	cliLoginDefaultLifetime = 30 * 24 * time.Hour
	// cliLoginStartsPerIP and cliLoginStartsWindow bound how many CLI sign-ins one address starts.
	cliLoginStartsPerIP  = 10
	cliLoginStartsWindow = 10 * time.Minute
	// cliLoginStartsPerNode bounds how many CLI sign-ins one node starts per minute, from anywhere.
	cliLoginStartsPerNode = 120
	// auditApplicationCLILogin is the audit log application of CLI sign-ins.
	auditApplicationCLILogin = "auth.cli_login"
)

// Error codes of POST /cli-login/token (RFC 8628 section 3.5) and of the other CLI sign-in routes.
const (
	cliErrPending      = "authorization_pending"
	cliErrSlowDown     = "slow_down"
	cliErrExpired      = "expired_token"
	cliErrAccessDenied = "access_denied"
	cliErrInvalid      = "invalid_request"
	cliErrUnknownCode  = "unknown_code"
	cliErrDecided      = "already_decided"
	cliErrRateLimited  = "rate_limited"
)

// cliLogin is the CLI sign-in of an API listener.
type cliLogin struct {
	store oidc.Store
	now   func() time.Time
	// interval is the polling interval the CLI is told (whole seconds)
	interval time.Duration
	// starts counts the CLI sign-ins started per network (an IPv4 address, an IPv6 /64), allStarts all of them
	// (this node)
	starts, allStarts *windowCounter
}

func newCLILogin(store oidc.Store) *cliLogin {
	if store == nil {
		return nil
	}
	return &cliLogin{store: store, now: time.Now, interval: oidc.CLILoginInterval,
		starts:    newWindowCounter(cliLoginStartsPerIP, cliLoginStartsWindow),
		allStarts: newWindowCounter(cliLoginStartsPerNode, time.Minute)}
}

// windowCounter counts events per key in a fixed window.
type windowCounter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	m      map[string]*windowCount
}

type windowCount struct {
	n     int
	start time.Time
}

func newWindowCounter(maxEvents int, window time.Duration) *windowCounter {
	return &windowCounter{max: maxEvents, window: window, m: map[string]*windowCount{}}
}

// allow counts an event of key at now and reports whether it is within the limit.
func (c *windowCounter) allow(key string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) > 10000 {
		for k, e := range c.m {
			if now.Sub(e.start) >= c.window {
				delete(c.m, k)
			}
		}
	}
	e, ok := c.m[key]
	if !ok || now.Sub(e.start) >= c.window {
		e = &windowCount{start: now}
		c.m[key] = e
	}
	e.n++
	return e.n <= c.max
}

// uiOrigin is the address of the web UI the CLI sends the person to: [oidc] ui_url, else [signup] public_url, else
// [api] base_url, else the scheme and host of req (the web UI served by this server).
func (al *APIListener) uiOrigin(req *http.Request) string {
	if al.oidcLogin != nil && al.oidcLogin.cfg.UIURL != "" {
		return strings.TrimRight(al.oidcLogin.cfg.UIURL, "/")
	}
	if al.config.Signup.Enabled && al.config.Signup.PublicURL != "" {
		return strings.TrimRight(al.config.Signup.PublicURL, "/")
	}
	if al.config.API.BaseURL != "" {
		return strings.TrimRight(al.config.API.BaseURL, "/")
	}
	scheme := "http"
	if req.TLS != nil || strings.EqualFold(req.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + req.Host
}

// auditCLILogin writes action of the CLI sign-in l to the audit log of ctx's tenant as username, with why ("" for
// no reason).
func (al *APIListener) auditCLILogin(ctx context.Context, req *http.Request, username, action string, l *oidc.CLILogin, reason string) {
	details := map[string]string{"client_name": l.ClientName, "ip": l.IP, "user_agent": l.UserAgent}
	if reason != "" {
		details["reason"] = reason
	}
	al.auditLog.Entry(auditApplicationCLILogin, action).
		WithHTTPRequest(req.WithContext(api.WithUser(ctx, username))).
		WithID(cliLoginAuditID(l.UserCodeHash)).
		WithRequest(details).
		Save()
}

// cliLoginAuditID names a CLI sign-in in the audit log without revealing its code.
func cliLoginAuditID(userCodeHash string) string {
	if len(userCodeHash) > 16 {
		return userCodeHash[:16]
	}
	return userCodeHash
}

type cliLoginStartRequest struct {
	ClientName string `json:"client_name"`
}

type cliLoginStartResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// handleCLILoginStart handles POST /cli-login (public): it starts a CLI sign-in.
func (al *APIListener) handleCLILoginStart(w http.ResponseWriter, req *http.Request) {
	c := al.cliLogin
	ctx := req.Context()
	w.Header().Set("Cache-Control", "no-store")
	var in cliLoginStartRequest
	if req.ContentLength != 0 {
		if err := parseRequestBody(req.Body, &in); err != nil {
			al.jsonError(w, err)
			return
		}
	}
	in.ClientName = strings.TrimSpace(in.ClientName)
	if len([]rune(in.ClientName)) > oidc.CLIClientNameMax || strings.IndexFunc(in.ClientName, unicode.IsControl) >= 0 {
		al.jsonErrorResponseWithErrCode(w, http.StatusBadRequest, cliErrInvalid, "client_name: at most 64 characters, no control characters")
		return
	}
	ip := chshare.RemoteIP(req)
	now := c.now()
	if !c.starts.allow(networkOf(ip), now) || !c.allStarts.allow("", now) {
		al.jsonErrorResponseWithErrCode(w, http.StatusTooManyRequests, cliErrRateLimited, "too many CLI sign-ins from this address: try again later")
		return
	}
	userAgent := req.UserAgent()
	if len(userAgent) > 512 {
		userAgent = userAgent[:512]
	}
	var deviceCode, userCode string
	var l oidc.CLILogin
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		if deviceCode, err = oidc.RandomToken(); err != nil {
			break
		}
		if userCode, err = oidc.NewUserCode(); err != nil {
			break
		}
		l = oidc.CLILogin{
			DeviceCodeHash: oidc.Hash(deviceCode),
			UserCodeHash:   oidc.Hash(userCode),
			ClientName:     in.ClientName,
			IP:             ip,
			UserAgent:      userAgent,
			CreatedAt:      now,
			ExpiresAt:      now.Add(oidc.CLILoginTTL),
			Interval:       int(c.interval / time.Second),
		}
		if err = c.store.SaveCLILogin(ctx, l); !errors.Is(err, oidc.ErrConflict) {
			break
		}
	}
	if err != nil {
		al.jsonErrorResponse(w, http.StatusInternalServerError, err)
		return
	}
	// no audit entry: anyone may start one; approvals, denials, sessions and refusals are audited
	shown := oidc.FormatUserCode(userCode)
	uri := al.uiOrigin(req) + cliLoginUIPath
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(cliLoginStartResponse{
		DeviceCode:              deviceCode,
		UserCode:                shown,
		VerificationURI:         uri,
		VerificationURIComplete: uri + "?code=" + shown,
		ExpiresIn:               int(oidc.CLILoginTTL / time.Second),
		Interval:                l.Interval,
	}))
}

type cliLoginTokenRequest struct {
	DeviceCode    string `json:"device_code"`
	TokenLifetime int64  `json:"token_lifetime"`
}

type cliLoginTokenResponse struct {
	Token        string    `json:"token"`
	Username     string    `json:"username"`
	Organization string    `json:"organization"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// cliTokenError answers a poll of POST /cli-login/token with an RFC 8628 error code.
func (al *APIListener) cliTokenError(w http.ResponseWriter, code, title string) {
	al.jsonErrorResponseWithErrCode(w, http.StatusBadRequest, code, title)
}

// cliTokenLifetime is the lifetime of the session a CLI asked for (seconds; 0 for the default), capped by the
// longest a session may live.
func cliTokenLifetime(seconds int64) time.Duration {
	if seconds <= 0 {
		return cliLoginDefaultLifetime
	}
	if seconds > int64(bearer.DefaultMaxTokenLifetime/time.Second) {
		return bearer.DefaultMaxTokenLifetime
	}
	return time.Duration(seconds) * time.Second
}

// handleCLILoginToken handles POST /cli-login/token (public): the CLI polls with its device code and gets the
// session once the sign-in is approved. The sign-in is consumed by the answer that carries the session.
func (al *APIListener) handleCLILoginToken(w http.ResponseWriter, req *http.Request) {
	c := al.cliLogin
	ctx := req.Context()
	w.Header().Set("Cache-Control", "no-store")
	var in cliLoginTokenRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if in.DeviceCode == "" {
		al.cliTokenError(w, cliErrInvalid, "device_code is required")
		return
	}
	now := c.now()
	deviceCodeHash := oidc.Hash(in.DeviceCode)
	l, tooSoon, err := c.store.PollCLILogin(ctx, deviceCodeHash)
	switch {
	case errors.Is(err, oidc.ErrNotFound):
		// a device code that never existed (or expired long ago) is guessed: it counts for the IP ban
		al.handleBannedIPs(req, false)
		al.cliTokenError(w, cliErrExpired, "the sign-in expired or is unknown: start again")
		return
	case err != nil:
		al.jsonError(w, err)
		return
	}
	switch {
	case l.Denied:
		al.cliTokenError(w, cliErrAccessDenied, "the sign-in was denied")
		return
	case l.Used || !l.ExpiresAt.After(now):
		al.cliTokenError(w, cliErrExpired, "the sign-in expired or was used already: start again")
		return
	}
	// a poll sooner than the interval (with some slack for the network; on the store's clock) is told to slow down
	if tooSoon {
		al.cliTokenError(w, cliErrSlowDown, "polling too fast: wait longer between polls")
		return
	}
	if l.ApprovedBy == "" {
		al.cliTokenError(w, cliErrPending, "waiting for the sign-in to be approved")
		return
	}

	tctx := tenant.WithID(ctx, tenant.ID(l.TenantID))
	// the approval is checked again: the membership and the sign-in policy may have changed since
	user, err := al.userService.GetByUsername(tctx, l.ApprovedBy)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if user == nil {
		al.auditCLILogin(tctx, req, l.ApprovedBy, "token_refused", l, "no longer a member")
		al.cliTokenError(w, cliErrAccessDenied, "the account is no longer a member of the organization")
		return
	}
	if err := al.cliSessionAllowed(tctx, l.ApprovedBy, l.AuthMethod, l.AuthProvider); err != nil {
		al.auditCLILogin(tctx, req, l.ApprovedBy, "token_refused", l, "sign-in policy: "+err.Error())
		al.cliTokenError(w, cliErrAccessDenied, "the organization's sign-in policy no longer allows this sign-in")
		return
	}
	if l.SessionID != 0 {
		ended, err := al.sessionIDEnded(tctx, l.SessionID)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if ended {
			al.auditCLILogin(tctx, req, l.ApprovedBy, "token_refused", l, "the session that approved it ended")
			al.cliTokenError(w, cliErrAccessDenied, "you signed out where you approved the sign-in: start again")
			return
		}
	}
	tctx = bearer.WithSignedInAt(tctx, l.SignedInAt)
	if l.AuthMethod == bearer.AuthMethodOIDC {
		tctx = al.oidcSessionContext(tctx, al.cliProvider(l.AuthProvider))
	}
	lifetime := cliTokenLifetime(in.TokenLifetime)
	expiresAt := time.Now().Add(lifetime)
	tokenStr, err := bearer.CreateAuthToken(tctx, al.apiSessions, al.config.API.JWTSecret, lifetime, l.ApprovedBy,
		bearer.ScopesAllExcluding2FaCheck, req.UserAgent(), chshare.RemoteIP(req))
	if err != nil {
		al.auditCLILogin(tctx, req, l.ApprovedBy, "token_failed", l, err.Error())
		al.jsonErrorResponse(w, http.StatusInternalServerError, err)
		return
	}
	// Using the sign-in comes last: one session only is given out, and none after endSessions, which either finds the
	// session or ends the sign-in.
	if err := c.store.UseCLILogin(ctx, deviceCodeHash, now); err != nil {
		if err := al.dropSession(tctx, tokenStr); err != nil {
			al.jsonError(w, err)
			return
		}
		if errors.Is(err, oidc.ErrExpired) {
			al.cliTokenError(w, cliErrExpired, "the sign-in expired or was used already: start again")
			return
		}
		al.jsonError(w, err)
		return
	}
	al.auditCLILogin(tctx, req, l.ApprovedBy, "token", l, "")
	al.loginSucceeded(tctx, l.ApprovedBy)
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(cliLoginTokenResponse{
		Token:        tokenStr,
		Username:     l.ApprovedBy,
		Organization: l.TenantID,
		ExpiresAt:    expiresAt.UTC().Truncate(time.Second),
	}))
}

// cliProvider is the provider of a CLI sign-in approved by an OIDC session: "" (approved by an earlier release) is
// the legacy provider ("" when there is none: such a sign-in is refused).
func (al *APIListener) cliProvider(id string) string {
	if id == "" && al.oidcLogin != nil {
		return al.oidcLogin.legacyID()
	}
	return id
}

// cliSessionAllowed checks, as POST /me/organization does, that username may have a session in the tenant of ctx
// that signed in by method (bearer.AuthMethodOIDC through provider, or a password).
func (al *APIListener) cliSessionAllowed(ctx context.Context, username, method, provider string) error {
	policy, err := al.signInPolicy(ctx, username)
	if err != nil {
		return err
	}
	if policy.Service() {
		return errServiceAccount
	}
	if method == bearer.AuthMethodOIDC {
		if !al.oidcAllowedVia(policy, al.cliProvider(provider)) {
			return errOIDCNotAllowed
		}
		return nil
	}
	if !policy.PasswordAllowed() {
		return al.errOIDCRequired()
	}
	return nil
}

// errOIDCNotAllowed doesn't send anyone to a password: operators and organizations that require single sign-on have none.
var errOIDCNotAllowed = errors.New("you can't use this sign-in provider in this organization: sign in again another way it allows")

type cliLoginInfo struct {
	UserCode   string    `json:"user_code"`
	ClientName string    `json:"client_name"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	State      string    `json:"state"`
	// SameIP: the CLI sign-in was started from the network of the request (the same IPv4 address, the same IPv6
	// /64). The web UI asks for the code to be typed and warns when it wasn't: a link sent by someone else.
	SameIP bool `json:"same_ip"`
}

// cliLoginOf returns the CLI sign-in named by the {user_code} of req for a session (basic auth is refused, like
// switching organizations). It answers and returns nil when there is none: an unknown or expired code counts for
// the IP ban, as a guessed sign-in code does.
func (al *APIListener) cliLoginOf(w http.ResponseWriter, req *http.Request) (*oidc.CLILogin, string) {
	if _, _, basic := req.BasicAuth(); basic {
		al.jsonErrorResponseWithTitle(w, http.StatusForbidden, "approving a CLI sign-in needs a session token: API tokens and passwords sent with each request are bound to one organization")
		return nil, ""
	}
	w.Header().Set("Cache-Control", "no-store")
	code, ok := oidc.NormalizeUserCode(mux.Vars(req)["user_code"])
	if !ok {
		al.handleBannedIPs(req, false)
		al.jsonErrorResponseWithErrCode(w, http.StatusNotFound, cliErrUnknownCode, "no such CLI sign-in code")
		return nil, ""
	}
	l, err := al.cliLogin.store.CLILoginByUserCode(req.Context(), oidc.Hash(code))
	if errors.Is(err, oidc.ErrNotFound) {
		al.handleBannedIPs(req, false)
		al.jsonErrorResponseWithErrCode(w, http.StatusNotFound, cliErrUnknownCode, "no such CLI sign-in code")
		return nil, ""
	}
	if err != nil {
		al.jsonError(w, err)
		return nil, ""
	}
	return l, code
}

// handleGetCLILogin handles GET /cli-login/{user_code} (session): the confirmation page's view of a CLI sign-in.
func (al *APIListener) handleGetCLILogin(w http.ResponseWriter, req *http.Request) {
	l, code := al.cliLoginOf(w, req)
	if l == nil {
		return
	}
	info := newCLILoginInfo(req, l, code, al.cliLogin.now())
	if info.State == oidc.CLIStateExpired {
		al.handleBannedIPs(req, false)
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(info))
}

// handleApproveCLILogin handles POST /cli-login/{user_code}/approve (session).
func (al *APIListener) handleApproveCLILogin(w http.ResponseWriter, req *http.Request) {
	al.decideCLILogin(w, req, false)
}

// handleDenyCLILogin handles POST /cli-login/{user_code}/deny (session).
func (al *APIListener) handleDenyCLILogin(w http.ResponseWriter, req *http.Request) {
	al.decideCLILogin(w, req, true)
}

// decideCLILogin approves (or denies) a CLI sign-in with the session of req. An approval binds the login, the
// organization of the session and how the session signed in; the organization's sign-in policy is checked as
// POST /me/organization checks it.
func (al *APIListener) decideCLILogin(w http.ResponseWriter, req *http.Request, deny bool) {
	ctx := req.Context()
	l, code := al.cliLoginOf(w, req)
	if l == nil {
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	d := oidc.CLIDecision{Denied: true}
	action := "deny"
	if !deny {
		method := sessionAuthMethod(req, al.config.API.JWTSecret)
		provider := al.sessionAuthProvider(req)
		if err := al.cliSessionAllowed(ctx, user.Username, method, provider); err != nil {
			if errors.Is(err, errOIDCNotAllowed) {
				al.jsonErrorResponseWithTitle(w, http.StatusForbidden, err.Error())
				return
			}
			al.respondSignInError(w, err)
			return
		}
		d = oidc.CLIDecision{ApprovedBy: user.Username, TenantID: string(tid), AuthMethod: method, AuthProvider: provider}
		if s := al.loginSession(req); s != nil {
			d.SessionID, d.SignedInAt = s.SessionID, s.SignedInAt
		}
		action = "approve"
	}
	err = al.cliLogin.store.DecideCLILogin(ctx, oidc.Hash(code), d, al.cliLogin.now())
	switch {
	case errors.Is(err, oidc.ErrNotFound):
		al.handleBannedIPs(req, false)
		al.jsonErrorResponseWithErrCode(w, http.StatusNotFound, cliErrUnknownCode, "no such CLI sign-in code")
		return
	case errors.Is(err, oidc.ErrExpired):
		al.handleBannedIPs(req, false)
		al.jsonErrorResponseWithErrCode(w, http.StatusGone, cliErrExpired, "the CLI sign-in expired: start it again")
		return
	case errors.Is(err, oidc.ErrDecided):
		al.jsonErrorResponseWithErrCode(w, http.StatusConflict, cliErrDecided, "the CLI sign-in was approved or denied already")
		return
	case err != nil:
		al.jsonError(w, err)
		return
	}
	if !deny {
		if ended, err := al.sessionEnded(req); err != nil || ended {
			after, cancel := afterRequest(ctx)
			defer cancel()
			if err := al.cliLogin.store.EndSignIns(after, user.Username, string(tid)); err != nil {
				al.jsonError(w, err)
				return
			}
			al.jsonErrorResponseWithTitle(w, http.StatusUnauthorized, "you were signed out")
			return
		}
	}
	al.auditCLILogin(ctx, req, user.Username, action, l, "")
	l.ApprovedBy, l.TenantID, l.AuthMethod, l.Denied = d.ApprovedBy, d.TenantID, d.AuthMethod, d.Denied
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(newCLILoginInfo(req, l, code, al.cliLogin.now())))
}

func newCLILoginInfo(req *http.Request, l *oidc.CLILogin, code string, now time.Time) cliLoginInfo {
	return cliLoginInfo{
		UserCode:   oidc.FormatUserCode(code),
		ClientName: l.ClientName,
		IP:         l.IP,
		UserAgent:  l.UserAgent,
		CreatedAt:  l.CreatedAt.UTC(),
		ExpiresAt:  l.ExpiresAt.UTC(),
		State:      l.State(now),
		SameIP:     sameNetwork(l.IP, chshare.RemoteIP(req)),
	}
}

// networkOf names the network of the address ip: the address itself, or its /64 for IPv6 (one subscriber's
// network); ip itself when it doesn't parse.
func networkOf(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap()
	if a.Is4() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return a.String()
	}
	return p.String()
}

// sameNetwork reports whether the addresses a and b are of the same network (networkOf).
func sameNetwork(a, b string) bool {
	return a != "" && networkOf(a) == networkOf(b)
}
