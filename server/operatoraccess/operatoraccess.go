// Package operatoraccess tells an organization's administrators of every way a platform operator (a member of the
// system organization) gains access to the organization's data or devices: an operator's membership (joining it, or
// accepting an invitation), more groups on it, a member who becomes an operator, any membership or invitation the
// operator API makes (for any login), a device an operator moves out of the organization or into it, an operator's
// download of the organization's export, a member the operator API removes (told to that member as well, and
// counted so that removing every administrator first doesn't leave nobody to tell), and an operator's change of how
// another member signs in (told to that member as well). Administrators an operator pushed out (removed, demoted or
// renamed) in the last 30 days keep being told while no independent administrator is left (migration 2330).
//
// The database writes a Notice in the transaction that makes the change (Postgres migration 2330), so no code path
// skips it and an operator who removes themselves again doesn't undo it. A Worker on each API node sends the notices:
// an entry in the organization's audit log, and an email to the administrators the organization had before the
// change (apart from the login) through the server's notifications ([smtp]), at least once. The email never holds up
// the change. Operators can't turn it off. Standalone servers have no operators and none of this.
//
// The operators themselves are told the same way when an operator is added, invited, renamed or removed (notices of
// SystemOrganization, migration 2440): every other operator, and the operator removed.
package operatoraccess

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// Kinds of Notice.
const (
	// KindJoined: the operator became a member of the organization.
	KindJoined = "joined"
	// KindGroups: groups were added to the operator's membership.
	KindGroups = "groups"
	// KindOperator: a member of the organization became an operator.
	KindOperator = "operator"
	// KindAdded: the operator API added a login that is no operator (directly, or by an invitation it accepted).
	KindAdded = "added"
	// KindInvited: the operator API invited a login.
	KindInvited = "invited"
	// KindMoved: an operator moved a device out of the organization.
	KindMoved = "moved"
	// KindMovedIn: an operator moved a device into the organization (from one it isn't told).
	KindMovedIn = "moved_in"
	// KindRemoved: the operator API (rportd org remove-admin) removed the member.
	KindRemoved = "removed"
	// KindExported: an operator downloaded the organization's export.
	KindExported = "exported"
	// KindAccount: an operator changed how a member signs in (Notice.Changes).
	KindAccount = "account"
)

// Changes of a KindAccount Notice.
const (
	ChangeLogin               = "login"
	ChangePassword            = "password"
	ChangeSecondFactor        = "second_factor"
	ChangeSecondFactorAddress = "second_factor_address"
	ChangeSignInMethod        = "sign_in_method"
	ChangeIdentity            = "identity"
	ChangeToken               = "token"
	ChangeSSHKey              = "ssh_key"
)

// Changes of a KindAccount Notice about an AI agent (agent access): its Operator is the agent's requester name
// ("agent:<name>/<id>"), and it goes to the administrators only. Migration 2300 of Postgres writes them.
const (
	// ChangeAgent: the agent was made or deleted, renamed, turned on or off, or its limits changed.
	ChangeAgent = "agent"
	// ChangeAgentToken: a token of the agent was made or revoked.
	ChangeAgentToken = "agent_token"
	// ChangeAgentTool: a tool was published to the agent, changed or withdrawn.
	ChangeAgentTool = "agent_tool"
	// ChangeAgentAccess: agent access was turned on or off in the organization.
	ChangeAgentAccess = "agent_access"
)

// agentChange reports whether c is a change of an AI agent.
func agentChange(c string) bool {
	return c == ChangeAgent || c == ChangeAgentToken || c == ChangeAgentTool || c == ChangeAgentAccess
}

// States of a Notice.
const (
	// StatePending: the email waits for its (next) try.
	StatePending = "pending"
	// StateDispatched: the email is in the notifications queue; its outcome is checked in the notification log.
	StateDispatched = "dispatched"
	StateSent       = "sent"
	// StateFailed: the email failed MaxTries times.
	StateFailed = "failed"
	// StateNoMail: the server has no usable [smtp]; nothing was sent.
	StateNoMail = "no_mail"
	// StateNoRecipients: the organization had no other administrator whose login is an email address.
	StateNoRecipients = "no_recipients"
	// StateNoChange: groups were rewritten without adding any, nor an operator taking any (no audit entry, no
	// email).
	StateNoChange = "no_change"
	// StateSummarized: the notice is in the summary email of another one (Notice.Summary).
	StateSummarized = "summarized"
)

// StaleAfter: a notice that is older than this when it is first handled (its nodes were down, or ran a release
// without the worker) is audited, and goes out in one summary email per organization with the others as old.
const StaleAfter = 7 * 24 * time.Hour

// ErrSuperseded: another node claimed the notice since (Store.Set changed nothing).
var ErrSuperseded = errors.New("operator access notice: claimed by another node since")

// Audit log application of the entries in the organization (actions join, add, invite, update, operator, export and
// remove; a move has its own entries).
const AuditApplication = "organization.operator_access"

// Email outcomes, as the operator API's answer gives them.
const (
	EmailQueued       = "queued"
	EmailNoMail       = "no_mail"
	EmailNoRecipients = "no_recipients"
	// EmailUnknown: the notice couldn't be read back (the operator API's answer only).
	EmailUnknown = "unknown"
)

// Notice is a platform operator's gain of access to an organization.
type Notice struct {
	ID               int64
	Organization     string
	OrganizationName string
	// Operator is the login that gained access (an operator, or a login the operator API added or invited); for
	// KindMoved, KindMovedIn and KindExported the operator; KindRemoved the member removed; KindAccount the member
	// whose sign-in changed (their login after a rename).
	Operator string
	Kind     string
	// Groups are the groups the membership gained (KindJoined, KindAdded, KindInvited, KindGroups), has
	// (KindOperator) or had (KindRemoved).
	Groups []string
	// Removed (KindGroups) are the groups the membership lost; the email tells of them when an operator took them.
	Removed []string
	// InvitedBy is who invited or added the login: "operator:<login>" through the operator API, "member:<login>" for a
	// member whose login reads like that; "" when unknown.
	InvitedBy string
	// Actor is who made the change, when known: the operator of the operator API, or the login that accepted an
	// invitation.
	Actor  string
	Reason string
	// Changes (KindAccount) are what changed, never a secret; OldLogin is the login before a rename.
	Changes  []string
	OldLogin string
	// TxID is the transaction that made the notice: the notices of one transaction go out in one email.
	TxID int64
	// KindMoved, KindMovedIn: the device; KindMoved: the organization it went to.
	DeviceID, DeviceName, Target, TargetName string
	// Recipients are the logins of the organization's administrators when the change was made, apart from the
	// login (the operator); KindRemoved: and the login. While none has an email address, also the administrators
	// the operator API removed in the last 30 days.
	Recipients []string
	CreatedAt  time.Time
	// Claim is the claim the notice was handed out with (Update.Claim).
	Claim int64
	// Summary: the notice's email sums up older ones (Store.Summarize), to SummaryTo: the organization's
	// administrators when it was summed up, and the members its notices removed.
	Summary   bool
	SummaryTo []string

	State          string
	Audited        bool
	NotificationID string
	Tries          int
	DispatchedAt   *time.Time
	Detail         string
}

// Update is the outcome of a try of a Notice.
type Update struct {
	// Claim is the Notice's: the outcome of a node whose claim is out of date is dropped (ErrSuperseded).
	Claim          int64
	State          string
	NotificationID string
	Tries          int
	NextTry        time.Time
	DispatchedAt   *time.Time
	Detail         string
}

// Store keeps the notices. It works across organizations (the system tenant's transactions).
type Store interface {
	// Claim returns up to limit due notices and holds them for lease, so other nodes skip them meanwhile.
	Claim(ctx context.Context, limit int, lease time.Duration) ([]Notice, error)
	// Audit writes the notice's entry in its organization's audit log with the given request (JSON), once: false
	// when it was written already.
	Audit(ctx context.Context, id int64, request string) (bool, error)
	// Set records the outcome of a try; ErrSuperseded when another node claimed the notice since.
	Set(ctx context.Context, id int64, u Update) error
	// Summarize makes the claimed pending notice n the summary of its organization's other pending notices made
	// before before that nobody tried yet, and returns n and those, oldest first; none when n isn't so claimed any
	// more.
	Summarize(ctx context.Context, n Notice, before time.Time) ([]Notice, error)
	// Gather makes the claimed untried pending notice n the one email of those of others (notices of its
	// transaction, as claimed) that are still untried and pending, and returns n and those, oldest first: only n when
	// none is left, none when n isn't so claimed any more.
	Gather(ctx context.Context, n Notice, others []Notice) ([]Notice, error)
}

// Answer is what the operator API (and rportd org add-admin) tells the operator about the notice its change made.
type Answer struct {
	// Email: queued, no_mail or no_recipients.
	Email string `json:"email"`
	// Recipients is how many administrators are emailed.
	Recipients int `json:"recipients"`
	// Message says it in words.
	Message string `json:"message"`
}

// AnswerFor describes the notice with the administrators' logins recipients, on a server whose mail is (not) ready.
func AnswerFor(recipients []string, mailReady bool) *Answer {
	n := len(Addresses(recipients))
	switch {
	case n == 0:
		return &Answer{Email: EmailNoRecipients, Message: "the organization has no other administrator with an email address: " +
			"nobody is emailed; it is in the organization's audit log"}
	case !mailReady:
		return &Answer{Email: EmailNoMail, Recipients: n, Message: fmt.Sprintf("this server has no [smtp]: the %d other "+
			"administrator(s) are not emailed; it is in the organization's audit log", n)}
	default:
		return &Answer{Email: EmailQueued, Recipients: n, Message: fmt.Sprintf("the organization's %d other administrator(s) "+
			"are emailed about it", n)}
	}
}

// Addresses are the logins that are email addresses, in order, without repeats.
func Addresses(logins []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range logins {
		if isEmail(l) && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

// MaxReason is the longest reason an operator may give, in characters.
const MaxReason = 500

// CheckReason trims an operator's reason and checks it: one line of at most MaxReason characters.
func CheckReason(r string) (string, error) {
	r = strings.TrimSpace(r)
	if len([]rune(r)) > MaxReason {
		return "", fmt.Errorf("the reason must be at most %d characters", MaxReason)
	}
	if strings.IndexFunc(r, unicode.IsControl) >= 0 {
		return "", errors.New("the reason must be one line of text")
	}
	return r, nil
}

// Mark is what the member list shows at a member.
type Mark struct {
	// Operator: the member is a platform operator.
	Operator bool
	// AddedByOperator: the operator API made the membership.
	AddedByOperator bool
	// Told: a notice about the member was made for other administrators with an email address (not, say, for a new
	// organization's first administrator, or a member from before the notices).
	Told bool
}

// Backend is a server's operator access notices (Postgres): the Store the Worker sends, and the member list's marks.
type Backend interface {
	Store
	// Marks returns the marks of those of usernames, members of the organization of ctx, that have one.
	Marks(ctx context.Context, usernames []string) (map[string]Mark, error)
	// Exported writes the notice of the operator by's download of the organization org's export, with reason, and
	// returns the administrators who are told. The export is handed out only after it.
	Exported(ctx context.Context, org, by, reason string) ([]string, error)
	// ActingOperator returns ctx made to carry an operator API change by username when username is a platform
	// operator acting in an organization (the tenant of ctx), so its membership changes there are told, or a change
	// in the system tenant (the operators are told of operators added, renamed or removed, by whom); else ctx.
	ActingOperator(ctx context.Context, username string) (context.Context, error)
}

// gainsNothing: n is a group rewrite that gained nothing, and lost nothing an operator took away.
func gainsNothing(n Notice) bool {
	return n.Kind == KindGroups && len(n.Groups) == 0 && (len(n.Removed) == 0 || n.Actor == "")
}
