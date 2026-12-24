package signup

import (
	"context"
	"fmt"
	netmail "net/mail"

	"github.com/pohcee/procy-server/server/membership"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/share/tenant"
)

// InvitationsPath is the web UI's list of the signed-in login's pending invitations.
const InvitationsPath = "/invitations"

var _ membership.Notifier = (*Service)(nil)

// NotifyAdded implements membership.Notifier: it emails a login that was added to (or invited into) an
// organization, through the signup mailer and below [signup] public_url. Logins that aren't email addresses get
// nothing. The email never holds a password.
func (s *Service) NotifyAdded(ctx context.Context, n membership.Notice) (bool, error) {
	if a, err := netmail.ParseAddress(n.Login); err != nil || a.Address != n.Login {
		return false, nil
	}
	name := n.Organization
	if o, err := s.o.Orgs.Get(ctx, n.Organization); err == nil && o.Name != "" {
		name = o.Name
	}
	if err := s.send(ctx, n.Login, addedMail(s.o.Config.PublicURL, name, n)); err != nil {
		return false, err
	}
	return true, nil
}

func addedMail(base, name string, n membership.Notice) mail {
	if tenant.ID(n.Organization) == operator.SystemTenant {
		return operatorMail(base, n)
	}
	org := fmt.Sprintf("%q", name)
	if name != n.Organization {
		org += " (id " + n.Organization + ")"
	}
	role := ""
	if n.Administrator {
		role = " as an administrator"
	}
	// "jason@x.io added you to" / "You were added to" (an operator, or nobody named)
	lead := func(active, passive string) string {
		if n.InvitedBy != "" {
			return n.InvitedBy + " " + active
		}
		return "You were " + passive
	}
	switch n.Kind {
	case membership.NoticeInvitation:
		return mail{subject: "Invitation to join " + name, body: fmt.Sprintf(`Hello,

%s the organization %s%s.

You already have an account with this address. Sign in as you usually do, then accept the invitation:

%s

If you don't expect it, decline it there or ignore this email: nothing changes until you accept.
`, lead("invited you to join", "invited to join"), org, role, base+InvitationsPath)}
	case membership.NoticeMemberPassword:
		return mail{subject: "You were added to " + name, body: fmt.Sprintf(`Hello,

%s the organization %s%s.

Sign in with this email address and the temporary password the person who added you gives you; you choose your
own at the first sign-in:

%s
`, lead("added you to", "added to"), org, role, base+SignInPath)}
	default:
		return mail{subject: "You were added to " + name, body: fmt.Sprintf(`Hello,

%s the organization %s%s.

Sign in with the single sign-on button of the sign-in page (such as "Sign in with Google" or "Sign in with
Microsoft"), using the account of this address (there is no password):

%s
`, lead("added you to", "added to"), org, role, base+SignInPath)}
	}
}

// operatorMail is addedMail for the platform operators (the system tenant): it says what an operator can do.
func operatorMail(base string, n membership.Notice) mail {
	const can = `Platform operators manage every organization of this server: they create, suspend and change
organizations, add their administrators and see their activity.`
	switch n.Kind {
	case membership.NoticeInvitation:
		lead := "You were invited"
		if n.InvitedBy != "" {
			lead = n.InvitedBy + " invited you"
		}
		return mail{subject: "Invitation to become a platform operator", body: fmt.Sprintf(`Hello,

%s to become a platform operator of this Procy server.

%s

You already have an account with this address. Sign in as you usually do, then accept the invitation:

%s

Where this server offers sign-in with Google, Microsoft or another provider, use that: operators can't sign in with
a password there. You can add such an account under "Ways to sign in" in your profile.

If you don't expect it, decline it there or ignore this email: nothing changes until you accept.
`, lead, can, base+InvitationsPath)}
	case membership.NoticeMemberPassword:
		return mail{subject: "You are now a platform operator", body: fmt.Sprintf(`Hello,

You are now a platform operator of this Procy server.

%s

Sign in with this email address and the temporary password the person who added you gives you; you choose your
own at the first sign-in:

%s
`, can, base+SignInPath)}
	default:
		return mail{subject: "You are now a platform operator", body: fmt.Sprintf(`Hello,

You are now a platform operator of this Procy server.

%s

Sign in with the single sign-on button of the sign-in page (such as "Sign in with Google" or "Sign in with
Microsoft"), using the account of this address (there is no password):

%s
`, can, base+SignInPath)}
	}
}
