package chserver

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/server/oidc"
)

// The text names the provider that refused, and never sends operators or single sign-on organizations to a password.
func TestUnverifiedDomainText(t *testing.T) {
	ms := unverifiedDomainText("Microsoft", true, &oidc.Identity{Email: "a@x.example"})
	assert.Contains(t, ms, "Microsoft can't confirm that your organization owns the domain of a@x.example")
	other := unverifiedDomainText("Okta", false, &oidc.Identity{Email: "a@x.example"})
	assert.Contains(t, other, "Okta didn't confirm the address a@x.example")
	assert.NotContains(t, other, "Microsoft")
	none := unverifiedDomainText("Okta", false, &oidc.Identity{})
	assert.Contains(t, none, "Okta didn't send an email address")
	for _, s := range []string{ms, other, none} {
		assert.NotContains(t, s, "password")
	}
	assert.NotContains(t, errOIDCNotAllowed.Error(), "password")
}
