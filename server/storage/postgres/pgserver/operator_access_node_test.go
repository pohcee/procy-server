package pgserver

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	smtpmock "github.com/mocktools/go-smtp-mock/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

func startSMTP(t *testing.T) *smtpmock.Server {
	t.Helper()
	s := smtpmock.New(smtpmock.ConfigurationAttr{MultipleMessageReceiving: true})
	require.NoError(t, s.Start())
	t.Cleanup(func() { _ = s.Stop() })
	return s
}

func smtpSettings(s *smtpmock.Server) string {
	return fmt.Sprintf("[smtp]\n  server = \"127.0.0.1:%d\"\n  sender_email = \"procy@example.com\"\n", s.PortNumber())
}

// mails are the messages s received by their To header (the addresses, sorted, joined by ","), unfolded.
func mails(s *smtpmock.Server) map[string]string {
	out := map[string]string{}
	for _, m := range s.Messages() {
		if !m.Msg() {
			continue
		}
		text := strings.NewReplacer("=\r\n", "", "=3D", "=", "=22", `"`, "\r\n", "\n").Replace(m.MsgRequest())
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
		out[strings.Join(to, ",")] += text
	}
	return out
}

// addOrgAdmin adds login to org as its administrator through the operator API and signs it in, setting its password.
func addOrgAdmin(t *testing.T, h *nodeFixture, op, org, login string) string {
	t.Helper()
	code, out := h.do(t, http.MethodPost, "/operator/organizations/"+org+"/admins", op, map[string]any{"username": login})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	pw := data(t, out)["password"].(string)
	code, out = h.do(t, http.MethodPost, "/login", "", map[string]string{"username": login, "password": pw, "new_password": testPassword})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	return data(t, out)["token"].(string)
}

func orgAudit(t *testing.T, h *nodeFixture, org string) []auditRow {
	t.Helper()
	var rows []auditRow
	require.NoError(t, h.db.Owner.Select(&rows, `SELECT coalesce(username, '') AS username, coalesce(remote_ip, '') AS remote_ip, application,
		action, coalesce(affected_id, '') AS affected_id, coalesce(request, '') AS request FROM auditlog WHERE tenant_id = $1 AND application = $2 ORDER BY id`,
		org, operatoraccess.AuditApplication))
	return rows
}

func TestNodeOperatorJoinEmailsTheAdministrators(t *testing.T) {
	mail := startSMTP(t)
	h := startNodeWith(t, nodeSettings{extra: smtpSettings(mail)})
	op := h.login(t, "op")
	code, out := h.do(t, http.MethodPost, "/operator/organizations", op, map[string]any{"id": "acme", "name": "Acme Corp"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	admin := addOrgAdmin(t, h, op, "acme", "admin@example.com")
	addOrgAdmin(t, h, op, "acme", "admin2@example.com")

	code, out = h.do(t, http.MethodPost, "/operator/organizations/acme/admins", op, map[string]any{"username": "op", "reason": "ticket 4711"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	a := data(t, out)
	assert.Equal(t, true, a["joined"])
	notice, ok := a["access_notice"].(map[string]any)
	require.True(t, ok, out["_raw"])
	assert.Equal(t, "queued", notice["email"])
	assert.EqualValues(t, 2, notice["recipients"])

	var got map[string]string
	require.Eventually(t, func() bool { got = mails(mail); return len(got) == 1 }, 15*time.Second, 50*time.Millisecond)
	text := got["admin2@example.com,admin@example.com"]
	require.NotEmpty(t, text, got)
	assert.Contains(t, text, "Acme Corp")
	assert.Contains(t, text, "Who:     op")
	assert.Contains(t, text, "Role:    Administrators")
	assert.Contains(t, text, `Reason:  "ticket 4711"`)

	require.Eventually(t, func() bool { return len(orgAudit(t, h, "acme")) == 1 }, 5*time.Second, 50*time.Millisecond)
	e := orgAudit(t, h, "acme")[0]
	assert.Equal(t, "op", e.Username)
	assert.Equal(t, "join", e.Action)
	assert.JSONEq(t, `{"operator":"op","kind":"joined","groups":["Administrators"],"reason":"ticket 4711","invited_by":"operator:op",
		"email":"queued","recipients":2}`, e.Request)

	// the organization's member list marks the operator; another organization's doesn't know of it
	code, out = h.do(t, http.MethodGet, "/users", admin, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	marks := map[string]any{}
	for _, u := range out["data"].([]any) {
		m := u.(map[string]any)
		marks[m["username"].(string)] = m["operator"]
	}
	assert.Equal(t, map[string]any{"admin@example.com": nil, "admin2@example.com": nil, "op": true}, marks)
	code, out = h.do(t, http.MethodGet, "/users", h.login(t, "bob"), nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.NotContains(t, out["_raw"], `"operator"`)
}

// Notices made while no node runs (rportd org add-admin, or a node that stopped) are sent when a node starts, once
// even with several nodes, each to its own organization's administrators.
func TestNodeOperatorNoticesSurviveARestartAndAreSentOnce(t *testing.T) {
	mail := startSMTP(t)
	d := pgtest.New(t)
	seedTenants(t, d)
	ctx := context.Background()
	cfg := &chconfig.Config{API: chconfig.APIConfig{PasswordMinLength: 14}}
	o := NewOperator(d.App, cfg)
	by := operator.Actor{Username: "op"}
	for _, org := range []string{"acme", "beta"} {
		_, err := o.Create(ctx, by, operator.NewOrganization{ID: org})
		require.NoError(t, err)
		_, err = o.AddAdmin(ctx, by, org, operator.NewAdmin{Username: "admin@" + org + ".example.com"})
		require.NoError(t, err)
		a, err := o.AddAdmin(ctx, by, org, operator.NewAdmin{Username: "op"})
		require.NoError(t, err)
		require.True(t, a.Joined)
		assert.Equal(t, operatoraccess.EmailNoMail, a.AccessNotice.Email, "this process has no [smtp]: the nodes send it")
	}

	startNodeOn(t, d, nodeSettings{extra: smtpSettings(mail), nodeID: "node-1"})
	startNodeOn(t, d, nodeSettings{extra: smtpSettings(mail), nodeID: "node-2"})
	require.Eventually(t, func() bool { return len(mail.Messages()) >= 2 }, 15*time.Second, 50*time.Millisecond)
	time.Sleep(2 * time.Second)
	got := mails(mail)
	assert.Len(t, mail.Messages(), 2, "once each")
	assert.Contains(t, got["admin@acme.example.com"], `"acme"`)
	assert.Contains(t, got["admin@beta.example.com"], `"beta"`)
	var states []string
	require.NoError(t, d.Owner.Select(&states, "SELECT state FROM operator_access_notices ORDER BY tenant_id"))
	assert.Equal(t, []string{operatoraccess.StateDispatched, operatoraccess.StateDispatched}, states)
}
