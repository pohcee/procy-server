package chconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
)

func TestOIDCConfig(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(secret, []byte("s3cret\n"), 0600))
	empty := filepath.Join(t.TempDir(), "empty")
	require.NoError(t, os.WriteFile(empty, nil, 0600))
	good := func() OIDCConfig {
		return OIDCConfig{Enabled: true, ClientID: "cid", ClientSecretFile: secret, RedirectURL: "https://procy.sh/api/v1/oidc/callback"}
	}

	c := &Config{OIDC: good()}
	require.NoError(t, c.parseAndValidateOIDC())
	assert.Equal(t, DefaultOIDCIssuer, c.OIDC.Issuer)
	assert.Equal(t, DefaultOIDCButtonLabel, c.OIDC.ButtonLabel)
	assert.Equal(t, "s3cret", c.OIDC.ClientSecret)
	assert.Equal(t, "https://procy.sh", c.OIDC.UIURL)
	assert.Equal(t, "https://procy.sh/auth/oidc", c.OIDC.UIReturnURL())

	off := &Config{OIDC: OIDCConfig{RedirectURL: "nonsense"}}
	require.NoError(t, off.parseAndValidateOIDC(), "disabled: not validated")

	for name, mutate := range map[string]func(o *OIDCConfig){
		"no client id":       func(o *OIDCConfig) { o.ClientID = "" },
		"no secret file":     func(o *OIDCConfig) { o.ClientSecretFile = "" },
		"missing secret":     func(o *OIDCConfig) { o.ClientSecretFile = filepath.Join(t.TempDir(), "nope") },
		"empty secret":       func(o *OIDCConfig) { o.ClientSecretFile = empty },
		"http redirect":      func(o *OIDCConfig) { o.RedirectURL = "http://procy.sh/api/v1/oidc/callback" },
		"wrong path":         func(o *OIDCConfig) { o.RedirectURL = "https://procy.sh/callback" },
		"http issuer":        func(o *OIDCConfig) { o.Issuer = "http://accounts.example.com" },
		"bad domain":         func(o *OIDCConfig) { o.AllowedDomains = []string{"a@b.com"} },
		"http ui url remote": func(o *OIDCConfig) { o.UIURL = "http://procy.sh" },
	} {
		t.Run(name, func(t *testing.T) {
			c := &Config{OIDC: good()}
			mutate(&c.OIDC)
			assert.Error(t, c.parseAndValidateOIDC())
		})
	}

	local := &Config{OIDC: good()}
	local.OIDC.Issuer = "http://127.0.0.1:1234"
	local.OIDC.RedirectURL = "http://localhost:3000/api/v1/oidc/callback"
	require.NoError(t, local.parseAndValidateOIDC(), "loopback http is allowed")
}

func TestOIDCDomainAllowed(t *testing.T) {
	o := OIDCConfig{Issuer: DefaultOIDCIssuer}
	assert.True(t, o.DomainAllowed("a@gmail.com", ""))
	o.AllowedDomains = []string{"Example.com"}
	assert.False(t, o.DomainAllowed("a@example.com", ""), "Google: a consumer account with a corporate address")
	assert.True(t, o.DomainAllowed("a@example.com", "example.com"))
	o.Issuer = "https://idp.example"
	assert.True(t, o.DomainAllowed("a@example.com", ""), "other providers: the email domain")
	assert.True(t, o.DomainAllowed("a@other.com", "example.com"), "the Workspace domain decides")
	assert.False(t, o.DomainAllowed("a@example.com", "other.com"))
	assert.False(t, o.DomainAllowed("a@gmail.com", ""))
	assert.False(t, o.DomainAllowed("nodomain", ""))
}

func loadOIDC(t *testing.T, toml string) *Config {
	t.Helper()
	v := viper.New()
	v.SetConfigType("toml")
	SetDefaults(v)
	c := &Config{}
	require.NoError(t, chshare.DecodeViperConfig(v, c, strings.NewReader(toml)))
	return c
}

// An [oidc] file of an earlier release keeps working unchanged: one Google provider, which operators use.
func TestOIDCOldConfigFile(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(secret, []byte("s3cret\n"), 0600))
	c := loadOIDC(t, `[oidc]
enabled = true
client_id = "cid.apps.googleusercontent.com"
client_secret_file = "`+secret+`"
redirect_url = "https://procy.example.com/api/v1/oidc/callback"
allowed_domains = ["example.com"]
`)
	require.NoError(t, c.parseAndValidateOIDC())
	require.Len(t, c.OIDC.Providers, 1)
	p := c.OIDC.Providers[0]
	assert.Equal(t, "google", p.ID)
	assert.Equal(t, OIDCTypeGoogle, p.Type)
	assert.Equal(t, DefaultOIDCIssuer, p.Issuer)
	assert.Equal(t, "s3cret", p.ClientSecret)
	assert.Equal(t, DefaultOIDCButtonLabel, p.ButtonLabel)
	assert.Equal(t, []string{"example.com"}, p.AllowedDomains)
	assert.True(t, p.OperatorsAllowed())
	// the single-provider fields keep their meaning for code that reads them
	assert.Equal(t, DefaultOIDCIssuer, c.OIDC.Issuer)
	assert.Equal(t, DefaultOIDCButtonLabel, c.OIDC.ButtonLabel)
	first, ok := c.OIDC.First()
	require.True(t, ok)
	assert.Equal(t, "google", first.ID)

	// an old file with another issuer: a generic provider "oidc"
	c = loadOIDC(t, `[oidc]
enabled = true
issuer = "https://idp.example.com"
client_id = "cid"
client_secret_file = "`+secret+`"
redirect_url = "https://procy.example.com/api/v1/oidc/callback"
button_label = "Sign in with Example"
`)
	require.NoError(t, c.parseAndValidateOIDC())
	require.Len(t, c.OIDC.Providers, 1)
	assert.Equal(t, OIDCProvider{ID: "oidc", Type: OIDCTypeGeneric, Issuer: "https://idp.example.com", ClientID: "cid", ClientSecretFile: secret,
		ButtonLabel: "Sign in with Example", Operators: c.OIDC.Providers[0].Operators, ClientSecret: "s3cret"}, c.OIDC.Providers[0])
	assert.True(t, c.OIDC.Providers[0].OperatorsAllowed())
}

func TestOIDCProviderList(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(secret, []byte("s3cret\n"), 0600))
	head := `[oidc]
enabled = true
redirect_url = "https://procy.example.com/api/v1/oidc/callback"
`
	google := `[[oidc.providers]]
id = "google"
type = "google"
client_id = "g"
client_secret_file = "` + secret + `"
`
	microsoft := `[[oidc.providers]]
id = "microsoft"
type = "microsoft"
client_id = "m"
client_secret_file = "` + secret + `"
`
	google += "operators = true\n"
	microsoft += "operators = false\n"
	c := loadOIDC(t, head+google+microsoft)
	require.NoError(t, c.parseAndValidateOIDC())
	require.Len(t, c.OIDC.Providers, 2)
	g, m := c.OIDC.Providers[0], c.OIDC.Providers[1]
	assert.Equal(t, DefaultOIDCIssuer, g.Issuer)
	assert.Equal(t, DefaultMicrosoftIssuer, m.Issuer)
	assert.Equal(t, DefaultMicrosoftButtonLabel, m.ButtonLabel)
	assert.Equal(t, "s3cret", m.ClientSecret)
	assert.True(t, g.OperatorsAllowed())
	assert.False(t, m.OperatorsAllowed())
	assert.Equal(t, MicrosoftGroup, m.IssuerGroup(), "one group whatever the authority or tenant")
	assert.Equal(t, DefaultOIDCIssuer, g.IssuerGroup())
	p, ok := c.OIDC.Provider("microsoft")
	assert.True(t, ok)
	assert.Equal(t, "m", p.ClientID)
	p, ok = c.OIDC.Provider("")
	assert.True(t, ok)
	assert.Equal(t, "google", p.ID)
	_, ok = c.OIDC.Provider("okta")
	assert.False(t, ok)

	c = loadOIDC(t, head+google+microsoft+"tenant = \"AAAAAAAA-2222-3333-4444-555555555555\"\n")
	require.NoError(t, c.parseAndValidateOIDC())
	assert.Equal(t, "https://login.microsoftonline.com/aaaaaaaa-2222-3333-4444-555555555555/v2.0", c.OIDC.Providers[1].Issuer,
		"one company's server: the tenant's authority")

	// operators don't depend on the order: written for every provider of the list, at least one true
	c = loadOIDC(t, head+microsoft+strings.Replace(google, "operators = true", "operators = false", 1)+"")
	assert.ErrorContains(t, c.parseAndValidateOIDC(), "operators")
	c = loadOIDC(t, head+strings.Replace(microsoft, "operators = false\n", "", 1)+google)
	assert.ErrorContains(t, c.parseAndValidateOIDC(), "operators")
	c = loadOIDC(t, head+strings.Replace(microsoft, "operators = false", "operators = true", 1)+google)
	require.NoError(t, c.parseAndValidateOIDC())
	assert.True(t, c.OIDC.Providers[0].OperatorsAllowed())
	assert.True(t, c.OIDC.Providers[1].OperatorsAllowed())

	for name, toml := range map[string]string{
		"mixed forms":         head + "client_id = \"x\"\n" + google,
		"bad id":              head + strings.Replace(google, `id = "google"`, `id = "Google!"`, 1),
		"duplicate id":        head + google + google,
		"unknown type":        head + strings.Replace(google, `type = "google"`, `type = "saml"`, 1),
		"generic no issuer":   head + strings.Replace(google, `type = "google"`, `type = "generic"`, 1),
		"generic google":      head + strings.Replace(google, `type = "google"`, "type = \"generic\"\nissuer = \"https://accounts.google.com\"", 1),
		"google other issuer": head + strings.Replace(google, `type = "google"`, "type = \"google\"\nissuer = \"https://idp.example.com\"", 1),
		"two microsoft":       head + microsoft + strings.Replace(microsoft, `id = "microsoft"`, `id = "entra"`, 1),
		"http issuer":         head + strings.Replace(microsoft, `type = "microsoft"`, "type = \"microsoft\"\nissuer = \"http://login.example.com/organizations/v2.0\"", 1),
		"no secret":           head + strings.Replace(microsoft, `client_secret_file = "`+secret+`"`, "", 1),
		"no client id":        head + strings.Replace(microsoft, `client_id = "m"`, "", 1),
		"bad domain":          head + microsoft + "allowed_domains = [\"a@b.com\"]\n",
		"tenant not a GUID":   head + microsoft + "tenant = \"contoso.com\"\n",
		"personal tenant":     head + microsoft + "tenant = \"9188040d-6c67-4c5b-b112-36a304b66dad\"\n",
		"tenant of google":    head + google + "tenant = \"11111111-2222-3333-4444-555555555555\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			c := loadOIDC(t, toml)
			assert.Error(t, c.parseAndValidateOIDC())
		})
	}
}

func TestOIDCProviderDomainAllowed(t *testing.T) {
	g := OIDCProvider{Type: OIDCTypeGoogle, AllowedDomains: []string{"example.com"}}
	assert.False(t, g.DomainAllowed("a@example.com", ""), "Google: only the Workspace domain counts")
	assert.True(t, g.DomainAllowed("a@other.com", "example.com"))

	// Microsoft: the email's domain; that the address is the person's is proven apart (vouched for or confirmed)
	m := OIDCProvider{Type: OIDCTypeMicrosoft, AllowedDomains: []string{"Example.com"}}
	assert.True(t, m.DomainAllowed("a@example.com", ""))
	assert.False(t, m.DomainAllowed("a@other.com", ""))
	assert.True(t, OIDCProvider{Type: OIDCTypeMicrosoft}.DomainAllowed("a@x.com", ""), "no list: everyone")

	o := OIDCProvider{Type: OIDCTypeGeneric, AllowedDomains: []string{"example.com"}}
	assert.True(t, o.DomainAllowed("a@example.com", ""))
	assert.False(t, o.DomainAllowed("nodomain", ""))
}

// The legacy provider (the one sessions and CLI approvals of earlier releases went through) is fixed: the provider
// of the single-provider form, the one marked legacy, else Google's; never the first of the list by position.
func TestOIDCLegacyProvider(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(secret, []byte("s3cret\n"), 0600))
	head := `[oidc]
enabled = true
redirect_url = "https://procy.example.com/api/v1/oidc/callback"
`
	google := "[[oidc.providers]]\nid = \"google\"\ntype = \"google\"\nclient_id = \"g\"\noperators = true\nclient_secret_file = \"" + secret + "\"\n"
	microsoft := "[[oidc.providers]]\nid = \"microsoft\"\ntype = \"microsoft\"\nclient_id = \"m\"\noperators = false\nclient_secret_file = \"" + secret + "\"\n"
	okta := "[[oidc.providers]]\nid = \"okta\"\ntype = \"generic\"\nissuer = \"https://okta.example.com\"\nclient_id = \"o\"\noperators = true\nclient_secret_file = \"" + secret + "\"\n"

	legacyOf := func(toml string) string {
		t.Helper()
		c := loadOIDC(t, toml)
		require.NoError(t, c.parseAndValidateOIDC())
		p, ok := c.OIDC.LegacyProvider()
		if !ok {
			return ""
		}
		return p.ID
	}
	assert.Equal(t, "google", legacyOf(head+google+microsoft))
	assert.Equal(t, "google", legacyOf(head+microsoft+google), "not the first: reordering changes nothing")
	assert.Equal(t, "", legacyOf(head+microsoft+okta), "none: sessions without a provider end")
	assert.Equal(t, "okta", legacyOf(head+microsoft+okta+"legacy = true\n"))
	assert.Equal(t, "okta", legacyOf(head+google+microsoft+okta+"legacy = true\n"), "marked wins over Google")
	assert.Equal(t, "oidc", legacyOf(`[oidc]
enabled = true
issuer = "https://idp.example.com"
client_id = "cid"
client_secret_file = "`+secret+`"
redirect_url = "https://procy.example.com/api/v1/oidc/callback"
`), "the single-provider form")

	c := loadOIDC(t, head+google+"legacy = true\n"+microsoft+"legacy = true\n")
	assert.ErrorContains(t, c.parseAndValidateOIDC(), "legacy")
}
