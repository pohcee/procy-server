package oidc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/pohcee/procy-server/server/chconfig"
)

var (
	// ErrNonce: the ID token does not carry the nonce of the sign-in (a replayed or substituted token).
	ErrNonce = errors.New("oidc: the ID token's nonce does not match the sign-in")
	// ErrPersonalAccount: a personal Microsoft account (only work and school accounts sign in).
	ErrPersonalAccount = errors.New("oidc: personal Microsoft accounts can't sign in")
	// ErrIssuer: a Microsoft ID token whose issuer, tenant or object id is not as Microsoft issues them.
	ErrIssuer = errors.New("oidc: the ID token's issuer doesn't match its tenant")
	// ErrOtherTenant: a Microsoft account of another tenant than the one the provider allows (tenant).
	ErrOtherTenant = errors.New("oidc: the account belongs to another Microsoft tenant")
)

// microsoftTenantPlaceholder is the part of Microsoft's issuer template that a token's tid replaces.
const microsoftTenantPlaceholder = "{tenantid}"

var guidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Provider is one OpenID Connect provider of [oidc]. Its discovery document is fetched on first use (and again
// after a failure), so the server starts even when the provider can't be reached.
type Provider struct {
	cfg         chconfig.OIDCProvider
	redirectURL string
	client      *http.Client

	mu       sync.Mutex
	oauth    *oauth2.Config
	verifier *gooidc.IDTokenVerifier
	// issuerTemplate is Microsoft's issuer, https://login.microsoftonline.com/{tenantid}/v2.0, from discovery
	issuerTemplate string
}

// NewProvider returns the provider cfg whose callback is redirectURL; client nil is a client with a 15 s timeout.
func NewProvider(cfg chconfig.OIDCProvider, redirectURL string, client *http.Client) *Provider {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &Provider{cfg: cfg, redirectURL: redirectURL, client: client}
}

// Config returns the provider's configuration.
func (p *Provider) Config() chconfig.OIDCProvider { return p.cfg }

// ID returns the provider's id.
func (p *Provider) ID() string { return p.cfg.ID }

// clientContext carries the provider's HTTP client for go-oidc and oauth2. It is not the request's context: the
// key set go-oidc keeps fetches keys with it later.
func (p *Provider) clientContext() context.Context {
	return gooidc.ClientContext(context.Background(), p.client)
}

func (p *Provider) microsoft() bool { return p.cfg.Type == chconfig.OIDCTypeMicrosoft }

func (p *Provider) discover() (*oauth2.Config, *gooidc.IDTokenVerifier, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.oauth != nil {
		return p.oauth, p.verifier, nil
	}
	ctx := p.clientContext()
	if p.microsoft() {
		// The discovery document names a template, not the issuer of any token: go-oidc is told not to compare
		// them, and Exchange checks every token's issuer against the template with the token's tenant.
		ctx = gooidc.InsecureIssuerURLContext(ctx, p.cfg.Issuer)
	}
	prov, err := gooidc.NewProvider(ctx, p.cfg.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("oidc: discovery of %s: %w", p.cfg.Issuer, err)
	}
	vc := &gooidc.Config{ClientID: p.cfg.ClientID}
	template := ""
	if p.microsoft() {
		var doc struct {
			Issuer string `json:"issuer"`
		}
		if err := prov.Claims(&doc); err != nil {
			return nil, nil, fmt.Errorf("oidc: discovery of %s: %w", p.cfg.Issuer, err)
		}
		if err := checkIssuerTemplate(doc.Issuer, p.cfg.Issuer, p.cfg.Tenant); err != nil {
			return nil, nil, err
		}
		template = doc.Issuer
		if p.cfg.Tenant != "" {
			// the tenant's own issuer, as a template, so a token's tid replaces it as for any authority
			template = strings.Replace(doc.Issuer, "/"+strings.ToLower(p.cfg.Tenant)+"/", "/"+microsoftTenantPlaceholder+"/", 1)
		}
		vc.SkipIssuerCheck = true
	}
	p.oauth = &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		Endpoint:     prov.Endpoint(),
		RedirectURL:  p.redirectURL,
		Scopes:       []string{gooidc.ScopeOpenID, "email", "profile"},
	}
	p.verifier = prov.Verifier(vc)
	p.issuerTemplate = template
	return p.oauth, p.verifier, nil
}

// checkIssuerTemplate accepts Microsoft's issuer template: one {tenantid} as a whole path segment, on the
// authority's scheme and host. With a tenant configured, the tenant's own issuer is accepted too (the discovery
// document of a tenant's authority names it).
func checkIssuerTemplate(template, authority, tenant string) error {
	bad := fmt.Errorf("oidc: the discovery document of %s names the issuer %q, not a template with %s: is this a Microsoft provider?",
		authority, template, microsoftTenantPlaceholder)
	switch {
	case strings.Count(template, microsoftTenantPlaceholder) == 1 && strings.Contains(template, "/"+microsoftTenantPlaceholder+"/"):
	case tenant != "" && strings.Count(template, "/"+strings.ToLower(tenant)+"/") == 1:
		template = strings.Replace(template, "/"+strings.ToLower(tenant)+"/", "/"+microsoftTenantPlaceholder+"/", 1)
	default:
		return bad
	}
	tu, err1 := url.Parse(strings.Replace(template, microsoftTenantPlaceholder, "t", 1))
	au, err2 := url.Parse(authority)
	if err1 != nil || err2 != nil || tu.Scheme != au.Scheme || tu.Host != au.Host || tu.RawQuery != "" || tu.Fragment != "" {
		return bad
	}
	return nil
}

// AuthURL returns the provider's authorization URL for a sign-in with state, nonce and the PKCE verifier.
func (p *Provider) AuthURL(state, nonce, verifier string) (string, error) {
	oc, _, err := p.discover()
	if err != nil {
		return "", err
	}
	opts := []oauth2.AuthCodeOption{
		oauth2.S256ChallengeOption(verifier),
		gooidc.Nonce(nonce),
		oauth2.SetAuthURLParam("prompt", "select_account"),
	}
	if len(p.cfg.AllowedDomains) == 1 {
		// a hint only; the callback checks the domain
		hint := "hd" // Google preselects the Workspace domain
		if p.microsoft() {
			hint = "domain_hint"
		}
		opts = append(opts, oauth2.SetAuthURLParam(hint, strings.TrimSpace(p.cfg.AllowedDomains[0])))
	}
	return oc.AuthCodeURL(state, opts...), nil
}

// AdminConsentURL returns the address at which an administrator of a Microsoft tenant approves the app for the
// whole organization (Microsoft answers the callback with admin_consent=True); "" for other providers.
func (p *Provider) AdminConsentURL(state string) string {
	if !p.microsoft() {
		return ""
	}
	q := url.Values{
		"client_id":    {p.cfg.ClientID},
		"scope":        {strings.Join([]string{gooidc.ScopeOpenID, "email", "profile"}, " ")},
		"redirect_uri": {p.redirectURL},
		"state":        {state},
	}
	return strings.TrimRight(p.cfg.Issuer, "/") + "/adminconsent?" + q.Encode()
}

// idClaims are the claims of the ID token rportd uses. email_verified is a boolean, but some providers send it as
// a string.
type idClaims struct {
	Email         string          `json:"email"`
	EmailVerified json.RawMessage `json:"email_verified"`
	HostedDomain  string          `json:"hd"`
	// Microsoft
	TenantID string          `json:"tid"`
	ObjectID string          `json:"oid"`
	EDOV     json.RawMessage `json:"xms_edov"`
	// Acct is the optional claim acct: 0 for a member of the tenant, 1 for a guest.
	Acct json.RawMessage `json:"acct"`
	// IDP is who authenticated the user when not the issuer (guests); absent or the issuer for members.
	IDP string `json:"idp"`
	// PreferredUsername and Name are shown to say which account asks; never used to decide anything.
	PreferredUsername string `json:"preferred_username"`
	Name              string `json:"name"`
}

// shownText makes s fit to be shown: control and formatting characters out, at most 200 characters.
func shownText(s string) string { return ShownText(s, 200) }

// MaxDisplayName is the most characters of a display name shown (with "…" when cut): what an account calls itself
// is shown quoted and short, apart from its address and tenant, so a long one can't pass for them.
const MaxDisplayName = 64

// ShownText makes s fit to be shown: control and formatting characters out, at most limit characters (the last
// one "…" when cut).
func ShownText(s string, limit int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > limit {
		s = strings.TrimSpace(string(r[:limit-1])) + "…"
	}
	return s
}

// member reports whether the claims show a member (not a guest) of the token's tenant: acct is 0, and idp, if
// sent, is the issuer. Without acct nobody is known to be a member.
func (c idClaims) member(issuer string) bool {
	acct := strings.Trim(strings.TrimSpace(string(c.Acct)), `"`)
	return acct == "0" && (c.IDP == "" || c.IDP == issuer)
}

// truthy reads a boolean claim that some providers send as a string or a number: true, "true", "1" and 1 are true,
// anything else (absent included) is false.
func truthy(raw json.RawMessage) bool {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	return strings.EqualFold(s, "true") || s == "1"
}

// Exchange redeems the authorization code with the PKCE verifier and verifies the ID token (signature, issuer,
// audience, expiry and nonce). For Microsoft the issuer must be the template with the token's own tenant, the
// tenant a work or school one, and the identity is the tenant's issuer and the user's object id.
func (p *Provider) Exchange(ctx context.Context, code, verifier, nonce string) (*Identity, error) {
	oc, v, err := p.discover()
	if err != nil {
		return nil, err
	}
	// the request's cancellation, the provider's client
	ectx := gooidc.ClientContext(ctx, p.client)
	tok, err := oc.Exchange(ectx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("oidc: code exchange: %w", err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || raw == "" {
		return nil, errors.New("oidc: the token response has no id_token")
	}
	idt, err := v.Verify(ectx, raw)
	if err != nil {
		return nil, fmt.Errorf("oidc: ID token: %w", err)
	}
	if idt.Nonce == "" || idt.Nonce != nonce {
		return nil, ErrNonce
	}
	var c idClaims
	if err := idt.Claims(&c); err != nil {
		return nil, fmt.Errorf("oidc: ID token claims: %w", err)
	}
	id := &Identity{
		Issuer:        NormalizeIssuer(idt.Issuer),
		Subject:       idt.Subject,
		Email:         strings.TrimSpace(c.Email),
		EmailVerified: truthy(c.EmailVerified),
		HostedDomain:  c.HostedDomain,
		Provider:      p.cfg.ID,
		Group:         p.cfg.IssuerGroup(),
		Account:       shownText(c.PreferredUsername),
		DisplayName:   ShownText(c.Name, MaxDisplayName),
	}
	if id.Account == "" {
		id.Account = shownText(id.Email)
	}
	switch p.cfg.Type {
	case chconfig.OIDCTypeMicrosoft:
		if err := p.checkMicrosoft(idt.Issuer, c); err != nil {
			return nil, err
		}
		id.Subject = c.ObjectID
		id.TenantID = c.TenantID
		id.HostedDomain = ""
		// Microsoft sends no email_verified. It vouches for the email of a member of the token's tenant whose
		// domain the tenant verified (xms_edov); with tenant set (one company's server), also for a member's email
		// of a domain of allowed_domains. A guest's email never: for a guest, xms_edov says how the guest signed in,
		// and the inviting tenant's administrator sets the guest's mail. Not vouched for, the address is confirmed
		// by a code mailed to it before it links an account.
		member := c.member(idt.Issuer)
		listed := p.cfg.Tenant != "" && p.cfg.EmailDomainListed(id.Email)
		id.DomainVerified = id.Email != "" && member && (truthy(c.EDOV) || listed)
		id.EmailVerified = id.DomainVerified
		id.Linkable = id.DomainVerified
	case chconfig.OIDCTypeGoogle:
		id.Linkable = LinkableEmail(*id)
	default:
		// a generic provider vouches for the email it says it verified; otherwise the address is confirmed by a code
		id.Linkable = id.EmailVerified && id.Email != ""
	}
	return id, nil
}

// checkMicrosoft checks a Microsoft ID token's tenant and issuer (the signature, audience and expiry are checked).
func (p *Provider) checkMicrosoft(issuer string, c idClaims) error {
	if !guidRe.MatchString(c.TenantID) {
		return fmt.Errorf("%w: tid %q is not a tenant id", ErrIssuer, c.TenantID)
	}
	if !guidRe.MatchString(c.ObjectID) {
		return fmt.Errorf("%w: oid %q is not an object id", ErrIssuer, c.ObjectID)
	}
	if p.issuerTemplate == "" || issuer != strings.Replace(p.issuerTemplate, microsoftTenantPlaceholder, c.TenantID, 1) {
		return fmt.Errorf("%w: iss %q, tid %q", ErrIssuer, issuer, c.TenantID)
	}
	if strings.EqualFold(c.TenantID, chconfig.MicrosoftPersonalTenant) {
		return ErrPersonalAccount
	}
	if p.cfg.Tenant != "" && !strings.EqualFold(c.TenantID, p.cfg.Tenant) {
		return fmt.Errorf("%w: tid %q is not the tenant %s of this server", ErrOtherTenant, c.TenantID, p.cfg.Tenant)
	}
	return nil
}

// DomainAllowed reports whether the provider's allowed_domains let id sign in.
func (p *Provider) DomainAllowed(id Identity) bool {
	return p.cfg.DomainAllowed(id.Email, id.HostedDomain)
}
