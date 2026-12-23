package chserver

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
)

func cookieLogin(scheme string) *oidcLogin {
	return &oidcLogin{cfg: chconfig.OIDCConfig{RedirectURL: scheme + "://api.example/api/v1/oidc/callback"}, cookiePath: "/api/v1/oidc"}
}

// reqCookie is a cookie as a request carries it (name and value only).
func reqCookie(name, value string) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

func requestWith(cookies ...*http.Cookie) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/oidc/callback", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	return req
}

// Over https the browser binding is a __Host- cookie: no other host (a sibling subdomain) can set or shadow it.
func TestOIDCBindingCookieOverHTTPS(t *testing.T) {
	o := cookieLogin("https")
	w := httptest.NewRecorder()
	o.setCookie(w, "b1", 60)
	set := w.Result().Cookies()
	require.Len(t, set, 1)
	c := set[0]
	assert.Equal(t, "__Host-procy_oidc", c.Name)
	assert.Equal(t, "/", c.Path)
	assert.Empty(t, c.Domain)
	assert.True(t, c.Secure)
	assert.True(t, c.HttpOnly)

	// clearing also clears the cookie of the previous release
	w = httptest.NewRecorder()
	o.setCookie(w, "", -1)
	names := map[string]string{}
	for _, c := range w.Result().Cookies() {
		names[c.Name] = c.Path
	}
	assert.Equal(t, map[string]string{"__Host-procy_oidc": "/", "procy_oidc": "/api/v1/oidc"}, names)

	host := func(v string) *http.Cookie { return reqCookie("__Host-procy_oidc", v) }
	old := func(v string) *http.Cookie { return reqCookie("procy_oidc", v) }

	v, legacy, ok := o.binding(requestWith(host("b1")), false)
	assert.True(t, ok)
	assert.False(t, legacy)
	assert.Equal(t, "b1", v)

	_, _, ok = o.binding(requestWith(host("b1"), host("planted")), true)
	assert.False(t, ok, "two cookies of the name: refused")

	v, _, ok = o.binding(requestWith(old("planted"), host("b1")), true)
	assert.True(t, ok)
	assert.Equal(t, "b1", v, "a cookie of the old name never shadows the binding")

	_, _, ok = o.binding(requestWith(old("planted")), false)
	assert.False(t, ok, "the old name only where the previous release may have started it")
	v, legacy, ok = o.binding(requestWith(old("b0")), true)
	assert.True(t, ok)
	assert.True(t, legacy)
	assert.Equal(t, "b0", v)
	_, _, ok = o.binding(requestWith(old("b0"), old("planted")), true)
	assert.False(t, ok, "two of the old name: refused")

	_, _, ok = o.binding(requestWith(), true)
	assert.False(t, ok)
}

// Over plain http (a test or a server without TLS) the cookie keeps its name; two of them are refused.
func TestOIDCBindingCookieOverHTTP(t *testing.T) {
	o := cookieLogin("http")
	w := httptest.NewRecorder()
	o.setCookie(w, "b1", 60)
	set := w.Result().Cookies()
	require.Len(t, set, 1)
	assert.Equal(t, "procy_oidc", set[0].Name)
	assert.Equal(t, "/", set[0].Path)
	assert.False(t, set[0].Secure)

	old := func(v string) *http.Cookie { return reqCookie("procy_oidc", v) }
	v, legacy, ok := o.binding(requestWith(old("b1")), false)
	assert.True(t, ok)
	assert.False(t, legacy)
	assert.Equal(t, "b1", v)
	_, _, ok = o.binding(requestWith(old("b1"), old("planted")), false)
	assert.False(t, ok)
}
