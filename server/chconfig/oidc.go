package chconfig

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
)

// Defaults of [oidc].
const (
	DefaultOIDCIssuer      = "https://accounts.google.com"
	DefaultOIDCButtonLabel = "Sign in with Google"
	// DefaultMicrosoftIssuer is the authority of a Microsoft provider: work and school accounts of any Microsoft Entra
	// tenant. Its discovery document names the issuer template https://login.microsoftonline.com/{tenantid}/v2.0.
	DefaultMicrosoftIssuer      = "https://login.microsoftonline.com/organizations/v2.0"
	DefaultMicrosoftButtonLabel = "Sign in with Microsoft"
	// DefaultGenericButtonLabel is the label of a generic provider that has none.
	DefaultGenericButtonLabel = "Sign in with single sign-on"
	// OIDCCallbackPath is the path of the callback below the API's address; redirect_url must end with it.
	OIDCCallbackPath = "/api/v1/oidc/callback"
	// OIDCUIPath is the page of the web UI a finished sign-in returns to (below ui_url).
	OIDCUIPath = "/auth/oidc"
)

// Types of sign-in providers ([[oidc.providers]] type).
const (
	// OIDCTypeGoogle is Google: an email is linked only when Google manages it (a Workspace or Gmail address).
	OIDCTypeGoogle = "google"
	// OIDCTypeMicrosoft is Microsoft Entra ID (work and school accounts): the issuer is per tenant, the identity is
	// the tenant and the user's object id, an email is linked only when the tenant verified its domain (xms_edov).
	OIDCTypeMicrosoft = "microsoft"
	// OIDCTypeGeneric is any other OpenID Connect provider: an email is linked when the provider says it is verified.
	OIDCTypeGeneric = "generic"
)

// Provider ids of the single-provider form of [oidc].
const (
	legacyGoogleID  = "google"
	legacyGenericID = "oidc"
)

var (
	oidcProviderIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	guidRe           = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// MicrosoftPersonalTenant is the tenant id (tid) of personal Microsoft accounts, which never sign in.
const MicrosoftPersonalTenant = "9188040d-6c67-4c5b-b112-36a304b66dad"

// OIDCConfig is [oidc]: sign-in through OpenID Connect providers (Google, Microsoft, others). The API process uses
// it. The providers are listed in [[oidc.providers]]; the older single-provider keys (issuer, client_id, …) still
// work and describe one provider. Mixing both is an error.
type OIDCConfig struct {
	Enabled bool `mapstructure:"enabled"`
	// Issuer is the provider's issuer URL; its discovery document is at Issuer/.well-known/openid-configuration.
	// Single-provider form.
	Issuer   string `mapstructure:"issuer"`
	ClientID string `mapstructure:"client_id"`
	// ClientSecretFile holds the client secret (the secret is never read from the config itself).
	ClientSecretFile string `mapstructure:"client_secret_file"`
	// RedirectURL is the callback registered with every provider: https://<api domain>/api/v1/oidc/callback.
	RedirectURL string `mapstructure:"redirect_url"`
	// UIURL is the address of the web UI a sign-in returns to (UIURL/auth/oidc); default the scheme and host of
	// RedirectURL.
	UIURL string `mapstructure:"ui_url"`
	// AllowedDomains, when set, allows only these domains: the Google Workspace domain (hd claim) of the account,
	// else the domain of its email. Single-provider form.
	AllowedDomains []string `mapstructure:"allowed_domains"`
	ButtonLabel    string   `mapstructure:"button_label"`

	// Providers is [[oidc.providers]]. After the validation it holds every provider, the single-provider form too.
	Providers []OIDCProvider `mapstructure:"providers"`

	// ClientSecret is read from ClientSecretFile by the validation.
	ClientSecret string `mapstructure:"-"`
}

// OIDCProvider is one sign-in provider of [oidc].
type OIDCProvider struct {
	// ID names the provider in URLs (GET /oidc/login?provider=…) and sessions: lowercase letters, digits and "-".
	ID string `mapstructure:"id"`
	// Type is OIDCTypeGoogle, OIDCTypeMicrosoft or OIDCTypeGeneric.
	Type string `mapstructure:"type"`
	// Issuer: generic, the provider's issuer URL (required); google, fixed; microsoft, the authority (default
	// DefaultMicrosoftIssuer; another one for national clouds).
	Issuer           string `mapstructure:"issuer"`
	ClientID         string `mapstructure:"client_id"`
	ClientSecretFile string `mapstructure:"client_secret_file"`
	ButtonLabel      string `mapstructure:"button_label"`
	// AllowedDomains, when set, allows only accounts of these domains (see DomainAllowed).
	AllowedDomains []string `mapstructure:"allowed_domains"`
	// Operators: platform operators may sign in through this provider. Required in [[oidc.providers]], at least one
	// true; the single-provider form allows them.
	Operators *bool `mapstructure:"operators"`
	// Tenant (microsoft only) is the id (a GUID) of the one Microsoft Entra tenant that may sign in: a server of one
	// company. Its members' emails of allowed_domains then count as vouched for without xms_edov (the server's
	// owner trusts the tenant); a guest's email never does. The default issuer becomes the tenant's authority.
	Tenant string `mapstructure:"tenant"`
	// Legacy marks the provider that the single-provider [oidc] of earlier releases was: their sessions and CLI
	// approvals name no provider and count as this one's. Default: Google's provider. At most one.
	Legacy bool `mapstructure:"legacy"`

	// ClientSecret is read from ClientSecretFile by the validation.
	ClientSecret string `mapstructure:"-"`
}

// OperatorsAllowed reports whether platform operators may sign in through the provider (after the validation,
// Operators is always set).
func (p OIDCProvider) OperatorsAllowed() bool { return p.Operators != nil && *p.Operators }

// MicrosoftGroup is the issuer group of Microsoft: fixed, whatever the authority (organizations, one tenant, a
// national cloud), so changing it keeps the account's one Microsoft identity.
const MicrosoftGroup = "microsoft"

// IssuerGroup is the key under which the identities of the provider are pinned to accounts: an account has at most
// one identity per group. Google's is its issuer, Microsoft's MicrosoftGroup (whatever the tenant, so a second
// tenant can't link an account that a first one is linked to), a generic provider's its issuer.
func (p OIDCProvider) IssuerGroup() string {
	if p.Type == OIDCTypeMicrosoft {
		return MicrosoftGroup
	}
	return p.Issuer
}

// EmailDomainListed reports whether the domain of email is one of AllowedDomains (false without any).
func (p OIDCProvider) EmailDomainListed(email string) bool {
	domain := emailDomain(email)
	for _, d := range p.AllowedDomains {
		if domain != "" && strings.EqualFold(strings.TrimSpace(d), domain) {
			return true
		}
	}
	return false
}

// Name is the provider's short name for texts: "Google", "Microsoft", else its button label without "Sign in with".
func (p OIDCProvider) Name() string {
	switch p.Type {
	case OIDCTypeGoogle:
		return "Google"
	case OIDCTypeMicrosoft:
		return "Microsoft"
	}
	if l := strings.TrimSpace(strings.TrimPrefix(p.ButtonLabel, "Sign in with ")); l != "" {
		return l
	}
	return "single sign-on"
}

// List returns the providers: Providers after the validation; before it (tests that build the config in code),
// the single-provider form as one provider.
func (o OIDCConfig) List() []OIDCProvider {
	if len(o.Providers) > 0 {
		return o.Providers
	}
	if !o.Enabled && o.ClientID == "" {
		return nil
	}
	p := o.legacyProvider()
	p.ClientSecret = o.ClientSecret
	setProviderDefaults(&p)
	if p.Operators == nil {
		yes := true
		p.Operators = &yes
	}
	return []OIDCProvider{p}
}

// First returns the first provider (the one older web UIs and CLIs know); false without any.
func (o OIDCConfig) First() (OIDCProvider, bool) {
	l := o.List()
	if len(l) == 0 {
		return OIDCProvider{}, false
	}
	return l[0], true
}

// Provider returns the provider id; "" is the first one.
func (o OIDCConfig) Provider(id string) (OIDCProvider, bool) {
	l := o.List()
	if len(l) == 0 {
		return OIDCProvider{}, false
	}
	if id == "" {
		return l[0], true
	}
	for _, p := range l {
		if p.ID == id {
			return p, true
		}
	}
	return OIDCProvider{}, false
}

// LegacyProvider returns the provider that sessions, sign-ins and CLI approvals naming none (made by earlier
// releases, which had one provider) belong to: the provider of the single-provider form, else the one with
// legacy = true, else the Google provider. Never chosen by position, so that reordering the list changes nothing;
// false when there is none (those sessions end).
func (o OIDCConfig) LegacyProvider() (OIDCProvider, bool) {
	l := o.List()
	if len(o.Providers) == 0 || o.usesLegacyKeys() {
		if len(l) == 1 {
			return l[0], true
		}
	}
	for _, p := range l {
		if p.Legacy {
			return p, true
		}
	}
	for _, p := range l {
		if p.Type == OIDCTypeGoogle {
			return p, true
		}
	}
	return OIDCProvider{}, false
}

func (o OIDCConfig) legacyProvider() OIDCProvider {
	issuer := o.Issuer
	if issuer == "" {
		issuer = DefaultOIDCIssuer
	}
	p := OIDCProvider{ID: legacyGenericID, Type: OIDCTypeGeneric, Issuer: issuer, ClientID: o.ClientID,
		ClientSecretFile: o.ClientSecretFile, ButtonLabel: o.ButtonLabel, AllowedDomains: o.AllowedDomains}
	if strings.TrimRight(issuer, "/") == DefaultOIDCIssuer {
		p.ID, p.Type = legacyGoogleID, OIDCTypeGoogle
	}
	return p
}

func (o OIDCConfig) usesLegacyKeys() bool {
	return o.Issuer != "" || o.ClientID != "" || o.ClientSecretFile != "" || len(o.AllowedDomains) > 0 || o.ButtonLabel != ""
}

func setProviderDefaults(p *OIDCProvider) {
	switch p.Type {
	case OIDCTypeGoogle:
		// the issuer as Google's ID tokens carry it
		p.Issuer = DefaultOIDCIssuer
		if p.ButtonLabel == "" {
			p.ButtonLabel = DefaultOIDCButtonLabel
		}
	case OIDCTypeMicrosoft:
		if p.Issuer == "" && p.Tenant != "" {
			p.Issuer = strings.Replace(DefaultMicrosoftIssuer, "/organizations/", "/"+strings.ToLower(p.Tenant)+"/", 1)
		}
		if p.Issuer == "" {
			p.Issuer = DefaultMicrosoftIssuer
		}
		p.Issuer = strings.TrimRight(p.Issuer, "/")
		if p.ButtonLabel == "" {
			p.ButtonLabel = DefaultMicrosoftButtonLabel
		}
	default:
		if p.ButtonLabel == "" {
			p.ButtonLabel = DefaultGenericButtonLabel
		}
	}
}

// DomainAllowed reports whether a verified account of email (Workspace domain hd, "" for none) may sign in. With
// Google only the Workspace domain counts: a consumer account may carry an address of any domain. Single-provider
// form; see
// OIDCProvider.DomainAllowed.
func (o OIDCConfig) DomainAllowed(email, hd string) bool {
	p := o.legacyProvider()
	return p.DomainAllowed(email, hd)
}

// DomainAllowed reports whether an account of email may sign in through the provider: hd is Google's Workspace
// domain ("" for none).
func (p OIDCProvider) DomainAllowed(email, hd string) bool {
	if len(p.AllowedDomains) == 0 {
		return true
	}
	domain := ""
	switch p.Type {
	case OIDCTypeGoogle:
		// only the Workspace domain: a consumer account may carry an address of any domain
		domain = hd
	case OIDCTypeMicrosoft:
		// the email's domain: that the address is the person's is proven apart (vouched for, or confirmed by code)
		domain = emailDomain(email)
	default:
		domain = hd
		if domain == "" {
			domain = emailDomain(email)
		}
	}
	if domain == "" {
		return false
	}
	for _, d := range p.AllowedDomains {
		if strings.EqualFold(strings.TrimSpace(d), domain) {
			return true
		}
	}
	return false
}

func emailDomain(email string) string {
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return ""
	}
	return email[at+1:]
}

// UIReturnURL is the page of the web UI a sign-in returns to.
func (o OIDCConfig) UIReturnURL() string {
	return strings.TrimRight(o.UIURL, "/") + OIDCUIPath
}

// secureURL accepts https URLs, and http ones only for a loopback host (tests and local development).
func secureURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, false
	}
	switch u.Scheme {
	case "https":
		return u, true
	case "http":
		host := u.Hostname()
		ip := net.ParseIP(host)
		return u, host == "localhost" || (ip != nil && ip.IsLoopback())
	}
	return nil, false
}

// validateOIDCType checks the provider's type and the keys that depend on it; microsoft counts the Microsoft providers.
func validateOIDCType(p *OIDCProvider, where string, microsoft *int) error {
	switch p.Type {
	case OIDCTypeGoogle:
		if p.Issuer != "" && strings.TrimRight(p.Issuer, "/") != DefaultOIDCIssuer {
			return fmt.Errorf("%s: a google provider's issuer is %s", where, DefaultOIDCIssuer)
		}
	case OIDCTypeMicrosoft:
		*microsoft++
		if *microsoft > 1 {
			return fmt.Errorf("%s: only one microsoft provider", where)
		}
		if p.Tenant != "" && (!guidRe.MatchString(p.Tenant) || strings.EqualFold(p.Tenant, MicrosoftPersonalTenant)) {
			return fmt.Errorf("%s: tenant must be the id (a GUID) of a Microsoft Entra tenant, it is %q", where, p.Tenant)
		}
	case OIDCTypeGeneric:
		if p.Issuer == "" {
			return fmt.Errorf("%s: a generic provider needs its issuer", where)
		}
		if strings.TrimRight(p.Issuer, "/") == DefaultOIDCIssuer {
			return fmt.Errorf("%s: Google's issuer needs type = %q", where, OIDCTypeGoogle)
		}
	}
	if p.Tenant != "" && p.Type != OIDCTypeMicrosoft {
		return fmt.Errorf("%s: tenant is for type = %q only", where, OIDCTypeMicrosoft)
	}
	switch p.Type {
	case OIDCTypeGoogle, OIDCTypeMicrosoft, OIDCTypeGeneric:
	default:
		return fmt.Errorf("%s: type must be %q, %q or %q, it is %q", where, OIDCTypeGoogle, OIDCTypeMicrosoft, OIDCTypeGeneric, p.Type)
	}
	return nil
}

func (c *Config) parseAndValidateOIDC() error {
	o := &c.OIDC
	if !o.Enabled {
		return nil
	}
	if len(o.Providers) > 0 && o.usesLegacyKeys() {
		return errors.New("[oidc]: use either [[oidc.providers]] or the single-provider keys (issuer, client_id, client_secret_file, " +
			"button_label, allowed_domains), not both")
	}
	legacy := len(o.Providers) == 0
	if legacy {
		p := o.legacyProvider()
		yes := true
		p.Operators = &yes
		o.Providers = []OIDCProvider{p}
	}
	ids, issuers, legacies := map[string]bool{}, map[string]bool{}, 0
	operators := false
	microsoft := 0
	for i := range o.Providers {
		p := &o.Providers[i]
		where := fmt.Sprintf("[[oidc.providers]] %q", p.ID)
		if legacy {
			where = "[oidc]"
		}
		if !oidcProviderIDRe.MatchString(p.ID) {
			return fmt.Errorf("%s: id must be 1 to 32 lowercase letters, digits or \"-\", it is %q", where, p.ID)
		}
		if ids[p.ID] {
			return fmt.Errorf("%s: the id is used twice", where)
		}
		ids[p.ID] = true
		if err := validateOIDCType(p, where, &microsoft); err != nil {
			return err
		}
		setProviderDefaults(p)
		if _, ok := secureURL(p.Issuer); !ok {
			return fmt.Errorf("%s: issuer must be an https URL, it is %q", where, p.Issuer)
		}
		if issuers[p.Issuer] {
			return fmt.Errorf("%s: another provider has the issuer %s", where, p.Issuer)
		}
		issuers[p.Issuer] = true
		if p.ClientID == "" {
			return fmt.Errorf("%s: client_id is required", where)
		}
		if p.ClientSecretFile == "" {
			return fmt.Errorf("%s: client_secret_file is required (the client secret is read only from a file)", where)
		}
		b, err := os.ReadFile(p.ClientSecretFile)
		if err != nil {
			return fmt.Errorf("%s: client_secret_file: %w", where, err)
		}
		p.ClientSecret = strings.TrimSpace(string(b))
		if p.ClientSecret == "" {
			return fmt.Errorf("%s: client_secret_file %q is empty", where, p.ClientSecretFile)
		}
		for _, d := range p.AllowedDomains {
			if strings.TrimSpace(d) == "" || strings.ContainsAny(d, "@/ ") {
				return fmt.Errorf("%s: allowed_domains: %q is not a domain", where, d)
			}
		}
		if p.Operators == nil {
			// who may sign in as a platform operator never depends on the order of the list
			return fmt.Errorf("%s: set operators = true or false: whether platform operators may sign in through it", where)
		}
		operators = operators || *p.Operators
		if p.Legacy {
			legacies++
		}
	}
	if legacies > 1 {
		return errors.New("[[oidc.providers]]: legacy = true is for one provider only (the one of earlier releases' single-provider [oidc])")
	}
	if !operators {
		return errors.New("[[oidc.providers]]: no provider has operators = true, so platform operators could never sign in")
	}
	if legacy {
		// the single-provider keys keep their validated values
		p := o.Providers[0]
		o.Issuer, o.ButtonLabel, o.ClientSecret = p.Issuer, p.ButtonLabel, p.ClientSecret
	}
	ru, ok := secureURL(o.RedirectURL)
	if !ok || !strings.HasSuffix(ru.Path, "/oidc/callback") || ru.RawQuery != "" || ru.Fragment != "" {
		return fmt.Errorf("[oidc] redirect_url must be the https address of the callback, https://<api domain>%s, it is %q",
			OIDCCallbackPath, o.RedirectURL)
	}
	if o.UIURL == "" {
		o.UIURL = ru.Scheme + "://" + ru.Host
	}
	if _, ok := secureURL(o.UIURL); !ok {
		return fmt.Errorf("[oidc] ui_url must be the https address of the web UI, it is %q", o.UIURL)
	}
	o.UIURL = strings.TrimRight(o.UIURL, "/")
	return nil
}
