package tenant_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/share/tenant"
)

type failingResolver struct{ err error }

func (r failingResolver) Resolve(*http.Request) (tenant.ID, error) { return "", r.err }

func TestMiddlewareSetsResolvedTenant(t *testing.T) {
	var got tenant.ID
	h := tenant.Middleware(tenant.DefaultResolver{}, nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = tenant.FromContext(r.Context())
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Equal(t, tenant.Default, got)
}

func TestMiddlewareRejectsUnknownTenant(t *testing.T) {
	called := false
	h := tenant.Middleware(failingResolver{}, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.False(t, called)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "unknown tenant\n", rec.Body.String())
}

// A failed lookup says nothing about the tenant: clients may try again.
func TestMiddlewareSaysWhenTheTenantCannotBeLookedUp(t *testing.T) {
	called := false
	var told error
	down := errors.New("database down")
	h := tenant.Middleware(failingResolver{down}, func(err error) { told = err })(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.False(t, called)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Equal(t, "2", rec.Header().Get("Retry-After"))
	assert.NotContains(t, rec.Body.String(), "database down")
	var payload struct {
		Errors []struct{ Title string } `json:"errors"`
	}
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
	assert.Len(t, payload.Errors, 1)
	assert.Equal(t, down, told)
}
