package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/tenant"
)

// The sign-in settings: an organization's OIDC requirement (administrators), the sign-in method of members
// (administrators, and members themselves) and the identity pinned to an account. The settings are stored on
// Postgres only (signInPolicies); standalone users always may use both.

// auditApplicationSignIn is the audit log application of sign-in setting changes.
const auditApplicationSignIn = "auth.signin"

type orgSignIn struct {
	RequireOIDC bool `json:"require_oidc"`
	OIDCEnabled bool `json:"oidc_enabled"`
	// Providers are the names of the sign-in providers ("Google", "Microsoft"), for "Require Google or Microsoft
	// sign-in".
	Providers []string `json:"providers"`
}

// oidcProviderNames returns the short names of the configured providers (none without [oidc]).
func (al *APIListener) oidcProviderNames() []string {
	out := []string{}
	if al.oidcLogin != nil {
		for _, p := range al.oidcLogin.providers {
			out = append(out, p.Config().Name())
		}
	}
	return out
}

// oidcNames is "Google", "Google or Microsoft", or "single sign-on" without [oidc].
func (al *APIListener) oidcNames() string {
	if al.oidcLogin == nil {
		return "single sign-on"
	}
	return al.oidcLogin.names(nil)
}

func (al *APIListener) inSystemTenant(ctx context.Context) bool {
	tid, err := tenant.FromContext(ctx)
	return err == nil && tid == operator.SystemTenant
}

// handleGetOrganizationSignIn handles GET /organization/sign-in.
func (al *APIListener) handleGetOrganizationSignIn(w http.ResponseWriter, req *http.Request) {
	require, err := al.signInPolicies.RequireOIDC(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(orgSignIn{RequireOIDC: require || al.inSystemTenant(req.Context()),
		OIDCEnabled: al.oidcLogin != nil, Providers: al.oidcProviderNames()}))
}

// handlePutOrganizationSignIn handles PUT /organization/sign-in {"require_oidc": bool}. Requiring OIDC needs [oidc]
// enabled, or nobody could sign in.
func (al *APIListener) handlePutOrganizationSignIn(w http.ResponseWriter, req *http.Request) {
	var in struct {
		RequireOIDC bool `json:"require_oidc"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if al.inSystemTenant(req.Context()) {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "platform operators always sign in with OIDC")
		return
	}
	if in.RequireOIDC && al.oidcLogin == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusConflict, "OIDC sign-in is not enabled on this server ([oidc])")
		return
	}
	if in.RequireOIDC && sessionAuthMethod(req, al.config.API.JWTSecret) != bearer.AuthMethodOIDC {
		// or the administrator locks themselves (and maybe everyone) out
		al.jsonErrorResponseWithTitle(w, http.StatusConflict, "sign in with "+al.oidcNames()+" before requiring "+al.oidcNames()+
			" sign-in for the organization")
		return
	}
	if err := al.signInPolicies.SetRequireOIDC(req.Context(), in.RequireOIDC); err != nil {
		al.jsonError(w, err)
		return
	}
	al.policyCache.forget()
	al.auditLog.Entry(auditApplicationSignIn, auditlog.ActionUpdate).WithHTTPRequest(req).WithRequest(in).Save()
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(orgSignIn{RequireOIDC: in.RequireOIDC, OIDCEnabled: al.oidcLogin != nil,
		Providers: al.oidcProviderNames()}))
}

// checkMethod validates the sign-in method m for username in the tenant of ctx: OIDC only needs [oidc] enabled,
// password only is refused where OIDC is required, and the platform operators have no service accounts.
func (al *APIListener) checkMethod(ctx context.Context, m oidc.Method) error {
	if m == oidc.MethodService && al.inSystemTenant(ctx) {
		return errors2.APIError{HTTPStatus: http.StatusBadRequest, Message: "platform operators can't be service accounts"}
	}
	if m == oidc.MethodOIDC && al.oidcLogin == nil {
		return errors2.APIError{HTTPStatus: http.StatusConflict, Message: "OIDC sign-in is not enabled on this server ([oidc])"}
	}
	if m == oidc.MethodPassword {
		if al.inSystemTenant(ctx) {
			return errors2.APIError{HTTPStatus: http.StatusBadRequest, Message: "platform operators sign in with OIDC only"}
		}
		require, err := al.signInPolicies.RequireOIDC(ctx)
		if err != nil {
			return err
		}
		if require {
			return errors2.APIError{HTTPStatus: http.StatusBadRequest, Message: "the organization requires OIDC sign-in"}
		}
	}
	return nil
}

func parseMethod(s string) (oidc.Method, error) {
	m, err := oidc.ParseMethod(s)
	if err != nil {
		return "", errors2.APIError{HTTPStatus: http.StatusBadRequest, Message: err.Error()}
	}
	return m, nil
}

// handlePutMeSignIn handles PUT /me/sign-in {"method": "both"|"password"|"oidc"}: a member's own choice. OIDC only
// needs an identity pinned (the member signed in through OIDC once), so nobody locks themselves out.
func (al *APIListener) handlePutMeSignIn(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	var in struct {
		Method string `json:"method"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	m, err := parseMethod(in.Method)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if m == oidc.MethodService {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "an administrator makes a member a service account (PUT /users/{user_id})")
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.checkMethod(ctx, m); err != nil {
		al.jsonError(w, err)
		return
	}
	if m == oidc.MethodOIDC {
		linked, err := al.oidcLogin.store.Linked(ctx, []string{user.Username})
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if len(linked[user.Username]) == 0 {
			al.jsonErrorResponseWithTitle(w, http.StatusConflict, "sign in with "+al.oidcNames()+" once before turning password sign-in off")
			return
		}
	}
	if err := al.signInPolicies.SetMethod(ctx, user.Username, m); err != nil {
		al.jsonError(w, err)
		return
	}
	al.policyCache.forget()
	al.auditLog.Entry(auditApplicationSignIn, auditlog.ActionUpdate).WithHTTPRequest(req).WithID(user.Username).WithRequest(in).Save()
	w.WriteHeader(http.StatusNoContent)
}

// handleDeleteUserOIDCIdentity handles DELETE /users/{user_id}/oidc-identity[?provider=…]: unpins the identities
// of a member's account, of one provider or all (its next OIDC sign-in pins again). Refused for an account shared
// with other organizations.
func (al *APIListener) handleDeleteUserOIDCIdentity(w http.ResponseWriter, req *http.Request) {
	username := mux.Vars(req)[routes.ParamUserID]
	group := ""
	providerID := req.URL.Query().Get("provider")
	if providerID != "" {
		p, ok := al.oidcLogin.provider(providerID)
		if !ok {
			al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, fmt.Sprintf("no sign-in provider %q", providerID))
			return
		}
		group = p.Config().IssuerGroup()
	}
	user, err := al.userService.GetByUsername(req.Context(), username)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if user == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, "user not found")
		return
	}
	if al.refuseSharedAccountChange(w, req, username, nil) {
		return
	}
	// the next one who signs in with the address gets the account
	if _, own := users.OwnerOf(al.asOwner(req, user.Username)); !own {
		if err := al.protectSSHKeys(req.Context(), user.Username); err != nil {
			al.jsonError(w, err)
			return
		}
	}
	err = al.oidcLogin.store.Unlink(req.Context(), username, group)
	if errors.Is(err, oidc.ErrNoSuchUser) {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	e := al.auditLog.Entry(auditApplicationOIDC, auditlog.ActionDelete).WithHTTPRequest(req).WithID(username)
	if providerID != "" {
		e = e.WithRequest(map[string]string{"provider": providerID})
	}
	e.Save()
	w.WriteHeader(http.StatusNoContent)
}

// oidcIdentityInfo is an identity pinned to an account, as GET …/oidc-identities shows it.
type oidcIdentityInfo struct {
	// Provider is the id of the provider ("" when it is no longer configured), ProviderLabel its name.
	Provider      string     `json:"provider"`
	ProviderLabel string     `json:"provider_label"`
	Email         string     `json:"email"`
	LinkedAt      time.Time  `json:"linked_at"`
	LastLoginAt   *time.Time `json:"last_login_at"`
}

func (al *APIListener) oidcIdentities(ctx context.Context, username string) ([]oidcIdentityInfo, error) {
	ids, err := al.oidcLogin.store.Identities(ctx, username)
	if err != nil {
		return nil, err
	}
	out := []oidcIdentityInfo{}
	for _, id := range ids {
		info := oidcIdentityInfo{ProviderLabel: "A provider no longer offered (" + id.Group + ")", Email: id.Email, LinkedAt: id.LinkedAt,
			LastLoginAt: id.LastLoginAt}
		if p, ok := al.oidcLogin.providerOfGroup(id.Group); ok {
			info.Provider, info.ProviderLabel = p.ID(), p.Config().Name()
		}
		out = append(out, info)
	}
	return out, nil
}

// handleGetUserOIDCIdentities handles GET /users/{user_id}/oidc-identities: the identities pinned to a member's
// account (administrators).
func (al *APIListener) handleGetUserOIDCIdentities(w http.ResponseWriter, req *http.Request) {
	username := mux.Vars(req)[routes.ParamUserID]
	user, err := al.userService.GetByUsername(req.Context(), username)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if user == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, "user not found")
		return
	}
	out, err := al.oidcIdentities(req.Context(), user.Username)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// handleGetMeOIDCIdentities handles GET /me/oidc-identities: the identities pinned to the caller's account.
func (al *APIListener) handleGetMeOIDCIdentities(w http.ResponseWriter, req *http.Request) {
	user, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out, err := al.oidcIdentities(req.Context(), user.Username)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// signInDetails are the sign-in fields of a user in GET /users and GET /me; nil fields are left out.
type signInDetails struct {
	SignIn     *oidc.Method
	OIDCLinked *bool
	// OIDCProviders are the ids of the configured providers linked (with several providers only)
	OIDCProviders []string
}

// signInDetailsOf returns the sign-in fields of usernames in the tenant of ctx.
func (al *APIListener) signInDetailsOf(ctx context.Context, usernames []string) (map[string]signInDetails, error) {
	out := map[string]signInDetails{}
	var methods map[string]oidc.Method
	if al.signInPolicies != nil {
		var err error
		if methods, err = al.signInPolicies.Methods(ctx); err != nil {
			return nil, err
		}
	}
	var linked map[string][]string
	if al.oidcLogin != nil {
		var err error
		if linked, err = al.oidcLogin.store.Linked(ctx, usernames); err != nil {
			return nil, err
		}
	}
	for _, u := range usernames {
		d := signInDetails{}
		if methods != nil {
			m := methods[u]
			if m == "" {
				m = oidc.MethodBoth
			}
			d.SignIn = &m
		}
		if linked != nil {
			l := len(linked[u]) > 0
			d.OIDCLinked = &l
			if len(al.oidcLogin.providers) > 1 {
				// in the order of the buttons
				d.OIDCProviders = []string{}
				for _, p := range al.oidcLogin.providers {
					if slices.Contains(linked[u], p.Config().IssuerGroup()) {
						d.OIDCProviders = append(d.OIDCProviders, p.ID())
					}
				}
			}
		}
		out[u] = d
	}
	return out, nil
}

// sessionAuthProvider is the sign-in provider of the request's OIDC session: its id, the legacy provider's for a
// session of an earlier release ("" when there is none: such a session is refused); "" for a password session (or
// without [oidc]).
func (al *APIListener) sessionAuthProvider(req *http.Request) string {
	tok, ok := bearer.GetBearerToken(req)
	if !ok || al.oidcLogin == nil {
		return ""
	}
	tc, err := bearer.ParseToken(tok, al.config.API.JWTSecret)
	if err != nil || !tc.AppClaims.IsOIDC() {
		return ""
	}
	if tc.AppClaims.IDP != "" {
		return tc.AppClaims.IDP
	}
	return al.oidcLogin.legacyID()
}

// sessionAuthMethod is how the request's session signed in: "oidc" or "password".
func sessionAuthMethod(req *http.Request, jwtSecret string) string {
	if tok, ok := bearer.GetBearerToken(req); ok {
		if tc, err := bearer.ParseToken(tok, jwtSecret); err == nil && tc.AppClaims.IsOIDC() {
			return bearer.AuthMethodOIDC
		}
	}
	return "password"
}
