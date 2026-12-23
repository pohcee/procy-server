package membership

import "context"

// NoticeKind is what happened to the login a Notice is about.
type NoticeKind string

// Kinds of Notice.
const (
	// NoticeMember: a new account, a member at once without a password; it signs in with single sign-on (OIDC).
	NoticeMember NoticeKind = "member"
	// NoticeMemberPassword: a new account, a member at once with a generated password that the administrator who
	// added it passes on (the email never holds it).
	NoticeMemberPassword NoticeKind = "member_password"
	// NoticeInvitation: an existing account was invited; it becomes a member when its owner accepts.
	NoticeInvitation NoticeKind = "invitation"
)

// Notice tells a login it was added to an organization.
type Notice struct {
	// Organization is the organization's id.
	Organization string
	// Login is who was added: emailed only when it is an email address.
	Login string
	// InvitedBy names who added it ("" leaves it out).
	InvitedBy string
	Kind      NoticeKind
	// Administrator: added to the Administrators group (the email says so).
	Administrator bool
}

// Notifier emails logins that were added to an organization. Sent reports whether an email went out: false
// without an error for a login that isn't an email address. A failed email never undoes the addition.
type Notifier interface {
	NotifyAdded(ctx context.Context, n Notice) (sent bool, err error)
}

// KindOf returns the Notice kind of an Invited outcome.
func KindOf(in *Invited) NoticeKind {
	switch {
	case in.Pending:
		return NoticeInvitation
	case in.NewAccount && in.Password != "":
		return NoticeMemberPassword
	default:
		return NoticeMember
	}
}
