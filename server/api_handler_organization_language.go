package chserver

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/share/i18n"
)

// The organization's default language (Postgres only): the language of the emails to members who chose none, and to
// addresses that are no member's. Administrators read and change it; "" is English.

// addOrganizationLanguageRoutes adds the routes where there is an organization language (Postgres).
func (al *APIListener) addOrganizationLanguageRoutes(adminOnly *mux.Router) {
	if al.orgLanguages == nil {
		return
	}
	adminOnly.HandleFunc("/organization/language", al.handleGetOrganizationLanguage).Methods(http.MethodGet)
	adminOnly.HandleFunc("/organization/language", al.handlePutOrganizationLanguage).Methods(http.MethodPut)
}

type orgLanguage struct {
	Language string `json:"language"`
}

// handleGetOrganizationLanguage handles GET /organization/language.
func (al *APIListener) handleGetOrganizationLanguage(w http.ResponseWriter, req *http.Request) {
	l, err := al.orgLanguages.Get(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(orgLanguage{Language: wireLanguage(l)}))
}

// wireLanguage is l as the API gives it: "" for English or none.
func wireLanguage(l i18n.Lang) string {
	if l == i18n.English {
		return ""
	}
	return string(l)
}

// handlePutOrganizationLanguage handles PUT /organization/language {"language": "de"}: "" (or "en") is English; a
// language the server doesn't speak is refused.
func (al *APIListener) handlePutOrganizationLanguage(w http.ResponseWriter, req *http.Request) {
	var in orgLanguage
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	l := i18n.English
	if in.Language != "" {
		if l = i18n.Parse(in.Language); l == "" {
			al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "unknown language "+quoteLanguage(in.Language)+
				": use one of en, de, fr, es, pt-BR, ja, it, or \"\" for English")
			return
		}
	}
	if al.inSystemTenant(req.Context()) && l != i18n.English {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "the platform operators' emails are in English")
		return
	}
	if err := al.orgLanguages.Set(req.Context(), l, api.GetUser(req.Context(), al.Logger)); err != nil {
		al.jsonError(w, err)
		return
	}
	out := orgLanguage{Language: wireLanguage(l)}
	al.auditLog.Entry(auditlog.ApplicationOrganizationLanguage, auditlog.ActionUpdate).WithHTTPRequest(req).WithRequest(out).Save()
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// quoteLanguage quotes what was sent, cut short, for the error.
func quoteLanguage(s string) string {
	if len(s) > 20 {
		s = s[:20] + "…"
	}
	return `"` + s + `"`
}
