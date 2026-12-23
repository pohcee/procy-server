package pgserver

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// startEarlierNode runs the rportd binary of an earlier release (RPORT_TEST_EARLIER_RPORTD) as an api node on d.
// The test is skipped without it.
func startEarlierNode(t *testing.T, d *pgtest.DB, extra string) *nodeFixture {
	t.Helper()
	bin := os.Getenv("RPORT_TEST_EARLIER_RPORTD")
	if bin == "" {
		t.Skip("RPORT_TEST_EARLIER_RPORTD names no rportd binary of an earlier release")
	}
	addr := freeAddr(t)
	dir := t.TempDir()
	conf := nodeConf(t, d.AppURL, addr, nodeSettings{nodeID: "earlier-1", api: "totp_enabled = true", extra: extra})
	path := filepath.Join(dir, "rportd.conf")
	require.NoError(t, os.WriteFile(path, []byte(conf), 0600))
	logFile, err := os.Create(filepath.Join(dir, "out.log"))
	require.NoError(t, err)
	cmd := exec.Command(bin, "-c", path) //nolint:gosec // a test: the binary the person running it named
	cmd.Stdout, cmd.Stderr = logFile, logFile
	require.NoError(t, cmd.Start())
	stop := func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			out, _ := os.ReadFile(logFile.Name())
			t.Logf("earlier node:\n%s", out)
		}
		logFile.Close()
	}
	t.Cleanup(stop)
	require.Eventually(t, func() bool {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			return false
		}
		c.Close()
		return true
	}, 30*time.Second, 100*time.Millisecond)
	return &nodeFixture{base: "http://" + addr + "/api/v1", stop: stop, db: d}
}

// totpLogin signs in user with the password and a TOTP code at h; secret is the user's, "" to create it.
func (h *nodeFixture) totpLogin(t *testing.T, user, secret string) (string, string) {
	t.Helper()
	code, out := h.do(t, http.MethodPost, "/login", "", map[string]string{"username": user, "password": testPassword})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	data := out["data"].(map[string]any)
	pending := data["token"].(string)
	require.NotNil(t, data["two_fa"], out["_raw"])
	if secret == "" {
		code, out = h.do(t, http.MethodPost, "/me/totp-secret", pending, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		secret = out["secret"].(string)
	}
	otp, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	code, out = h.do(t, http.MethodPost, "/verify-2fa", pending, map[string]string{"username": user, "token": otp})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	return out["data"].(map[string]any)["token"].(string), secret
}

func meStatus(t *testing.T, h *nodeFixture, tok string) int {
	t.Helper()
	code, _ := h.do(t, http.MethodGet, "/me", tok, nil)
	return code
}

// A node of this release and a node of an earlier one (0.34) on one database, with two sign-in providers on the
// newer one and the legacy one alone on the earlier, and TOTP on both: what works across them.
func TestNodeEarlierReleaseNextToThisOne(t *testing.T) {
	google := oidcfake.New(t, "google-client", "google-secret")
	microsoft := oidcfake.NewMicrosoft(t, "ms-client", "ms-secret")
	d := pgtest.New(t)
	seedTenants(t, d)
	newer := startNodeOn(t, d, nodeSettings{nodeID: "newer-1", api: "totp_enabled = true", extra: twoProviders(t, google, microsoft)})
	legacyOnly := fmt.Sprintf("[oidc]\n  enabled = true\n  issuer = %q\n  client_id = %q\n  client_secret_file = %q\n  redirect_url = %q\n  button_label = \"Sign in with Google\"\n",
		google.URL, google.ClientID, google.SecretFile(t), oidcRedirect)
	earlier := startEarlierNode(t, d, legacyOnly)
	// TOTP: the secret made at the earlier node, sessions of either node work on both
	var aliceSecret string
	t.Run("totp", func(t *testing.T) {
		tok, secret := earlier.totpLogin(t, "alice", "")
		aliceSecret = secret
		assert.Equal(t, http.StatusOK, meStatus(t, earlier, tok))
		assert.Equal(t, http.StatusOK, meStatus(t, newer, tok), "a session of the earlier node on the newer")
		tok, _ = newer.totpLogin(t, "alice", aliceSecret)
		assert.Equal(t, http.StatusOK, meStatus(t, newer, tok))
		assert.Equal(t, http.StatusOK, meStatus(t, earlier, tok), "a password+TOTP session of the newer node on the earlier")

		// the pending login lives in the node's memory: the code goes to the node that took the password
		code, out := earlier.do(t, http.MethodPost, "/login", "", map[string]string{"username": "alice", "password": testPassword})
		require.Equal(t, http.StatusOK, code, out["_raw"])
		pending := out["data"].(map[string]any)["token"].(string)
		otp, err := totp.GenerateCode(aliceSecret, time.Now())
		require.NoError(t, err)
		code, out = newer.do(t, http.MethodPost, "/verify-2fa", pending, map[string]string{"username": "alice", "token": otp})
		t.Logf("password at the earlier node, code at the newer: %d %s", code, out["_raw"])
	})

	// members of both providers, added at the newer node
	alice, _ := newer.totpLogin(t, "alice", aliceSecret)
	for _, u := range []string{"gail@example.com", "mike@example.com"} {
		code, out := newer.do(t, http.MethodPost, "/users", alice, map[string]any{"username": u, "sign_in": "oidc", "groups": []string{"Administrators"}})
		require.Equal(t, http.StatusCreated, code, out["_raw"])
	}

	t.Run("google at the earlier node", func(t *testing.T) {
		google.SignInAs(googleUser("g-gail", "gail@example.com"))
		frag, b := earlier.oidcSignInBrowser(t, earlier)
		require.NotEmpty(t, frag.Get("code"), frag)
		code, data := earlier.oidcToken(t, b, frag.Get("code"), "")
		require.Equal(t, http.StatusOK, code, data)
		tok := data["token"].(string)
		assert.Equal(t, http.StatusOK, meStatus(t, earlier, tok))
		assert.Equal(t, http.StatusOK, meStatus(t, newer, tok))
		assert.Equal(t, "google", newer.me(t, tok)["auth_provider"], "the earlier node's sign-in is the legacy provider's")
	})

	t.Run("google at the newer node", func(t *testing.T) {
		google.SignInAs(googleUser("g-gail", "gail@example.com"))
		tok := newer.providerLogin(t, "google", "")
		assert.Equal(t, http.StatusOK, meStatus(t, newer, tok))
		assert.Equal(t, http.StatusOK, meStatus(t, earlier, tok), "the legacy provider's session works on the earlier node")
	})

	t.Run("microsoft at the newer node", func(t *testing.T) {
		microsoft.SignInAs(microsoftUser(tenantContoso, "00000000-0000-0000-0000-00000000a001", "mike@example.com"))
		tok := newer.providerLogin(t, "microsoft", "")
		assert.Equal(t, http.StatusOK, meStatus(t, newer, tok))
		assert.Equal(t, http.StatusUnauthorized, meStatus(t, earlier, tok), "documented: earlier nodes answer 401")
	})

	t.Run("started at the earlier node, back at the newer", func(t *testing.T) {
		google.SignInAs(googleUser("g-gail", "gail@example.com"))
		frag, b := earlier.oidcSignInBrowser(t, newer)
		require.NotEmpty(t, frag.Get("code"), frag)
		assert.Equal(t, "google", frag.Get("provider"))
		code, data := newer.oidcToken(t, b, frag.Get("code"), "")
		require.Equal(t, http.StatusOK, code, data)
		assert.Equal(t, http.StatusOK, meStatus(t, earlier, data["token"].(string)))
	})

	// over plain http both releases use the cookie procy_oidc, so the earlier node finishes a Google sign-in the newer
	// one started, as the legacy provider (over https the newer one's cookie is __Host-procy_oidc, which an earlier
	// node doesn't read: "started in another browser")
	t.Run("google started at the newer node, back at the earlier", func(t *testing.T) {
		google.SignInAs(googleUser("g-gail", "gail@example.com"))
		b2 := oidcfake.NewBrowser(t)
		cb, err := url.Parse(b2.Authorize(t, b2.Start(t, newer.base+"/oidc/login?provider=google")))
		require.NoError(t, err)
		target, err := url.Parse(earlier.base)
		require.NoError(t, err)
		cb.Host = target.Host
		_, frag := b2.Callback(t, cb.String())
		require.NotEmpty(t, frag.Get("code"), frag)
		code, data := earlier.oidcToken(t, b2, frag.Get("code"), "")
		require.Equal(t, http.StatusOK, code, data)
		assert.Equal(t, http.StatusOK, meStatus(t, newer, data["token"].(string)))
	})

	// a Microsoft sign-in can't finish there: the earlier node redeems the code at its one provider
	t.Run("microsoft started at the newer node, back at the earlier", func(t *testing.T) {
		microsoft.SignInAs(microsoftUser(tenantContoso, "00000000-0000-0000-0000-00000000a001", "mike@example.com"))
		b := oidcfake.NewBrowser(t)
		cb, err := url.Parse(b.Authorize(t, b.Start(t, newer.base+"/oidc/login?provider=microsoft")))
		require.NoError(t, err)
		target, err := url.Parse(earlier.base)
		require.NoError(t, err)
		cb.Host = target.Host
		_, frag := b.Callback(t, cb.String())
		assert.Empty(t, frag.Get("code"), frag)
		assert.Equal(t, "server_error", frag.Get("error"), "the person signs in again")
	})

	var n int
	require.NoError(t, d.Owner.QueryRowContext(context.Background(), "SELECT count(*) FROM accounts WHERE totp_secret <> ''").Scan(&n))
	assert.Equal(t, 1, n)
}
