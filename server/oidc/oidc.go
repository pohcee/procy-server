// Package oidc is OpenID Connect sign-in ("Sign in with Google", "Sign in with Microsoft", others): the providers (discovery, the authorization code
// flow with PKCE, ID token verification), the storage of pending sign-ins and of the identities pinned to accounts,
// and the sign-in policy of memberships and organizations. The HTTP handlers live with the other login handlers in
// the server package; the Postgres storage in storage/postgres/oidc, the standalone one (SQLite) here.
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/netip"
	"strings"
	"time"
)

// Lifetimes of the pending sign-in (from GET /oidc/login to the callback) and of the sign-in code the callback hands
// to the web UI (until POST /oidc/token).
const (
	LoginTTL  = 10 * time.Minute
	TicketTTL = 5 * time.Minute
)

var (
	// ErrNotFound: no such pending sign-in or sign-in code.
	ErrNotFound = errors.New("oidc: not found")
	// ErrExpired: the sign-in code expired or was used already.
	ErrExpired = errors.New("oidc: sign-in code expired or used")
	// ErrUnknownAccount: no account has the identity's email (accounts are never created by a sign-in).
	ErrUnknownAccount = errors.New("oidc: no account with this email")
	// ErrAmbiguous: several logins match the email when case is ignored.
	ErrAmbiguous = errors.New("oidc: several accounts match this email")
	// ErrMismatch: the account matching the email is pinned to a different identity of the same issuer.
	ErrMismatch = errors.New("oidc: the account is linked to a different identity")
	// ErrNotLinkable: the identity isn't pinned and may not be pinned (Identity.Linkable).
	ErrNotLinkable = errors.New("oidc: the email of this account can't be linked")
	// ErrNoSuchUser: the login is not a member of the organization.
	ErrNoSuchUser = errors.New("oidc: no such user")
	// ErrOtherProvider: the account the email matches signs in through another provider already: a second one is
	// linked from a session of the account (Connect), never by email.
	ErrOtherProvider = errors.New("oidc: the account is linked to another provider")
	// ErrConfirmFirst: the account the email matches has identities only of providers no longer configured; its
	// address must be confirmed by an emailed code (Identity.Confirmed) before the email links it.
	ErrConfirmFirst = errors.New("oidc: the address must be confirmed first")
	// ErrOtherBrowser: the confirmation exists, but this browser didn't start it (or its binding cookie expired):
	// refused, but not a guessed token.
	ErrOtherBrowser = errors.New("oidc: started in another browser")
	// ErrLimited: too many confirmations were started (ConfirmationLimits).
	ErrLimited = errors.New("oidc: too many confirmations")
	// ErrWrongCode: the confirmation code is wrong; attempts remain.
	ErrWrongCode = errors.New("oidc: wrong confirmation code")
)

// Confirmations of an address a provider didn't vouch for.
const (
	// ConfirmationTTL is how long a mailed code is valid.
	ConfirmationTTL = 10 * time.Minute
	// ConfirmationAttempts is how many codes may be tried for one confirmation.
	ConfirmationAttempts = 5
	// ConfirmationWindow is the window of the rate limits (ConfirmationCounts).
	ConfirmationWindow = time.Hour
	// ConnectTTL is how long a connection may take from the profile to the provider and back.
	ConnectTTL = 10 * time.Minute
)

// Ticket purposes.
const (
	// PurposeSignIn is a sign-in code for POST /oidc/token.
	PurposeSignIn = ""
	// PurposeConnectStart starts connecting a provider to the account of a session (GET /oidc/login?connect=).
	PurposeConnectStart = "connect_start"
	// PurposeConnect is a connected identity waiting for the session that started it to accept it.
	PurposeConnect = "connect"
)

// NormalizeEmail returns email in the one form emails are compared in: ASCII lower case. ok is false for an email
// with any non-ASCII character (look-alike letters such as the Kelvin sign that Unicode case folding maps to ASCII
// ones); such an email matches no account.
func NormalizeEmail(email string) (normalized string, ok bool) {
	b := []byte(strings.TrimSpace(email))
	for i, c := range b {
		switch {
		case c >= 0x7f || c < 0x20:
			return "", false
		case 'A' <= c && c <= 'Z':
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b), len(b) > 0
}

// Resolution is the account Resolve found for an identity.
type Resolution struct {
	Username string
	// Pinned: the identity is pinned to the account already (not a first sign-in).
	Pinned bool
	// Linked: Resolve pinned the identity to the account now.
	Linked bool
}

// Confirmation is a pending confirmation of an address: the identity of a sign-in whose provider didn't vouch for
// its email, waiting for the code mailed to the address. The token (held by the web UI) and the code are stored as
// hashes only; BindingHash ties it to the browser that started the sign-in.
type Confirmation struct {
	TokenHash   string `db:"token_hash"`
	CodeHash    string `db:"code_hash"`
	BindingHash string `db:"binding_hash"`
	Provider    string `db:"provider"`
	Issuer      string `db:"issuer"`
	Subject     string `db:"subject"`
	Email       string `db:"email"`
	Group       string `db:"issuer_group"`
	TenantID    string `db:"idp_tenant"`
	ReturnTo    string `db:"return_to"`
	IP          string `db:"ip"`
	// Account and DisplayName: the provider account's sign-in name (or address) and display name, as the provider
	// sent them: what the code page and the email show of the account asking.
	Account     string     `db:"account"`
	DisplayName string     `db:"display_name"`
	Attempts    int        `db:"attempts"`
	CreatedAt   time.Time  `db:"created_at"`
	ExpiresAt   time.Time  `db:"expires_at"`
	UsedAt      *time.Time `db:"used_at"`
}

// Identity returns the identity c confirms the email of (Linkable: the address is the person's).
func (c Confirmation) Identity() Identity {
	return Identity{Issuer: c.Issuer, Subject: c.Subject, Email: c.Email, EmailVerified: true, Linkable: true, Provider: c.Provider,
		Group: c.Group, TenantID: c.TenantID, Account: c.Account, DisplayName: c.DisplayName, Confirmed: true}
}

// ConfirmationCode returns the hash a code is stored as: with the token, so equal codes never hash alike.
func ConfirmationCode(token, code string) string { return Hash(token + "\x00" + code) }

// ConfirmationLimits are the most confirmations started since Since: per address, per provider identity, per client
// address (ConfirmationIP).
type ConfirmationLimits struct {
	Since               time.Time
	Email, Identity, IP int
}

// ConfirmationIP is the key a client address counts under for the limits: an IPv6 address by its /64 (one
// subscriber's network), an IPv4 address as it is.
func ConfirmationIP(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap()
	if a.Is4() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return ip
	}
	return p.String()
}

// Identity is a verified sign-in at the provider.
type Identity struct {
	Issuer        string
	Subject       string
	Email         string
	EmailVerified bool
	// HostedDomain is Google's hd claim (the Workspace domain), "" for none.
	HostedDomain string
	// Linkable: the identity may be pinned to the account its email matches. Only identities whose email the
	// provider vouches for are (see LinkableEmail; Microsoft: DomainVerified); an identity pinned already signs in
	// regardless.
	Linkable bool
	// Provider is the id of the provider of [oidc] the sign-in went through.
	Provider string
	// Group is the provider's issuer group (chconfig.OIDCProvider.IssuerGroup): an account has at most one identity
	// pinned per group.
	Group string
	// TenantID is Microsoft's tid ("" for other providers).
	TenantID string
	// Account and DisplayName: the account's sign-in name (preferred_username, else the email) and name claim, to
	// show which account is asking; never used to decide anything.
	Account, DisplayName string
	// DomainVerified is Microsoft's xms_edov: the tenant verified the domain of Email.
	DomainVerified bool
	// Confirmed: the provider didn't vouch for Email, a code mailed to it confirmed it (Confirmation.Identity).
	Confirmed bool
	// ReleasedLink: the sign-in went through the legacy provider (chconfig.OIDCConfig.LegacyProvider), which vouches
	// for Email by the released version's rules (EmailVerified, LinkableEmail). An account whose identities are all
	// of providers no longer configured, every one pinned by the released version (no issuer group), is then linked
	// by the email as that version did, without a code: an unchanged configuration keeps its sign-ins. A pin of this
	// version (it has a group), or another provider, still needs Confirmed.
	ReleasedLink bool
}

// googleIssuer is Google's issuer; its consumer accounts may carry an email of another domain that the account
// holder verified once and may no longer control. Google's ID tokens may name it without the scheme
// (googleIssuerBare), and the released version pinned identities under the issuer as the token had it.
const (
	googleIssuer     = "https://accounts.google.com"
	googleIssuerBare = "accounts.google.com"
)

// NormalizeIssuer returns the one form an issuer is compared in: Google's with https:// (its tokens may leave it out).
func NormalizeIssuer(issuer string) string {
	if issuer == googleIssuerBare {
		return googleIssuer
	}
	return issuer
}

// issuerForms returns the forms issuer may have been pinned under (Google's with and without the scheme).
func issuerForms(issuer string) (string, string) {
	if NormalizeIssuer(issuer) == googleIssuer {
		return googleIssuer, googleIssuerBare
	}
	return issuer, issuer
}

// PinGroupSQL is the SQL expression of the group of a pinned identity: its issuer_group, else (pinned by the released
// version) its issuer, Google's in one form.
const PinGroupSQL = `CASE coalesce(nullif(issuer_group, ''), issuer) WHEN 'accounts.google.com' THEN 'https://accounts.google.com'
	ELSE coalesce(nullif(issuer_group, ''), issuer) END`

// LinkableEmail reports whether a first sign-in of id may pin it by its email. For Google, only accounts whose email
// Google manages: a Workspace account (hd claim) or a Gmail address. Other issuers are trusted with email_verified.
func LinkableEmail(id Identity) bool {
	if id.Issuer != googleIssuer {
		return true
	}
	if id.HostedDomain != "" {
		return true
	}
	at := strings.LastIndex(id.Email, "@")
	if at < 0 {
		return false
	}
	switch strings.ToLower(id.Email[at+1:]) {
	case "gmail.com", "googlemail.com":
		return true
	}
	return false
}

// Login is a pending sign-in: created by GET /oidc/login, taken (once) by the callback. The state and the browser
// binding are stored as hashes only.
type Login struct {
	StateHash   string    `db:"state_hash"`
	Nonce       string    `db:"nonce"`
	Verifier    string    `db:"verifier"`
	BindingHash string    `db:"binding_hash"`
	ReturnTo    string    `db:"return_to"`
	ExpiresAt   time.Time `db:"expires_at"`
	// Provider is the id of the provider the sign-in went to; the callback takes the provider from here, never from
	// the request. "" (written by an earlier release) is the first provider.
	Provider string `db:"provider"`
	// ConnectUser and ConnectSession: a connection of a provider to the account of a session (Connect in the
	// profile), not a sign-in; "" for a sign-in.
	ConnectUser    string `db:"connect_user"`
	ConnectSession int64  `db:"connect_session"`
}

// Ticket is a finished sign-in waiting for POST /oidc/token: a one-time code (stored as a hash) naming the login.
type Ticket struct {
	CodeHash string `db:"code_hash"`
	Username string `db:"username"`
	// BindingHash is the browser binding of the sign-in: the code is traded only by the browser that started it.
	BindingHash string    `db:"binding_hash"`
	ExpiresAt   time.Time `db:"expires_at"`
	// Provider is the provider the sign-in went through ("" from an earlier release: the first provider).
	Provider string `db:"provider"`
	// Purpose is PurposeSignIn, PurposeConnectStart or PurposeConnect.
	Purpose string `db:"purpose"`
	// SessionID is the session a connection belongs to (connect purposes).
	SessionID int64  `db:"session_id"`
	ReturnTo  string `db:"return_to"`
	// The identity a connection pins (PurposeConnect).
	IDIssuer  string `db:"id_issuer"`
	IDSubject string `db:"id_subject"`
	IDEmail   string `db:"id_email"`
	IDGroup   string `db:"id_group"`
	IDTenant  string `db:"id_tenant"`
	// IDAccount and IDName: the provider account's sign-in name (or address) and display name, to show it.
	IDAccount string `db:"id_account"`
	IDName    string `db:"id_name"`
}

// PinnedIdentity is a provider identity pinned to an account.
type PinnedIdentity struct {
	Issuer string `db:"issuer"`
	// Group is the identity's issuer group (the provider's configured issuer; the issuer for one pinned by an
	// earlier release).
	Group       string     `db:"issuer_group"`
	Email       string     `db:"email"`
	LinkedAt    time.Time  `db:"linked_at"`
	LastLoginAt *time.Time `db:"last_login_at"`
}

// Store keeps pending sign-ins, sign-in codes and the identities pinned to accounts. Every node of a cluster uses
// the same store, so any node handles any step.
type Store interface {
	// SaveLogin stores a pending sign-in (and may delete expired ones).
	SaveLogin(ctx context.Context, l Login) error
	// TakeLogin removes and returns the pending sign-in of stateHash; ErrNotFound when there is none or it expired.
	// A state is taken at most once.
	TakeLogin(ctx context.Context, stateHash string, now time.Time) (*Login, error)
	// SaveTicket stores a sign-in code.
	SaveTicket(ctx context.Context, t Ticket) error
	// GetTicket returns the sign-in code codeHash: ErrNotFound when it never existed, ErrExpired when it expired or
	// was used.
	GetTicket(ctx context.Context, codeHash string, now time.Time) (*Ticket, error)
	// UseTicket marks the sign-in code used; ErrExpired when it was used (or expired) meanwhile.
	UseTicket(ctx context.Context, codeHash string, now time.Time) error
	// Resolve returns the login of id: the account id is pinned to, else (id.Linkable) the one account whose login
	// equals the email in ASCII lower case (NormalizeEmail), which it pins id to when pin is true
	// (ErrNotLinkable, ErrUnknownAccount, ErrAmbiguous, ErrMismatch otherwise). An account has at most one identity
	// per issuer and per group (id.Group; "" is the issuer), and an email links an account only while it has no
	// identity of another group (ErrOtherProvider, with the Resolution's Username set). Only identities of groups
	// (configured providers) count for that; nil counts all. An account whose identities are all of other groups
	// is linked by the email only when id.Confirmed (else ErrConfirmFirst, with the Username set): removing a
	// provider never lets a provider vouching more weakly take its accounts by email.
	Resolve(ctx context.Context, id Identity, pin bool, groups []string) (Resolution, error)
	// Link pins id to username whatever its email (a connection from a session of the account): ErrMismatch when
	// id is pinned to another account or username has another identity of id's group. Linking an identity pinned
	// to username already is no error.
	Link(ctx context.Context, username string, id Identity) error
	// ReserveConfirmation stores the pending confirmation c unless, among those started since l.Since, l.Email have
	// c's address (when it has one), l.Identity c's identity, or l.IP c.IP (ErrLimited). The count and the insert
	// are one step for every node: parallel requests never pass a limit. It may delete confirmations used or
	// expired a day ago.
	ReserveConfirmation(ctx context.Context, c Confirmation, l ConfirmationLimits) error
	// GetConfirmation returns the confirmation tokenHash for the browser bindingHash while it can be used:
	// ErrOtherBrowser when another browser asks, ErrNotFound when there is none, or it expired or was used.
	GetConfirmation(ctx context.Context, tokenHash, bindingHash string, now time.Time) (*Confirmation, error)
	// SetConfirmationEmail sets the address of a confirmation the provider sent none for (typed by the person) and
	// the hash of the code mailed to it, once, and returns the confirmation: ErrOtherBrowser when another browser
	// asks, ErrNotFound when there is none, it has an address already, or it expired or was used. Like ReserveConfirmation, in one step,
	// ErrLimited when l.Email others have the address, l.Identity others its identity, or l.IP others come from ip
	// (the address of the request typing it).
	SetConfirmationEmail(ctx context.Context, tokenHash, bindingHash, email, codeHash, ip string, now time.Time,
		l ConfirmationLimits) (*Confirmation, error)
	// TryConfirmation checks the code of the confirmation tokenHash (codeHash: ConfirmationCode) from the browser
	// bindingHash: the confirmation, used, when it is right; ErrWrongCode with the attempts left when it isn't;
	// ErrExpired when it expired, was used, or has no attempts left; ErrNotFound when there is none; ErrOtherBrowser
	// when another browser asks (no attempt is counted then).
	TryConfirmation(ctx context.Context, tokenHash, bindingHash, codeHash string, now time.Time) (*Confirmation, int, error)
	// Linked returns the groups (see Identity.Group) of the identities pinned to each of usernames; a username with
	// none is absent.
	Linked(ctx context.Context, usernames []string) (map[string][]string, error)
	// Identities returns the identities pinned to username.
	Identities(ctx context.Context, username string) ([]PinnedIdentity, error)
	// Unlink removes the identities of group ("" for all) pinned to username (a member of the tenant of ctx on
	// Postgres); the next sign-in pins again.
	Unlink(ctx context.Context, username, group string) error

	// SaveCLILogin stores a CLI sign-in and deletes those expired for longer than CLILoginGrace; ErrConflict when its
	// device or user code is in use.
	SaveCLILogin(ctx context.Context, l CLILogin) error
	// CLILoginByUserCode returns the CLI sign-in of userCodeHash, in any state; ErrNotFound when there is none.
	CLILoginByUserCode(ctx context.Context, userCodeHash string) (*CLILogin, error)
	// DecideCLILogin approves or denies the pending CLI sign-in of userCodeHash: ErrNotFound when there is none,
	// ErrExpired when it expired, ErrDecided when it was approved or denied already.
	DecideCLILogin(ctx context.Context, userCodeHash string, d CLIDecision, now time.Time) error
	// PollCLILogin returns the CLI sign-in of deviceCodeHash and whether this poll came too soon after the last
	// accepted one (CLIPollTooSoon, on the store's clock: the database's on Postgres, so the nodes' clocks don't
	// matter). An accepted poll is recorded as the last poll; one too soon writes nothing. ErrNotFound when there is
	// none.
	PollCLILogin(ctx context.Context, deviceCodeHash string) (l *CLILogin, tooSoon bool, err error)
	// UseCLILogin consumes the approved CLI sign-in of deviceCodeHash (its session is issued once); ErrExpired when it
	// is not approved, was denied, used or expired.
	UseCLILogin(ctx context.Context, deviceCodeHash string, now time.Time) error
	// EndSignIns makes the CLI sign-ins that username approved for the organization tenantID useless, if their
	// session wasn't issued yet. With tenantID "" it does so for every organization, and for sign-in codes too.
	EndSignIns(ctx context.Context, username, tenantID string) error
}

// Method is how a member of an organization may sign in.
type Method string

// Sign-in methods of a membership.
const (
	MethodBoth     Method = "both"
	MethodPassword Method = "password"
	MethodOIDC     Method = "oidc"
	// MethodService is a service account: it never signs in (no password, no OIDC, no sessions) and uses API
	// tokens only, which the organization's administrators manage.
	MethodService Method = "service"
)

// ParseMethod validates s.
func ParseMethod(s string) (Method, error) {
	switch m := Method(s); m {
	case MethodBoth, MethodPassword, MethodOIDC, MethodService:
		return m, nil
	}
	return "", fmt.Errorf("sign_in must be %q, %q, %q or %q, not %q", MethodBoth, MethodPassword, MethodOIDC, MethodService, s)
}

// Policy is the sign-in policy of one membership.
type Policy struct {
	// System: the membership is in the platform operators' organization, which signs in through OIDC only.
	System bool
	// RequireOIDC: the organization requires OIDC sign-in.
	RequireOIDC bool
	// Method is the membership's own setting ("" is MethodBoth).
	Method Method
}

// PasswordAllowed reports whether the membership may sign in with a password.
func (p Policy) PasswordAllowed() bool {
	return !p.System && !p.RequireOIDC && p.Method != MethodOIDC && p.Method != MethodService
}

// OIDCAllowed reports whether the membership may sign in through OIDC: never for a service account, always where
// OIDC is required, otherwise unless the member is set to password only.
func (p Policy) OIDCAllowed() bool {
	if p.Method == MethodService {
		return false
	}
	return p.System || p.RequireOIDC || p.Method != MethodPassword
}

// Service reports whether the membership is a service account (API tokens only).
func (p Policy) Service() bool {
	return p.Method == MethodService
}

// Policies stores the sign-in settings (Postgres). Standalone servers have none: every user is MethodBoth.
type Policies interface {
	// Policy returns the settings of username in the tenant of ctx (System is left to the caller).
	Policy(ctx context.Context, username string) (Policy, error)
	// RequireOIDC reports whether the tenant of ctx requires OIDC sign-in.
	RequireOIDC(ctx context.Context) (bool, error)
	// SetRequireOIDC sets it for the tenant of ctx (an organization's administrator).
	SetRequireOIDC(ctx context.Context, require bool) error
	// SetMethod sets the method of username in the tenant of ctx; ErrNoSuchUser when it is not a member.
	SetMethod(ctx context.Context, username string, m Method) error
	// Methods returns the method of every member of the tenant of ctx.
	Methods(ctx context.Context) (map[string]Method, error)
}

// RandomToken returns a random URL-safe token of 32 bytes.
func RandomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("oidc: random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Hash is how states, browser bindings and sign-in codes are stored: hex SHA-256.
func Hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// laterCodePrefix starts the codes (sign-in codes of a provider other than the first, connections) that a server of
// the previous release must not find: it looks a code up by Hash(code), TicketHash differs for these.
const laterCodePrefix = "l."

// LaterCode returns a one-time code that only servers with several providers find (TicketHash).
func LaterCode() (string, error) {
	t, err := RandomToken()
	return laterCodePrefix + t, err
}

// TicketHash is the hash a ticket's code is stored as.
func TicketHash(code string) string {
	if strings.HasPrefix(code, laterCodePrefix) {
		return Hash("later\x00" + code)
	}
	return Hash(code)
}

// RandomDigits returns n random decimal digits (an emailed confirmation code).
func RandomDigits(n int) (string, error) {
	b := make([]byte, n)
	for i := range b {
		v, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", fmt.Errorf("oidc: random: %w", err)
		}
		b[i] = "0123456789"[v.Int64()]
	}
	return string(b), nil
}
