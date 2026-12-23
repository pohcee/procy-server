package chserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/session"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/files"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// cliClock is the clock of the CLI sign-ins of a test server.
type cliClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *cliClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *cliClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func useCLIClock(s *Server) *cliClock {
	c := &cliClock{now: time.Now()}
	s.apiListener.cliLogin.now = c.Now
	// slow_down is decided on the store's clock: the shortest interval keeps the tests short
	s.apiListener.cliLogin.interval = time.Second
	return c
}

// startPasswordServer is a standalone server (SQLite, one static user) without [oidc].
func startPasswordServer(t *testing.T) (string, *Server) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	base := "http://" + l.Addr().String()
	cfg := storageTestConfig(t)
	cfg.API.Auth = oidcTestUser + ":" + oidcTestPassword
	cfg.Logging.LogLevel = logger.LogLevelError
	cfg.API.MaxRequestBytes = 1 << 20
	cfg.API.JWTSecret = "a-jwt-secret-for-the-cli-login-tests"
	cfg.API.MaxFailedLogin = 100
	cfg.API.BanTime = 60
	cfg.API.AuditLog.Enable = true
	s, err := NewServer(context.Background(), cfg, &ServerOpts{FilesAPI: files.NewFileSystem()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	hs := &httptest.Server{Listener: l, Config: &http.Server{Handler: s.apiListener.router, ReadHeaderTimeout: time.Minute}}
	hs.Start()
	t.Cleanup(hs.Close)
	return base, s
}

// passwordSession signs in with the password and returns the session token.
func passwordSession(t *testing.T, base string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, base+"/api/v1/login", nil)
	require.NoError(t, err)
	req.SetBasicAuth(oidcTestUser, oidcTestPassword)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var body struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	require.NotEmpty(t, body.Data.Token)
	return body.Data.Token
}

type cliStart struct {
	DeviceCode, UserCode, URI, URIComplete string
	ExpiresIn, Interval                    float64
}

func startCLILogin(t *testing.T, base, clientName string) cliStart {
	t.Helper()
	code, out := oidcCall(t, http.MethodPost, base+"/api/v1/cli-login", "", map[string]string{"client_name": clientName})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	d := out["data"].(map[string]any)
	return cliStart{DeviceCode: d["device_code"].(string), UserCode: d["user_code"].(string), URI: d["verification_uri"].(string),
		URIComplete: d["verification_uri_complete"].(string), ExpiresIn: d["expires_in"].(float64), Interval: d["interval"].(float64)}
}

// pollCLI polls POST /cli-login/token; it returns the status, the error code (or "") and the data.
func pollCLI(t *testing.T, base, deviceCode string, lifetime int64) (int, string, map[string]any) {
	t.Helper()
	body := map[string]any{"device_code": deviceCode}
	if lifetime != 0 {
		body["token_lifetime"] = lifetime
	}
	code, out := oidcCall(t, http.MethodPost, base+"/api/v1/cli-login/token", "", body)
	return code, errCode(out), dataOf(out)
}

func errCode(out map[string]any) string {
	errs, _ := out["errors"].([]any)
	if len(errs) == 0 {
		return ""
	}
	c, _ := errs[0].(map[string]any)["code"].(string)
	return c
}

func dataOf(out map[string]any) map[string]any {
	d, _ := out["data"].(map[string]any)
	return d
}

func TestCLILoginWithPasswordSession(t *testing.T) {
	base, s := startPasswordServer(t)
	useCLIClock(s)
	session := passwordSession(t, base)

	st := startCLILogin(t, base, "laptop")
	assert.Len(t, st.UserCode, 9)
	assert.Regexp(t, `^[A-HJKMNP-Z2-9]{4}-[A-HJKMNP-Z2-9]{4}$`, st.UserCode)
	assert.NotEmpty(t, st.DeviceCode)
	assert.Equal(t, base+"/cli-login", st.URI, "no ui_url, signup or base_url: the address of the request")
	assert.Equal(t, base+"/cli-login?code="+st.UserCode, st.URIComplete)
	assert.Equal(t, 600.0, st.ExpiresIn)
	assert.Equal(t, 1.0, st.Interval)

	// pending, then too fast
	code, ec, _ := pollCLI(t, base, st.DeviceCode, 0)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Equal(t, "authorization_pending", ec)
	_, ec, _ = pollCLI(t, base, st.DeviceCode, 0)
	assert.Equal(t, "slow_down", ec)
	time.Sleep(time.Second)

	// the confirmation page; the code is typed in any case, with or without the dash
	code, out := oidcCall(t, http.MethodGet, base+"/api/v1/cli-login/"+strings.ToLower(strings.ReplaceAll(st.UserCode, "-", "")), session, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	info := dataOf(out)
	assert.Equal(t, st.UserCode, info["user_code"])
	assert.Equal(t, "laptop", info["client_name"])
	assert.Equal(t, "127.0.0.1", info["ip"])
	assert.Equal(t, "Go-http-client/1.1", info["user_agent"])
	assert.Equal(t, "pending", info["state"])
	assert.Equal(t, true, info["same_ip"], "approved from where it was started")
	assert.NotEmpty(t, info["created_at"])
	assert.NotEmpty(t, info["expires_at"])

	// API tokens and passwords can't approve
	req, err := http.NewRequest(http.MethodPost, base+"/api/v1/cli-login/"+st.UserCode+"/approve", nil)
	require.NoError(t, err)
	req.SetBasicAuth(oidcTestUser, oidcTestPassword)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	// nor anyone signed out
	code, _ = oidcCall(t, http.MethodPost, base+"/api/v1/cli-login/"+st.UserCode+"/approve", "", nil)
	assert.Equal(t, http.StatusUnauthorized, code)

	code, out = oidcCall(t, http.MethodPost, base+"/api/v1/cli-login/"+st.UserCode+"/approve", session, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "approved", dataOf(out)["state"])
	code, out = oidcCall(t, http.MethodPost, base+"/api/v1/cli-login/"+st.UserCode+"/deny", session, nil)
	assert.Equal(t, http.StatusConflict, code)
	assert.Equal(t, "already_decided", errCode(out))

	code, ec, data := pollCLI(t, base, st.DeviceCode, 0)
	require.Equal(t, http.StatusOK, code, ec)
	token, _ := data["token"].(string)
	require.NotEmpty(t, token)
	assert.Equal(t, oidcTestUser, data["username"])
	assert.Equal(t, "default", data["organization"])
	// a website session says so; a procy login one doesn't, so it can't decide access requests
	for tok, web := range map[string]bool{session: true, token: false} {
		parsed, err := bearer.ParseToken(tok, s.config.API.JWTSecret)
		require.NoError(t, err)
		assert.Equal(t, web, parsed.AppClaims.Web)
	}
	exp, err := time.Parse(time.RFC3339, data["expires_at"].(string))
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(30*24*time.Hour), exp, time.Minute, "30 days by default")

	// the session works and signed in as the approving one did
	code, out = oidcCall(t, http.MethodGet, base+"/api/v1/me", token, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, oidcTestUser, dataOf(out)["username"])
	assert.NotEqual(t, "oidc", dataOf(out)["auth_method"])

	// issued once
	time.Sleep(time.Second)
	_, ec, _ = pollCLI(t, base, st.DeviceCode, 0)
	assert.Equal(t, "expired_token", ec)

	// audited: the request (no organization yet), the approval and the issued session
	assert.Eventually(t, func() bool {
		status, out := oidcCall(t, http.MethodGet, base+"/api/v1/auditlog?filter[application]=auth.cli_login", session, nil)
		if status != http.StatusOK {
			return false
		}
		actions := map[string]bool{}
		for _, e := range out["data"].([]any) {
			actions[e.(map[string]any)["action"].(string)] = true
		}
		return actions["approve"] && actions["token"] && !actions["request"]
	}, 5*time.Second, 50*time.Millisecond)

	// logout revokes it
	code, _ = oidcCall(t, http.MethodDelete, base+"/api/v1/logout", token, nil)
	assert.Equal(t, http.StatusNoContent, code)
	code, _ = oidcCall(t, http.MethodGet, base+"/api/v1/me", token, nil)
	assert.Equal(t, http.StatusUnauthorized, code)
}

func TestCLILoginRefusals(t *testing.T) {
	base, s := startPasswordServer(t)
	clock := useCLIClock(s)
	session := passwordSession(t, base)

	t.Run("denied", func(t *testing.T) {
		st := startCLILogin(t, base, "")
		code, out := oidcCall(t, http.MethodPost, base+"/api/v1/cli-login/"+st.UserCode+"/deny", session, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		assert.Equal(t, "denied", dataOf(out)["state"])
		_, ec, _ := pollCLI(t, base, st.DeviceCode, 0)
		assert.Equal(t, "access_denied", ec)
	})
	t.Run("expired", func(t *testing.T) {
		st := startCLILogin(t, base, "")
		clock.Add(oidc.CLILoginTTL + time.Second)
		t.Cleanup(func() { clock.Add(-oidc.CLILoginTTL - time.Second) })
		code, out := oidcCall(t, http.MethodGet, base+"/api/v1/cli-login/"+st.UserCode, session, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		assert.Equal(t, "expired", dataOf(out)["state"])
		code, out = oidcCall(t, http.MethodPost, base+"/api/v1/cli-login/"+st.UserCode+"/approve", session, nil)
		assert.Equal(t, http.StatusGone, code, out["_raw"])
		assert.Equal(t, "expired_token", errCode(out))
		_, ec, _ := pollCLI(t, base, st.DeviceCode, 0)
		assert.Equal(t, "expired_token", ec)
	})
	t.Run("unknown codes", func(t *testing.T) {
		for _, c := range []string{"ABCD-EFGH", "not-a-code", "0000-0000"} {
			code, out := oidcCall(t, http.MethodGet, base+"/api/v1/cli-login/"+c, session, nil)
			assert.Equal(t, http.StatusNotFound, code, c)
			assert.Equal(t, "unknown_code", errCode(out), c)
		}
		code, out := oidcCall(t, http.MethodPost, base+"/api/v1/cli-login/ABCD-EFGH/approve", session, nil)
		assert.Equal(t, http.StatusNotFound, code)
		assert.Equal(t, "unknown_code", errCode(out))
		code, ec, _ := pollCLI(t, base, "guessed", 0)
		assert.Equal(t, http.StatusBadRequest, code)
		assert.Equal(t, "expired_token", ec)
		code, ec, _ = pollCLI(t, base, "", 0)
		assert.Equal(t, http.StatusBadRequest, code)
		assert.Equal(t, "invalid_request", ec)
	})
	t.Run("client name", func(t *testing.T) {
		code, out := oidcCall(t, http.MethodPost, base+"/api/v1/cli-login", "", map[string]string{"client_name": strings.Repeat("x", 65)})
		assert.Equal(t, http.StatusBadRequest, code)
		assert.Equal(t, "invalid_request", errCode(out))
		code, out = oidcCall(t, http.MethodPost, base+"/api/v1/cli-login", "", map[string]string{"client_name": "a\nb"})
		assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
		// no body at all is fine
		code, out = oidcCall(t, http.MethodPost, base+"/api/v1/cli-login", "", nil)
		assert.Equal(t, http.StatusOK, code, out["_raw"])
	})
	t.Run("lifetime is capped", func(t *testing.T) {
		st := startCLILogin(t, base, "")
		code, out := oidcCall(t, http.MethodPost, base+"/api/v1/cli-login/"+st.UserCode+"/approve", session, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		code, ec, data := pollCLI(t, base, st.DeviceCode, 1_000_000_000)
		require.Equal(t, http.StatusOK, code, ec)
		exp, err := time.Parse(time.RFC3339, data["expires_at"].(string))
		require.NoError(t, err)
		assert.WithinDuration(t, time.Now().Add(90*24*time.Hour), exp, time.Minute)

		st = startCLILogin(t, base, "")
		code, _ = oidcCall(t, http.MethodPost, base+"/api/v1/cli-login/"+st.UserCode+"/approve", session, nil)
		require.Equal(t, http.StatusOK, code)
		_, _, data = pollCLI(t, base, st.DeviceCode, 3600)
		exp, err = time.Parse(time.RFC3339, data["expires_at"].(string))
		require.NoError(t, err)
		assert.WithinDuration(t, time.Now().Add(time.Hour), exp, time.Minute)
	})
	t.Run("starts are rate limited per address", func(t *testing.T) {
		s.apiListener.cliLogin.starts = newWindowCounter(2, time.Minute)
		t.Cleanup(func() { s.apiListener.cliLogin.starts = newWindowCounter(cliLoginStartsPerIP, cliLoginStartsWindow) })
		startCLILogin(t, base, "")
		startCLILogin(t, base, "")
		code, out := oidcCall(t, http.MethodPost, base+"/api/v1/cli-login", "", nil)
		assert.Equal(t, http.StatusTooManyRequests, code)
		assert.Equal(t, "rate_limited", errCode(out))
		clock.Add(time.Minute)
		t.Cleanup(func() { clock.Add(-time.Minute) })
		startCLILogin(t, base, "")
	})
}

func TestCLILoginGuessedCodesCountForTheIPBan(t *testing.T) {
	base, s := startPasswordServer(t)
	session := passwordSession(t, base)
	s.apiListener.bannedIPs.AddSuccessAttempt("127.0.0.1")
	for i := 0; i < 100; i++ {
		code, ec, _ := pollCLI(t, base, "guessed", 0)
		require.Equal(t, http.StatusBadRequest, code, ec)
	}
	assert.True(t, s.apiListener.bannedIPs.IsBanned("127.0.0.1"))
	code, _ := oidcCall(t, http.MethodGet, base+"/api/v1/cli-login/ABCD-EFGH", session, nil)
	assert.NotEqual(t, http.StatusNotFound, code, "banned")
}

func TestCLILoginWithOIDCSession(t *testing.T) {
	f := startOIDCServer(t)
	f.srv.apiListener.oidcLogin.cfg.UIURL = "https://ui.example.com/"
	useCLIClock(f.srv)
	f.fake.SignInAs(oidcfake.User{Subject: "google-ann", Email: oidcTestUser, EmailVerified: true})
	b := oidcfake.NewBrowser(t)
	frag := b.SignIn(t, f.startURL(""))
	code, out := oidcCallWith(t, b.Client, http.MethodPost, f.base+"/api/v1/oidc/token", "", map[string]string{"code": frag.Get("code")})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	session := dataOf(out)["token"].(string)
	parsed, err := bearer.ParseToken(session, f.srv.config.API.JWTSecret)
	require.NoError(t, err)
	assert.True(t, parsed.AppClaims.Web, "signed in on the website")

	st := startCLILogin(t, f.base, "build box")
	assert.Equal(t, "https://ui.example.com/cli-login", st.URI, "[oidc] ui_url")

	// a member set to password only can't approve with a Google session
	f.srv.apiListener.signInPolicies = fakePolicies{p: oidc.Policy{Method: oidc.MethodPassword}}
	code, _ = oidcCall(t, http.MethodPost, f.base+"/api/v1/cli-login/"+st.UserCode+"/approve", session, nil)
	assert.Equal(t, http.StatusForbidden, code)
	f.srv.apiListener.signInPolicies = nil
	f.srv.apiListener.policyCache.forget()

	code, out = oidcCall(t, http.MethodPost, f.base+"/api/v1/cli-login/"+st.UserCode+"/approve", session, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, ec, data := pollCLI(t, f.base, st.DeviceCode, 0)
	require.Equal(t, http.StatusOK, code, ec)
	code, out = oidcCall(t, http.MethodGet, f.base+"/api/v1/me", data["token"].(string), nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "oidc", dataOf(out)["auth_method"], "the CLI session signed in as the approving one did")

	// the policy is checked again when the session is issued
	st = startCLILogin(t, f.base, "")
	code, out = oidcCall(t, http.MethodPost, f.base+"/api/v1/cli-login/"+st.UserCode+"/approve", session, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	f.srv.apiListener.signInPolicies = fakePolicies{p: oidc.Policy{Method: oidc.MethodService}}
	t.Cleanup(func() { f.srv.apiListener.signInPolicies = nil })
	time.Sleep(time.Second)
	_, ec, _ = pollCLI(t, f.base, st.DeviceCode, 0)
	assert.Equal(t, "access_denied", ec)
}

// fakePolicies gives every member the policy p.
type fakePolicies struct {
	oidc.Policies
	p oidc.Policy
}

func (f fakePolicies) Policy(context.Context, string) (oidc.Policy, error) { return f.p, nil }

func TestCLILoginUIOrigin(t *testing.T) {
	_, s := startPasswordServer(t)
	al := s.apiListener
	req := httptest.NewRequest(http.MethodPost, "http://procy.internal:3000/api/v1/cli-login", nil)
	assert.Equal(t, "http://procy.internal:3000", al.uiOrigin(req))
	req.Header.Set("X-Forwarded-Proto", "https")
	assert.Equal(t, "https://procy.internal:3000", al.uiOrigin(req))
	al.config.API.BaseURL = "https://api.example.com/"
	assert.Equal(t, "https://api.example.com", al.uiOrigin(req), "[api] base_url")
	al.config.Signup.Enabled = true
	al.config.Signup.PublicURL = "https://www.example.com"
	assert.Equal(t, "https://www.example.com", al.uiOrigin(req), "[signup] public_url")
}

func TestUserCodes(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		c, err := oidc.NewUserCode()
		require.NoError(t, err)
		assert.Len(t, c, 8)
		assert.NotContains(t, c, "0")
		assert.NotContains(t, c, "O")
		assert.NotContains(t, c, "1")
		assert.NotContains(t, c, "I")
		assert.NotContains(t, c, "L")
		seen[c] = true
		n, ok := oidc.NormalizeUserCode(strings.ToLower(oidc.FormatUserCode(c)))
		assert.True(t, ok)
		assert.Equal(t, c, n)
	}
	assert.Greater(t, len(seen), 190)
	for _, bad := range []string{"", "ABCD-EFG", "ABCD-EFGHJ", "ABCD-EFG0", "ABCD/EFGH"} {
		_, ok := oidc.NormalizeUserCode(bad)
		assert.False(t, ok, bad)
	}
}

func TestCLILoginTokenRefusalsAreAudited(t *testing.T) {
	base, s := startPasswordServer(t)
	useCLIClock(s)
	session := passwordSession(t, base)
	st := startCLILogin(t, base, "")
	code, out := oidcCall(t, http.MethodPost, base+"/api/v1/cli-login/"+st.UserCode+"/approve", session, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	// the member became a service account after the approval
	s.apiListener.signInPolicies = fakePolicies{p: oidc.Policy{Method: oidc.MethodService}}
	_, ec, _ := pollCLI(t, base, st.DeviceCode, 0)
	assert.Equal(t, "access_denied", ec)
	s.apiListener.signInPolicies = nil
	s.apiListener.policyCache.forget()
	assert.Eventually(t, func() bool {
		status, out := oidcCall(t, http.MethodGet, base+"/api/v1/auditlog?filter[application]=auth.cli_login", session, nil)
		if status != http.StatusOK {
			return false
		}
		for _, e := range out["data"].([]any) {
			if e := e.(map[string]any); e["action"] == "token_refused" && strings.Contains(fmt.Sprint(e["request"]), "service account") {
				return true
			}
		}
		return false
	}, 5*time.Second, 50*time.Millisecond)
}

func TestCLILoginStartsAreCappedPerNode(t *testing.T) {
	base, s := startPasswordServer(t)
	useCLIClock(s)
	s.apiListener.cliLogin.allStarts = newWindowCounter(1, time.Minute)
	startCLILogin(t, base, "")
	code, out := oidcCall(t, http.MethodPost, base+"/api/v1/cli-login", "", nil)
	assert.Equal(t, http.StatusTooManyRequests, code)
	assert.Equal(t, "rate_limited", errCode(out))
}

func TestCLILoginNetworks(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"192.0.2.1", "192.0.2.1", true},
		{"192.0.2.1", "192.0.2.2", false},
		{"::ffff:192.0.2.1", "192.0.2.1", true},
		{"2001:db8:1:2::1", "2001:db8:1:2:ffff::9", true},
		{"2001:db8:1:2::1", "2001:db8:1:3::1", false},
		{"", "", false},
	} {
		assert.Equal(t, tc.same, sameNetwork(tc.a, tc.b), "%s %s", tc.a, tc.b)
	}
	assert.Equal(t, "2001:db8:1:2::/64", networkOf("2001:db8:1:2:abcd::1"))
	assert.Equal(t, "192.0.2.7", networkOf("192.0.2.7"))
}

// cliCallFrom is oidcCall through a reverse proxy that forwards for the client at xff ("" for none).
func cliCallFrom(t *testing.T, method, u, token, xff string, body any) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, u, rd)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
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

// behindProxy makes the test server believe X-Forwarded-For from the loopback address, as from a load balancer.
func behindProxy(t *testing.T) {
	chshare.SetTrustedProxies([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")})
	t.Cleanup(func() { chshare.SetTrustedProxies(nil) })
}

func startCLILoginFrom(t *testing.T, base, xff string) (int, string) {
	t.Helper()
	code, out := cliCallFrom(t, http.MethodPost, base+"/api/v1/cli-login", "", xff, map[string]string{"client_name": "laptop"})
	if code != http.StatusOK {
		return code, errCode(out)
	}
	return code, dataOf(out)["user_code"].(string)
}

func TestCLILoginSameIP(t *testing.T) {
	base, s := startPasswordServer(t)
	useCLIClock(s)
	behindProxy(t)
	session := passwordSession(t, base)

	info := func(userCode, xff string) map[string]any {
		t.Helper()
		code, out := cliCallFrom(t, http.MethodGet, base+"/api/v1/cli-login/"+userCode, session, xff, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		return dataOf(out)
	}

	// IPv4: the same address only
	_, v4 := startCLILoginFrom(t, base, "198.51.100.7")
	got := info(v4, "198.51.100.7")
	assert.Equal(t, "198.51.100.7", got["ip"])
	assert.Equal(t, true, got["same_ip"])
	assert.Equal(t, false, info(v4, "198.51.100.8")["same_ip"], "another address")
	assert.Equal(t, false, info(v4, "")["same_ip"], "the proxy itself")

	// IPv6: the same /64
	_, v6 := startCLILoginFrom(t, base, "2001:db8:1:2::1")
	assert.Equal(t, true, info(v6, "2001:db8:1:2:ffff::9")["same_ip"], "same /64")
	assert.Equal(t, false, info(v6, "2001:db8:1:3::1")["same_ip"], "another /64")

	// the approval reports it too
	code, out := cliCallFrom(t, http.MethodPost, base+"/api/v1/cli-login/"+v4+"/approve", session, "203.0.113.5", nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, false, dataOf(out)["same_ip"])
	assert.Equal(t, "approved", dataOf(out)["state"])
}

func TestCLILoginStartsAreLimitedPerNetwork(t *testing.T) {
	base, s := startPasswordServer(t)
	useCLIClock(s)
	behindProxy(t)
	s.apiListener.cliLogin.starts = newWindowCounter(1, time.Minute)

	code, _ := startCLILoginFrom(t, base, "2001:db8:1:2::1")
	require.Equal(t, http.StatusOK, code)
	code, ec := startCLILoginFrom(t, base, "2001:db8:1:2::2")
	assert.Equal(t, http.StatusTooManyRequests, code, "another address of the same /64")
	assert.Equal(t, "rate_limited", ec)
	code, _ = startCLILoginFrom(t, base, "2001:db8:1:3::1")
	assert.Equal(t, http.StatusOK, code, "another /64")
	code, _ = startCLILoginFrom(t, base, "198.51.100.7")
	assert.Equal(t, http.StatusOK, code, "an IPv4 address")
	code, _ = startCLILoginFrom(t, base, "198.51.100.8")
	assert.Equal(t, http.StatusOK, code, "the next IPv4 address is another network")
}

// failingSessions is a session storage that can't save.
type failingSessions struct{ session.StorageProvider }

func (failingSessions) GetAll(context.Context) ([]session.APISession, error) { return nil, nil }
func (failingSessions) Get(_ context.Context, id int64) (bool, session.APISession, error) {
	return true, session.APISession{SessionID: id, ExpiresAt: time.Now().Add(time.Hour)}, nil
}
func (failingSessions) Save(context.Context, session.APISession) (int64, error) {
	return 0, errors.New("session storage unavailable")
}

func TestCLILoginTokenFailuresAreAudited(t *testing.T) {
	base, s := startPasswordServer(t)
	useCLIClock(s)
	session := passwordSession(t, base)
	st := startCLILogin(t, base, "")
	code, out := oidcCall(t, http.MethodPost, base+"/api/v1/cli-login/"+st.UserCode+"/approve", session, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])

	sessions := s.apiListener.apiSessions
	failing, err := newFailingSessionCache()
	require.NoError(t, err)
	s.apiListener.apiSessions = failing
	code, _, _ = pollCLI(t, base, st.DeviceCode, 0)
	assert.Equal(t, http.StatusInternalServerError, code)
	s.apiListener.apiSessions = sessions

	// nothing was given out, so the CLI may ask again
	time.Sleep(time.Second)
	code, ec, _ := pollCLI(t, base, st.DeviceCode, 0)
	assert.Equal(t, http.StatusOK, code, ec)
	time.Sleep(time.Second)
	_, ec, _ = pollCLI(t, base, st.DeviceCode, 0)
	assert.Equal(t, "expired_token", ec)

	assert.Eventually(t, func() bool {
		status, out := oidcCall(t, http.MethodGet, base+"/api/v1/auditlog?filter[application]=auth.cli_login", session, nil)
		if status != http.StatusOK {
			return false
		}
		for _, e := range out["data"].([]any) {
			if e := e.(map[string]any); e["action"] == "token_failed" && strings.Contains(fmt.Sprint(e["request"]), "session storage unavailable") {
				return true
			}
		}
		return false
	}, 5*time.Second, 50*time.Millisecond)
}

func newFailingSessionCache() (*session.Cache, error) {
	return session.NewCache(tenant.WithID(context.Background(), tenant.Default), bearer.DefaultTokenLifetime, time.Hour, failingSessions{}, nil)
}
