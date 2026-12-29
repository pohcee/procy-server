package chserver

import (
	"errors"
	"net/http"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
)

// handleListAuditLog handles GET /auditlog
func (al *APIListener) handleListAuditLog(w http.ResponseWriter, req *http.Request) {
	al.serveAuditLog(w, req, al.auditLog.List)
}

// handleAuditLogValues handles GET /auditlog/values: what the entries the user may see can be filtered by
func (al *APIListener) handleAuditLogValues(w http.ResponseWriter, req *http.Request) {
	al.serveAuditLog(w, req, al.auditLog.Values)
}

func (al *APIListener) serveAuditLog(w http.ResponseWriter, req *http.Request, read func(*http.Request, *users.User) (*api.SuccessPayload, error)) {
	curUser, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	result, err := read(req, curUser)
	if err != nil {
		var nae *auditlog.NotAllowedError
		if errors.As(err, &nae) {
			al.jsonErrorResponseWithError(w, http.StatusForbidden, "filter forbidden", err)
			return
		}
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, result)
}
