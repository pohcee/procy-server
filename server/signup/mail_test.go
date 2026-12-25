package signup

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/server/membership"
	"github.com/pohcee/procy-server/share/i18n"
)

func TestApprovalMails(t *testing.T) {
	m := readyMailIn(i18n.English, "https://ui.example", "Acme", "acme-x1", MethodEmail)
	assert.Contains(t, m.body, "https://ui.example/auth")
	assert.Contains(t, m.body, "the password you chose")
	m = readyMailIn(i18n.English, "https://ui.example", "Acme", "acme-x1", MethodGoogle)
	assert.Contains(t, m.body, "Sign in with Google")
	assert.NotContains(t, m.body, "password")
	m = readyMailIn(i18n.English, "https://ui.example", "Acme", "acme-x1", MethodMicrosoft)
	assert.Contains(t, m.body, "Sign in with Microsoft")
	assert.NotContains(t, m.body, "password")
	assert.Contains(t, readyMailIn(i18n.English, "https://ui.example", "Acme", "acme-x1", MethodOIDC).body, "single sign-on")

	assert.NotContains(t, deniedMail("Acme", " ").body, "reason")
	assert.Contains(t, deniedMail("Acme", "duplicate").body, "The reason given: duplicate")

	no := false
	n := notifyMail("https://ui.example", &Signup{OrgName: "Acme", Email: "a@acme.example", Domain: "acme.example", MXFound: &no, Method: MethodGoogle}, false)
	assert.Equal(t, `New signup waiting: "Acme"`, n.subject)
	assert.Contains(t, n.body, "Mail server:  NO")
	assert.Contains(t, n.body, "Google sign-in")
	assert.Contains(t, n.body, "https://ui.example/operator/signups\n")
	n = notifyMail("https://ui.example", &Signup{OrgName: "Acme", Method: MethodMicrosoft}, false)
	assert.Contains(t, n.body, "Microsoft sign-in (the tenant verified the domain)")
	assert.Contains(t, notifyMail("https://ui.example", &Signup{Domain: "gmail.com"}, true).body, "gmail.com (free mail)")
	assert.Contains(t, notifyMail("https://ui.example", &Signup{}, false).body, "not checked")
}

func TestIsFreeMail(t *testing.T) {
	assert.True(t, IsFreeMail("gmail.com"))
	assert.True(t, IsFreeMail("Proton.Me"))
	assert.False(t, IsFreeMail("acme.example"))
}

func TestNotifyMailSaysHowAMicrosoftAddressWasConfirmed(t *testing.T) {
	n := notifyMail("https://ui.example", &Signup{OrgName: "Acme", Method: MethodMicrosoft, EmailConfirmed: true}, false)
	assert.Contains(t, n.body, "Microsoft sign-in (the address confirmed by an emailed code)")
	assert.NotContains(t, n.body, "verified the domain")
	n = notifyMail("https://ui.example", &Signup{OrgName: "Acme", Method: MethodOIDC, EmailConfirmed: true}, false)
	assert.Contains(t, n.body, "single sign-on (the address confirmed by an emailed code)")
}

func TestAddedMailOfAnOperator(t *testing.T) {
	inv := addedMail("https://ui.example", "_system", membership.Notice{Organization: "_system", Login: "b@x.example",
		Kind: membership.NoticeInvitation, Administrator: true})
	assert.Equal(t, "Invitation to become a platform operator", inv.subject)
	assert.Contains(t, inv.body, "become a platform operator of this Procy server")
	assert.Contains(t, inv.body, "every organization")
	assert.Contains(t, inv.body, "https://ui.example/invitations")
	assert.NotContains(t, inv.body, "_system")
	added := addedMail("https://ui.example", "_system", membership.Notice{Organization: "_system", Login: "b@x.example",
		Kind: membership.NoticeMember, Administrator: true})
	assert.Equal(t, "You are now a platform operator", added.subject)
	assert.Contains(t, added.body, `"Sign in with Google" or "Sign in with`+"\n"+`Microsoft"`)
	assert.NotContains(t, added.body, "_system")
	// organizations are unchanged
	org := addedMail("https://ui.example", "Acme", membership.Notice{Organization: "acme", Login: "b@x.example", Kind: membership.NoticeInvitation})
	assert.Equal(t, "Invitation to join Acme", org.subject)
}

func TestLifetimeInWords(t *testing.T) {
	assert.Equal(t, "24 hours", lifetime(i18n.English, 24*time.Hour))
	assert.Equal(t, "1 hour", lifetime(i18n.English, time.Hour))
	assert.Equal(t, "90 minutes", lifetime(i18n.English, 90*time.Minute))
	assert.Equal(t, "24 Stunden", lifetime(i18n.German, 24*time.Hour))
	assert.Equal(t, "24時間", lifetime(i18n.Japanese, 24*time.Hour))
	m := verifyMail(i18n.English, "https://x.io", "t", "Acme", 24*time.Hour, false)
	assert.Contains(t, m.body, "open this link within 24 hours:")
}
