package chserver

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/oidc/oidcfake"
)

// pinAs writes a pinned identity straight into the server's api_sessions database: group "" is a pin of the
// released version (no issuer group), any other one of this version.
func (f *providersFixture) pinAs(t *testing.T, issuer, subject, username, group string) {
	t.Helper()
	now := time.Now().UTC()
	f.exec(t, `INSERT INTO oidc_identities (issuer, subject, username, email, linked_at, last_login_at, issuer_group)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, issuer, subject, username, username, now, now, group)
}

// exec runs query on the server's api_sessions database.
func (f *providersFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	db, err := sqlx.Connect("sqlite3", filepath.Join(f.srv.config.Server.DataDir, "api_sessions.db"))
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(query, args...)
	require.NoError(t, err)
}

// An unchanged configuration keeps the sign-ins it had: an account whose only pin is of an issuer replaced before
// this release (written by the released version, no issuer group) is linked by its email through the legacy
// provider, as the released version did, with or without [smtp]; the link is audited and, with mail, emailed.
// Another provider, or a pin written by this version, still needs the emailed code (refused without mail).
func TestReleasedPinsKeepLinkingByEmail(t *testing.T) {
	for _, withMail := range []bool{false, true} {
		name := "without smtp"
		if withMail {
			name = "with smtp"
		}
		t.Run(name, func(t *testing.T) {
			f := startProvidersServer(t, "")
			var mail *testMailer
			if withMail {
				mail = useTestMailer(t)
			}
			f.pinAs(t, "https://replaced-idp.example", "r-ann", oidcTestUser, "")

			// the legacy provider vouches for the address: linked by email, no code
			f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})
			frag, b := f.signIn(t, "google")
			require.NotEmpty(t, frag.Get("code"), "the released behavior: a sign-in, no code: %v", frag)
			gs := tokenOf(t, f.base, b, frag)
			assert.Equal(t, "google", f.me(t, gs)["auth_provider"])
			if withMail {
				mail.last(t, oidcTestUser, "was connected to your account")
			}
		})
	}
}

// Only the legacy provider keeps the released behavior: Microsoft (not legacy) needs the code for the same pin.
func TestReleasedPinsNotForOtherProviders(t *testing.T) {
	for _, withMail := range []bool{false, true} {
		t.Run(map[bool]string{false: "without smtp", true: "with smtp"}[withMail], func(t *testing.T) {
			f := startProvidersServer(t, "")
			if withMail {
				useTestMailer(t)
			}
			f.pinAs(t, "https://replaced-idp.example", "r-ann", oidcTestUser, "")
			f.microsoft.SignInAs(annAtMicrosoft(contosoTenant))
			frag, _ := f.signIn(t, "microsoft")
			if withMail {
				assert.NotEmpty(t, frag.Get("confirm"), frag)
			} else {
				assert.Equal(t, oidcErrConfirmUnavailable, frag.Get("error"), frag)
			}
			assert.Empty(t, frag.Get("code"), frag)
		})
	}
}

// A pin written by this version (it has an issuer group) never qualifies, even through the legacy provider.
func TestReleasedPinsNotForPinsOfThisVersion(t *testing.T) {
	for _, withMail := range []bool{false, true} {
		t.Run(map[bool]string{false: "without smtp", true: "with smtp"}[withMail], func(t *testing.T) {
			f := startProvidersServer(t, "")
			if withMail {
				useTestMailer(t)
			}
			f.pinAs(t, "https://removed-idp.example", "x-ann", oidcTestUser, "https://removed-idp.example")
			f.google.SignInAs(oidcfake.User{Subject: "g-ann", Email: oidcTestUser, EmailVerified: true})
			frag, _ := f.signIn(t, "google")
			if withMail {
				assert.NotEmpty(t, frag.Get("confirm"), frag)
			} else {
				assert.Equal(t, oidcErrConfirmUnavailable, frag.Get("error"), frag)
			}
			assert.Empty(t, frag.Get("code"), frag)
		})
	}
}
