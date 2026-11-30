package chserver

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/routes"
)

// Service accounts (Postgres): members whose sign-in method is "service". They never sign in, so they can't
// create their own API tokens: the organization's administrators list, create, rename and revoke them through
// /users/{user_id}/tokens, the same handlers as /me/tokens. Only service accounts have these routes: an
// administrator never mints a token that acts as a person.

// tokenUser returns whose API tokens the request manages: the service account of the route's user id
// (/users/{user_id}/tokens, administrators) or the request's own login (/me/tokens). It answers the request and
// returns false when there is none.
func (al *APIListener) tokenUser(w http.ResponseWriter, req *http.Request) (*users.User, bool) {
	ctx := req.Context()
	username, admin := mux.Vars(req)[routes.ParamUserID]
	if !admin {
		user, err := al.getUserModel(ctx)
		if err != nil {
			al.jsonErrorResponse(w, http.StatusInternalServerError, err)
			return nil, false
		}
		if user == nil {
			al.jsonErrorResponseWithTitle(w, http.StatusNotFound, "user not found")
			return nil, false
		}
		return user, true
	}
	user, err := al.userService.GetByUsername(ctx, username)
	if err != nil {
		al.jsonError(w, err)
		return nil, false
	}
	if user == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, "user not found")
		return nil, false
	}
	p, err := al.signInPolicy(ctx, username)
	if err != nil {
		al.jsonError(w, err)
		return nil, false
	}
	if !p.Service() {
		al.jsonErrorResponseWithTitle(w, http.StatusConflict, "only a service account's API tokens are managed by administrators: members manage their own")
		return nil, false
	}
	return user, true
}

// tokenAuditApplication is the audit log application of a token change through req.
func tokenAuditApplication(req *http.Request) string {
	if _, admin := mux.Vars(req)[routes.ParamUserID]; admin {
		return auditlog.ApplicationAuthUserToken
	}
	return auditlog.ApplicationAuthUserMeToken
}
