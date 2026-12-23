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

// who is a login as an email names it: as it is when it is an email address, else quoted ("the platform operator
// "operator"").
func who(login string) string {
	if isEmail(login) {
		return oneLine(login)
	}
	return fmt.Sprintf("%q", oneLine(login))
}

// lostByOperator: n (KindGroups) tells of groups an operator took away.
func lostByOperator(n Notice) bool {
	return n.Kind == KindGroups && len(n.Removed) > 0 && n.Actor != ""
}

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
	name := orgName(n)
	operator := who(n.Operator)
	actor := oneLine(n.Actor)
	org := fmt.Sprintf("%q (id %s)", name, n.Organization)
	groups := groupList(n)
	lost := oneLine(strings.Join(n.Removed, ", "))

	var lead string
	switch n.Kind {
	case KindGroups:
		subject = fmt.Sprintf("A platform operator has more access to %q", name)
		switch rport := rportOperator(n); {
		case lostByOperator(n):
			subject = fmt.Sprintf("A platform operator changed the groups of %s in %q", operator, name)
			gained := "no other group"
			if len(n.Groups) > 0 {
				gained = groups
			}
			lead = fmt.Sprintf("the platform operator %s changed the groups of %s, a member of your organization %s:\n"+
				"now also in: %s; no longer in: %s.", byOperator(n), operator, org, gained, lost)
		case rport != "" && rport != oneLine(n.Operator):
			lead = fmt.Sprintf("the platform operator %s added %s, a member of your organization %s, to: %s.", who(rport), operator, org, groups)
		default:
			lead = fmt.Sprintf("the platform operator %s, a member of your organization %s, was added to: %s.", operator, org, groups)
		}
	case KindOperator:
		subject = fmt.Sprintf("A member of %q is now a platform operator", name)
		lead = fmt.Sprintf("%s, a member of your organization %s, became a platform operator of this service. Their\n"+
			"access to the organization didn't change, but it is now held by an operator.", operator, org)
	case KindAdded:
		subject = fmt.Sprintf("A platform operator added %s as %s of %q", operator, role(n.Groups), name)
		lead = fmt.Sprintf("the platform operator %s added %s to your organization %s.", byOperator(n), operator, org)
	case KindInvited:
		subject = fmt.Sprintf("A platform operator invited %s to %q", operator, name)
		lead = fmt.Sprintf("the platform operator %s invited %s to your organization %s.\n"+
			"The login gets this access when they accept; until then you can withdraw the invitation.", byOperator(n), operator, org)
	case KindExported:
		subject = fmt.Sprintf("A platform operator downloaded the export of %q", name)
		lead = fmt.Sprintf("the platform operator %s downloaded the export of your organization %s: its members and\n"+
			"groups, devices and device groups, stored tunnels, schedules and script library.\n"+
			"Account passwords and stored credentials are removed; scripts and settings may contain secrets someone typed\n"+
			"into them.", operator, org)
	case KindMoved:
		subject = fmt.Sprintf("A platform operator moved the device %q out of %q", oneLine(n.DeviceName), name)
		lead = fmt.Sprintf("the platform operator %s moved the device %s out of your organization %s\nto the organization %s.",
			operator, device(n), org, target(n))
	case KindMovedIn:
		subject = fmt.Sprintf("A platform operator moved the device %q into %q", oneLine(n.DeviceName), name)
		lead = fmt.Sprintf("the platform operator %s moved the device %s into your organization %s\nfrom another organization.",
			operator, device(n), org)
	case KindRemoved:
		subject = fmt.Sprintf("A platform operator removed %s from %q", operator, name)
		lead = fmt.Sprintf("the platform operator %s removed %s (%s) from your organization %s.", byOperator(n), operator, groups, org)
	default:
		subject = fmt.Sprintf("A platform operator joined %q", name)
		lead = fmt.Sprintf("a platform operator of this service joined your organization %s.", org)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Hello,\n\n%s\n\n", lead)
	fmt.Fprintf(&b, "Who:     %s\n", oneLine(n.Operator))
	if !n.CreatedAt.IsZero() {
		fmt.Fprintf(&b, "When:    %s\n", n.CreatedAt.UTC().Format("2006-01-02 15:04 MST"))
	}
	switch n.Kind {
	case KindMoved:
		fmt.Fprintf(&b, "Device:  %s (id %s)\n", oneLine(n.DeviceName), oneLine(n.DeviceID))
		fmt.Fprintf(&b, "To:      %s (id %s)\n", oneLine(n.TargetName), oneLine(n.Target))
	case KindMovedIn:
		fmt.Fprintf(&b, "Device:  %s (id %s)\n", oneLine(n.DeviceName), oneLine(n.DeviceID))
	case KindRemoved:
		fmt.Fprintf(&b, "Had:     %s\n", groups)
	case KindExported:
	default:
		fmt.Fprintf(&b, "Role:    %s\n", groups)
		if lostByOperator(n) {
			fmt.Fprintf(&b, "Lost:    %s\n", lost)
		}
		if added := addedBy(n); added != "" {
			fmt.Fprintf(&b, "Added:   %s\n", added)
		}
	}
	if r := oneLine(n.Reason); r != "" {
		fmt.Fprintf(&b, "Reason:  %q\n", r)
	}

	switch n.Kind {
	case KindMoved:
		b.WriteString("\nWhat this means: the device, its stored tunnels and its connection settings are now in the other\n" +
			"organization; its members can reach it, and yours no longer can.\n")
	case KindMovedIn:
		b.WriteString("\nWhat this means: the device, its stored tunnels and its connection settings are now in your\n" +
			"organization; its members can reach it.\n")
	case KindRemoved:
		b.WriteString("\nWhat this means: they can no longer sign in to the organization or reach its devices.\n")
	case KindExported:
	default:
		if lostByOperator(n) && len(n.Groups) == 0 {
			b.WriteString("\nWhat this means: they keep only what their other groups allow in the organization.\n")
			break
		}
		b.WriteString("\nWhat this lets them see: ")
		switch {
		case hasAdministrators(n.Groups):
			b.WriteString("as an administrator they can see and change everything in the organization:\n" +
				"its devices and connections to them, members and groups, vault, scripts and schedules, tunnels, audit log\n" +
				"and terminal recordings.\n")
		case len(n.Groups) > 0:
			fmt.Fprintf(&b, "what the groups %s allow in the organization.\n", groups)
		default:
			b.WriteString("what a member without groups may see in the organization.\n")
		}
	}

	b.WriteString("\n")
	links(&b, name, base)
	if u := undo(n); u != "" {
		fmt.Fprintf(&b, "\nIf you didn't expect this, %s and reply to this email", u)
	} else {
		b.WriteString("\nIf you didn't expect this, reply to this email")
	}
	if contact := contactOf(n, actor); contact != "" {
		fmt.Fprintf(&b, ", or ask %s directly", contact)
	}
	footer(&b, name, n.Kind == KindRemoved)
	return subject, b.String()
}

// MailSummary is the one email about ns, notices of one organization that are older than StaleAfter when they are
// first handled, oldest first. Notices that gained nothing (a group rewrite) are left out.
func MailSummary(ns []Notice, base string) (subject, body string) {
	var items []string
	for _, n := range ns {
		if gainsNothing(n) {
			continue
		}
		items = append(items, fmt.Sprintf("- %s: %s", n.CreatedAt.UTC().Format("2006-01-02 15:04 MST"), summaryLine(n)))
	}
	name := ""
	org := ""
	if len(ns) > 0 {
		name, org = orgName(ns[0]), ns[0].Organization
	}
	changes := fmt.Sprintf("%d changes", len(items))
	if len(items) == 1 {
		changes = "1 change"
	}
	subject = fmt.Sprintf("Platform operator access to %q: %s", name, changes)

	var b strings.Builder
	fmt.Fprintf(&b, "Hello,\n\nplatform operators of this service made these changes to your organization %q (id %s).\n"+
		"They were made more than %d days ago, but the server couldn't tell you then. Each is in the organization's\n"+
		"audit log.\n\n", name, org, int(StaleAfter.Hours()/24))
	for _, it := range items {
		b.WriteString(it)
		b.WriteString("\n")
	}
	b.WriteString("\n")
	links(&b, name, base)
	b.WriteString("\nIf you didn't expect any of this, remove the members you don't want, and reply to this email")
	footer(&b, name, false)
	return subject, b.String()
}

func summaryLine(n Notice) string {
	operator := who(n.Operator)
	groups := groupList(n)
	var s string
	switch n.Kind {
	case KindGroups:
		if lostByOperator(n) {
			s = fmt.Sprintf("the platform operator %s took %s from %s", byOperator(n), oneLine(strings.Join(n.Removed, ", ")), operator)
			if len(n.Groups) > 0 {
				s += fmt.Sprintf(" and added %s", groups)
			}
			break
		}
		s = fmt.Sprintf("the platform operator %s was added to %s", operator, groups)
	case KindOperator:
		s = fmt.Sprintf("the member %s became a platform operator (%s)", operator, groups)
	case KindAdded:
		s = fmt.Sprintf("the platform operator %s added %s (%s)", byOperator(n), operator, groups)
	case KindInvited:
		s = fmt.Sprintf("the platform operator %s invited %s (%s)", byOperator(n), operator, groups)
	case KindMoved:
		s = fmt.Sprintf("the platform operator %s moved the device %s to %s", operator, device(n), target(n))
	case KindMovedIn:
		s = fmt.Sprintf("the platform operator %s moved the device %s in from another organization", operator, device(n))
	case KindRemoved:
		s = fmt.Sprintf("the platform operator %s removed %s (%s)", byOperator(n), operator, groups)
	case KindExported:
		s = fmt.Sprintf("the platform operator %s downloaded the organization's export", operator)
	default:
		s = fmt.Sprintf("the platform operator %s joined (%s)", operator, groups)
	}
	if r := oneLine(n.Reason); r != "" {
		s += fmt.Sprintf(", reason %q", r)
	}
	return s
}

func orgName(n Notice) string {
	if name := oneLine(n.OrganizationName); name != "" {
		return name
	}
	return n.Organization
}

func groupList(n Notice) string {
	if len(n.Groups) == 0 {
		return "no group yet"
	}
	return oneLine(strings.Join(n.Groups, ", "))
}

func role(groups []string) string {
	if hasAdministrators(groups) {
		return "an administrator"
	}
	return "a member"
}

func device(n Notice) string {
	return fmt.Sprintf("%q (id %s)", oneLine(n.DeviceName), oneLine(n.DeviceID))
}

func target(n Notice) string {
	return fmt.Sprintf("%q (id %s)", oneLine(n.TargetName), oneLine(n.Target))
}

// rportOperator is the operator of the operator API who made n ("" when none did).
func rportOperator(n Notice) string {
	if strings.HasPrefix(n.InvitedBy, "operator:") {
		return oneLine(strings.TrimPrefix(n.InvitedBy, "operator:"))
	}
	if n.Actor != "" && n.Actor != n.Operator {
		return oneLine(n.Actor)
	}
	return ""
}

func byOperator(n Notice) string {
	if o := rportOperator(n); o != "" {
		return who(o)
	}
	return "(unknown)"
}

func undo(n Notice) string {
	switch n.Kind {
	case KindInvited:
		return "withdraw the invitation"
	case KindMoved:
		return "ask for the device back"
	case KindMovedIn, KindExported, KindRemoved:
		return ""
	}
	return "remove them"
}

// contactOf is whom the email names to ask: the operator who made the change, if their login is an email address.
func contactOf(n Notice, actor string) string {
	switch {
	case n.Kind == KindAdded || n.Kind == KindInvited:
		if o := rportOperator(n); isEmail(o) {
			return o
		}
	case actor != "" && isEmail(actor):
		return actor
	case isEmail(n.Operator):
		return oneLine(n.Operator)
	}
	return ""
}

func links(b *strings.Builder, name, base string) {
	if base != "" {
		fmt.Fprintf(b, "Review the members, and remove one if you need to:\n%s%s\n\n", base, UsersPath)
		fmt.Fprintf(b, "What everyone does in the organization is in its audit log:\n%s%s\n\n", base, AuditsPath)
		fmt.Fprintf(b, "If you belong to several organizations, choose %q first.\n", name)
	} else {
		b.WriteString("Review the members, and remove one if you need to, under Settings, Users in the web UI. What\n" +
			"everyone does in the organization is in its audit log.\n")
	}
}

// footer ends the email; removed: it tells of a removal, which its member gets too.
func footer(b *strings.Builder, name string, removed bool) {
	were := "or a platform operator recently removed you or took Administrators from you"
	if removed {
		were = "or were until this change"
	}
	fmt.Fprintf(b, ".\n\nYou get this email because you are an administrator of %q, %s. It is sent whenever\n"+
		"a platform operator gains access to the organization, or removes or demotes one of its members;\n"+
		"operators can't turn it off.\n", name, were)
}

func addedBy(n Notice) string {
	by := oneLine(n.InvitedBy)
	switch {
	case by == "":
		return ""
	case by == "operator:"+n.Operator:
		return "by themselves"
	case strings.HasPrefix(by, "operator:"):
		return "by the platform operator " + who(strings.TrimPrefix(by, "operator:"))
	case strings.HasPrefix(by, "signup:"):
		return "through a signup"
	case strings.HasPrefix(by, "member:"):
		return fmt.Sprintf("invited by the member %q", strings.TrimPrefix(by, "member:"))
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
