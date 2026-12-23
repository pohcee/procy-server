package operatoraccess

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

var joinedAt = time.Date(2026, 12, 23, 14, 5, 0, 0, time.UTC)

func TestMailJoinedAsAdministrator(t *testing.T) {
	n := Notice{Organization: "acme", OrganizationName: "Acme Corp", Operator: "ops@example.com", Kind: KindJoined,
		Groups: []string{"Administrators"}, InvitedBy: "operator:ops@example.com", Reason: "Ticket 4711: device offline",
		CreatedAt: joinedAt}
	subject, body := Mail(n, "https://ui.example.com")
	assert.Equal(t, `A platform operator joined "Acme Corp"`, subject)
	for _, want := range []string{
		`a platform operator of this service joined your organization "Acme Corp" (id acme)`,
		"Who:     ops@example.com",
		"When:    2026-12-23 14:05 UTC",
		"Role:    Administrators",
		"Added:   by themselves",
		`Reason:  "Ticket 4711: device offline"`,
		"see and change everything in the organization",
		"terminal recordings",
		"https://ui.example.com/users",
		"https://ui.example.com/audits",
		"ops@example.com directly",
		"operators can't turn it off",
	} {
		assert.Contains(t, body, want)
	}
	assert.NotContains(t, body, "password")
}

func TestMailWordsPerKind(t *testing.T) {
	for _, tc := range []struct {
		name    string
		n       Notice
		subject string
		want    []string
	}{{
		name:    "invited by an administrator, other groups, no reason",
		n:       Notice{Organization: "acme", OrganizationName: "acme", Operator: "ops@example.com", Kind: KindJoined, Groups: []string{"Support", "Viewers"}, InvitedBy: "alice@example.com"},
		subject: `A platform operator joined "acme"`,
		want:    []string{`(id acme)`, "Role:    Support, Viewers", "Added:   invited by alice@example.com", "what the groups Support, Viewers allow"},
	}, {
		name:    "added by another operator",
		n:       Notice{Organization: "acme", OrganizationName: "Acme", Operator: "ops@example.com", Kind: KindJoined, InvitedBy: "operator:lead@example.com"},
		subject: `A platform operator joined "Acme"`,
		want:    []string{"Added:   by the platform operator lead@example.com", "Role:    no group yet"},
	}, {
		name:    "groups added",
		n:       Notice{Organization: "acme", OrganizationName: "Acme", Operator: "ops@example.com", Kind: KindGroups, Groups: []string{"Administrators"}},
		subject: `A platform operator has more access to "Acme"`,
		want:    []string{"the platform operator ops@example.com, a member of your organization", "was added to: Administrators"},
	}, {
		name:    "became an operator",
		n:       Notice{Organization: "acme", OrganizationName: "Acme", Operator: "ops@example.com", Kind: KindOperator, Groups: []string{"Viewers"}},
		subject: `A member of "Acme" is now a platform operator`,
		want:    []string{"ops@example.com, a member of your organization", "became a platform operator of this service", "Role:    Viewers"},
	}} {
		t.Run(tc.name, func(t *testing.T) {
			subject, body := Mail(tc.n, "https://ui.example.com")
			assert.Equal(t, tc.subject, subject)
			for _, w := range tc.want {
				assert.Contains(t, body, w)
			}
			assert.NotContains(t, body, "Reason:")
		})
	}
}

func TestMailWithoutWebAddress(t *testing.T) {
	_, body := Mail(Notice{Organization: "acme", Operator: "ops", Kind: KindJoined}, "")
	assert.Contains(t, body, "Settings, Users")
	assert.NotContains(t, body, "http")
	assert.NotContains(t, body, "ops directly", "a login that isn't an email address isn't offered as a contact")
}

func TestMailKeepsReasonAndNamesOnOneLine(t *testing.T) {
	_, body := Mail(Notice{Organization: "acme", OrganizationName: "Evil\nSubject: x", Operator: "ops@example.com", Kind: KindJoined,
		Reason: "a\r\nb"}, "")
	assert.NotContains(t, body, "\nSubject: x")
	assert.NotContains(t, body, "\r")
	subject, _ := Mail(Notice{Organization: "acme", OrganizationName: "Evil\nSubject: x", Kind: KindJoined}, "")
	assert.False(t, strings.ContainsAny(subject, "\r\n"))
}

func TestCheckReason(t *testing.T) {
	r, err := CheckReason("  Ticket 4711  ")
	assert.NoError(t, err)
	assert.Equal(t, "Ticket 4711", r)
	_, err = CheckReason(strings.Repeat("x", MaxReason+1))
	assert.ErrorContains(t, err, "at most 500")
	_, err = CheckReason("two\nlines")
	assert.ErrorContains(t, err, "one line")
	r, err = CheckReason("")
	assert.NoError(t, err)
	assert.Empty(t, r)
}
