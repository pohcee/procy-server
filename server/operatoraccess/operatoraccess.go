// Package operatoraccess tells an organization's administrators of every platform operator (a member of the system
// organization) who gains access to the organization: a membership (an operator joining it, or accepting an
// invitation), more groups on a membership, or a member who becomes an operator.
//
// The database writes a Notice in the transaction that makes the change (Postgres migration 2330), so no code path
// skips it and an operator who removes themselves again doesn't undo it. A Worker on each API node sends the notices:
// an entry in the organization's audit log, and an email to the administrators the organization had before the
// change (apart from the operator) through the server's notifications ([smtp]). The email never holds up the change.
// Operators can't turn it off. Standalone servers have no operators and none of this.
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
)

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
	// StateNoChange: groups were rewritten without adding any (no audit entry, no email).
	StateNoChange = "no_change"
)

// Audit log application of the entries in the organization (actions join, update and operator).
const AuditApplication = "organization.operator_access"

// Email outcomes, as the audit log entry and the operator API's answer give them.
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
	// Operator is the operator's login.
	Operator string
	Kind     string
	// Groups are the groups the membership gained (KindJoined, KindGroups) or has (KindOperator).
	Groups []string
	// InvitedBy is who invited the operator ("operator:<login>" through the operator API); "" when unknown.
	InvitedBy string
	Reason    string
	// Recipients are the logins of the organization's administrators when the change was made, apart from the
	// operator.
	Recipients []string
	CreatedAt  time.Time

	State          string
	Audited        bool
	NotificationID string
	Tries          int
	DispatchedAt   *time.Time
	Detail         string
}

// Update is the outcome of a try of a Notice.
type Update struct {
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
	// Set records the outcome of a try.
	Set(ctx context.Context, id int64, u Update) error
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
			"nobody was emailed; the join is in the organization's audit log and member list"}
	case !mailReady:
		return &Answer{Email: EmailNoMail, Recipients: n, Message: fmt.Sprintf("this server has no [smtp]: the %d other "+
			"administrator(s) were not emailed; the join is in the organization's audit log and member list", n)}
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

// Backend is a server's operator access notices (Postgres): the Store the Worker sends, and the member list's marks.
type Backend interface {
	Store
	// Operators returns which of usernames, members of the organization of ctx, are platform operators.
	Operators(ctx context.Context, usernames []string) (map[string]bool, error)
}
