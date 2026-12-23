package oidc_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/oidc"
)

func TestLaterCodes(t *testing.T) {
	code, err := oidc.LaterCode()
	require.NoError(t, err)
	assert.NotEqual(t, oidc.Hash(code), oidc.TicketHash(code), "a server of the previous release (Hash) doesn't find it")
	plain, err := oidc.RandomToken()
	require.NoError(t, err)
	assert.Equal(t, oidc.Hash(plain), oidc.TicketHash(plain), "other codes as before")
	d, err := oidc.RandomDigits(6)
	require.NoError(t, err)
	assert.Regexp(t, `^[0-9]{6}$`, d)
}

func TestNormalizeEmail(t *testing.T) {
	for in, want := range map[string]string{"Ann@Example.COM": "ann@example.com", " a@b.example ": "a@b.example"} {
		got, ok := oidc.NormalizeEmail(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, got)
	}
	for _, in := range []string{"\u212Aelvin@example.com", "ann@exаmple.com", "a\x00@b", "a\x7f@b", ""} {
		_, ok := oidc.NormalizeEmail(in)
		assert.False(t, ok, "%q", in)
	}
}

// The limits count an IPv6 client by its /64.
func TestConfirmationIP(t *testing.T) {
	assert.Equal(t, "192.0.2.7", oidc.ConfirmationIP("192.0.2.7"))
	assert.Equal(t, "192.0.2.7", oidc.ConfirmationIP("::ffff:192.0.2.7"))
	assert.Equal(t, "2001:db8:1:2::/64", oidc.ConfirmationIP("2001:db8:1:2:aaaa:bbbb:cccc:dddd"))
	assert.Equal(t, oidc.ConfirmationIP("2001:db8:1:2::1"), oidc.ConfirmationIP("2001:db8:1:2:ffff::9"))
	assert.Equal(t, "not-an-ip", oidc.ConfirmationIP("not-an-ip"))
}

// Google's tokens may name its issuer without https://: it is one issuer.
func TestNormalizeIssuer(t *testing.T) {
	assert.Equal(t, "https://accounts.google.com", oidc.NormalizeIssuer("accounts.google.com"))
	assert.Equal(t, "https://accounts.google.com", oidc.NormalizeIssuer("https://accounts.google.com"))
	assert.Equal(t, "https://idp.example", oidc.NormalizeIssuer("https://idp.example"))
	assert.False(t, oidc.LinkableEmail(oidc.Identity{Issuer: oidc.NormalizeIssuer("accounts.google.com"), Email: "ann@elsewhere.example"}),
		"Google's rules whichever form the token has")
}

func TestShownTextCuts(t *testing.T) {
	assert.Equal(t, "abc", oidc.ShownText(" a\u200bb\x07c ", 64))
	cut := oidc.ShownText(strings.Repeat("x", 100), oidc.MaxDisplayName)
	assert.Equal(t, oidc.MaxDisplayName, len([]rune(cut)))
	assert.True(t, strings.HasSuffix(cut, "…"))
}
