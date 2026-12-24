package pgserver

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	"github.com/pohcee/procy-server/share/i18n"
)

// regexpCode finds the code in a German code email.
var regexpCode = regexp.MustCompile(`Ihr Code: ([0-9]+)`)

// doWith is do with extra request headers.
func (h *nodeFixture) doWith(t *testing.T, method, path, token string, body any, header http.Header) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.base+path, rd)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	out["_raw"] = string(raw)
	return resp.StatusCode, out
}

func (h *nodeFixture) orgLanguage(t *testing.T, tok string) string {
	t.Helper()
	code, out := h.do(t, http.MethodGet, "/organization/language", tok, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	return data(t, out)["language"].(string)
}

// A signup through a provider in German: the language the signup page asked for (?language=) is kept through the
// provider's sign-in, so the emailed code, the waiting and the ready emails are German, the operators' notice stays
// English, and the new organization speaks German by default. Its administrators change that.
func TestNodeSignupInGerman(t *testing.T) {
	h, sink, fake, op := startGoogleSignupNode(t, "require_approval = true\n  notify_email = \"ops@example.com\"\n")

	code, out := h.do(t, http.MethodGet, "/signup", "", nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, true, data(t, out)["languages"], "the UI may send a language")

	fake.SignInAs(oidcfake.User{Subject: "google-mo", Email: "mo@example.com", EmailVerified: false})
	b := oidcfake.NewBrowser(t)
	cb, err := url.Parse(b.Authorize(t, b.Start(t, h.base+"/oidc/signup?organization="+url.QueryEscape("Mos Labor")+"&language=de")))
	require.NoError(t, err)
	target, err := url.Parse(h.base)
	require.NoError(t, err)
	cb.Host = target.Host
	_, frag := b.Callback(t, cb.String())
	token := frag.Get("confirm")
	require.NotEmpty(t, token, frag)

	mail := sink.lastAbout(t, "mo@example.com", "Ihr Code: ")
	assert.True(t, strings.HasPrefix(mail.subject, "Ihr Code für Procy auf "), mail.subject)
	g := regexpCode.FindStringSubmatch(mail.body)
	require.NotNil(t, g, mail.body)
	code, out = h.browserPost(t, b, "/oidc/confirm", map[string]string{"token": token, "code": g[1]})
	require.Equal(t, http.StatusOK, code, out["_raw"])

	waiting := sink.lastAbout(t, "mo@example.com", "wartet auf Genehmigung")
	assert.Equal(t, "Ihre Registrierung für Mos Labor wartet auf Genehmigung", waiting.subject)
	notice := sink.last(t, "ops@example.com")
	assert.Contains(t, notice.subject+notice.body, "Mos Labor")
	assert.NotContains(t, notice.body, "Registrierung", "the operators' notice is English")

	row := queueRows(t, h, op, "awaiting_approval")["mo@example.com"]
	require.NotNil(t, row)
	code, out = h.do(t, http.MethodPost, "/operator/signups/"+row["id"].(string)+"/approve", op, nil)
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.Equal(t, i18n.Sprintf(i18n.German, "Your organization %s is ready", "Mos Labor"), sink.lastAbout(t, "mo@example.com", "ist bereit").subject)

	mo := h.oidcLogin(t, fake, "google-mo", "mo@example.com")
	assert.Equal(t, "de", h.orgLanguage(t, mo), "the signup's language became the organization's")

	code, out = h.do(t, http.MethodPut, "/organization/language", mo, map[string]string{"language": "pt-br"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "pt-BR", data(t, out)["language"])
	assert.Equal(t, "pt-BR", h.orgLanguage(t, mo))
	code, out = h.do(t, http.MethodPut, "/organization/language", mo, map[string]string{"language": "xx"})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	code, out = h.do(t, http.MethodPut, "/organization/language", mo, map[string]string{"language": ""})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "", h.orgLanguage(t, mo), "English")
	code, out = h.do(t, http.MethodPut, "/organization/language", mo, map[string]any{"language": "de", "extra": 1})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	assert.Equal(t, "", h.orgLanguage(t, mo))

	// a signup by email: the browser's Accept-Language, unless the page names a language; unknown ones are ignored
	body := signupBody("fay@example.com", "Fays Labo")
	body["language"] = "tlh"
	code, out = h.doWith(t, http.MethodPost, "/signup", "", body, http.Header{"Accept-Language": {"fr-CH, fr;q=0.9, en;q=0.5"}})
	require.Equal(t, http.StatusAccepted, code, out["_raw"])
	assert.Equal(t, "Confirmez votre adresse e-mail", sink.last(t, "fay@example.com").subject)

	body = signupBody("gus@example.com", "Gus")
	body["language"] = "es"
	code, out = h.doWith(t, http.MethodPost, "/signup", "", body, http.Header{"Accept-Language": {"fr"}})
	require.Equal(t, http.StatusAccepted, code, out["_raw"])
	assert.Equal(t, "Confirma tu dirección de correo", sink.last(t, "gus@example.com").subject)

}
