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

// Mail is the email to the administrators about n (to the operators about a notice of SystemOrganization); base is the web UI's address ("" leaves the links out).
func Mail(n Notice, base string) (subject, body string) {
	if forOperators(n) {
		return operatorsMail(n, base)
	}
	return organizationMail(n, base)
}

// organizationMail is the email to an organization's administrators about n.
func organizationMail(n Notice, base string) (subject, body string) {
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
			subject = fmt.Sprintf("A platform operator changed the groups of %s in %q", operator, name)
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
	case KindAccount:
		subject = fmt.Sprintf("A platform operator changed how %s signs in to %q", operator, name)
		if agent, id, ok := agentOf(n); ok {
			subject = fmt.Sprintf("A platform operator changed the AI agent %q in %q", agent, name)
			lead = fmt.Sprintf("the platform operator %s changed the AI agent %q (id %s) of your organization %s:\n%s.",
				byOperator(n), agent, id, org, changeList(n))
			break
		}
		if n.OldLogin != "" {
			lead = fmt.Sprintf("the platform operator %s renamed the login %s, a member of your organization %s, to %s,\n"+
				"and so changed how they sign in: %s.", byOperator(n), who(n.OldLogin), org, operator, changeList(n))
		} else {
			lead = fmt.Sprintf("the platform operator %s changed how %s, a member of your organization %s, signs in:\n%s.",
				byOperator(n), operator, org, changeList(n))
		}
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
	case KindAccount:
		if n.OldLogin != "" {
			fmt.Fprintf(&b, "Was:     %s\n", oneLine(n.OldLogin))
		}
		if _, _, ok := agentOf(n); ok {
			fmt.Fprintf(&b, "By:      %s\n", byOperator(n))
			fmt.Fprintf(&b, "Changed: %s\n", changeList(n))
			break
		}
		fmt.Fprintf(&b, "By:      %s\n", byOperator(n))
		fmt.Fprintf(&b, "Changed: %s\n", changeList(n))
		if len(n.Groups) > 0 {
			fmt.Fprintf(&b, "Role:    %s\n", groups)
		}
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
	case KindAccount:
		if _, _, ok := agentOf(n); ok {
			b.WriteString("\nWhat this means: whoever has one of the agent's tokens can use the tools published to it, on the\n" +
				"devices they name, while agent access is on; what it had before may no longer work. This email holds no\n" +
				"token.\n")
			break
		}
		b.WriteString("\nWhat this means: whoever has what the operator set can sign in, or use the API, as this member,\n" +
			"with their access; what they had before may no longer work. This email holds no password or token.\n")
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
	footer(&b, name, becauseOf(n.Kind))
	return subject, b.String()
}

// MailSummary is the one email about ns, notices of one organization, oldest first: of one transaction, or (stale)
// those older than StaleAfter when they are first handled. Notices that gained nothing (a group rewrite) are left out.
func MailSummary(ns []Notice, base string, stale bool) (subject, body string) {
	if len(ns) > 0 && forOperators(ns[0]) {
		// a summary is of one organization's notices
		return operatorsSummary(ns, base, stale)
	}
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
	if stale {
		fmt.Fprintf(&b, "Hello,\n\nplatform operators of this service made these changes to your organization %q (id %s).\n"+
			"They were made more than %d days ago, but the server couldn't tell you then. Each is in the organization's\n"+
			"audit log.\n\n", name, org, int(StaleAfter.Hours()/24))
	} else {
		fmt.Fprintf(&b, "Hello,\n\na platform operator of this service made these changes to your organization %q (id %s)\n"+
			"at once. Each is in the organization's audit log.\n\n", name, org)
	}
	for _, it := range items {
		b.WriteString(it)
		b.WriteString("\n")
	}
	b.WriteString("\n")
	links(&b, name, base)
	b.WriteString("\nIf you didn't expect any of this, remove the members you don't want, and reply to this email")
	footer(&b, name, becauseSummary)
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
	case KindAccount:
		if agent, _, ok := agentOf(n); ok {
			s = fmt.Sprintf("the platform operator %s changed the AI agent %q: %s", byOperator(n), agent, changeList(n))
			break
		}
		if n.OldLogin != "" {
			s = fmt.Sprintf("the platform operator %s renamed %s to %s (%s)", byOperator(n), who(n.OldLogin), operator, changeList(n))
			break
		}
		s = fmt.Sprintf("the platform operator %s changed how %s signs in: %s", byOperator(n), operator, changeList(n))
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
	case KindAccount:
		if _, _, ok := agentOf(n); ok {
			return "check the agent under Settings, AI agents,"
		}
		return "check their sign-in under Settings, Users,"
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

// Why an email's recipient gets it (footer).
const (
	becauseAdministrator = "or a platform operator recently removed you, renamed you or took Administrators from you"
	becauseRemoved       = "or were until this change"
	becauseAccount       = "or it is about your login"
	becauseSummary       = "or a change in it is about your login, or a platform\noperator recently removed you, renamed you or took Administrators from you"
)

func becauseOf(kind string) string {
	switch kind {
	case KindRemoved:
		return becauseRemoved
	case KindAccount:
		return becauseAccount
	}
	return becauseAdministrator
}

// footer ends the email; because says why else than as an administrator its recipient gets it.
func footer(b *strings.Builder, name, because string) {
	fmt.Fprintf(b, ".\n\nYou get this email because you are an administrator of %q, %s. It is sent whenever\n"+
		"a platform operator gains access to the organization, removes or demotes one of its members, or changes how\n"+
		"one of them signs in; operators can't turn it off.\n", name, because)
}

// changeWords name the changes of a KindAccount notice.
var changeWords = map[string]string{
	ChangeLogin:               "login",
	ChangePassword:            "password",
	ChangeSecondFactor:        "second factor (authenticator app)",
	ChangeSecondFactorAddress: "where second-factor codes are sent",
	ChangeSignInMethod:        "sign-in method",
	ChangeIdentity:            "linked sign-in identity (Google, Microsoft or another provider)",
	ChangeToken:               "API token",
	ChangeSSHKey:              "SSH key",
	ChangeAgent:               "the agent itself (made, deleted, renamed, turned on or off, or its limits)",
	ChangeAgentToken:          "AI agent token",
	ChangeAgentTool:           "tools published to it",
	ChangeAgentAccess:         "AI agent access of the organization turned on or off",
}

// agentOf is the name and id of the AI agent a KindAccount notice is about (its Operator is the agent's requester
// name, "agent:<name>/<id>", and its changes are an agent's only); ok is false for a member's.
func agentOf(n Notice) (name, id string, ok bool) {
	if n.Kind != KindAccount || len(n.Changes) == 0 || !strings.HasPrefix(n.Operator, "agent:") {
		return "", "", false
	}
	for _, c := range n.Changes {
		if !agentChange(c) {
			return "", "", false
		}
	}
	name, id, _ = strings.Cut(strings.TrimPrefix(n.Operator, "agent:"), "/")
	return oneLine(name), oneLine(id), true
}

func changeList(n Notice) string {
	words := make([]string, 0, len(n.Changes))
	for _, c := range n.Changes {
		if w, ok := changeWords[c]; ok {
			words = append(words, w)
		} else {
			words = append(words, oneLine(c))
		}
	}
	if len(words) == 0 {
		return "their sign-in"
	}
	return strings.Join(words, ", ")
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
