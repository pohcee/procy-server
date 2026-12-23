package chserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/oidc"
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
	o.setCookie(w, flowSignIn, "b1")
	set := w.Result().Cookies()
	require.Len(t, set, 1)
	c := set[0]
	assert.Equal(t, "__Host-procy_oidc", c.Name)
	assert.Equal(t, "/", c.Path)
	assert.Empty(t, c.Domain)
	assert.True(t, c.Secure)
	assert.True(t, c.HttpOnly)
	assert.Equal(t, int((oidc.LoginTTL+oidc.TicketTTL)/time.Second), c.MaxAge)

	host := func(v string) *http.Cookie { return reqCookie("__Host-procy_oidc", v) }
	old := func(v string) *http.Cookie { return reqCookie("procy_oidc", v) }

	v, legacy, ok := o.binding(requestWith(host("b1")), flowSignIn, false)
	assert.True(t, ok)
	assert.False(t, legacy)
	assert.Equal(t, "b1", v)

	_, _, ok = o.binding(requestWith(host("b1"), host("planted")), flowSignIn, true)
	assert.False(t, ok, "two cookies of the name: refused")

	v, _, ok = o.binding(requestWith(old("planted"), host("b1")), flowSignIn, true)
	assert.True(t, ok)
	assert.Equal(t, "b1", v, "a cookie of the old name never shadows the binding")

	_, _, ok = o.binding(requestWith(old("planted")), flowSignIn, false)
	assert.False(t, ok, "the old name only for a sign-in the previous release started")
	v, legacy, ok = o.binding(requestWith(old("b0")), flowSignIn, true)
	assert.True(t, ok)
	assert.True(t, legacy)
	assert.Equal(t, "b0", v)
	_, _, ok = o.binding(requestWith(old("b0"), old("planted")), flowSignIn, true)
	assert.False(t, ok, "two of the old name: refused")
	for _, f := range []oidcFlow{flowConfirm, flowConnect} {
		_, _, ok = o.binding(requestWith(old("b0"), host("b1")), f, true)
		assert.False(t, ok, "a confirmation or a connection has its own cookie, never the old one")
	}

	_, _, ok = o.binding(requestWith(), flowSignIn, true)
	assert.False(t, ok)
}

// Each kind of flow has its own cookie, and a browser keeps its binding of a kind for every flow of that kind.
func TestOIDCBindingPerFlow(t *testing.T) {
	o := cookieLogin("https")
	names := map[oidcFlow]string{flowSignIn: "__Host-procy_oidc", flowConfirm: "__Host-procy_oidc_confirm", flowConnect: "__Host-procy_oidc_connect"}
	for f, name := range names {
		w := httptest.NewRecorder()
		first, err := o.bind(w, requestWith(), f)
		require.NoError(t, err)
		set := w.Result().Cookies()
		require.Len(t, set, 1)
		assert.Equal(t, name, set[0].Name)
		assert.Equal(t, first, set[0].Value)

		w = httptest.NewRecorder()
		again, err := o.bind(w, requestWith(reqCookie(name, first)), f)
		require.NoError(t, err)
		assert.Equal(t, first, again, "another tab: the same binding")

		w = httptest.NewRecorder()
		fresh, err := o.bind(w, requestWith(reqCookie(name, "short")), f)
		require.NoError(t, err)
		assert.NotEqual(t, "short", fresh, "only a binding this server makes is kept")
		w = httptest.NewRecorder()
		fresh, err = o.bind(w, requestWith(reqCookie(name, first), reqCookie(name, first)), f)
		require.NoError(t, err)
		assert.NotEqual(t, first, fresh, "two cookies of the name: a new binding")
	}
}

// Over plain http (a test or a server without TLS) the cookie keeps its name; two of them are refused, and setting
// the sign-in cookie clears the previous release's (same name, the OIDC routes' path).
func TestOIDCBindingCookieOverHTTP(t *testing.T) {
	o := cookieLogin("http")
	w := httptest.NewRecorder()
	o.setCookie(w, flowSignIn, "b1")
	got := map[string]string{}
	for _, c := range w.Result().Cookies() {
		got[c.Path] = c.Name + "=" + c.Value
		assert.False(t, c.Secure)
	}
	assert.Equal(t, map[string]string{"/": "procy_oidc=b1", "/api/v1/oidc": "procy_oidc="}, got)

	old := func(v string) *http.Cookie { return reqCookie("procy_oidc", v) }
	v, legacy, ok := o.binding(requestWith(old("b1")), flowSignIn, false)
	assert.True(t, ok)
	assert.False(t, legacy)
	assert.Equal(t, "b1", v)
	_, _, ok = o.binding(requestWith(old("b1"), old("planted")), flowSignIn, false)
	assert.False(t, ok)
}
