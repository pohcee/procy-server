package pgserver

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/oidc/oidcfake"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// mailTo is the recipients of a message (sorted, joined by ",") and its text, unfolded.
func mailTo(m string) (string, string) {
	text := unfolded(m)
	var to []string
	for _, line := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(line, "To: "); ok {
			for _, a := range strings.Split(rest, ",") {
				to = append(to, strings.Trim(strings.TrimSpace(a), "<>"))
			}
			break
		}
	}
	sort.Strings(to)
	return strings.Join(to, ","), text
}

// nextMail waits for the n-th message s receives (counting from 1) and returns its recipients and text; no further
// message may follow it within a moment.
func nextMail(t *testing.T, s *smtpSink, n int) (string, string) {
	t.Helper()
	require.Eventually(t, func() bool { return len(s.messages()) >= n }, 15*time.Second, 50*time.Millisecond)
	time.Sleep(300 * time.Millisecond)
	msgs := s.messages()
	require.Len(t, msgs, n, "one email for the change")
	return mailTo(msgs[n-1])
}

// operatorInAcme makes "acme" with the administrators admin@example.com and admin2@example.com, lets the operator op
// join it, and returns the operator's session switched into it and the first administrator's session.
func operatorInAcme(t *testing.T, h *nodeFixture, mail *smtpSink, op string) (inAcme, admin string) {
	t.Helper()
	code, out := h.do(t, http.MethodPost, "/operator/organizations", op, map[string]any{"id": "acme", "name": "Acme Corp"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	admin = addOrgAdmin(t, h, op, "acme", "admin@example.com")
	addOrgAdmin(t, h, op, "acme", "admin2@example.com")
	code, out = h.do(t, http.MethodPost, "/operator/organizations/acme/admins", op, map[string]any{"username": opLogin(t, h, op)})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	require.Eventually(t, func() bool {
		n := 0
		for _, m := range mail.messages() {
			if strings.Contains(unfolded(m), `"Acme Corp"`) {
				n++
			}
		}
		return n == 2
	}, 15*time.Second, 50*time.Millisecond)
	code, out = h.do(t, http.MethodPost, "/me/organization", op, map[string]string{"organization": "acme"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	return data(t, out)["token"].(string), admin
}

func opLogin(t *testing.T, h *nodeFixture, token string) string {
	t.Helper()
	code, out := h.do(t, http.MethodGet, "/me", token, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	return data(t, out)["username"].(string)
}

// M2: an operator acting in an organization through the website who changes how a member signs in tells the member
// and the administrators, without the secret; an ordinary administrator's change, and the operator's own, tell
// nobody. L1: the notices of one change are one email.
func TestNodeOperatorChangingASignInEmailsTheMemberAndTheAdministrators(t *testing.T) {
	mail := startSMTP(t)
	h := startNodeWith(t, nodeSettings{extra: smtpSettings(mail)})
	inAcme, admin := operatorInAcme(t, h, mail, h.login(t, "op"))
	sent := 2

	// the administrator adds a member with an SSH key, a service account and a group of five: nobody is told
	const devPassword = "devs long enough password 1"
	code, out := h.do(t, http.MethodPost, "/users", admin, map[string]any{"username": "dev@example.com", "password": testPassword,
		"groups": []string{"Viewers"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	dev := h.loginTo(t, "dev@example.com", "acme")
	code, out = h.do(t, http.MethodPost, "/me/ssh-keys", dev, map[string]any{"name": "laptop", "generate": true, "passphrase": "long enough"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	keyID := strconv.Itoa(int(data(t, out)["id"].(float64)))
	code, out = h.do(t, http.MethodPost, "/users", admin, map[string]any{"username": "ci-bot", "sign_in": "service"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	for i := range 5 {
		code, out = h.do(t, http.MethodPost, "/users", admin, map[string]any{"username": "team" + strconv.Itoa(i) + "@example.net",
			"password": devPassword, "groups": []string{"Team"}})
		require.Equal(t, http.StatusCreated, code, out["_raw"])
	}
	code, out = h.do(t, http.MethodPut, "/users/dev@example.com", admin, map[string]any{"password": "an administrators new password 2"})
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/me/tokens", inAcme, map[string]string{"scope": "read+write", "name": "own"})
	require.Equal(t, http.StatusOK, code, "the operator's own token: %s", out["_raw"])
	ownToken := data(t, out)["token"].(string)
	time.Sleep(time.Second)
	require.Len(t, mail.messages(), sent, "ordinary changes and the operator's own token tell nobody")

	// a new password
	const opPassword = "the operators password for dev 3"
	code, out = h.do(t, http.MethodPut, "/users/dev@example.com", inAcme, map[string]any{"password": opPassword})
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	sent++
	to, text := nextMail(t, mail, sent)
	assert.Equal(t, "admin2@example.com,admin@example.com,dev@example.com", to, "the member and the administrators")
	assert.Contains(t, text, "changed how dev@example.com")
	assert.Contains(t, text, "password")
	assert.NotContains(t, text, opPassword)
	assert.NotContains(t, text, "$2")

	// the SSH key, with the operator's API token
	code, out = h.basic(t, http.MethodDelete, "/users/dev@example.com/ssh-keys/"+keyID, "op", ownToken)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	sent++
	to, text = nextMail(t, mail, sent)
	assert.Equal(t, "admin2@example.com,admin@example.com,dev@example.com", to)
	assert.Contains(t, text, "SSH key")

	// a service account's token
	code, out = h.do(t, http.MethodPost, "/users/ci-bot/tokens", inAcme, map[string]string{"name": "deploy", "scope": "read+write"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	token := data(t, out)["token"].(string)
	prefix := data(t, out)["prefix"].(string)
	sent++
	to, text = nextMail(t, mail, sent)
	assert.Equal(t, "admin2@example.com,admin@example.com", to, "ci-bot has no address")
	assert.Contains(t, text, "API token")
	assert.NotContains(t, text, token)
	assert.NotContains(t, text, strings.SplitN(token, "_", 2)[1])
	code, out = h.do(t, http.MethodDelete, "/users/ci-bot/tokens/"+prefix, inAcme, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	sent++
	_, text = nextMail(t, mail, sent)
	assert.Contains(t, text, "API token")

	// L1: deleting a group of five members is one email
	code, out = h.do(t, http.MethodDelete, "/user-groups/Team", inAcme, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	sent++
	to, text = nextMail(t, mail, sent)
	assert.Equal(t, "admin2@example.com,admin@example.com", to)
	for i := range 5 {
		assert.Contains(t, text, "team"+strconv.Itoa(i)+"@example.net")
	}

	// L2: changing a group goes through the check too, and an ordinary administrator's change is untold
	code, out = h.do(t, http.MethodPut, "/user-groups/Viewers", inAcme, map[string]any{"permissions": map[string]bool{"commands": true}})
	require.Equal(t, http.StatusOK, code, out["_raw"])

	// the audit log has an entry per change, none with the secret
	require.Eventually(t, func() bool { return len(orgAudit(t, h, "acme")) >= 3+4+5 }, 5*time.Second, 50*time.Millisecond)
	var account int
	for _, e := range orgAudit(t, h, "acme") {
		assert.NotContains(t, e.Request, opPassword)
		assert.NotContains(t, e.Request, token)
		if strings.Contains(e.Request, `"kind":"account"`) {
			account++
			assert.Equal(t, "op", e.Username)
		}
	}
	assert.Equal(t, 4, account)
	time.Sleep(500 * time.Millisecond)
	assert.Len(t, mail.messages(), sent)
}

// M1: an operator renaming an administrator tells the old address, the new one and the other administrators, and
// the original addresses keep getting the notices for 30 days: renamed twice, then demoted or removed, several of
// them one after another.
func TestNodeOperatorRenamingAnAdministratorKeepsTellingTheOldAddress(t *testing.T) {
	mail := startSMTP(t)
	h := startNodeWith(t, nodeSettings{extra: smtpSettings(mail)})
	inAcme, _ := operatorInAcme(t, h, mail, h.login(t, "op"))
	sent := 2
	rename := func(from, to string) {
		t.Helper()
		code, out := h.do(t, http.MethodPut, "/users/"+from, inAcme, map[string]any{"username": to})
		require.Equal(t, http.StatusNoContent, code, out["_raw"])
		sent++
	}

	rename("admin@example.com", "new1@example.net")
	to, text := nextMail(t, mail, sent)
	assert.Equal(t, "admin2@example.com,admin@example.com,new1@example.net", to)
	assert.Contains(t, text, "admin@example.com")
	assert.Contains(t, text, "new1@example.net")
	assert.Contains(t, text, "login")

	rename("admin2@example.com", "new2@example.net")
	to, _ = nextMail(t, mail, sent)
	assert.Equal(t, "admin2@example.com,admin@example.com,new1@example.net,new2@example.net", to)

	rename("new1@example.net", "new1b@example.net")
	to, _ = nextMail(t, mail, sent)
	assert.Equal(t, "admin2@example.com,admin@example.com,new1b@example.net,new2@example.net", to, "the original address, not the one in between")

	// demoted, then removed: the original addresses are still told
	code, out := h.do(t, http.MethodPut, "/users/new2@example.net", inAcme, map[string]any{"groups": []string{"Viewers"}})
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	sent++
	to, text = nextMail(t, mail, sent)
	assert.Contains(t, text, "no longer in: Administrators")
	for _, want := range []string{"admin@example.com", "admin2@example.com", "new2@example.net", "new1b@example.net"} {
		assert.Contains(t, strings.Split(to, ","), want)
	}
	assert.NotContains(t, strings.Split(to, ","), "new1@example.net")
	code, out = h.do(t, http.MethodDelete, "/users/new1b@example.net", inAcme, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	sent++
	to, _ = nextMail(t, mail, sent)
	for _, want := range []string{"admin@example.com", "admin2@example.com", "new1b@example.net"} {
		assert.Contains(t, strings.Split(to, ","), want)
	}

	// and so is what follows
	code, out = h.do(t, http.MethodPost, "/users", inAcme, map[string]any{"username": "helper@example.org", "groups": []string{"Administrators"},
		"password": "a long enough password 1"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	sent++
	to, text = nextMail(t, mail, sent)
	assert.Contains(t, text, "added helper@example.org")
	for _, want := range []string{"admin@example.com", "admin2@example.com"} {
		assert.Contains(t, strings.Split(to, ","), want)
	}
}

// M2: unlinking a member's sign-in identity is told to the member and the administrators.
func TestNodeOperatorUnlinkingAnIdentityEmailsTheMember(t *testing.T) {
	mail := startSMTP(t)
	h, fake, d := startOIDCNodeWith(t, smtpSettings(mail))
	require.NoError(t, AddUser(t.Context(), d.App, operator.SystemTenant, "root@example.com", testPassword, nil))
	root := h.oidcLogin(t, fake, "google-root", "root@example.com")
	inAcme, admin := operatorInAcme(t, h, mail, root)

	code, out := h.do(t, http.MethodPost, "/users", admin, map[string]any{"username": "pat@example.com", "sign_in": "oidc", "groups": []string{"Viewers"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	h.oidcLogin(t, fake, "google-pat", "pat@example.com")
	time.Sleep(time.Second)
	sent := len(mail.messages()) // and the sign-in emails

	code, out = h.do(t, http.MethodDelete, "/users/pat@example.com/oidc-identity", inAcme, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	sent++
	to, text := nextMail(t, mail, sent)
	assert.Equal(t, "admin2@example.com,admin@example.com,pat@example.com", to)
	assert.Contains(t, text, "linked sign-in")
	assert.NotContains(t, text, "google-pat")
}

// startOIDCNodeWith is startOIDCNode with extra settings.
func startOIDCNodeWith(t *testing.T, extra string) (*nodeFixture, *oidcfake.Server, *pgtest.DB) {
	t.Helper()
	fake := oidcfake.New(t, "procy-client", "procy-secret")
	d := pgtest.New(t)
	seedTenants(t, d)
	h := startNodeOn(t, d, nodeSettings{extra: oidcOn(t, fake) + extra})
	return h, fake, d
}

// The reviewer's sequence: both administrators demoted, then administrators the operator added: the demoted keep
// hearing of what follows, also the second addition and after the demoted one is renamed.
func TestNodeOperatorDemotingAllAdministratorsKeepsTellingThem(t *testing.T) {
	mail := startSMTP(t)
	h := startNodeWith(t, nodeSettings{extra: smtpSettings(mail)})
	inAcme, _ := operatorInAcme(t, h, mail, h.login(t, "op"))
	sent := 2
	step := func(method, path string, body map[string]any, want int) []string {
		t.Helper()
		code, out := h.do(t, method, path, inAcme, body)
		require.Equal(t, want, code, out["_raw"])
		sent++
		to, _ := nextMail(t, mail, sent)
		return strings.Split(to, ",")
	}
	viewers := map[string]any{"groups": []string{"Viewers"}}
	admin := func(login string) map[string]any {
		return map[string]any{"username": login, "groups": []string{"Administrators"}, "password": "a long enough password 1"}
	}

	assert.Equal(t, []string{"admin2@example.com", "admin@example.com"}, step(http.MethodPut, "/users/admin@example.com", viewers, http.StatusNoContent))
	assert.Contains(t, step(http.MethodPut, "/users/admin2@example.com", viewers, http.StatusNoContent), "admin2@example.com")
	assert.Equal(t, []string{"admin2@example.com", "admin@example.com"}, step(http.MethodPost, "/users", admin("alias@evil.example"), http.StatusCreated))
	assert.Equal(t, []string{"admin2@example.com", "admin@example.com", "alias@evil.example"},
		step(http.MethodPost, "/users", admin("alias2@evil.example"), http.StatusCreated))
	assert.Contains(t, step(http.MethodPut, "/users/admin@example.com", map[string]any{"username": "admin@evil.example"}, http.StatusNoContent),
		"admin@example.com")
	got := step(http.MethodPost, "/users", admin("alias3@evil.example"), http.StatusCreated)
	assert.Subset(t, got, []string{"admin@example.com", "admin2@example.com"})
	assert.NotContains(t, got, "admin@evil.example")
}
