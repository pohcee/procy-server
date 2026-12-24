package operatoraccess

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/tenant"
)

func operatorsNotice(kind, login, actor string) Notice {
	return Notice{Organization: SystemOrganization, OrganizationName: "Platform operators", Operator: login, Kind: kind,
		Groups: []string{"Administrators"}, Actor: actor, CreatedAt: joinedAt}
}

func TestOperatorsMailWords(t *testing.T) {
	added := operatorsNotice(KindAdded, "new@example.com", "lead@example.com")
	added.Reason = "on call"
	accepted := operatorsNotice(KindAdded, "new@example.com", "new@example.com")
	accepted.InvitedBy = "operator:lead@example.com"
	given := operatorsNotice(KindAdded, "new@example.com", "lead@example.com")
	given.Changes = []string{ChangeAdministrators}
	taken := operatorsNotice(KindRemoved, "old@example.com", "lead@example.com")
	taken.Changes = []string{ChangeAdministrators}
	renamed := operatorsNotice(KindAccount, "new@example.com", "lead@example.com")
	renamed.Changes, renamed.OldLogin = []string{ChangeLogin}, "old@example.com"
	acceptedAgain := operatorsNotice(KindAdded, "old@example.com", "old@example.com")
	acceptedAgain.InvitedBy = TakeOverActor
	for _, tc := range []struct {
		name    string
		n       Notice
		subject string
		want    []string
		not     []string
	}{{
		name:    "added on the website",
		n:       added,
		subject: "new@example.com is now a platform operator",
		want: []string{"lead@example.com added new@example.com as a platform operator of this service.",
			"Who:     new@example.com", "By:      lead@example.com", "When:    2026-12-23 14:05 UTC", `Reason:  "on call"`,
			"they manage every organization on this server",
			"To undo it, remove them on the Operators page:\nhttps://ui.example.com/users",
			`choose "Platform operators" first`, "ask lead@example.com about it", "operators can't turn it off"},
		not: []string{"or were until this change"},
	}, {
		name:    "added on the command line",
		n:       operatorsNotice(KindAdded, "new@example.com", "cli:root"),
		subject: "new@example.com is now a platform operator",
		want: []string{"Hello,\n\nThe server's command line", `command line (system user "root") added new@example.com`,
			`By:      the server's command line (system user "root")`},
		not: []string{"ask "},
	}, {
		name:    "added by an older server",
		n:       operatorsNotice(KindAdded, "new@example.com", ""),
		subject: "new@example.com is now a platform operator",
		want:    []string{"Hello,\n\nSomeone the server", "(an older server version, or a change in the database itself) added new@example.com"},
	}, {
		name:    "an invitation accepted",
		n:       accepted,
		subject: "new@example.com is now a platform operator",
		want: []string{"new@example.com accepted the invitation of lead@example.com to become a platform operator",
			"By:      themselves, accepting the invitation"},
		not: []string{"ask "},
	}, {
		name:    "a member given Administrators",
		n:       given,
		subject: "new@example.com is now a platform operator",
		want:    []string{"lead@example.com gave new@example.com, a member of the platform operators' organization, the Administrators group"},
	}, {
		name:    "invited",
		n:       operatorsNotice(KindInvited, "new@example.com", "lead@example.com"),
		subject: "new@example.com was invited to become a platform operator",
		want: []string{"lead@example.com invited new@example.com to become a platform operator", "They become one when they accept.",
			"To undo it, revoke the invitation on the Operators page:"},
	}, {
		name:    "removed",
		n:       operatorsNotice(KindRemoved, "old@example.com", "lead@example.com"),
		subject: "old@example.com is no longer a platform operator",
		want: []string{"lead@example.com removed old@example.com as a platform operator", "their sessions and API tokens there end",
			"To undo it, add them again with Add operator on the Operators page:", "or were until this change"},
	}, {
		name:    "Administrators taken",
		n:       taken,
		subject: "old@example.com is no longer a platform operator",
		want:    []string{"lead@example.com took the Administrators group from old@example.com", "give them the Administrators group again"},
	}, {
		name:    "renamed",
		n:       renamed,
		subject: "Platform operator old@example.com renamed to new@example.com",
		want: []string{"lead@example.com renamed the platform operator old@example.com to new@example.com.",
			"Who:     new@example.com", "Was:     old@example.com", "whoever has the address new@example.com",
			"the first time they sign in with Google or Microsoft", "old@example.com no longer signs in as an operator",
			"rename them back through the user API of the platform operators' organization, or remove them on the Operators page", "ask lead@example.com about it",
			"or it is about your login"},
	}, {
		name:    "an operator's account taken over by a signup",
		n:       operatorsNotice(KindRemoved, "old@example.com", TakeOverActor),
		subject: "old@example.com is no longer a platform operator",
		want: []string{"The owner of the address old@example.com signed up with it",
			"nobody had proven to own before", "Its operator membership became an invitation",
			"By:      a signup with the address, which took over the account",
			"If they shouldn't be an operator, revoke the invitation on the Operators page:", "or were until this change"},
		not: []string{"ask "},
	}, {
		name:    "the invitation of a take-over accepted",
		n:       acceptedAgain,
		subject: "old@example.com is now a platform operator",
		want:    []string{"old@example.com accepted the invitation to become a platform operator of this service."},
		not:     []string{"signup:take-over"},
	}} {
		t.Run(tc.name, func(t *testing.T) {
			subject, body := Mail(tc.n, "https://ui.example.com")
			assert.Equal(t, tc.subject, subject)
			for _, w := range tc.want {
				if !strings.Contains(w, "\n") { // a sentence may be broken anywhere
					assert.Contains(t, strings.Join(strings.Fields(body), " "), strings.Join(strings.Fields(w), " "))
					continue
				}
				assert.Contains(t, body, w)
			}
			for _, line := range strings.Split(body, "\n") {
				assert.LessOrEqual(t, len(line), 105)
			}
			for _, w := range tc.not {
				assert.NotContains(t, body, w)
			}
			assert.NotContains(t, body, "organization's administrators")
			assert.NotContains(t, body, "—")
		})
	}
}

func TestOperatorsMailWithoutABaseURL(t *testing.T) {
	_, body := Mail(operatorsNotice(KindAdded, "new@example.com", "lead@example.com"), "")
	assert.Contains(t, body, "To undo it, remove them on the Operators page of the web UI.")
	assert.NotContains(t, body, "http")
}

func TestOperatorsMailSummary(t *testing.T) {
	renamed := operatorsNotice(KindAccount, "new2@example.com", "lead@example.com")
	renamed.Changes, renamed.OldLogin = []string{ChangeLogin}, "ops@example.com"
	ns := []Notice{operatorsNotice(KindAdded, "new@example.com", "lead@example.com"), operatorsNotice(KindRemoved, "old@example.com", "cli:root"),
		renamed, operatorsNotice(KindRemoved, "gone@example.com", TakeOverActor)}
	subject, body := MailSummary(ns, "https://ui.example.com", true)
	assert.Equal(t, "Platform operators changed: 4 changes", subject)
	for _, w := range []string{"more than 7 days ago",
		"- 2026-12-23 14:05 UTC: lead@example.com added new@example.com as a platform operator",
		`- 2026-12-23 14:05 UTC: the server's command line (system user "root") removed the platform operator old@example.com`,
		"- 2026-12-23 14:05 UTC: lead@example.com renamed the platform operator ops@example.com to new2@example.com",
		"- 2026-12-23 14:05 UTC: a signup took over the unproven account of the platform operator gone@example.com (an invitation now)",
		"To undo any of it, use the Operators page:\nhttps://ui.example.com/users", "or were until this change"} {
		assert.Contains(t, body, w)
	}
}

func TestWorkerEmailsTheOperators(t *testing.T) {
	removed := operatorsNotice(KindRemoved, "old@example.com", "lead@example.com")
	removed.ID, removed.TxID = 1, 7
	removed.Changes = []string{ChangeAdministrators}
	removed.Recipients = []string{"ops@example.com", "old@example.com"}
	f := newFixture(t, true, removed)
	f.run(t)

	require.Len(t, f.disp.sent, 1)
	s := f.disp.sent[0]
	assert.Equal(t, tenant.ID(SystemOrganization), s.tenant, "sent and logged in the operators' organization")
	assert.Equal(t, []string{"ops@example.com", "old@example.com"}, s.data.Recipients)
	assert.Equal(t, "old@example.com is no longer a platform operator", s.data.Subject)
	a := auditOf(t, f, 1)
	assert.Equal(t, []any{ChangeAdministrators}, a["changes"])
	assert.Equal(t, StateDispatched, f.store.get(1).State)
}

func TestWorkerWithoutMailTellsNoOperator(t *testing.T) {
	added := operatorsNotice(KindAdded, "new@example.com", "lead@example.com")
	added.ID, added.Recipients = 1, []string{"ops@example.com"}
	f := newFixture(t, false, added)
	f.run(t)
	assert.Empty(t, f.disp.sent)
	assert.Equal(t, StateNoMail, f.store.get(1).State)
	assert.True(t, f.store.get(1).Audited, "the operators' audit log has it")
}

func TestWorkerEmailsTheOperatorsOfARename(t *testing.T) {
	n := operatorsNotice(KindAccount, "new@example.com", "lead@example.com")
	n.ID, n.TxID = 1, 7
	n.Changes, n.OldLogin = []string{ChangeLogin}, "old@example.com"
	n.Recipients = []string{"ops@example.com", "old@example.com", "new@example.com"}
	f := newFixture(t, true, n)
	f.run(t)

	require.Len(t, f.disp.sent, 1)
	s := f.disp.sent[0]
	assert.Equal(t, tenant.ID(SystemOrganization), s.tenant)
	assert.Equal(t, []string{"ops@example.com", "old@example.com", "new@example.com"}, s.data.Recipients)
	assert.Equal(t, "Platform operator old@example.com renamed to new@example.com", s.data.Subject)
	a := auditOf(t, f, 1)
	assert.Equal(t, []any{ChangeLogin}, a["changes"])
	assert.Equal(t, "old@example.com", a["old_login"])
}
