package chserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/auditlog"
	auditconfig "github.com/pohcee/procy-server/server/auditlog/config"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/tenant"
)

// memLanguage is an organization's language in memory.
type memLanguage struct {
	lang i18n.Lang
	by   string
}

func (m *memLanguage) Get(context.Context) (i18n.Lang, error) { return m.lang, nil }
func (m *memLanguage) Set(_ context.Context, l i18n.Lang, by string) error {
	if l == i18n.English {
		l = ""
	}
	m.lang, m.by = l, by
	return nil
}

// Administrators read and set the organization's language; English is "", a language the server doesn't speak is
// refused, the platform operators' organization stays English, and each change is audited.
func TestOrganizationLanguageAPI(t *testing.T) {
	store := &memAuditLog{}
	audit, err := auditlog.New(context.Background(), testLog, noClients{}, auditconfig.Config{Enable: true}, store)
	require.NoError(t, err)
	m := &memLanguage{}
	al := &APIListener{Logger: testLog, orgLanguages: m, apiServices: &apiServices{
		config: &chconfig.Config{API: chconfig.APIConfig{MaxRequestBytes: 1024 * 1024}}, auditLog: audit}}
	call := func(tid tenant.ID, method, body string) (int, string) {
		req := httptest.NewRequest(method, "/api/v1/organization/language", strings.NewReader(body))
		req = req.WithContext(api.WithUser(tenant.WithID(req.Context(), tid), "ann@example.com"))
		w := httptest.NewRecorder()
		if method == http.MethodGet {
			al.handleGetOrganizationLanguage(w, req)
		} else {
			al.handlePutOrganizationLanguage(w, req)
		}
		return w.Code, w.Body.String()
	}
	get := func() string {
		code, body := call("acme", http.MethodGet, "")
		require.Equal(t, http.StatusOK, code, body)
		var out struct{ Data orgLanguage }
		require.NoError(t, json.Unmarshal([]byte(body), &out))
		return out.Data.Language
	}

	assert.Equal(t, "", get(), "English")
	code, body := call("acme", http.MethodPut, `{"language":"DE-at"}`)
	require.Equal(t, http.StatusOK, code, body)
	assert.JSONEq(t, `{"data":{"language":"de"}}`, body)
	assert.Equal(t, "de", get())
	assert.Equal(t, "ann@example.com", m.by)

	for _, bad := range []string{`{"language":"tlh"}`, `{"language":"de","x":1}`, `{`} {
		code, body = call("acme", http.MethodPut, bad)
		assert.Equal(t, http.StatusBadRequest, code, body)
	}
	assert.Equal(t, "de", get())
	code, body = call(operator.SystemTenant, http.MethodPut, `{"language":"fr"}`)
	assert.Equal(t, http.StatusBadRequest, code, body)
	code, body = call(operator.SystemTenant, http.MethodPut, `{"language":""}`)
	assert.Equal(t, http.StatusOK, code, body, "English is fine")

	code, body = call("acme", http.MethodPut, `{"language":"en"}`)
	require.Equal(t, http.StatusOK, code, body)
	assert.Equal(t, "", get())

	var got []string
	for _, e := range store.entries {
		got = append(got, e.Application+" "+e.Action+" "+e.Request)
	}
	assert.Equal(t, []string{
		`organization.language update {"language":"de"}`,
		`organization.language update {"language":""}`,
		`organization.language update {"language":""}`,
	}, got)
}
