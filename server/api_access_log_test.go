package chserver

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/handlers"
	"github.com/stretchr/testify/assert"
)

// The access log never keeps the one-time values of sign-in URLs (a connection's start, the provider's code and
// state), while handlers still see them.
func TestAccessLogLeavesOutSignInSecrets(t *testing.T) {
	var log bytes.Buffer
	var seen string
	h := redactForAccessLog(handlers.CombinedLoggingHandler(&log, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = r.URL.Query().Get("connect")
	})))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/oidc/login?connect=l.secret-start&provider=microsoft", nil))
	assert.Equal(t, "l.secret-start", seen)
	assert.NotContains(t, log.String(), "secret-start")
	assert.Contains(t, log.String(), "/api/v1/oidc/login?")
	assert.Contains(t, log.String(), "provider=microsoft")

	log.Reset()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/oidc/callback?code=prov-code&state=st4te", nil))
	assert.NotContains(t, log.String(), "prov-code")
	assert.NotContains(t, log.String(), "st4te")

	log.Reset()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/clients?filter=x", nil))
	assert.Contains(t, log.String(), "/api/v1/clients?filter=x", "other requests as before")
}
