package chserver

import (
	"bytes"
	"fmt"
	"io"
	"net/http"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/routes"
)

const ErrCodeClientAuthPasswordNotSupported = "ERR_CODE_CLIENT_AUTH_PASSWORD_NOT_SUPPORTED" //nolint:gosec // G101: an error code

// clientAuthPasswordRequest is the optional body of POST /clients-auth/{client_auth_id}/password.
type clientAuthPasswordRequest struct {
	Password string `json:"password"`
}

// handlePostClientAuthPassword gives existing client credentials a new password: the one of the request, or a
// generated one when the body is empty or names none. The response carries the password, once (a provider that
// stores hashes can't show it again). A device connected with the old password stays connected; the old password
// is refused at its next login.
func (al *APIListener) handlePostClientAuthPassword(w http.ResponseWriter, req *http.Request) {
	if !al.allowClientAuthWrite(w) {
		return
	}
	setter, ok := al.clientAuthProvider.(clientsauth.PasswordSetter)
	if !ok {
		al.jsonErrorResponseWithErrCode(w, http.StatusMethodNotAllowed, ErrCodeClientAuthPasswordNotSupported,
			"The client authentication provider can't change passwords.")
		return
	}
	clientAuthID := mux.Vars(req)[routes.ParamClientAuthID]

	password, generated, ok := al.clientAuthPasswordOf(w, req)
	if !ok {
		return
	}

	updated, err := setter.SetPassword(req.Context(), clientAuthID, password)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if !updated {
		al.jsonErrorResponseWithErrCode(w, http.StatusNotFound, ErrCodeClientAuthNotFound, fmt.Sprintf("Client Auth with ID=%q not found.", clientAuthID))
		return
	}

	// never the password itself
	al.auditLog.Entry(auditlog.ApplicationClientAuth, auditlog.ActionUpdate).
		WithHTTPRequest(req).
		WithID(clientAuthID).
		WithRequest(map[string]interface{}{"password": "changed", "generated": generated}).
		Save()
	al.Infof("ClientAuth %q: password changed.", clientAuthID)

	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(clientsauth.ClientAuth{ID: clientAuthID, Password: password}))
}

// clientAuthPasswordOf returns the password of the request, or a generated one (generated = true), or writes the
// error response and returns ok = false.
func (al *APIListener) clientAuthPasswordOf(w http.ResponseWriter, req *http.Request) (password string, generated, ok bool) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		al.jsonErrorResponseWithDetail(w, http.StatusBadRequest, ErrCodeInvalidRequest, "Invalid request body.", err.Error())
		return "", false, false
	}
	var in clientAuthPasswordRequest
	if len(bytes.TrimSpace(body)) > 0 {
		if err := parseRequestBody(io.NopCloser(bytes.NewReader(body)), &in); err != nil {
			al.jsonError(w, err)
			return "", false, false
		}
	}
	if in.Password == "" {
		if password, err = clientsauth.GeneratePassword(); err != nil {
			al.jsonErrorResponse(w, http.StatusInternalServerError, err)
			return "", false, false
		}
		return password, true, true
	}
	if len(in.Password) < MinCredentialsLength {
		al.jsonErrorResponseWithDetail(w, http.StatusBadRequest, ErrCodeInvalidRequest, "Invalid password.", fmt.Sprintf("Min size is %d.", MinCredentialsLength))
		return "", false, false
	}
	return in.Password, false, true
}
