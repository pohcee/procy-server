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
		name: "a member's groups added by an operator",
		n: Notice{Organization: "acme", OrganizationName: "Acme", Operator: "carl@example.com", Kind: KindGroups,
			Groups: []string{"Approvers"}, Actor: "ops@example.com", InvitedBy: "operator:ops@example.com"},
		subject: `A platform operator changed the groups of carl@example.com in "Acme"`,
		want:    []string{"the platform operator ops@example.com added carl@example.com, a member of your organization"},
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

func TestMailOperatorAPIChangesForAnyLogin(t *testing.T) {
	added := Notice{Organization: "acme", OrganizationName: "Acme", Operator: "helper@example.net", Kind: KindAdded,
		Groups: []string{"Administrators"}, InvitedBy: "operator:ops@example.com", Actor: "ops@example.com", Reason: "migration help", CreatedAt: joinedAt}
	subject, body := Mail(added, "https://ui.example.com")
	assert.Equal(t, `A platform operator added helper@example.net as an administrator of "Acme"`, subject)
	for _, want := range []string{
		"the platform operator ops@example.com added helper@example.net to your organization",
		"Who:     helper@example.net",
		"Added:   by the platform operator ops@example.com",
		`Reason:  "migration help"`,
		"see and change everything in the organization",
		"https://ui.example.com/users",
	} {
		assert.Contains(t, body, want)
	}

	invited := added
	invited.Kind, invited.Groups = KindInvited, []string{"Viewers"}
	subject, body = Mail(invited, "https://ui.example.com")
	assert.Equal(t, `A platform operator invited helper@example.net to "Acme"`, subject)
	for _, want := range []string{
		"the platform operator ops@example.com invited helper@example.net to your organization",
		"gets this access when they accept",
		"withdraw the invitation",
		"what the groups Viewers allow",
	} {
		assert.Contains(t, body, want)
	}
}

func TestMailOperatorMovedADevice(t *testing.T) {
	n := Notice{Organization: "acme", OrganizationName: "Acme", Operator: "ops@example.com", Actor: "ops@example.com", Kind: KindMoved,
		DeviceID: "dev-1", DeviceName: "Front desk", Target: "other", TargetName: "Other Org", Reason: "customer asked", CreatedAt: joinedAt}
	subject, body := Mail(n, "https://ui.example.com")
	assert.Equal(t, `A platform operator moved the device "Front desk" out of "Acme"`, subject)
	for _, want := range []string{
		`the platform operator ops@example.com moved the device "Front desk" (id dev-1) out of your organization "Acme" (id acme)`,
		`to the organization "Other Org" (id other)`,
		"Device:  Front desk (id dev-1)",
		"To:      Other Org (id other)",
		`Reason:  "customer asked"`,
		"its members can reach it",
		"https://ui.example.com/audits",
	} {
		assert.Contains(t, body, want)
	}
	assert.NotContains(t, body, "Role:")
}

func TestMailSummary(t *testing.T) {
	ns := []Notice{
		{Organization: "acme", OrganizationName: "Acme", Operator: "ops@example.com", Kind: KindJoined, Groups: []string{"Administrators"}, CreatedAt: joinedAt},
		{Organization: "acme", OrganizationName: "Acme", Operator: "ops@example.com", Kind: KindMoved, DeviceID: "dev-1", DeviceName: "Front desk",
			Target: "other", TargetName: "Other Org", CreatedAt: joinedAt.Add(time.Hour)},
		{Organization: "acme", OrganizationName: "Acme", Operator: "x@example.com", Kind: KindGroups, CreatedAt: joinedAt},
	}
	subject, body := MailSummary(ns, "https://ui.example.com", true)
	assert.Equal(t, `Platform operator access to "Acme": 2 changes`, subject, "a group rewrite that gained nothing isn't one")
	for _, want := range []string{
		"2026-12-23 14:05 UTC: the platform operator ops@example.com joined (Administrators)",
		`2026-12-23 15:05 UTC: the platform operator ops@example.com moved the device "Front desk" (id dev-1) to "Other Org" (id other)`,
		"more than 7 days ago",
		"https://ui.example.com/audits",
	} {
		assert.Contains(t, body, want)
	}
	assert.NotContains(t, body, "x@example.com")
}

func TestMailOperatorExported(t *testing.T) {
	n := Notice{Organization: "acme", OrganizationName: "Acme", Operator: "ops@example.com", Actor: "ops@example.com", Kind: KindExported,
		Reason: "support case", CreatedAt: joinedAt}
	subject, body := Mail(n, "https://ui.example.com")
	assert.Equal(t, `A platform operator downloaded the export of "Acme"`, subject)
	for _, want := range []string{
		"the platform operator ops@example.com downloaded the export of your organization",
		"script library",
		"Account passwords and stored credentials are removed; scripts and settings may contain secrets someone typed\ninto them.",
		`Reason:  "support case"`,
		"If you didn't expect this, reply to this email, or ask ops@example.com directly",
	} {
		assert.Contains(t, body, want)
	}
	assert.NotContains(t, body, "Role:")
	assert.NotContains(t, body, "What this lets them see")
}

// N1: the target of an operator's move learns of the device, not where it came from.
func TestMailOperatorMovedADeviceIn(t *testing.T) {
	n := Notice{Organization: "beta", OrganizationName: "Beta", Operator: "ops@example.com", Actor: "ops@example.com", Kind: KindMovedIn,
		DeviceID: "dev-1", DeviceName: "Front desk", Reason: "customer asked", CreatedAt: joinedAt}
	subject, body := Mail(n, "https://ui.example.com")
	assert.Equal(t, `A platform operator moved the device "Front desk" into "Beta"`, subject)
	for _, want := range []string{
		`the platform operator ops@example.com moved the device "Front desk" (id dev-1) into your organization "Beta" (id beta)`,
		"from another organization",
		"Device:  Front desk (id dev-1)",
		`Reason:  "customer asked"`,
		"https://ui.example.com/audits",
	} {
		assert.Contains(t, body, want)
	}
	assert.NotContains(t, body, "To:")
	assert.NotContains(t, body, "Role:")
	_, sum := MailSummary([]Notice{n}, "", true)
	assert.Contains(t, sum, `moved the device "Front desk" (id dev-1) in from another organization`)
}

// N2: the administrator an operator removes is told, and so are the others.
func TestMailOperatorRemovedAnAdministrator(t *testing.T) {
	n := Notice{Organization: "acme", OrganizationName: "Acme", Operator: "alice@example.com", Actor: "ops@example.com", Kind: KindRemoved,
		Groups: []string{"Administrators"}, CreatedAt: joinedAt}
	subject, body := Mail(n, "https://ui.example.com")
	assert.Equal(t, `A platform operator removed alice@example.com from "Acme"`, subject)
	for _, want := range []string{
		`the platform operator ops@example.com removed alice@example.com (Administrators) from your organization "Acme" (id acme)`,
		"Who:     alice@example.com",
		"or ask ops@example.com directly",
		"administrator of \"Acme\", or were until this change",
	} {
		assert.Contains(t, body, want)
	}
	assert.NotContains(t, body, "What this lets them see")
	_, sum := MailSummary([]Notice{n}, "", true)
	assert.Contains(t, sum, "the platform operator ops@example.com removed alice@example.com (Administrators)")
}

// N3: an invitation of a member whose login reads "operator:..." is not the operator API's.
func TestMailInvitedByAMember(t *testing.T) {
	n := Notice{Organization: "acme", OrganizationName: "Acme", Operator: "op2@example.com", Kind: KindJoined, Groups: []string{"Support"},
		InvitedBy: "member:operator:ops@example.com", CreatedAt: joinedAt}
	_, body := Mail(n, "")
	assert.Contains(t, body, `Added:   invited by the member "operator:ops@example.com"`)
	assert.NotContains(t, body, "by the platform operator")
}

// A login that is no email address is quoted, so "the platform operator operator" doesn't happen.
func TestMailQuotesLoginsThatArentAddresses(t *testing.T) {
	n := Notice{Organization: "acme", OrganizationName: "Acme", Operator: "operator", Kind: KindExported, Actor: "operator", CreatedAt: joinedAt}
	_, body := Mail(n, "")
	assert.Contains(t, body, `the platform operator "operator" downloaded the export`)
	assert.Contains(t, body, "Who:     operator")
	added := Notice{Organization: "acme", OrganizationName: "Acme", Operator: "helper", Kind: KindAdded, Groups: []string{"Viewers"},
		InvitedBy: "operator:operator", Actor: "operator", CreatedAt: joinedAt}
	subject, body := Mail(added, "")
	assert.Equal(t, `A platform operator added "helper" as a member of "Acme"`, subject)
	assert.Contains(t, body, `the platform operator "operator" added "helper" to your organization`)
	assert.Contains(t, body, `Added:   by the platform operator "operator"`)
}

// P4: an operator taking Administrators away is told, to the member too.
func TestMailOperatorTookAGroupAway(t *testing.T) {
	n := Notice{Organization: "acme", OrganizationName: "Acme", Operator: "admin2@example.com", Kind: KindGroups, Groups: []string{"Viewers"},
		Removed: []string{"Administrators"}, Actor: "operator", CreatedAt: joinedAt}
	subject, body := Mail(n, "")
	assert.Equal(t, `A platform operator changed the groups of admin2@example.com in "Acme"`, subject)
	assert.Contains(t, body, `the platform operator "operator" changed the groups of admin2@example.com`)
	assert.Contains(t, body, "now also in: Viewers; no longer in: Administrators.")
	assert.Contains(t, body, "Lost:    Administrators")
	_, sum := MailSummary([]Notice{n}, "", true)
	assert.Contains(t, sum, `the platform operator "operator" took Administrators from admin2@example.com and added Viewers`)
}

func TestMailAccount(t *testing.T) {
	n := Notice{Organization: "acme", OrganizationName: "Acme", Operator: "new@example.net", OldLogin: "old@example.com", Kind: KindAccount,
		Changes: []string{ChangeLogin, ChangeIdentity}, Actor: "ops@example.com", Groups: []string{"Administrators"}}
	subject, body := Mail(n, "")
	assert.Equal(t, `A platform operator changed how new@example.net signs in to "Acme"`, subject)
	text := strings.Join(strings.Fields(body), " ")
	for _, want := range []string{"renamed the login old@example.com", "to new@example.net", "Was: old@example.com",
		"Changed: login, linked sign-in identity", "holds no password or token", "or it is about your login",
		"check their sign-in under Settings, Users, and reply"} {
		assert.Contains(t, text, want)
	}
	n.OldLogin, n.Changes = "", []string{ChangePassword, ChangeToken}
	_, body = Mail(n, "")
	assert.Contains(t, strings.Join(strings.Fields(body), " "), "changed how new@example.net, a member of your organization")
	_, sum := MailSummary([]Notice{n}, "", false)
	assert.Contains(t, sum, "changed how new@example.net signs in: password, API token")
}

// An operator's change of an AI agent is told like a service account's token, naming the agent.
func TestMailAgent(t *testing.T) {
	n := Notice{Organization: "acme", OrganizationName: "Acme", Operator: "agent:ops/0b8f5a4e-3c1d-4e7a-9a52-6f1b2c3d4e5f",
		Kind: KindAccount, Changes: []string{ChangeAgentToken, ChangeAgentTool}, Actor: "op@example.com"}
	subject, body := Mail(n, "")
	assert.Equal(t, `A platform operator changed the AI agent "ops" in "Acme"`, subject)
	text := strings.Join(strings.Fields(body), " ")
	for _, want := range []string{`changed the AI agent "ops" (id 0b8f5a4e-3c1d-4e7a-9a52-6f1b2c3d4e5f) of your organization`,
		"Changed: AI agent token, tools published to it", "This email holds no token", "check the agent under Settings, AI agents"} {
		assert.Contains(t, text, want)
	}
	assert.NotContains(t, text, "a member of your organization")
	_, sum := MailSummary([]Notice{n}, "", false)
	assert.Contains(t, sum, `the platform operator op@example.com changed the AI agent "ops": AI agent token, tools published to it`)

	// a person whose login starts with agent: (made before it was reserved) is a member
	n.Operator, n.Changes = "agent:legacy", []string{ChangeToken}
	_, body = Mail(n, "")
	assert.Contains(t, strings.Join(strings.Fields(body), " "), `changed how "agent:legacy", a member of your organization`)
}
