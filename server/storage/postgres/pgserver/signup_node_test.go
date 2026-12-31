package pgserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/signup"
	pgsignup "github.com/pohcee/procy-server/server/storage/postgres/signup"
	"github.com/pohcee/procy-server/share/tenant"
)

// mailSink records the signup emails.
type mailSink struct {
	mu   sync.Mutex
	sent []sentMail
	// unsent is how many of the next emails the mail server doesn't accept for now
	unsent int
}

// notNow is the failure of an email that certainly wasn't accepted.
type notNow struct{}

func (notNow) Error() string                     { return "try later" }
func (notNow) NextTry(int) (time.Duration, bool) { return time.Millisecond, true }

type sentMail struct{ to, subject, body string }

func (m *mailSink) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.unsent > 0 {
		m.unsent--
		return notNow{}
	}
	m.sent = append(m.sent, sentMail{to, subject, body})
	return nil
}

func (m *mailSink) all() []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]sentMail(nil), m.sent...)
}

func (m *mailSink) last(t *testing.T, to string) sentMail {
	t.Helper()
	return m.lastAbout(t, to, "")
}

// lastAbout returns the newest email to to whose subject or body has about, waiting for it: some are sent in the background.
func (m *mailSink) lastAbout(t *testing.T, to, about string) sentMail {
	t.Helper()
	var all []sentMail
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		all = m.all()
		for i := len(all) - 1; i >= 0; i-- {
			if all[i].to == to && strings.Contains(all[i].subject+"\n"+all[i].body, about) {
				return all[i]
			}
		}
	}
	t.Fatalf("no email to %s about %q in %v", to, about, all)
	return sentMail{}
}

var tokenInLink = regexp.MustCompile(`\?token=([A-Za-z0-9_%-]+)`)

func (m sentMail) token(t *testing.T) string {
	t.Helper()
	g := tokenInLink.FindStringSubmatch(m.body)
	require.NotNil(t, g, "no link in %q", m.body)
	tok, err := url.QueryUnescape(g[1])
	require.NoError(t, err)
	return tok
}

// fakeCaptcha accepts the response "solved".
type fakeCaptcha struct{}

func (fakeCaptcha) Verify(_ context.Context, response, _ string) error {
	if response != "solved" {
		return signup.ErrCaptcha
	}
	return nil
}

const signupPassword = "a much longer passphrase 1984"

// startSignupNode runs a node with [signup] on (settings are added to the section) and the fake mailer and
// captcha.
func startSignupNode(t *testing.T, settings string) (*nodeFixture, *mailSink) {
	t.Helper()
	sink := &mailSink{}
	signupOverrides.mailer, signupOverrides.captcha = sink, fakeCaptcha{}
	if signupOverrides.lookupMX == nil {
		signupOverrides.lookupMX = func(context.Context, string) error { return nil }
	}
	t.Cleanup(func() {
		signupOverrides.mailer, signupOverrides.captcha, signupOverrides.lookupMX, signupOverrides.plans = nil, nil, nil, nil
	})
	h := startNodeWith(t, nodeSettings{extra: signupBillingOn(t) + `
[signup]
  enabled = true
  public_url = "https://ui.example"
  mail = "log"
  captcha = "turnstile"
  captcha_secret_file = "` + secretFile(t) + `"
` + settings})
	return h, sink
}

// signupPlans are the plans of the signup tests: a 14-day trial of team, capped at 25 devices without a card.
const signupPlans = nodePlans + `
[trial]
  plan = "team"
  days = 14
  max_clients = 25
  transfer = "25GiB"
`

func signupBillingOn(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plans.toml")
	require.NoError(t, os.WriteFile(path, []byte(signupPlans), 0o600))
	return meteringOn + fmt.Sprintf("[billing]\n  enabled = true\n  plans_file = %q\n", path)
}

func secretFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "captcha")
	require.NoError(t, os.WriteFile(p, []byte("secret\n"), 0600))
	return p
}

func signupBody(email, org string) map[string]string {
	return map[string]string{"email": email, "organization": org, "captcha": "solved"}
}

func (h *nodeFixture) loginPw(t *testing.T, user, password string) (int, string) {
	t.Helper()
	code, out := h.do(t, http.MethodPost, "/login", "", map[string]string{"username": user, "password": password})
	if code != http.StatusOK {
		return code, ""
	}
	return code, data(t, out)["token"].(string)
}

func TestSignupFullFlow(t *testing.T) {
	h, sink := startSignupNode(t, "")
	op := h.login(t, "op")
	assert.Equal(t, true, capabilities(t, h, op)["signup"])

	code, out := h.do(t, http.MethodGet, "/signup", "", nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "turnstile", data(t, out)["captcha"])
	assert.EqualValues(t, 14, data(t, out)["trial_days"])

	// refused before any email: bad captcha, bad email, control characters in the name, a password (chosen at verify)
	body := signupBody("Dana@Example.COM", "Dana's Widgets, Inc.")
	body["captcha"] = "robot"
	code, out = h.do(t, http.MethodPost, "/signup", "", body)
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("not-an-email", "x"))
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("dana@example.com", "Evil\r\nBcc: x@y.z"))
	assert.Equal(t, http.StatusBadRequest, code)
	withPassword := signupBody("dana@example.com", "x")
	withPassword["password"] = signupPassword
	code, _ = h.do(t, http.MethodPost, "/signup", "", withPassword)
	assert.Equal(t, http.StatusBadRequest, code, "unknown field")
	assert.Empty(t, sink.all())

	code, out = h.do(t, http.MethodPost, "/signup", "", signupBody("Dana@Example.COM", "Dana's Widgets, Inc."))
	require.Equal(t, http.StatusAccepted, code, out["_raw"])
	m := sink.last(t, "dana@example.com")
	assert.Contains(t, m.body, "https://ui.example/auth/signup/verify?token=")
	tok := m.token(t)

	// the token is stored hashed only
	var stored []string
	require.NoError(t, h.db.Owner.Select(&stored, "SELECT coalesce(token_hash, '') FROM signups"))
	require.Len(t, stored, 1)
	assert.NotContains(t, stored[0], tok)

	// a weak password is refused and the link still works
	code, out = h.do(t, http.MethodPost, "/signup/verify", "", map[string]string{"token": tok, "password": "short"})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	assert.Contains(t, out["_raw"], "ERR_CODE_INVALID_PASSWORD")
	code, out = h.do(t, http.MethodPost, "/signup/verify", "", map[string]string{"token": tok, "password": signupPassword})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	res := data(t, out)
	assert.Equal(t, "completed", res["status"])
	assert.Equal(t, false, res["checkout_required"])
	assert.Equal(t, "team", res["plan"].(map[string]any)["plan"])
	assert.Equal(t, "trial", res["plan"].(map[string]any)["billing_status"])
	org := res["organization"].(string)
	assert.Regexp(t, `^dana-s-widgets-inc-[a-z0-9]{6}$`, org)

	// single use
	code, out = h.do(t, http.MethodPost, "/signup/verify", "", map[string]string{"token": tok, "password": signupPassword})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	assert.Contains(t, out["_raw"], "ERR_CODE_SIGNUP_LINK_INVALID")
	assert.NotContains(t, out["_raw"], "ERR_CODE_INVALID_PASSWORD")

	// the new administrator logs in with the password they chose, in the new organization
	code, dana := h.loginPw(t, "dana@example.com", signupPassword)
	require.Equal(t, http.StatusOK, code)
	var keyCode int // they chose their password
	keyCode, out = h.do(t, http.MethodPost, "/me/ssh-keys", dana, map[string]any{"name": "plain", "generate": true})
	require.Equal(t, http.StatusCreated, keyCode, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/me", dana, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, []any{"Administrators"}, data(t, out)["groups"])
	assert.Equal(t, true, data(t, out)["email_verified"], "signing up proved the mailbox")
	code, out = h.do(t, http.MethodGet, "/operator/organizations/"+org, op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.EqualValues(t, 25, data(t, out)["device_limit"], "constrained until a card is on file")
	assert.Equal(t, "Dana's Widgets, Inc.", data(t, out)["name"])

	// the email is a user now: the same answer, a notice instead of a link
	code, out = h.do(t, http.MethodPost, "/signup", "", signupBody("dana@example.com", "Another"))
	require.Equal(t, http.StatusAccepted, code, out["_raw"])
	m = sink.last(t, "dana@example.com")
	assert.Equal(t, "You already have an account", m.subject)
	assert.NotContains(t, m.body, "token=")

	// operators list the signups
	code, out = h.do(t, http.MethodGet, "/operator/signups", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	list := out["data"].([]any)
	require.Len(t, list, 2)
	assert.Equal(t, "existing", list[0].(map[string]any)["status"])
	assert.Equal(t, "completed", list[1].(map[string]any)["status"])
	assert.Equal(t, org, list[1].(map[string]any)["organization_id"])
	assert.NotContains(t, out["_raw"], "password")
	code, _ = h.do(t, http.MethodGet, "/operator/signups", dana, nil)
	assert.Equal(t, http.StatusNotFound, code, "not for organization admins")

	var hash string
	require.NoError(t, h.db.Owner.Get(&hash, "SELECT password_hash FROM signups WHERE status = 'completed'"))
	assert.Empty(t, hash, "the password hash is cleared once used")

	var actions []string
	require.NoError(t, h.db.Owner.Select(&actions, `SELECT application || ' ' || action || ' ' || username || ' ' || remote_ip FROM auditlog
		WHERE tenant_id = '_system' ORDER BY id`))
	assert.Contains(t, actions, "signup request signup:dana@example.com 127.0.0.1")
	assert.Contains(t, actions, "operator.organization create signup:dana@example.com 127.0.0.1")
	assert.Contains(t, actions, "operator.organization.admin create signup:dana@example.com 127.0.0.1")
	assert.Contains(t, actions, "signup create signup:dana@example.com 127.0.0.1")
}

func TestSignupTokenExpiry(t *testing.T) {
	h, sink := startSignupNode(t, "")
	code, out := h.do(t, http.MethodPost, "/signup", "", signupBody("erin@example.com", "Erin"))
	require.Equal(t, http.StatusAccepted, code, out["_raw"])
	tok := sink.last(t, "erin@example.com").token(t)
	_, err := h.db.Owner.Exec("UPDATE signups SET expires_at = now() - interval '1 second'")
	require.NoError(t, err)
	code, out = h.do(t, http.MethodPost, "/signup/verify", "", map[string]string{"token": tok, "password": signupPassword})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/signup/verify", "", map[string]string{"token": "made-up", "password": signupPassword})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	code, _ = h.loginPw(t, "erin@example.com", signupPassword)
	assert.Equal(t, http.StatusUnauthorized, code)
}

func TestSignupRateLimitPerIP(t *testing.T) {
	h, _ := startSignupNode(t, "max_per_ip_per_day = 2\n")
	for i, want := range []int{http.StatusAccepted, http.StatusAccepted, http.StatusTooManyRequests} {
		code, out := h.do(t, http.MethodPost, "/signup", "", signupBody(fmt.Sprintf("u%d@d%d.example", i, i), "Org"))
		assert.Equal(t, want, code, "%d: %s", i, out["_raw"])
	}
}

func TestSignupRateLimitPerDomainAndEmail(t *testing.T) {
	h, _ := startSignupNode(t, "max_per_ip_per_day = -1\nmax_per_domain_per_day = 2\nmax_per_email_per_day = 1\n")
	code, _ := h.do(t, http.MethodPost, "/signup", "", signupBody("a@same.example", "Org"))
	assert.Equal(t, http.StatusAccepted, code)
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("A@same.example", "Org"))
	assert.Equal(t, http.StatusTooManyRequests, code, "per email, case-insensitive")
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("b@same.example", "Org"))
	assert.Equal(t, http.StatusAccepted, code, "a refused request counts for nothing")
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("c@same.example", "Org"))
	assert.Equal(t, http.StatusTooManyRequests, code, "per domain")
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("c@other.example", "Org"))
	assert.Equal(t, http.StatusAccepted, code)
}

// A link that certainly wasn't mailed leaves the daily limit of the address alone, but not the one of the IP.
func TestSignupUnsentEmailDoesNotCount(t *testing.T) {
	h, sink := startSignupNode(t, "max_per_ip_per_day = 4\n  max_per_email_per_day = 1\n")
	sink.mu.Lock()
	sink.unsent = 4 // two requests of two tries
	sink.mu.Unlock()
	for range 2 {
		code, out := h.do(t, http.MethodPost, "/signup", "", signupBody("ida@example.com", "Ida"))
		require.Equal(t, http.StatusServiceUnavailable, code, out["_raw"])
	}
	code, out := h.do(t, http.MethodPost, "/signup", "", signupBody("ida@example.com", "Ida"))
	require.Equal(t, http.StatusAccepted, code, out["_raw"])
	assert.Len(t, sink.all(), 1)
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("ida@example.com", "Ida"))
	assert.Equal(t, http.StatusTooManyRequests, code, "one email a day")
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("jon@example.com", "Jon"))
	require.Equal(t, http.StatusAccepted, code)
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("kay@example.com", "Kay"))
	assert.Equal(t, http.StatusTooManyRequests, code, "the unsent ones count for the IP")
}

func TestSignupBlockedDomains(t *testing.T) {
	list := filepath.Join(t.TempDir(), "blocked.txt")
	require.NoError(t, os.WriteFile(list, []byte("# disposable\nmailinator.com\n"), 0600))
	h, sink := startSignupNode(t, fmt.Sprintf("blocked_domains_file = %q\n", list))
	for _, e := range []string{"x@mailinator.com", "x@eu.mailinator.com", "x@MAILINATOR.com"} {
		code, out := h.do(t, http.MethodPost, "/signup", "", signupBody(e, "Org"))
		assert.Equal(t, http.StatusBadRequest, code, "%s: %s", e, out["_raw"])
	}
	assert.Empty(t, sink.all())
	code, _ := h.do(t, http.MethodPost, "/signup", "", signupBody("x@notmailinator.com", "Org"))
	assert.Equal(t, http.StatusAccepted, code)
}

func TestSignupMXCheck(t *testing.T) {
	signupOverrides.lookupMX = func(_ context.Context, domain string) error {
		if domain == "no-mx.example" {
			return errors.New("no mail server")
		}
		return nil
	}
	h, _ := startSignupNode(t, "check_mx = true\n")
	code, _ := h.do(t, http.MethodPost, "/signup", "", signupBody("x@has-mx.example", "Org"))
	assert.Equal(t, http.StatusAccepted, code)
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("x@no-mx.example", "Org"))
	assert.Equal(t, http.StatusBadRequest, code)
}

func TestSignupRequireApproval(t *testing.T) {
	h, sink := startSignupNode(t, "require_approval = true\n")
	op := h.login(t, "op")
	for _, e := range []string{"fay@example.com", "gus@example.com"} {
		code, out := h.do(t, http.MethodPost, "/signup", "", signupBody(e, "Org of "+e))
		require.Equal(t, http.StatusAccepted, code, out["_raw"])
		code, out = h.do(t, http.MethodPost, "/signup/verify", "", map[string]string{"token": sink.lastAbout(t, e, "Confirm").token(t), "password": signupPassword})
		require.Equal(t, http.StatusAccepted, code, out["_raw"])
		assert.Equal(t, "awaiting_approval", data(t, out)["status"])
	}
	code, _ := h.loginPw(t, "fay@example.com", signupPassword)
	assert.Equal(t, http.StatusUnauthorized, code, "nothing is created before the approval")

	code, out := h.do(t, http.MethodGet, "/operator/signups?status=awaiting_approval", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	ids := map[string]string{}
	for _, s := range out["data"].([]any) {
		m := s.(map[string]any)
		ids[m["email"].(string)] = m["id"].(string)
	}
	require.Len(t, ids, 2)

	code, out = h.do(t, http.MethodPost, "/operator/signups/"+ids["fay@example.com"]+"/approve", op, nil)
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	sink.lastAbout(t, "fay@example.com", "is ready")
	code, _ = h.loginPw(t, "fay@example.com", signupPassword)
	assert.Equal(t, http.StatusOK, code)
	code, _ = h.do(t, http.MethodPost, "/operator/signups/"+ids["fay@example.com"]+"/approve", op, nil)
	assert.Equal(t, http.StatusConflict, code, "approved already")

	code, out = h.do(t, http.MethodPost, "/operator/signups/"+ids["gus@example.com"]+"/deny", op, map[string]string{"reason": "spam"})
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	code, _ = h.loginPw(t, "gus@example.com", signupPassword)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = h.do(t, http.MethodPost, "/operator/signups/nope/approve", op, nil)
	assert.Equal(t, http.StatusNotFound, code)
}

// signUp creates an organization through the signup flow and returns its id and the admin's token.
func signUp(t *testing.T, h *nodeFixture, sink *mailSink, email string) (string, string) {
	t.Helper()
	code, out := h.do(t, http.MethodPost, "/signup", "", signupBody(email, "Org"))
	require.Equal(t, http.StatusAccepted, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/signup/verify", "", map[string]string{"token": sink.lastAbout(t, email, "Confirm").token(t), "password": signupPassword})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	org := data(t, out)["organization"].(string)
	code, tok := h.loginPw(t, email, signupPassword)
	require.Equal(t, http.StatusOK, code)
	return org, tok
}

func TestOrganizationExport(t *testing.T) {
	h, sink := startSignupNode(t, "")
	// a stored tunnel with a password in its options, and a non-administrator
	_, err := h.db.Owner.Exec(`INSERT INTO stored_tunnels (tenant_id, id, client_id, created_at, name, further_options)
		VALUES ('a', 'st1', 'web01', now(), 'rdp', '{"auth_user": "u", "auth_password": "hunter2"}')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO clients (tenant_id, id, client_auth_id, details) SELECT tenant_id, 'erp', client_auth_id, details
		FROM clients WHERE tenant_id = 'a' AND id = 'web01'`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO doors (tenant_id, id, name, entry_client_id, listen, sources, exit_client_id, target, created_at,
		created_by, updated_at, updated_by) VALUES ('a', 'd1', 'Warehouse to ERP', 'web01', '192.0.2.20:515', '["192.0.2.0/28"]', 'erp',
		'127.0.0.1:515', now(), 'alice', now(), 'alice')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO client_groups (tenant_id, id, description, params, allowed_user_groups) VALUES ('a', 'servers', '', '{}', '[]')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO device_profiles (tenant_id, id, name, position, settings, tunnels, created_at, created_by, updated_at, updated_by)
		VALUES ('a', 'p1', 'Servers', 1, '{"monitoring": {"interval_s": 300}}', '[{"name": "ERP"}]', now(), 'alice', now(), 'alice')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO device_profile_groups (tenant_id, profile_id, group_id) VALUES ('a', 'p1', 'servers')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO device_profile_clients (tenant_id, profile_id, client_id) VALUES ('a', 'p1', 'erp')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO device_settings (tenant_id, client_id, settings, updated_at, updated_by)
		VALUES ('a', 'web01', '{"monitoring": {"enabled": false}}', now(), 'alice')`)
	require.NoError(t, err)
	// a storage location with its (encrypted) key, a copy and a cloud drive: the key never leaves
	_, err = h.db.Owner.Exec(`INSERT INTO storage_locations (tenant_id, id, name, bucket, prefix, access, secret, key_email, created_at,
		created_by, updated_at, updated_by) VALUES ('a', 'l1', 'Archive', 'example-archive', 'procy/', 'key', 'ENCRYPTEDKEYMARK',
		'copier@example-project.iam.gserviceaccount.com', now(), 'alice', now(), 'alice')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO storage_copies (tenant_id, id, client_id, location_id, source_kind, source_path, direction,
		interval_s, skip, max_delete_pct, created_at, created_by, updated_at, updated_by) VALUES ('a', 'k1', 'web01', 'l1', 'folder',
		'/srv/exports', 'upload', 300, '["*.tmp"]', 25, now(), 'alice', now(), 'alice')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO storage_drives (tenant_id, id, client_id, location_id, mount, cache_max_mb, cache_min_free_mb,
		cache_age_h, save_after_s, fresh_s, created_at, created_by, updated_at, updated_by) VALUES ('a', 'v1', 'erp', 'l1', 'Z:',
		10240, 1024, 168, 5, 60, now(), 'alice', now(), 'alice')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO storage_locations (tenant_id, id, name, bucket, access, keyless, add_only, created_at,
		created_by, updated_at, updated_by) VALUES ('a', 'l2', 'Vault', 'example-vault', 'key', true, true, now(), 'alice', now(), 'alice')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO storage_backups (tenant_id, id, client_id, location_id, name, source_path, keep_latest,
		keep_weekly, created_at, created_by, updated_at, updated_by) VALUES ('a', 'b1', 'web01', 'l2', 'Nightly', '/srv/backups', 6, 0,
		now(), 'alice', now(), 'alice')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO direct_connections (tenant_id, setting) VALUES ('a', '{"keys": [], "origins": [], "procy_path": "direct"}')`)
	require.NoError(t, err)
	_, err = h.db.Owner.Exec(`INSERT INTO direct_devices (tenant_id, client_id, setting, updated_at, updated_by)
		VALUES ('a', 'web01', '{"tunnel": null, "forwarded": {"udp_port": 7651}}', now(), 'alice')`)
	require.NoError(t, err)
	require.NoError(t, AddUser(context.Background(), h.db.App, "a", "carl", testPassword, []string{"Viewers"}))
	carl := h.login(t, "carl")
	code, _ := h.do(t, http.MethodGet, "/organization/export", carl, nil)
	assert.Equal(t, http.StatusForbidden, code, "administrators only")
	code, _ = h.do(t, http.MethodPost, "/organization/deletion", carl, map[string]string{"confirm": "a"})
	assert.Equal(t, http.StatusForbidden, code, "administrators only")

	alice := h.login(t, "alice")
	code, out := h.do(t, http.MethodGet, "/organization/export", alice, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.NotContains(t, out["_raw"], "hunter2")
	assert.Contains(t, out["_raw"], "auth_user")
	e := data(t, out)
	assert.Equal(t, signup.ExportFormat, e["format"])
	assert.Equal(t, "a", e["organization"].(map[string]any)["id"])
	users := e["users"].([]any)
	require.Len(t, users, 2)
	assert.Equal(t, "alice", users[0].(map[string]any)["username"])
	clients := e["clients"].([]any)
	require.Len(t, clients, 2)
	assert.Equal(t, "web01", clients[1].(map[string]any)["id"])
	doors, _ := e["doors"].([]any)
	require.Len(t, doors, 1)
	assert.Equal(t, "Warehouse to ERP", doors[0].(map[string]any)["name"])
	assert.Equal(t, "relay", doors[0].(map[string]any)["path"])
	direct, _ := e["direct_connections"].([]any)
	require.Len(t, direct, 1)
	assert.Equal(t, "direct", direct[0].(map[string]any)["setting"].(map[string]any)["procy_path"])
	devices, _ := e["direct_devices"].([]any)
	require.Len(t, devices, 1)
	assert.Equal(t, "web01", devices[0].(map[string]any)["client_id"])
	assert.Equal(t, []any{"192.0.2.0/28"}, doors[0].(map[string]any)["sources"])
	profiles, _ := e["device_profiles"].([]any)
	require.Len(t, profiles, 1)
	profile := profiles[0].(map[string]any)
	assert.Equal(t, map[string]any{"monitoring": map[string]any{"interval_s": 300.0}}, profile["settings"])
	assert.Equal(t, []any{map[string]any{"name": "ERP"}}, profile["tunnels"])
	assert.Equal(t, []any{"servers"}, profile["client_group_ids"])
	assert.Equal(t, []any{"erp"}, profile["client_ids"])
	own, _ := e["device_settings"].([]any)
	require.Len(t, own, 1)
	assert.Equal(t, "web01", own[0].(map[string]any)["client_id"])
	locations, _ := e["storage_locations"].([]any)
	require.Len(t, locations, 2)
	assert.Equal(t, "copier@example-project.iam.gserviceaccount.com", locations[0].(map[string]any)["key_email"])
	assert.Equal(t, []any{"procy", true}, []any{locations[1].(map[string]any)["access"], locations[1].(map[string]any)["add_only"]})
	backups, _ := e["storage_backups"].([]any)
	require.Len(t, backups, 1)
	assert.Equal(t, []any{"Nightly", 6.0, []any{}}, []any{backups[0].(map[string]any)["name"], backups[0].(map[string]any)["keep_latest"],
		backups[0].(map[string]any)["skip"]})
	assert.NotContains(t, out["_raw"], "ENCRYPTEDKEYMARK", "never the key of a location")
	copies, _ := e["storage_copies"].([]any)
	require.Len(t, copies, 1)
	assert.Equal(t, []any{"*.tmp"}, copies[0].(map[string]any)["skip"])
	drives, _ := e["storage_drives"].([]any)
	require.Len(t, drives, 1)
	assert.Equal(t, "Z:", drives[0].(map[string]any)["mount"])
	assert.NotEmpty(t, e["library"], "the built-in entries")
	raw := strings.ToLower(out["_raw"].(string))
	assert.NotContains(t, raw, "password")
	assert.NotContains(t, raw, "totp")
	assert.NotContains(t, raw, "b-web", "only its own organization")

	_, owner := signUp(t, h, sink, "owner@example.com")
	code, out = h.do(t, http.MethodGet, "/organization/export", owner, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "owner@example.com", data(t, out)["users"].([]any)[0].(map[string]any)["username"])
	code, _ = h.do(t, http.MethodGet, "/organization/export", h.login(t, "op"), nil)
	assert.Equal(t, http.StatusForbidden, code, "not in the system organization")

	op := h.login(t, "op")
	code, out = h.do(t, http.MethodGet, "/operator/organizations/b/export", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Contains(t, out["_raw"], "b-web")
	code, _ = h.do(t, http.MethodGet, "/operator/organizations/_system/export", op, nil)
	assert.Equal(t, http.StatusNotFound, code)
}

func TestOrganizationDeletionHoldCancelAndExpedite(t *testing.T) {
	h, sink := startSignupNode(t, "")
	op := h.login(t, "op")
	org, admin := signUp(t, h, sink, "hal@example.com")

	code, out := h.do(t, http.MethodPost, "/organization/deletion", admin, map[string]string{"confirm": "wrong"})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/organization/deletion", admin, map[string]string{"confirm": org, "reason": "done with it"})
	require.Equal(t, http.StatusAccepted, code, out["_raw"])
	assert.Equal(t, "pending", data(t, out)["state"])
	assert.EqualValues(t, 1, data(t, out)["cancel_links_sent"])

	// suspended at once
	code, _ = h.do(t, http.MethodGet, "/me", admin, nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = h.do(t, http.MethodPost, "/operator/organizations/"+org+"/deletion", op, map[string]string{})
	assert.Equal(t, http.StatusConflict, code, "pending already")

	// the administrator cancels with the mailed link
	m := sink.last(t, "hal@example.com")
	assert.Contains(t, m.subject, "will be deleted")
	code, out = h.do(t, http.MethodPost, "/signup/cancel-deletion", "", map[string]string{"token": m.token(t)})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/signup/cancel-deletion", "", map[string]string{"token": m.token(t)})
	assert.Equal(t, http.StatusBadRequest, code, "used: %s", out["_raw"])
	code, admin = h.loginPw(t, "hal@example.com", signupPassword)
	require.Equal(t, http.StatusOK, code, "active again")

	// an operator starts it (the administrators get a notice without a link), cancels it, starts it again and
	// expedites it
	code, out = h.do(t, http.MethodPost, "/operator/organizations/"+org+"/deletion", op, map[string]string{"reason": "abuse"})
	require.Equal(t, http.StatusAccepted, code, out["_raw"])
	assert.EqualValues(t, 0, data(t, out)["cancel_links_sent"])
	m = sink.last(t, "hal@example.com")
	assert.Contains(t, m.body, "a platform operator")
	assert.NotContains(t, m.body, "token=")
	code, out = h.do(t, http.MethodDelete, "/operator/organizations/"+org+"/deletion", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, _ = h.do(t, http.MethodGet, "/me", admin, nil)
	assert.Equal(t, http.StatusOK, code)
	code, _ = h.do(t, http.MethodPost, "/operator/organizations/"+org+"/deletion", op, map[string]string{})
	require.Equal(t, http.StatusAccepted, code)
	code, out = h.do(t, http.MethodPost, "/operator/organizations/"+org+"/deletion/expedite", op, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	code, _ = h.do(t, http.MethodPost, "/operator/organizations/"+org+"/deletion/expedite", op, nil)
	assert.Equal(t, http.StatusNotFound, code, "nothing pending")

	code, _ = h.do(t, http.MethodGet, "/operator/organizations/"+org, op, nil)
	assert.Equal(t, http.StatusNotFound, code)
	var n int
	require.NoError(t, h.db.Owner.Get(&n, "SELECT count(*) FROM users WHERE tenant_id = $1", org))
	assert.Zero(t, n)
	require.NoError(t, h.db.Owner.Get(&n, "SELECT count(*) FROM library_entries WHERE tenant_id = $1", org))
	assert.Zero(t, n)
	require.NoError(t, h.db.Owner.Get(&n, "SELECT count(*) FROM deleted_tenant_ids WHERE id = $1", org))
	assert.Equal(t, 1, n)
	assertNoTenantRows(t, h, org)

	// the id is never given out again
	code, out = h.do(t, http.MethodPost, "/operator/organizations", op, map[string]any{"id": org})
	assert.Equal(t, http.StatusConflict, code, out["_raw"])

	code, out = h.do(t, http.MethodGet, "/operator/deletions", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	var states []string
	for _, d := range out["data"].([]any) {
		states = append(states, d.(map[string]any)["state"].(string))
	}
	assert.Equal(t, []string{"done", "canceled", "canceled"}, states)

	var actions []string
	require.NoError(t, h.db.Owner.Select(&actions, `SELECT action FROM auditlog WHERE tenant_id = '_system'
		AND application = 'organization.deletion' AND affected_id = $1 ORDER BY id`, org))
	assert.Equal(t, []string{"request", "cancel", "request", "cancel", "request", "expedite", "delete"}, actions)
}

// assertNoTenantRows checks that no table with a tenant_id column has rows of org left, except the change feed
// (pruned) and the billing records, which are kept, detached, for the accounting retention.
func assertNoTenantRows(t *testing.T, h *nodeFixture, org string) {
	t.Helper()
	var kept int
	require.NoError(t, h.db.Owner.Get(&kept, "SELECT count(*) FROM org_billing WHERE tenant_id = $1", org))
	assert.Equal(t, 1, kept, "the billing record stays")
	var tables []string
	require.NoError(t, h.db.Owner.Select(&tables, `SELECT table_name FROM information_schema.columns
		WHERE table_schema = 'public' AND column_name = 'tenant_id' AND table_name NOT IN ('changes', 'org_billing', 'billing_periods')`))
	for _, tbl := range tables {
		var n int
		require.NoError(t, h.db.Owner.Get(&n, fmt.Sprintf("SELECT count(*) FROM %q WHERE tenant_id = $1", tbl), org))
		assert.Zero(t, n, tbl)
	}
}

func signupStore(h *nodeFixture) pgsignup.Store { return pgsignup.Store{DB: h.db.App} }

// fakeShredder records the shredded tenants.
type fakeShredder struct{ shredded []tenant.ID }

func (f *fakeShredder) Shred(_ context.Context, tid tenant.ID) error {
	f.shredded = append(f.shredded, tid)
	return nil
}

// The upkeep deletes an organization once its hold ended, after shredding its vault key, and leaves one an operator
// reactivated meanwhile.
func TestOrganizationDeletionUpkeep(t *testing.T) {
	h, sink := startSignupNode(t, "")
	org1, _ := signUp(t, h, sink, "ida@example.com")
	org2, _ := signUp(t, h, sink, "jo@example.com")
	org3, _ := signUp(t, h, sink, "kim@example.com")
	op := h.login(t, "op")
	for _, o := range []string{org1, org2, org3} {
		code, out := h.do(t, http.MethodPost, "/operator/organizations/"+o+"/deletion", op, map[string]string{})
		require.Equal(t, http.StatusAccepted, code, out["_raw"])
	}
	// org1's hold ended, org2's too but an operator reactivated it, org3's is still running
	_, err := h.db.Owner.Exec("UPDATE org_deletions SET delete_after = now() - interval '1 minute' WHERE organization_id IN ($1, $2)", org1, org2)
	require.NoError(t, err)
	code, out := h.do(t, http.MethodPost, "/operator/organizations/"+org2+"/activate", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])

	shred := &fakeShredder{}
	cfg := loadConfig(t, nodeConf(t, h.db.AppURL, freeAddr(t), nodeSettings{extra: "[signup]\nenabled = true\npublic_url = \"https://ui.example\"\nmail = \"log\"\n"}))
	svc := signup.New(signup.Options{
		Config: cfg.Signup, Store: signupStore(h), Orgs: NewOperator(h.db.App, cfg), Accounts: accounts{db: h.db.App},
		Plans: signup.NoPlans{}, Mailer: sink, Shredder: shred,
	})
	// what is kept outside the database goes first; if it can't, the organization stays for the next upkeep
	var before []tenant.ID
	svc.SetBeforeDelete(func(_ context.Context, tid tenant.ID) error {
		before = append(before, tid)
		return errors.New("the bucket doesn't answer")
	})
	require.ErrorContains(t, svc.Upkeep(context.Background()), "the bucket doesn't answer")
	_, err = NewOperator(h.db.App, cfg).Get(context.Background(), org1)
	require.NoError(t, err, "not deleted yet")
	svc.SetBeforeDelete(func(_ context.Context, tid tenant.ID) error {
		before = append(before, tid)
		return nil
	})
	require.NoError(t, svc.Upkeep(context.Background()))
	assert.Equal(t, []tenant.ID{tenant.ID(org1), tenant.ID(org1)}, before)
	assert.Equal(t, []tenant.ID{tenant.ID(org1), tenant.ID(org1)}, shred.shredded, "shredding again does no harm")

	o := NewOperator(h.db.App, cfg)
	_, err = o.Get(context.Background(), org1)
	assert.True(t, errors.Is(err, operator.ErrNotFound), "%v", err)
	got, err := o.Get(context.Background(), org2)
	require.NoError(t, err)
	assert.Equal(t, operator.StatusActive, got.Status)
	got, err = o.Get(context.Background(), org3)
	require.NoError(t, err)
	assert.Equal(t, operator.StatusSuspended, got.Status)

	code, out = h.do(t, http.MethodGet, "/operator/deletions", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	byOrg := map[string]string{}
	for _, d := range out["data"].([]any) {
		m := d.(map[string]any)
		byOrg[m["organization_id"].(string)] = m["state"].(string)
	}
	assert.Equal(t, map[string]string{org1: "done", org2: "canceled", org3: "pending"}, byOrg)
}

func TestSignupFunctionOnlyForDueDeletions(t *testing.T) {
	h, sink := startSignupNode(t, "")
	org, _ := signUp(t, h, sink, "lee@example.com")
	_, err := h.db.App.Exec("SELECT rport_signup_delete_tenant($1)", org)
	assert.ErrorContains(t, err, "only by platform operators")
	op := h.login(t, "op")
	code, _ := h.do(t, http.MethodPost, "/operator/organizations/"+org+"/deletion", op, map[string]string{})
	require.Equal(t, http.StatusAccepted, code)
	err = signupStore(h).DeleteOrganization(context.Background(), org, "test", time.Now())
	assert.ErrorContains(t, err, "no deletion under way", "pending, not claimed")

	// once claimed, the organization can't be reactivated (its vault key may be gone)
	_, err = h.db.Owner.Exec("UPDATE org_deletions SET state = 'deleting' WHERE organization_id = $1", org)
	require.NoError(t, err)
	_, err = NewOperator(h.db.App, loadConfig(t, nodeConf(t, h.db.AppURL, freeAddr(t), nodeSettings{}))).SetStatus(context.Background(), ops, org, operator.StatusActive)
	assert.ErrorContains(t, err, "is being deleted")
	code, _ = h.do(t, http.MethodPost, "/signup/cancel-deletion", "", map[string]string{"token": "x"})
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = h.do(t, http.MethodDelete, "/operator/organizations/"+org+"/deletion", op, nil)
	assert.Equal(t, http.StatusNotFound, code, "no pending deletion to cancel")
}

func TestOrganizationExpediteReactivated(t *testing.T) {
	h, sink := startSignupNode(t, "")
	op := h.login(t, "op")
	org, _ := signUp(t, h, sink, "max@example.com")
	code, _ := h.do(t, http.MethodPost, "/operator/organizations/"+org+"/deletion", op, map[string]string{})
	require.Equal(t, http.StatusAccepted, code)
	code, _ = h.do(t, http.MethodPost, "/operator/organizations/"+org+"/activate", op, nil)
	require.Equal(t, http.StatusOK, code)
	code, out := h.do(t, http.MethodPost, "/operator/organizations/"+org+"/deletion/expedite", op, nil)
	assert.Equal(t, http.StatusConflict, code, out["_raw"])
	code, _ = h.do(t, http.MethodGet, "/operator/organizations/"+org, op, nil)
	assert.Equal(t, http.StatusOK, code, "kept")
}

func TestSignupConcurrentApprovals(t *testing.T) {
	h, sink := startSignupNode(t, "require_approval = true\n")
	op := h.login(t, "op")
	code, _ := h.do(t, http.MethodPost, "/signup", "", signupBody("ned@example.com", "Ned"))
	require.Equal(t, http.StatusAccepted, code)
	code, _ = h.do(t, http.MethodPost, "/signup/verify", "", map[string]string{"token": sink.last(t, "ned@example.com").token(t), "password": signupPassword})
	require.Equal(t, http.StatusAccepted, code)
	var id string
	require.NoError(t, h.db.Owner.Get(&id, "SELECT id FROM signups"))
	codes := make(chan int, 4)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _ := h.do(t, http.MethodPost, "/operator/signups/"+id+"/approve", op, nil)
			codes <- c
		}()
	}
	wg.Wait()
	close(codes)
	created := 0
	for c := range codes {
		if c == http.StatusCreated {
			created++
		} else {
			assert.Equal(t, http.StatusConflict, c)
		}
	}
	assert.Equal(t, 1, created)
	var n int
	require.NoError(t, h.db.Owner.Get(&n, "SELECT count(*) FROM deleted_tenant_ids"))
	assert.Zero(t, n, "no organization made and thrown away")
}

// An organization's administrator creates an account for someone else's address before its owner signs up: the
// owner, proving the mailbox, takes the account over: the administrator's password stops working, and the
// membership the administrator gave it becomes an invitation.
func TestSignupTakesOverUnprovenAccount(t *testing.T) {
	h, sink := startSignupNode(t, "")
	alice := h.login(t, "alice")
	code, out := h.do(t, http.MethodPost, "/organization/members", alice, map[string]any{"username": "ceo@corp.example", "groups": []string{"Administrators"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	generated := data(t, out)["password"].(string)
	// the administrator uses it: replaces the password and holds a session
	code, out = h.do(t, http.MethodPost, "/login", "", map[string]string{"username": "ceo@corp.example", "password": generated, "new_password": "the admin's choice 1234"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	adminsSession := data(t, out)["token"].(string)
	// and approves a CLI sign-in, to fetch its session later
	code, out = h.do(t, http.MethodPost, "/cli-login", "", nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	cli := data(t, out)
	code, out = h.do(t, http.MethodPost, "/cli-login/"+cli["user_code"].(string)+"/approve", adminsSession, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])

	code, out = h.do(t, http.MethodPost, "/signup", "", signupBody("ceo@corp.example", "Corp"))
	require.Equal(t, http.StatusAccepted, code, out["_raw"])
	m := sink.last(t, "ceo@corp.example")
	assert.Contains(t, m.body, "nobody has confirmed it")
	code, out = h.do(t, http.MethodPost, "/signup/verify", "", map[string]string{"token": m.token(t), "password": signupPassword})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	org := data(t, out)["organization"].(string)

	code, _ = h.do(t, http.MethodGet, "/me", adminsSession, nil)
	assert.Equal(t, http.StatusUnauthorized, code, "and so is the session")
	code, ceo := h.loginPw(t, "ceo@corp.example", signupPassword)
	require.Equal(t, http.StatusOK, code)
	var keyCode int // they chose their password
	keyCode, out = h.do(t, http.MethodPost, "/me/ssh-keys", ceo, map[string]any{"name": "plain", "generate": true})
	require.Equal(t, http.StatusCreated, keyCode, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/me", ceo, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, []any{"Administrators"}, data(t, out)["groups"])
	var tenants []string
	require.NoError(t, h.db.Owner.Select(&tenants, "SELECT tenant_id FROM user_logins WHERE username = 'ceo@corp.example'"))
	assert.Equal(t, []string{org}, tenants, "only its own organization")
	code, out = h.do(t, http.MethodGet, "/me/invitations", ceo, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Contains(t, out["_raw"], `"a"`, "a's membership is an invitation now")
	// which the owner may accept, without the administrator being signed in as them
	code, out = h.do(t, http.MethodPost, "/me/invitations/a", ceo, nil)
	require.Less(t, code, 300, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/cli-login/token", "", map[string]string{"device_code": cli["device_code"].(string)})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	assert.Contains(t, out["_raw"], "expired_token")
	// a's administrator can't touch it any more
	code, _ = h.do(t, http.MethodPut, "/users/ceo@corp.example", alice, map[string]any{"password": "another long password 99"})
	assert.NotEqual(t, http.StatusOK, code)
	code, _ = h.loginPw(t, "ceo@corp.example", "the admin's choice 1234")
	assert.Equal(t, http.StatusUnauthorized, code, "the administrator's password is gone")

	var n int
	require.NoError(t, h.db.Owner.Get(&n, "SELECT count(*) FROM accounts WHERE username = 'ceo@corp.example' AND email_verified_at IS NOT NULL AND two_fa_send_to = username AND totp_secret = ''"))
	assert.Equal(t, 1, n)
	require.NoError(t, h.db.Owner.Get(&n, "SELECT count(*) FROM auditlog WHERE tenant_id = '_system' AND action = 'take_over' AND affected_id = 'ceo@corp.example'"))
	assert.Equal(t, 1, n)
}

// A signed-in account confirms its email with the link and its session together; only a confirmed account can be
// invited into more organizations; a rename unconfirms it.
func TestSignupConfirmEmailAndInvitations(t *testing.T) {
	h, sink := startSignupNode(t, "")
	alice, bob := h.login(t, "alice"), h.login(t, "bob")
	code, out := h.do(t, http.MethodPost, "/organization/members", alice, map[string]any{"username": "pat@corp.example", "groups": []string{"Administrators"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/login", "", map[string]string{"username": "pat@corp.example", "password": data(t, out)["password"].(string),
		"new_password": signupPassword})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	pat := data(t, out)["token"].(string)
	code, out = h.do(t, http.MethodGet, "/me", pat, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, false, data(t, out)["email_verified"], "created by an administrator: unproven")

	// unproven: no invitation into b
	code, out = h.do(t, http.MethodPost, "/organization/members", bob, map[string]any{"username": "pat@corp.example"})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	assert.Contains(t, out["_raw"], "confirmed its email")

	code, out = h.do(t, http.MethodPost, "/me/email-confirmation", pat, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, true, data(t, out)["sent"])
	tok := sink.last(t, "pat@corp.example").token(t)
	code, _ = h.do(t, http.MethodPost, "/me/email-confirmation/confirm", "", map[string]string{"token": tok})
	assert.Equal(t, http.StatusUnauthorized, code, "the link alone is not enough")
	code, _ = h.do(t, http.MethodPost, "/me/email-confirmation/confirm", alice, map[string]string{"token": tok})
	assert.Equal(t, http.StatusBadRequest, code, "another account can't use it")
	code, out = h.do(t, http.MethodPost, "/me/email-confirmation/confirm", pat, map[string]string{"token": tok})
	require.Equal(t, http.StatusOK, code, "still usable by its account: %s", out["_raw"])
	assert.Equal(t, true, data(t, out)["verified"])
	code, out = h.do(t, http.MethodGet, "/me", pat, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, true, data(t, out)["email_verified"])
	code, _ = h.do(t, http.MethodPost, "/me/email-confirmation/confirm", pat, map[string]string{"token": tok})
	assert.Equal(t, http.StatusBadRequest, code, "single use")
	code, out = h.do(t, http.MethodPost, "/me/email-confirmation", pat, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, true, data(t, out)["verified"], "nothing more to do")

	// verified now: a signup with it gets the "already have an account" notice
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("pat@corp.example", "Pat's"))
	require.Equal(t, http.StatusAccepted, code)
	assert.Equal(t, "You already have an account", sink.last(t, "pat@corp.example").subject)

	// a rename names another mailbox: unconfirmed again, so invitations are refused and a signup takes it over
	code, out = h.do(t, http.MethodPut, "/users/pat@corp.example", alice, map[string]any{"username": "boss@corp.example"})
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/organization/members", bob, map[string]any{"username": "boss@corp.example"})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	code, _ = h.do(t, http.MethodPost, "/signup", "", signupBody("boss@corp.example", "Boss"))
	require.Equal(t, http.StatusAccepted, code)
	assert.Contains(t, sink.last(t, "boss@corp.example").body, "nobody has confirmed it")

	// logins that are not lower-case email addresses can't be confirmed
	code, _ = h.do(t, http.MethodPost, "/me/email-confirmation", alice, nil)
	assert.Equal(t, http.StatusBadRequest, code)
	code, out = h.do(t, http.MethodPost, "/organization/members", alice, map[string]any{"username": "Mixed@corp.example", "groups": []string{"Viewers"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/login", "", map[string]string{"username": "Mixed@corp.example", "password": data(t, out)["password"].(string),
		"new_password": signupPassword})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, _ = h.do(t, http.MethodPost, "/me/email-confirmation", data(t, out)["token"].(string), nil)
	assert.Equal(t, http.StatusBadRequest, code)
}

// Without [billing] a new organization gets no plan and no trial.
func TestSignupWithoutBilling(t *testing.T) {
	sink := &mailSink{}
	signupOverrides.mailer = sink
	t.Cleanup(func() { signupOverrides.mailer = nil })
	h := startNodeWith(t, nodeSettings{extra: "[signup]\n  enabled = true\n  public_url = \"https://ui.example\"\n  mail = \"log\"\n"})
	code, out := h.do(t, http.MethodGet, "/signup", "", nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.EqualValues(t, 0, data(t, out)["trial_days"])
	code, out = h.do(t, http.MethodPost, "/signup", "", map[string]string{"email": "zed@example.com", "organization": "Zed"})
	require.Equal(t, http.StatusAccepted, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/signup/verify", "", map[string]string{"token": sink.last(t, "zed@example.com").token(t), "password": signupPassword})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.Nil(t, data(t, out)["plan"])
	assert.Equal(t, false, data(t, out)["checkout_required"])
}

// With [signup] on, an administrator's invitation emails the login (an email address), never with its password.
func TestNodeInviteEmailsTheLogin(t *testing.T) {
	h, sink := startSignupNode(t, "")
	bob := h.login(t, "bob")
	code, out := h.do(t, http.MethodPost, "/organization/members", bob, map[string]any{"username": "dee@example.com", "groups": []string{"Administrators"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	data := out["data"].(map[string]any)
	assert.Equal(t, true, data["notified"])
	m := sink.last(t, "dee@example.com")
	assert.Equal(t, "You were added to b", m.subject)
	assert.Contains(t, m.body, "bob added you to the organization \"b\" as an administrator")
	assert.Contains(t, m.body, "https://ui.example/auth")
	assert.NotContains(t, m.body, data["password"].(string), "the password is never emailed")

	// a login that isn't an email address gets none
	n := len(sink.all())
	code, out = h.do(t, http.MethodPost, "/organization/members", bob, map[string]any{"username": "kiosk", "groups": []string{"Viewers"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.Equal(t, false, out["data"].(map[string]any)["notified"])
	assert.Len(t, sink.all(), n)
}

// A signup doesn't take over the unproven account of the last platform operator; another operator's it does, and the
// operators are told that the membership is an invitation now.
func TestSignupTakesOverNoLastOperator(t *testing.T) {
	h, sink := startSignupNode(t, "")
	for _, q := range []string{
		// boss is the only operator
		"DELETE FROM user_groups WHERE tenant_id = '_system' AND group_name = 'Administrators'",
		"INSERT INTO users (tenant_id, username) VALUES ('_system', 'boss@corp.example')",
		"INSERT INTO user_groups (tenant_id, username, group_name) VALUES ('_system', 'boss@corp.example', 'Administrators')",
	} {
		_, err := h.db.Owner.Exec(q)
		require.NoError(t, err)
	}
	signUp := func() (int, map[string]any) {
		code, out := h.do(t, http.MethodPost, "/signup", "", signupBody("boss@corp.example", "Corp"))
		require.Equal(t, http.StatusAccepted, code, out["_raw"])
		return h.do(t, http.MethodPost, "/signup/verify", "", map[string]string{"token": sink.last(t, "boss@corp.example").token(t), "password": signupPassword})
	}
	code, out := signUp()
	assert.Equal(t, http.StatusConflict, code, out["_raw"])
	var operators []string
	require.NoError(t, h.db.Owner.Select(&operators, "SELECT username FROM user_groups WHERE tenant_id = '_system' AND group_name = 'Administrators'"))
	assert.Equal(t, []string{"boss@corp.example"}, operators, "still the operator")

	for _, q := range []string{
		"INSERT INTO user_groups (tenant_id, username, group_name) VALUES ('_system', 'op', 'Administrators')",
		"DELETE FROM operator_access_notices",
	} {
		_, err := h.db.Owner.Exec(q)
		require.NoError(t, err)
	}
	code, out = signUp()
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	require.NoError(t, h.db.Owner.Select(&operators, "SELECT username FROM user_groups WHERE tenant_id = '_system' AND group_name = 'Administrators'"))
	assert.Equal(t, []string{"op"}, operators)
	var notice struct {
		Kind       string `db:"kind"`
		Actor      string `db:"actor"`
		Recipients string `db:"recipients"`
	}
	require.NoError(t, h.db.Owner.Get(&notice, `SELECT kind, actor, array_to_string(recipients, ',') AS recipients
		FROM operator_access_notices WHERE tenant_id = '_system'`))
	assert.Equal(t, "removed", notice.Kind)
	assert.Equal(t, "signup:take-over", notice.Actor)
	assert.Equal(t, "op,boss@corp.example", notice.Recipients)
}
