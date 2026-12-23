package operatoraccess

import (
	"fmt"
	netmail "net/mail"
	"strings"
	"unicode"
)

// The web UI's member list and audit log.
const (
	UsersPath  = "/users"
	AuditsPath = "/audits"
)

func isEmail(login string) bool {
	a, err := netmail.ParseAddress(login)
	return err == nil && a.Address == login && a.Name == ""
}

// oneLine replaces line breaks and other control characters, so a name or reason can't add lines or headers.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// Mail is the email to the administrators about n; base is the web UI's address ("" leaves the links out).
func Mail(n Notice, base string) (subject, body string) {
	name := oneLine(n.OrganizationName)
	if name == "" {
		name = n.Organization
	}
	operator := oneLine(n.Operator)
	org := fmt.Sprintf("%q (id %s)", name, n.Organization)
	groups := "no group yet"
	if len(n.Groups) > 0 {
		groups = oneLine(strings.Join(n.Groups, ", "))
	}

	var lead string
	switch n.Kind {
	case KindGroups:
		subject = fmt.Sprintf("A platform operator has more access to %q", name)
		lead = fmt.Sprintf("the platform operator %s, a member of your organization %s, was added to: %s.", operator, org, groups)
	case KindOperator:
		subject = fmt.Sprintf("A member of %q is now a platform operator", name)
		lead = fmt.Sprintf("%s, a member of your organization %s, became a platform operator of this service. Their\n"+
			"access to the organization didn't change, but it is now held by an operator.", operator, org)
	default:
		subject = fmt.Sprintf("A platform operator joined %q", name)
		lead = fmt.Sprintf("a platform operator of this service joined your organization %s.", org)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Hello,\n\n%s\n\n", lead)
	fmt.Fprintf(&b, "Who:     %s\n", operator)
	if !n.CreatedAt.IsZero() {
		fmt.Fprintf(&b, "When:    %s\n", n.CreatedAt.UTC().Format("2006-01-02 15:04 MST"))
	}
	fmt.Fprintf(&b, "Role:    %s\n", groups)
	if added := addedBy(n); added != "" {
		fmt.Fprintf(&b, "Added:   %s\n", added)
	}
	if r := oneLine(n.Reason); r != "" {
		fmt.Fprintf(&b, "Reason:  %q\n", r)
	}

	b.WriteString("\nWhat this lets them see: ")
	if hasAdministrators(n.Groups) {
		b.WriteString("as an administrator they can see and change everything in the organization:\n" +
			"its devices and connections to them, members and groups, vault, scripts and schedules, tunnels, audit log\n" +
			"and terminal recordings.\n")
	} else if len(n.Groups) > 0 {
		fmt.Fprintf(&b, "what the groups %s allow in the organization.\n", groups)
	} else {
		b.WriteString("what a member without groups may see in the organization.\n")
	}

	b.WriteString("\n")
	if base != "" {
		fmt.Fprintf(&b, "Review the members, and remove one if you need to:\n%s%s\n\n", base, UsersPath)
		fmt.Fprintf(&b, "What everyone does in the organization is in its audit log:\n%s%s\n\n", base, AuditsPath)
		fmt.Fprintf(&b, "If you belong to several organizations, choose %q first.\n", name)
	} else {
		b.WriteString("Review the members, and remove one if you need to, under Settings, Users in the web UI. What\n" +
			"everyone does in the organization is in its audit log.\n")
	}

	b.WriteString("\nIf you didn't expect this, remove them and reply to this email")
	if isEmail(n.Operator) {
		fmt.Fprintf(&b, ", or ask %s directly", operator)
	}
	fmt.Fprintf(&b, ".\n\nYou get this email because you are an administrator of %q. It is sent whenever a platform\n"+
		"operator gains access to the organization; operators can't turn it off.\n", name)
	return subject, b.String()
}

func addedBy(n Notice) string {
	by := oneLine(n.InvitedBy)
	switch {
	case by == "":
		return ""
	case by == "operator:"+n.Operator:
		return "by themselves"
	case strings.HasPrefix(by, "operator:"):
		return "by the platform operator " + strings.TrimPrefix(by, "operator:")
	case strings.HasPrefix(by, "signup:"):
		return "through a signup"
	default:
		return "invited by " + by
	}
}

func hasAdministrators(groups []string) bool {
	for _, g := range groups {
		if g == "Administrators" {
			return true
		}
	}
	return false
}
