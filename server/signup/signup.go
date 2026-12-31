// Package signup is self-service signup on a server on Postgres ([signup] enabled): a visitor gives an email, an
// organization name and a password, confirms the email through a single-use link, and gets a new organization with
// themself as its first administrator, on the trial plan. Organization administrators can export their
// organization's configuration and delete it (after a hold); platform operators list and approve signups and start,
// cancel or expedite deletions. Every action is written to the audit log of the system tenant.
//
// The storage is the Store interface (Postgres: storage/postgres/signup); organizations are created and suspended
// through operator.Service; plans and trials come from billing through Plans (StandInPlans until the plans exist).
// Standalone servers have none of it.
package signup

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/pohcee/procy-server/server/languages"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/tenant"
)

// Signup statuses.
const (
	StatusPending          = "pending"
	StatusExisting         = "existing"
	StatusVerifyEmail      = "verify_email"
	StatusVerified         = "verified"
	StatusAwaitingApproval = "awaiting_approval"
	StatusCreating         = "creating"
	StatusCompleted        = "completed"
	StatusDenied           = "denied"
	StatusExpired          = "expired"
)

// Deletion states.
const (
	DeletionPending  = "pending"
	DeletionDeleting = "deleting"
	DeletionCanceled = "canceled"
	DeletionDone     = "done"
)

// Audit log applications and actions, written in the system tenant.
const (
	AuditApplicationSignup   = "signup"
	AuditApplicationDeletion = "organization.deletion"
	AuditApplicationExport   = "organization.export"
	AuditActionRequest       = "request"
	AuditActionVerify        = "verify"
	AuditActionCreate        = "create"
	AuditActionApprove       = "approve"
	AuditActionDeny          = "deny"
	AuditActionCancel        = "cancel"
	AuditActionExpedite      = "expedite"
	AuditActionDelete        = "delete"
	AuditActionExport        = "export"
	AuditActionTakeOver      = "take_over"
	AuditActionVerifyEmail   = "verify_email"
)

var (
	// ErrInvalid: the input is not valid; wrapped with the reason.
	ErrInvalid = errors.New("invalid input")
	// ErrPassword: the password is refused (too short, too long or too guessable). Errors wrapping it are also
	// ErrInvalid.
	ErrPassword = errors.New("the password is not accepted")
	// ErrCaptcha: the captcha was not solved.
	ErrCaptcha = errors.New("the captcha check failed")
	// ErrDomain: the email domain is not accepted.
	ErrDomain = errors.New("this email domain is not accepted for signup")
	// ErrRateLimited: too many signups from this address, domain or email today.
	ErrRateLimited = errors.New("too many signups; try again tomorrow")
	// ErrToken: the link is unknown, used or expired.
	ErrToken = errors.New("the link is not valid: it was used already or it expired")
	// ErrNotFound: no such signup or deletion.
	ErrNotFound = errors.New("not found")
	// ErrConflict: the signup or the organization is not in a state that allows this.
	ErrConflict = errors.New("conflict")
	// ErrMail: the email could not be sent.
	ErrMail = errors.New("the email could not be sent")
	// ErrEmailSignupOff: [signup] oidc_only refuses signups by email (and links mailed before it was set).
	ErrEmailSignupOff = errors.New("signup by email is off: continue with single sign-on")
	// ErrAccountExists: the proven email has an account already (sign in instead). It is also ErrConflict.
	ErrAccountExists = fmt.Errorf("%w: this email address has an account; sign in instead", ErrConflict)
)

// Error codes of POST /signup/verify (the HTTP statuses are the ones of ErrInvalid and ErrToken).
const (
	// ErrCodeInvalidPassword: the password is refused; the link still works, try another password.
	ErrCodeInvalidPassword = "ERR_CODE_INVALID_PASSWORD" //nolint:gosec // an error code, not a credential
	// ErrCodeSignupLinkInvalid: the link is unknown, used or expired.
	ErrCodeSignupLinkInvalid = "ERR_CODE_SIGNUP_LINK_INVALID"
)

// passwordError is a refused password: it is both ErrInvalid and ErrPassword.
type passwordError struct{ reason string }

func (e passwordError) Error() string { return ErrInvalid.Error() + ": " + e.reason }

func (e passwordError) Is(target error) bool { return target == ErrInvalid || target == ErrPassword }

// Signup is one accepted signup request.
type Signup struct {
	ID             string     `json:"id" db:"id"`
	Email          string     `json:"email" db:"email"`
	Domain         string     `json:"domain" db:"domain"`
	RemoteIP       string     `json:"remote_ip" db:"remote_ip"`
	OrgName        string     `json:"organization_name" db:"org_name"`
	PasswordHash   string     `json:"-" db:"password_hash"`
	TokenHash      *string    `json:"-" db:"token_hash"`
	Status         string     `json:"status" db:"status"`
	CreatedAt      time.Time  `json:"created_at" db:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at" db:"expires_at"`
	VerifiedAt     *time.Time `json:"verified_at" db:"verified_at"`
	DecidedAt      *time.Time `json:"decided_at" db:"decided_at"`
	DecidedBy      string     `json:"decided_by" db:"decided_by"`
	Reason         string     `json:"reason" db:"reason"`
	OrganizationID *string    `json:"organization_id" db:"organization_id"`
	// Method is how the email was proven: MethodEmail (the emailed link), MethodGoogle, MethodMicrosoft or
	// MethodOIDC (a sign-in through that provider).
	Method string `json:"method" db:"method"`
	// MXFound: the email domain had a mail server when the signup was requested; nil when not looked up.
	MXFound *bool `json:"mx_found" db:"mx_found"`
	// The provider identity of a signup through a provider (MethodGoogle, MethodMicrosoft, MethodOIDC): pinned to
	// the account when the organization is created, and shown to the operators (Microsoft: the tenant id and the
	// object id name the person, the email is the tenant's to set). Empty for MethodEmail.
	IDPIssuer  string `json:"idp_issuer" db:"idp_issuer"`
	IDPSubject string `json:"idp_subject" db:"idp_subject"`
	IDPGroup   string `json:"-" db:"idp_group"`
	IDPTenant  string `json:"idp_tenant" db:"idp_tenant"`
	// EmailConfirmed: the provider didn't vouch for the email, a code mailed to it confirmed it.
	EmailConfirmed bool `json:"email_confirmed" db:"email_confirmed"`
	// Language is the language of the signup's emails, and the default of its organization ("de"; "": English).
	Language string `json:"language" db:"language"`

	// What the operators' queue shows (List only).
	// FreeMail: the domain is a large free mail provider (the domain checks below don't apply to it).
	FreeMail bool `json:"free_mail" db:"-"`
	// DomainCustomers counts the completed signups of the same domain (0 for free mail).
	DomainCustomers int `json:"domain_customers" db:"domain_customers"`
	// EmailDeniedBefore and DomainDeniedBefore count the other denied signups of the email and of the domain (0
	// for free mail).
	EmailDeniedBefore  int `json:"email_denied_before" db:"email_denied_before"`
	DomainDeniedBefore int `json:"domain_denied_before" db:"domain_denied_before"`
}

// lang is the language of the signup's emails.
func (s *Signup) lang() i18n.Lang { return i18n.Parse(s.Language).OrEnglish() }

// How the email of a signup was proven.
const (
	MethodEmail  = "email"
	MethodGoogle = "google"
	// MethodMicrosoft: a Microsoft sign-in whose tenant verified the email's domain, or whose address a mailed code
	// confirmed (EmailConfirmed).
	MethodMicrosoft = "microsoft"
	// MethodOIDC: a sign-in through another OpenID Connect provider that verified the email.
	MethodOIDC = "oidc"
)

// ProviderIdentity is the provider identity a signup through a provider proved its email with.
type ProviderIdentity struct {
	Issuer, Subject, Group, TenantID string
	// Confirmed: the provider didn't vouch for the email; a code mailed to it confirmed it.
	Confirmed bool
}

// Update changes a signup's status (and what goes with it). PasswordHash is cleared when ClearPassword.
type Update struct {
	Status         string
	VerifiedAt     *time.Time
	ExpiresAt      *time.Time
	DecidedAt      *time.Time
	DecidedBy      string
	Reason         string
	OrganizationID string
	// PasswordHash, when set, is stored (a signup waiting for approval keeps the password chosen at verify)
	PasswordHash  string
	ClearPassword bool
}

// Counts are the signups since a time from one IP, email domain and email.
type Counts struct {
	IP, Domain, Email int
}

// Deletion is a request to delete an organization.
type Deletion struct {
	ID               int64      `json:"id" db:"id"`
	OrganizationID   string     `json:"organization_id" db:"organization_id"`
	OrganizationName string     `json:"organization_name" db:"organization_name"`
	State            string     `json:"state" db:"state"`
	RequestedAt      time.Time  `json:"requested_at" db:"requested_at"`
	RequestedBy      string     `json:"requested_by" db:"requested_by"`
	Reason           string     `json:"reason" db:"reason"`
	DeleteAfter      time.Time  `json:"delete_after" db:"delete_after"`
	CancelTokenHash  *string    `json:"-" db:"cancel_token_hash"`
	PreviousStatus   string     `json:"previous_status" db:"previous_status"`
	FinishedAt       *time.Time `json:"finished_at" db:"finished_at"`
	FinishedBy       string     `json:"finished_by" db:"finished_by"`
	// CancelLinksSent is how many administrators were mailed a link to cancel (RequestDeletion only).
	CancelLinksSent int `json:"cancel_links_sent" db:"-"`
}

// AuditEntry is a signup or deletion action for the system tenant's audit log.
type AuditEntry struct {
	Time        time.Time
	Actor       operator.Actor
	Application string
	Action      string
	ID          string
	Request     any
}

// Store keeps signups and deletions (in the system tenant) and does what needs direct database access.
type Store interface {
	// CountSince counts the signups created at or after since from ip, in domain and for email. The ones for email
	// leave out those whose link certainly wasn't mailed (StatusExpired with ReasonNotMailed).
	CountSince(ctx context.Context, since time.Time, ip, domain, email string) (Counts, error)
	Insert(ctx context.Context, s Signup) error
	Get(ctx context.Context, id string) (*Signup, error)
	// List returns the newest signups first; status "" is every status. The rows carry the queue's counts
	// (DomainCustomers, EmailDeniedBefore, DomainDeniedBefore), not yet adjusted for free mail.
	List(ctx context.Context, status string, limit int) ([]Signup, error)
	// ClaimToken takes the unexpired signup in status whose token hash is tokenHash and makes its token unusable
	// (single use), atomically. ErrToken when there is none.
	ClaimToken(ctx context.Context, tokenHash, status string, now time.Time) (*Signup, error)
	// RestoreToken gives a claimed signup its token back (its creation failed and may be retried).
	RestoreToken(ctx context.Context, id, tokenHash string) error
	SetStatus(ctx context.Context, id string, u Update) error
	// Transition changes the status of signup id from from to to, atomically, and returns it; ErrNotFound when it
	// is not in from.
	Transition(ctx context.Context, id, from, to string) (*Signup, error)
	// Expire marks pending and awaiting signups whose expiry passed as expired and clears their passwords.
	Expire(ctx context.Context, now time.Time) (int, error)
	// AdminEmails returns the email addresses of the administrators of the organization, with their logins.
	AdminEmails(ctx context.Context, org string) ([]languages.Recipient, error)

	// AddDeletion records a pending deletion (a zero DeleteAfter is the database's now); ErrConflict when one is
	// pending or under way for the organization already.
	AddDeletion(ctx context.Context, d Deletion) (*Deletion, error)
	PendingDeletion(ctx context.Context, org string) (*Deletion, error)
	DeletionByCancelToken(ctx context.Context, tokenHash string) (*Deletion, error)
	// FinishDeletion sets the state (canceled or done) of a pending deletion; ErrNotFound when none is pending.
	FinishDeletion(ctx context.Context, org, state, by string, at time.Time) (*Deletion, error)
	// SetDeleteAfter moves the date of a pending deletion; a zero time is now by the database clock.
	SetDeleteAfter(ctx context.Context, org string, at time.Time) error
	// ClaimDeletion moves the deletion of org to deleting, atomically, when it is pending and due and the
	// organization suspended, or returns it when it is deleting already; ErrNotFound otherwise.
	ClaimDeletion(ctx context.Context, org string) (*Deletion, error)
	// DueDeletions are the pending deletions whose date is at or before now, and those under way.
	DueDeletions(ctx context.Context, now time.Time) ([]Deletion, error)
	ListDeletions(ctx context.Context, state string, limit int) ([]Deletion, error)
	// DeleteOrganization deletes the tenant org of a claimed deletion and marks the deletion done, in one
	// transaction.
	DeleteOrganization(ctx context.Context, org, by string, at time.Time) error

	// Export returns the configuration of the organization, without secrets.
	Export(ctx context.Context, org string) (*Export, error)

	Audit(ctx context.Context, e AuditEntry) error
}

// Account is what signup knows of the account of a login (migration 1400: one account per login, a member of
// several organizations).
type Account struct {
	Exists bool
	// Verified: the owner of the mailbox named by the login proved it (a signup or an email confirmation).
	Verified bool
	// PasswordExpired: the password was generated by an administrator and never replaced.
	PasswordExpired bool
}

// TakeOver reports whether the owner of the mailbox may take the account over at signup: nobody proved to own it
// (an administrator created it). Proving the mailbox is a stronger claim to an email login than holding its
// password; the account's memberships become invitations its owner accepts or declines.
func (a Account) TakeOver() bool { return a.Exists && !a.Verified }

// Accounts are the accounts signup creates, verifies and takes over.
type Accounts interface {
	Account(ctx context.Context, login string) (Account, error)
	// SetPasswordHash sets the password of login, a member of org, from a bcrypt hash.
	SetPasswordHash(ctx context.Context, org, login, hash string) error
	// MarkVerified records that the owner of the mailbox login names proved it.
	MarkVerified(ctx context.Context, login string) error
	// TakeOver gives an account that TakeOver() allows to the mailbox owner, in one transaction: it joins org (just
	// created) as an administrator, its other memberships become invitations, its sessions and API tokens end,
	// and it gets the password from hash, no TOTP, 2FA to the email and its email verified. false when the account
	// doesn't qualify (any more).
	TakeOver(ctx context.Context, login, hash, org string) (bool, error)
}

// Plans is what signup needs from billing (billing-plans stream): the plan and limits of a new organization, and
// closing its billing when it is deleted.
type Plans interface {
	// StartOrganization puts a new organization on the trial plan (or the default plan without a trial), applies
	// the plan's limits for an organization without a payment method, and says whether the user must go to
	// checkout before using it.
	StartOrganization(ctx context.Context, by operator.Actor, org string) (*PlanStart, error)
	// DeletionRequested is called when the organization's deletion is requested: cancel its subscription and
	// report the final usage.
	DeletionRequested(ctx context.Context, by operator.Actor, org string) error
	// BeforeDelete is called just before the organization's data is deleted: detach the billing records that are
	// kept for accounting.
	BeforeDelete(ctx context.Context, org string) error
}

// PlanStart is the plan a new organization starts on.
type PlanStart struct {
	Plan string `json:"plan"`
	// BillingStatus is "trial", or the status of the default plan ("paying" for a free plan)
	BillingStatus    string     `json:"billing_status"`
	TrialEndsAt      *time.Time `json:"trial_ends_at,omitempty"`
	CheckoutRequired bool       `json:"checkout_required"`
}

// Shredder destroys the vault key of a tenant (vaultkms.Provider). nil when the vault uses a passphrase: its values
// are deleted with the tenant.
type Shredder interface {
	Shred(ctx context.Context, tid tenant.ID) error
}

// Mailer sends a plain text email, once. A failure that has the method NextTry(tried int) (time.Duration, bool) of
// rmailer.NotSentError means that the email certainly wasn't accepted and may be sent again.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Captcha checks the response of a captcha widget.
type Captcha interface {
	Verify(ctx context.Context, response, remoteIP string) error
}

// Export is the configuration of an organization, without secrets (no passwords, TOTP secrets, API tokens, client
// credentials, vault values or keys of storage locations).
type Export struct {
	Format       string         `json:"format"`
	Organization map[string]any `json:"organization"`
	ExportedAt   time.Time      `json:"exported_at"`
	Users        []any          `json:"users"`
	UserGroups   []any          `json:"user_groups"`
	Clients      []any          `json:"clients"`
	ClientGroups []any          `json:"client_groups"`
	// settings of devices kept on the server: device profiles, and the devices' own
	DeviceProfiles []any `json:"device_profiles"`
	DeviceSettings []any `json:"device_settings"`
	Tunnels        []any `json:"stored_tunnels"`
	Doors          []any `json:"doors"`
	// direct connections: the organization's setting (one row or none) and the devices'
	DirectConnections []any `json:"direct_connections"`
	DirectDevices     []any `json:"direct_devices"`
	// cloud storage: locations (without their keys), copies, cloud drives and backups (not their sets: the bucket has
	// them)
	StorageLocations []any `json:"storage_locations"`
	StorageCopies    []any `json:"storage_copies"`
	StorageDrives    []any `json:"storage_drives"`
	StorageBackups   []any `json:"storage_backups"`
	Schedules        []any `json:"schedules"`
	Library          []any `json:"library"`
}

// ExportFormat names the export's format and version.
const ExportFormat = "procy-organization-export/1"
