package pgserver

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

func smtpSettings(s *smtpSink) string {
	return fmt.Sprintf("[smtp]\n  server = \"127.0.0.1:%d\"\n  sender_email = \"procy@example.com\"\n  reply_to = \"support@example.com\"\n", s.port())
}

// unfolded is a message's text with its quoted-printable lines and folded headers joined.
func unfolded(msg string) string {
	return strings.NewReplacer("=\r\n", "", "=3D", "=", "=22", `"`, "\r\n ", " ", "\r\n", "\n").Replace(msg)
}

// mails are the messages s received by their To header (the addresses, sorted, joined by ","), unfolded.
func mails(s *smtpSink) map[string]string {
	out := map[string]string{}
	for _, m := range s.messages() {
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
	require.Eventually(t, func() bool { got = mails(mail); return len(got) == 2 }, 15*time.Second, 50*time.Millisecond)
	// the first administrator of the new organization: nobody to tell; the second one: the first is told
	assert.Contains(t, got["admin@example.com"], "A platform operator added admin2@example.com as an administrator")
	text := got["admin2@example.com,admin@example.com"]
	require.NotEmpty(t, text, got)
	assert.Contains(t, text, "Acme Corp")
	assert.Contains(t, text, "Reply-To: <support@example.com>")
	assert.Contains(t, text, "Who:     op")
	assert.Contains(t, text, "Role:    Administrators")
	assert.Contains(t, text, `Reason:  "ticket 4711"`)

	require.Eventually(t, func() bool { return len(orgAudit(t, h, "acme")) == 3 }, 5*time.Second, 50*time.Millisecond)
	audit := orgAudit(t, h, "acme")
	for _, e := range audit[:2] {
		assert.Equal(t, "op", e.Username, "by the operator who added them")
		assert.Equal(t, "add", e.Action)
	}
	e := audit[2]
	assert.Equal(t, "op", e.Username)
	assert.Equal(t, "join", e.Action)
	assert.JSONEq(t, `{"operator":"op","kind":"joined","groups":["Administrators"],"reason":"ticket 4711","invited_by":"operator:op",
		"by":"op","email_to":["admin2@example.com","admin@example.com"]}`, e.Request)

	// the organization's member list marks the operator and whom the operator API added; another organization's
	// doesn't know of them
	code, out = h.do(t, http.MethodGet, "/users", admin, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	marks := map[string][2]any{}
	for _, u := range out["data"].([]any) {
		m := u.(map[string]any)
		marks[m["username"].(string)] = [2]any{m["operator"], m["added_by_operator"]}
	}
	assert.Equal(t, map[string][2]any{"admin@example.com": {nil, true}, "admin2@example.com": {nil, true}, "op": {true, true}}, marks)
	code, out = h.do(t, http.MethodGet, "/users", h.login(t, "bob"), nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.NotContains(t, out["_raw"], `"operator"`)
	assert.NotContains(t, out["_raw"], `"added_by_operator"`)
}

// H1: the operator API adding or inviting a login that is no operator is told as well: a new account, and an
// existing ordinary account, when invited and when it accepts.
func TestNodeOperatorAddingAnyLoginEmailsTheAdministrators(t *testing.T) {
	mail := startSMTP(t)
	h := startNodeWith(t, nodeSettings{extra: smtpSettings(mail)})
	op := h.login(t, "op")
	code, out := h.do(t, http.MethodPost, "/operator/organizations", op, map[string]any{"id": "acme", "name": "Acme Corp"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	addOrgAdmin(t, h, op, "acme", "admin@example.com")

	code, out = h.do(t, http.MethodPost, "/operator/organizations/acme/admins", op, map[string]any{"username": "helper@example.net", "reason": "setup"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	notice := data(t, out)["access_notice"].(map[string]any)
	assert.Equal(t, "queued", notice["email"])
	assert.EqualValues(t, 1, notice["recipients"])

	// bob, an ordinary account of organization b, invited: told now, and when bob accepts
	code, out = h.do(t, http.MethodPost, "/operator/organizations/acme/admins", op, map[string]any{"username": "bob"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	assert.Equal(t, true, data(t, out)["pending"])
	notice = data(t, out)["access_notice"].(map[string]any)
	assert.Equal(t, "queued", notice["email"])
	assert.EqualValues(t, 2, notice["recipients"])
	code, out = h.do(t, http.MethodPost, "/me/invitations/acme", h.login(t, "bob"), nil)
	require.Less(t, code, 300, out["_raw"])

	var got []string
	require.Eventually(t, func() bool {
		got = got[:0]
		for _, m := range mail.messages() {
			got = append(got, unfolded(m))
		}
		return len(got) == 3
	}, 15*time.Second, 50*time.Millisecond)
	all := strings.Join(got, "\n")
	for _, want := range []string{
		`A platform operator added helper@example.net as an administrator of "Acme Corp"`,
		`A platform operator invited "bob" to "Acme Corp"`,
		`A platform operator added "bob" as an administrator of "Acme Corp"`,
	} {
		assert.Contains(t, all, want)
	}
	require.Eventually(t, func() bool { return len(orgAudit(t, h, "acme")) == 4 }, 5*time.Second, 50*time.Millisecond)
	var actions []string
	for _, e := range orgAudit(t, h, "acme") {
		actions = append(actions, e.Action+" "+e.AffectedID+" by "+e.Username)
	}
	assert.Equal(t, []string{"add admin@example.com by op", "add helper@example.net by op", "invite bob by op", "add bob by bob"}, actions)
}

// H2: an operator's move of a device emails the source organization's administrators.
func TestNodeOperatorMoveEmailsTheSourceAdministrators(t *testing.T) {
	mail := startSMTP(t)
	d := pgtest.New(t)
	seedTenants(t, d)
	ctx := context.Background()
	require.NoError(t, AddTenant(ctx, d.Owner, "x", "Other Org"))
	require.NoError(t, AddUser(ctx, d.App, "a", "admin@a.example.com", testPassword, []string{"Administrators"}))
	require.NoError(t, AddUser(ctx, d.App, "x", "admin@x.example.com", testPassword, []string{"Administrators"}))
	addMovableClient(t, d, "a", "mv01", nil)
	h := startNodeOn(t, d, nodeSettings{extra: smtpSettings(mail)})
	op := h.login(t, "op")

	code, out := h.do(t, http.MethodPost, "/operator/organizations/a/clients/mv01/move", op,
		map[string]string{"organization": "x", "reason": "bad\nreason"})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/operator/organizations/a/clients/mv01/move", op,
		map[string]string{"organization": "x", "reason": "the customer asked"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	notice := data(t, out)["access_notice"].(map[string]any)
	assert.Equal(t, "queued", notice["email"])
	assert.EqualValues(t, 1, notice["recipients"], "alice's login is no email address")

	var got map[string]string
	require.Eventually(t, func() bool { got = mails(mail); return len(got) == 2 }, 15*time.Second, 50*time.Millisecond)
	// N1: the target's administrators learn of the device, not where it came from
	in := got["admin@x.example.com"]
	assert.Contains(t, in, `A platform operator moved the device "name-mv01" into "Other Org"`)
	assert.Contains(t, in, "from another organization")
	assert.NotContains(t, in, "(id a)")
	text := got["admin@a.example.com"]
	for _, want := range []string{
		`A platform operator moved the device "name-mv01" out of`,
		"Device:  name-mv01 (id mv01)",
		"(id x)",
		`Reason:  "the customer asked"`,
	} {
		assert.Contains(t, text, want)
	}
	var notices int
	require.NoError(t, d.Owner.Get(&notices, "SELECT count(*) FROM operator_access_notices WHERE kind = 'moved'"))
	assert.Equal(t, 1, notices)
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
	require.Eventually(t, func() bool { return len(mail.messages()) >= 2 }, 15*time.Second, 50*time.Millisecond)
	time.Sleep(2 * time.Second)
	got := mails(mail)
	assert.Len(t, mail.messages(), 2, "once each")
	assert.Contains(t, got["admin@acme.example.com"], `"acme"`)
	assert.Contains(t, got["admin@beta.example.com"], `"beta"`)
	var states []string
	require.NoError(t, d.Owner.Select(&states, "SELECT state FROM operator_access_notices WHERE kind = 'joined' ORDER BY tenant_id"))
	assert.Equal(t, []string{operatoraccess.StateDispatched, operatoraccess.StateDispatched}, states)
}

// An operator's download of an organization's export (its members, devices, tunnels, schedules and scripts) is told
// to the organization's administrators before the export is handed out.
func TestNodeOperatorExportEmailsTheAdministrators(t *testing.T) {
	mail := startSMTP(t)
	h, _ := startSignupNode(t, "\n"+smtpSettings(mail))
	require.NoError(t, AddUser(context.Background(), h.db.App, "b", "admin@b.example.com", testPassword, []string{"Administrators"}))
	op := h.login(t, "op")
	code, out := h.do(t, http.MethodGet, "/operator/organizations/b/export?reason=two%0Alines", op, nil)
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/operator/organizations/b/export?reason=support+case", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])

	var got map[string]string
	require.Eventually(t, func() bool { got = mails(mail); return len(got) == 1 }, 15*time.Second, 50*time.Millisecond)
	text := got["admin@b.example.com"]
	assert.Contains(t, text, "A platform operator downloaded the export of")
	assert.Contains(t, text, `Reason:  "support case"`)
	require.Eventually(t, func() bool { return len(orgAudit(t, h, "b")) == 1 }, 5*time.Second, 50*time.Millisecond)
	assert.Equal(t, "export", orgAudit(t, h, "b")[0].Action)

	// an administrator's export of their own organization tells nobody
	code, out = h.do(t, http.MethodGet, "/organization/export", h.loginTo(t, "admin@b.example.com", "b"), nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	var n int
	require.NoError(t, h.db.Owner.Get(&n, "SELECT count(*) FROM operator_access_notices WHERE kind = 'exported'"))
	assert.Equal(t, 1, n)

	// no notice, no export, and no audit entry of one in the system tenant
	exports := func() (n int) {
		require.NoError(t, h.db.Owner.Get(&n, "SELECT count(*) FROM auditlog WHERE tenant_id = '_system' AND application = 'organization.export'"))
		return n
	}
	before := exports()
	require.Positive(t, before)
	var app string
	require.NoError(t, h.db.App.Get(&app, "SELECT current_user"))
	_, err := h.db.Owner.Exec(`REVOKE EXECUTE ON FUNCTION rport_operator_access_exported(text, text, text) FROM "` + app + `"`)
	require.NoError(t, err)
	code, out = h.do(t, http.MethodGet, "/operator/organizations/b/export", op, nil)
	assert.Equal(t, http.StatusInternalServerError, code, out["_raw"])
	assert.NotContains(t, out["_raw"], "admin@b.example.com")
	assert.Equal(t, before, exports(), "a refused export isn't audited as one")
}

// N2: rportd org remove-admin tells the administrator it removes and the remaining ones; once nobody is left, the
// next operator change is told to the administrators an operator removed.
func TestNodeOperatorRemovingAnAdministratorEmailsThem(t *testing.T) {
	mail := startSMTP(t)
	d := pgtest.New(t)
	seedTenants(t, d)
	ctx := context.Background()
	require.NoError(t, AddUser(ctx, d.App, "a", "one@a.example.com", testPassword, []string{"Administrators"}))
	require.NoError(t, AddUser(ctx, d.App, "a", "two@a.example.com", testPassword, []string{"Administrators"}))
	o := NewOperator(d.App, &chconfig.Config{API: chconfig.APIConfig{PasswordMinLength: 14}})
	by := operator.Actor{Username: "op"}
	require.NoError(t, o.RemoveAdmin(ctx, by, "a", "one@a.example.com", false))
	require.NoError(t, o.RemoveAdmin(ctx, by, "a", "two@a.example.com", false))
	require.NoError(t, o.RemoveAdmin(ctx, by, "a", "alice", true))
	_, err := o.AddAdmin(ctx, by, "a", operator.NewAdmin{Username: "new@elsewhere.example.net"})
	require.NoError(t, err)

	startNodeOn(t, d, nodeSettings{extra: smtpSettings(mail)})
	require.Eventually(t, func() bool { return len(mail.messages()) >= 4 }, 15*time.Second, 50*time.Millisecond)
	time.Sleep(time.Second)
	got := mails(mail)
	require.Len(t, got, 1, "every email went to the same two: %v", got)
	text := got["one@a.example.com,two@a.example.com"]
	for _, want := range []string{
		"removed one@a.example.com", // to the removed one and the remaining one
		"removed two@a.example.com", // alice is left, but has no address: the one an operator removed is told too
		`removed "alice"`,
		"added new@elsewhere.example.net", // nobody left to tell: the administrators an operator removed
	} {
		assert.Contains(t, text, want)
	}
	assert.Len(t, mail.messages(), 4)
}

// P4: an operator who joined an organization and changes its members on the website (a session switched into it, or
// an API token of it) is told like the operator API: taking Administrators away, removing an administrator and adding
// one. Once no administrator with an email address is left, the ones the operator demoted or removed are told.
func TestNodeOperatorChangingMembersOnTheWebsiteEmailsTheAdministrators(t *testing.T) {
	mail := startSMTP(t)
	h := startNodeWith(t, nodeSettings{extra: smtpSettings(mail)})
	op := h.login(t, "op")
	code, out := h.do(t, http.MethodPost, "/operator/organizations", op, map[string]any{"id": "acme", "name": "Acme Corp"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	addOrgAdmin(t, h, op, "acme", "admin@example.com")
	addOrgAdmin(t, h, op, "acme", "admin2@example.com")
	code, out = h.do(t, http.MethodPost, "/operator/organizations/acme/admins", op, map[string]any{"username": "op"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	require.Eventually(t, func() bool { return len(mail.messages()) == 2 }, 15*time.Second, 50*time.Millisecond)

	code, out = h.do(t, http.MethodPost, "/me/organization", op, map[string]string{"organization": "acme"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	inAcme := data(t, out)["token"].(string)
	code, out = h.do(t, http.MethodPost, "/me/tokens", inAcme, map[string]string{"scope": "read+write", "name": "ops"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	apiToken := data(t, out)["token"].(string)

	// takes Administrators away from admin2, removes admin with the API token, adds helper
	code, out = h.do(t, http.MethodPut, "/users/admin2@example.com", inAcme, map[string]any{"groups": []string{"Viewers"}})
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	code, out = h.basic(t, http.MethodDelete, "/users/admin@example.com", "op", apiToken)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/users", inAcme, map[string]any{"username": "helper@example.net", "groups": []string{"Administrators"},
		"password": "a long enough password 1"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])

	require.Eventually(t, func() bool { return len(mail.messages()) == 5 }, 15*time.Second, 50*time.Millisecond)
	text := mails(mail)["admin2@example.com,admin@example.com"]
	for _, want := range []string{
		`no longer in: Administrators`,               // the demotion, to admin and to admin2
		`removed admin@example.com (Administrators)`, // admin2 is no administrator now: told as demoted by an operator
		`added helper@example.net`,                   // nobody with an address left: the demoted and the removed
	} {
		assert.Contains(t, text, want)
	}
	require.Eventually(t, func() bool { return len(orgAudit(t, h, "acme")) >= 6 }, 5*time.Second, 50*time.Millisecond)
	var actions []string
	for _, e := range orgAudit(t, h, "acme")[3:] {
		assert.Equal(t, "op", e.Username)
		actions = append(actions, e.Action)
	}
	assert.Equal(t, []string{"update", "remove", "add"}, actions)
}
