package chserver

import (
	"context"
	"fmt"
	"net/http"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/share/tenant"
)

// handleDeleteMyPassword handles DELETE /me/password: users who sign in through OIDC remove the password of their
// account, which then signs in through OIDC only, in every organization. Only a session that signed in through OIDC
// may: one that signed in with the password may be of somebody who knows it.
func (al *APIListener) handleDeleteMyPassword(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	s := al.loginSession(req)
	if s == nil || !s.IsOIDC() {
		al.jsonError(w, errors2.APIError{HTTPStatus: http.StatusForbidden,
			Message: "sign in with " + al.oidcNames() + " to remove your password"})
		return
	}
	u, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if u.Username != s.Username {
		al.jsonError(w, errOtherName)
		return
	}
	if u.Password == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	linked, err := al.oidcLogin.store.Linked(ctx, []string{u.Username})
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if len(linked[u.Username]) == 0 {
		al.jsonError(w, errors2.APIError{HTTPStatus: http.StatusConflict,
			Message: "sign in with " + al.oidcNames() + " once before you remove your password"})
		return
	}
	if err := al.signsInWithoutPassword(ctx, u.Username, s.IDP); err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.userService.RemovePassword(al.asOwner(req, u.Username), u.Username); err != nil {
		al.jsonError(w, err)
		return
	}
	al.policyCache.forget()
	al.auditLog.Entry(auditlog.ApplicationAuthUserMe, auditlog.ActionDelete).
		WithHTTPRequest(req).
		WithID(u.Username).
		WithRequest(map[string]string{"removed": "password"}).
		Save()
	w.WriteHeader(http.StatusNoContent)
}

// signsInWithoutPassword fails unless username can sign in through the provider of its session (provider; "" for the
// legacy one) in each of its organizations, suspended ones too: without a password, that is the only way in.
func (al *APIListener) signsInWithoutPassword(ctx context.Context, username, provider string) error {
	ids, err := al.organizationsOf(ctx, username)
	if err != nil {
		return err
	}
	names := map[string]string{}
	if al.memberships != nil {
		orgs, err := al.memberships.Organizations(ctx, username)
		if err != nil {
			return err
		}
		for _, o := range orgs {
			names[o.ID] = o.Name
		}
	}
	for _, id := range ids {
		if id == operator.SystemTenant {
			continue // platform operators sign in through OIDC only (signInPolicy)
		}
		p, err := al.signInPolicy(tenant.WithID(ctx, id), username)
		if err != nil {
			return err
		}
		if !al.oidcAllowedVia(p, provider) {
			name := names[string(id)]
			if name == "" {
				name = string(id)
			}
			via := "single sign-on"
			if q, ok := al.oidcLogin.provider(provider); ok {
				via = providerName(q.Config())
			}
			return errors2.APIError{HTTPStatus: http.StatusConflict, Message: fmt.Sprintf(
				"in the organization %q you can't sign in with %s, so you need your password there", name, via)}
		}
	}
	return nil
}
