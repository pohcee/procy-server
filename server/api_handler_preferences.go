package chserver

import (
	"errors"
	"io"
	"net/http"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/preferences"
)

// maxPreferencesRequest leaves room for a request that replaces a full document, with its nulls and spaces.
const maxPreferencesRequest = 2 * preferences.MaxBytes

func (al *APIListener) handleGetPreferences(w http.ResponseWriter, req *http.Request) {
	user, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	doc, err := al.preferences.Get(req.Context(), user.Username)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(doc))
}

// handlePutPreferences merges the body into the user's preferences: each of its members replaces the one of the same
// name, null removes it.
func (al *APIListener) handlePutPreferences(w http.ResponseWriter, req *http.Request) {
	user, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	patch, err := io.ReadAll(req.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			err = preferences.ErrTooLarge
		} else {
			err = errors2.APIError{Err: err, HTTPStatus: http.StatusBadRequest}
		}
		al.jsonError(w, err)
		return
	}
	doc, err := al.preferences.Merge(req.Context(), user.Username, patch)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(doc))
}
