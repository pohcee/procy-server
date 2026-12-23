package agentaccess

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckPathAllowsUnderPrefix(t *testing.T) {
	prefixes := []string{"/api/v1/", "/status"}
	for raw, want := range map[string]string{
		"/api/v1/":                  "/api/v1/",
		"/api/v1":                   "/api/v1",
		"/api/v1/patients?limit=10": "/api/v1/patients?limit=10",
		"/api/v1/a%20b":             "/api/v1/a%20b",
		"/status":                   "/status",
		"/status/":                  "/status/",
		"/status/x?q=%2F..%2F":      "/status/x?q=%2F..%2F",
		"/api/v1/x?":                "/api/v1/x?",
	} {
		got, err := CheckPath(raw, prefixes)
		require.NoError(t, err, raw)
		assert.Equal(t, want, got, raw)
	}
}

func TestCheckPathRefusesTricks(t *testing.T) {
	prefixes := []string{"/api/v1/", "/status"}
	for _, raw := range []string{
		"",
		"api/v1/x",                     // relative
		"//evil.example/api/v1/",       // scheme-relative: another host
		"http://evil.example/api/v1/",  // absolute URL
		"/api/v1/../admin",             // dot segments
		"/api/v1/./x",                  //
		"/api/v1/%2e%2e/admin",         // encoded dots
		"/api/v1/%2E%2E/admin",         //
		"/api/v1/.%2e/admin",           //
		"/api/v1/x%2f..%2fadmin",       // encoded slash
		"/api/v1/x%5c..%5cadmin",       // encoded backslash
		"/api/v1/x\\..\\admin",         // backslash
		"/api/v1/%252e%252e/admin",     // double encoding
		"/api/v1//admin",               // empty segment
		"/api/v1/x;/../admin",          // matrix parameters
		"/api/v1/x#frag",               // fragment
		"/api/v1/x\r\nHost: evil",      // header injection
		"/api/v1/x\x00",                // NUL
		"/api/v1/x%00",                 // encoded NUL
		"/api/v1/x%0d%0aHost:%20evil",  // encoded CRLF
		"/api/v1/é",                    // non-ASCII
		"/api/v1/x y",                  // space
		"/statusx",                     // prefix without boundary
		"/status-admin",                //
		"/admin",                       // elsewhere
		"/api",                         // above the prefix
		"/api/v1/x?%zz",                // invalid query
		"/@evil.example/api/v1/",       // userinfo-like
		"/api/v1/x%",                   // broken escape
		"/api/v1/" + string(make([]byte, 3000)),
	} {
		_, err := CheckPath(raw, prefixes)
		assert.Error(t, err, "%q", raw)
	}
}

func TestCheckPrefix(t *testing.T) {
	for _, ok := range []string{"/", "/api/", "/api/v1", "/a-b_c.d/"} {
		_, err := CheckPrefix(ok)
		assert.NoError(t, err, ok)
	}
	for _, bad := range []string{"", "api", "//x", "/a/../b", "/a/./b", "/a//b", "/a?b", "/a#b", "/a\\b", "/a%2fb", "/a;b"} {
		_, err := CheckPrefix(bad)
		assert.Error(t, err, bad)
	}
}

func TestRootPrefixAllowsEverythingClean(t *testing.T) {
	got, err := CheckPath("/x/y", []string{"/"})
	require.NoError(t, err)
	assert.Equal(t, "/x/y", got)
	_, err = CheckPath("/x/../y", []string{"/"})
	assert.Error(t, err)
}
