package operatoraccess

import (
	"fmt"
	netmail "net/mail"
	"strings"
	"unicode"

	"github.com/pohcee/procy-server/share/i18n"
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
func Mail(n Notice, base string) (subject, body string) { return MailIn(i18n.English, n, base) }

// MailIn is Mail in l (the organization's language). The operators' emails are in English.
func MailIn(l i18n.Lang, n Notice, base string) (subject, body string) {
	if forOperators(n) {
		return operatorsMail(n, base)
	}
	return organizationMail(l, n, base)
}

// orgRef names the organization name with its id: "Acme" (id acme).
func orgRef(l i18n.Lang, name, id string) string { return i18n.Sprintf(l, "%q (id %s)", name, id) }

// organizationMail is the email to an organization's administrators about n.
func organizationMail(l i18n.Lang, n Notice, base string) (subject, body string) {
	name := orgName(n)
	operator := who(n.Operator)
	actor := oneLine(n.Actor)
	org := orgRef(l, name, n.Organization)
	groups := groupList(l, n)
	lost := oneLine(strings.Join(n.Removed, ", "))

	var lead string
	switch n.Kind {
	case KindGroups:
		subject = i18n.Sprintf(l, "A platform operator has more access to %q", name)
		switch rport := rportOperator(n); {
		case lostByOperator(n):
			subject = i18n.Sprintf(l, "A platform operator changed the groups of %s in %q", operator, name)
			gained := i18n.T(l, "no other group")
			if len(n.Groups) > 0 {
				gained = groups
			}
			lead = i18n.Sprintf(l, "the platform operator %s changed the groups of %s, a member of your organization %s:\n"+
				"now also in: %s; no longer in: %s.", byOperator(l, n), operator, org, gained, lost)
		case rport != "" && rport != oneLine(n.Operator):
			subject = i18n.Sprintf(l, "A platform operator changed the groups of %s in %q", operator, name)
			lead = i18n.Sprintf(l, "the platform operator %s added %s, a member of your organization %s, to: %s.", who(rport), operator, org, groups)
		default:
			lead = i18n.Sprintf(l, "the platform operator %s, a member of your organization %s, was added to: %s.", operator, org, groups)
		}
	case KindOperator:
		subject = i18n.Sprintf(l, "A member of %q is now a platform operator", name)
		lead = i18n.Sprintf(l, "%s, a member of your organization %s, became a platform operator of this service. Their\n"+
			"access to the organization didn't change, but it is now held by an operator.", operator, org)
	case KindAdded:
		if hasAdministrators(n.Groups) {
			subject = i18n.Sprintf(l, "A platform operator added %s as an administrator of %q", operator, name)
		} else {
			subject = i18n.Sprintf(l, "A platform operator added %s as a member of %q", operator, name)
		}
		lead = i18n.Sprintf(l, "the platform operator %s added %s to your organization %s.", byOperator(l, n), operator, org)
	case KindInvited:
		subject = i18n.Sprintf(l, "A platform operator invited %s to %q", operator, name)
		lead = i18n.Sprintf(l, "the platform operator %s invited %s to your organization %s.\n"+
			"The login gets this access when they accept; until then you can withdraw the invitation.", byOperator(l, n), operator, org)
	case KindExported:
		subject = i18n.Sprintf(l, "A platform operator downloaded the export of %q", name)
		lead = i18n.Sprintf(l, "the platform operator %s downloaded the export of your organization %s: its members and\n"+
			"groups, devices and device groups, stored tunnels, schedules and script library.\n"+
			"Account passwords and stored credentials are removed; scripts and settings may contain secrets someone typed\n"+
			"into them.", operator, org)
	case KindMoved:
		subject = i18n.Sprintf(l, "A platform operator moved the device %q out of %q", oneLine(n.DeviceName), name)
		lead = i18n.Sprintf(l, "the platform operator %s moved the device %s out of your organization %s\nto the organization %s.",
			operator, device(l, n), org, target(l, n))
	case KindMovedIn:
		subject = i18n.Sprintf(l, "A platform operator moved the device %q into %q", oneLine(n.DeviceName), name)
		lead = i18n.Sprintf(l, "the platform operator %s moved the device %s into your organization %s\nfrom another organization.",
			operator, device(l, n), org)
	case KindRemoved:
		subject = i18n.Sprintf(l, "A platform operator removed %s from %q", operator, name)
		lead = i18n.Sprintf(l, "the platform operator %s removed %s (%s) from your organization %s.", byOperator(l, n), operator, groups, org)
	case KindAccount:
		subject = i18n.Sprintf(l, "A platform operator changed how %s signs in to %q", operator, name)
		if agent, id, ok := agentOf(n); ok {
			subject = i18n.Sprintf(l, "A platform operator changed the AI agent %q in %q", agent, name)
			lead = i18n.Sprintf(l, "the platform operator %s changed the AI agent %q (id %s) of your organization %s:\n%s.",
				byOperator(l, n), agent, id, org, changeList(l, n))
			break
		}
		if n.OldLogin != "" {
			lead = i18n.Sprintf(l, "the platform operator %s renamed the login %s, a member of your organization %s, to %s,\n"+
				"and so changed how they sign in: %s.", byOperator(l, n), who(n.OldLogin), org, operator, changeList(l, n))
		} else {
			lead = i18n.Sprintf(l, "the platform operator %s changed how %s, a member of your organization %s, signs in:\n%s.",
				byOperator(l, n), operator, org, changeList(l, n))
		}
	default:
		subject = i18n.Sprintf(l, "A platform operator joined %q", name)
		lead = i18n.Sprintf(l, "a platform operator of this service joined your organization %s.", org)
	}

	var b strings.Builder
	b.WriteString(i18n.Sprintf(l, "Hello,\n\n%s\n\n", lead))
	b.WriteString(i18n.Sprintf(l, "Who:     %s\n", oneLine(n.Operator)))
	if !n.CreatedAt.IsZero() {
		b.WriteString(i18n.Sprintf(l, "When:    %s\n", n.CreatedAt.UTC().Format("2006-01-02 15:04 MST")))
	}
	switch n.Kind {
	case KindMoved:
		b.WriteString(i18n.Sprintf(l, "Device:  %s (id %s)\n", oneLine(n.DeviceName), oneLine(n.DeviceID)))
		b.WriteString(i18n.Sprintf(l, "To:      %s (id %s)\n", oneLine(n.TargetName), oneLine(n.Target)))
	case KindMovedIn:
		b.WriteString(i18n.Sprintf(l, "Device:  %s (id %s)\n", oneLine(n.DeviceName), oneLine(n.DeviceID)))
	case KindRemoved:
		b.WriteString(i18n.Sprintf(l, "Had:     %s\n", groups))
	case KindAccount:
		if n.OldLogin != "" {
			b.WriteString(i18n.Sprintf(l, "Was:     %s\n", oneLine(n.OldLogin)))
		}
		if _, _, ok := agentOf(n); ok {
			b.WriteString(i18n.Sprintf(l, "By:      %s\n", byOperator(l, n)))
			b.WriteString(i18n.Sprintf(l, "Changed: %s\n", changeList(l, n)))
			break
		}
		b.WriteString(i18n.Sprintf(l, "By:      %s\n", byOperator(l, n)))
		b.WriteString(i18n.Sprintf(l, "Changed: %s\n", changeList(l, n)))
		if len(n.Groups) > 0 {
			b.WriteString(i18n.Sprintf(l, "Role:    %s\n", groups))
		}
	case KindExported:
	default:
		b.WriteString(i18n.Sprintf(l, "Role:    %s\n", groups))
		if lostByOperator(n) {
			b.WriteString(i18n.Sprintf(l, "Lost:    %s\n", lost))
		}
		if added := addedBy(l, n); added != "" {
			b.WriteString(i18n.Sprintf(l, "Added:   %s\n", added))
		}
	}
	if r := oneLine(n.Reason); r != "" {
		b.WriteString(i18n.Sprintf(l, "Reason:  %q\n", r))
	}

	switch n.Kind {
	case KindMoved:
		b.WriteString(i18n.T(l, "\nWhat this means: the device, its stored tunnels and its connection settings are now in the other\n"+
			"organization; its members can reach it, and yours no longer can.\n"))
	case KindMovedIn:
		b.WriteString(i18n.T(l, "\nWhat this means: the device, its stored tunnels and its connection settings are now in your\n"+
			"organization; its members can reach it.\n"))
	case KindRemoved:
		b.WriteString(i18n.T(l, "\nWhat this means: they can no longer sign in to the organization or reach its devices.\n"))
	case KindAccount:
		if _, _, ok := agentOf(n); ok {
			b.WriteString(i18n.T(l, "\nWhat this means: whoever has one of the agent's tokens can use the tools published to it, on the\n"+
				"devices they name, while agent access is on; what it had before may no longer work. This email holds no\n"+
				"token.\n"))
			break
		}
		b.WriteString(i18n.T(l, "\nWhat this means: whoever has what the operator set can sign in, or use the API, as this member,\n"+
			"with their access; what they had before may no longer work. This email holds no password or token.\n"))
	case KindExported:
	default:
		switch {
		case lostByOperator(n) && len(n.Groups) == 0:
			b.WriteString(i18n.T(l, "\nWhat this means: they keep only what their other groups allow in the organization.\n"))
		case hasAdministrators(n.Groups):
			b.WriteString(i18n.T(l, "\nWhat this lets them see: as an administrator they can see and change everything in the organization:\n"+
				"its devices and connections to them, members and groups, vault, scripts and schedules, tunnels, audit log\n"+
				"and terminal recordings.\n"))
		case len(n.Groups) > 0:
			b.WriteString(i18n.Sprintf(l, "\nWhat this lets them see: what the groups %s allow in the organization.\n", groups))
		default:
			b.WriteString(i18n.T(l, "\nWhat this lets them see: what a member without groups may see in the organization.\n"))
		}
	}

	b.WriteString("\n")
	links(l, &b, name, base)
	b.WriteString(ending(l, n, contactOf(n, actor)))
	b.WriteString(footer(l, name, becauseOf(n.Kind)))
	return subject, b.String()
}

// ending is the sentence that says what to do about n if it wasn't expected (contact: whom to ask, "" for nobody),
// without its full stop, which the footer has.
func ending(l i18n.Lang, n Notice, contact string) string {
	agent := false
	if _, _, ok := agentOf(n); ok {
		agent = true
	}
	if contact == "" {
		switch n.Kind {
		case KindInvited:
			return i18n.T(l, "\nIf you didn't expect this, withdraw the invitation and reply to this email")
		case KindMoved:
			return i18n.T(l, "\nIf you didn't expect this, ask for the device back and reply to this email")
		case KindMovedIn, KindExported, KindRemoved:
			return i18n.T(l, "\nIf you didn't expect this, reply to this email")
		case KindAccount:
			if agent {
				return i18n.T(l, "\nIf you didn't expect this, check the agent under Settings, AI agents, and reply to this email")
			}
			return i18n.T(l, "\nIf you didn't expect this, check their sign-in under Settings, Users, and reply to this email")
		}
		return i18n.T(l, "\nIf you didn't expect this, remove them and reply to this email")
	}
	switch n.Kind {
	case KindInvited:
		return i18n.Sprintf(l, "\nIf you didn't expect this, withdraw the invitation and reply to this email, or ask %s directly", contact)
	case KindMoved:
		return i18n.Sprintf(l, "\nIf you didn't expect this, ask for the device back and reply to this email, or ask %s directly", contact)
	case KindMovedIn, KindExported, KindRemoved:
		return i18n.Sprintf(l, "\nIf you didn't expect this, reply to this email, or ask %s directly", contact)
	case KindAccount:
		if agent {
			return i18n.Sprintf(l, "\nIf you didn't expect this, check the agent under Settings, AI agents, and reply to this email, or ask %s directly", contact)
		}
		return i18n.Sprintf(l, "\nIf you didn't expect this, check their sign-in under Settings, Users, and reply to this email, or ask %s directly", contact)
	}
	return i18n.Sprintf(l, "\nIf you didn't expect this, remove them and reply to this email, or ask %s directly", contact)
}

// MailSummary is the one email about ns, notices of one organization, oldest first: of one transaction, or (stale)
// those older than StaleAfter when they are first handled. Notices that gained nothing (a group rewrite) are left out.
func MailSummary(ns []Notice, base string, stale bool) (subject, body string) {
	return MailSummaryIn(i18n.English, ns, base, stale)
}

// MailSummaryIn is MailSummary in l (the organization's language). The operators' emails are in English.
func MailSummaryIn(l i18n.Lang, ns []Notice, base string, stale bool) (subject, body string) {
	if len(ns) > 0 && forOperators(ns[0]) {
		// a summary is of one organization's notices
		return operatorsSummary(ns, base, stale)
	}
	var items []string
	for _, n := range ns {
		if gainsNothing(n) {
			continue
		}
		items = append(items, i18n.Sprintf(l, "- %s: %s", n.CreatedAt.UTC().Format("2006-01-02 15:04 MST"), summaryLine(l, n)))
	}
	name := ""
	org := ""
	if len(ns) > 0 {
		name, org = orgName(ns[0]), ns[0].Organization
	}
	subject = i18n.N(l, "Platform operator access to %[2]q: %[1]d change", "Platform operator access to %[2]q: %[1]d changes",
		len(items), len(items), name)

	var b strings.Builder
	if stale {
		b.WriteString(i18n.Sprintf(l, "Hello,\n\nplatform operators of this service made these changes to your organization %q (id %s).\n"+
			"They were made more than %d days ago, but the server couldn't tell you then. Each is in the organization's\n"+
			"audit log.\n\n", name, org, int(StaleAfter.Hours()/24)))
	} else {
		b.WriteString(i18n.Sprintf(l, "Hello,\n\na platform operator of this service made these changes to your organization %q (id %s)\n"+
			"at once. Each is in the organization's audit log.\n\n", name, org))
	}
	for _, it := range items {
		b.WriteString(it)
		b.WriteString("\n")
	}
	b.WriteString("\n")
	links(l, &b, name, base)
	b.WriteString(i18n.T(l, "\nIf you didn't expect any of this, remove the members you don't want, and reply to this email"))
	b.WriteString(footer(l, name, becauseSummary))
	return subject, b.String()
}

func summaryLine(l i18n.Lang, n Notice) string {
	operator := who(n.Operator)
	groups := groupList(l, n)
	var s string
	switch n.Kind {
	case KindGroups:
		if lostByOperator(n) {
			took := oneLine(strings.Join(n.Removed, ", "))
			if len(n.Groups) > 0 {
				s = i18n.Sprintf(l, "the platform operator %s took %s from %s and added %s", byOperator(l, n), took, operator, groups)
			} else {
				s = i18n.Sprintf(l, "the platform operator %s took %s from %s", byOperator(l, n), took, operator)
			}
			break
		}
		s = i18n.Sprintf(l, "the platform operator %s was added to %s", operator, groups)
	case KindOperator:
		s = i18n.Sprintf(l, "the member %s became a platform operator (%s)", operator, groups)
	case KindAdded:
		s = i18n.Sprintf(l, "the platform operator %s added %s (%s)", byOperator(l, n), operator, groups)
	case KindInvited:
		s = i18n.Sprintf(l, "the platform operator %s invited %s (%s)", byOperator(l, n), operator, groups)
	case KindMoved:
		s = i18n.Sprintf(l, "the platform operator %s moved the device %s to %s", operator, device(l, n), target(l, n))
	case KindMovedIn:
		s = i18n.Sprintf(l, "the platform operator %s moved the device %s in from another organization", operator, device(l, n))
	case KindRemoved:
		s = i18n.Sprintf(l, "the platform operator %s removed %s (%s)", byOperator(l, n), operator, groups)
	case KindExported:
		s = i18n.Sprintf(l, "the platform operator %s downloaded the organization's export", operator)
	case KindAccount:
		if agent, _, ok := agentOf(n); ok {
			s = i18n.Sprintf(l, "the platform operator %s changed the AI agent %q: %s", byOperator(l, n), agent, changeList(l, n))
			break
		}
		if n.OldLogin != "" {
			s = i18n.Sprintf(l, "the platform operator %s renamed %s to %s (%s)", byOperator(l, n), who(n.OldLogin), operator, changeList(l, n))
			break
		}
		s = i18n.Sprintf(l, "the platform operator %s changed how %s signs in: %s", byOperator(l, n), operator, changeList(l, n))
	default:
		s = i18n.Sprintf(l, "the platform operator %s joined (%s)", operator, groups)
	}
	if r := oneLine(n.Reason); r != "" {
		s += i18n.Sprintf(l, ", reason %q", r)
	}
	return s
}

func orgName(n Notice) string {
	if name := oneLine(n.OrganizationName); name != "" {
		return name
	}
	return n.Organization
}

func groupList(l i18n.Lang, n Notice) string {
	if len(n.Groups) == 0 {
		return i18n.T(l, "no group yet")
	}
	return oneLine(strings.Join(n.Groups, ", "))
}

func device(l i18n.Lang, n Notice) string {
	return orgRef(l, oneLine(n.DeviceName), oneLine(n.DeviceID))
}

func target(l i18n.Lang, n Notice) string {
	return orgRef(l, oneLine(n.TargetName), oneLine(n.Target))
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

func byOperator(l i18n.Lang, n Notice) string {
	if o := rportOperator(n); o != "" {
		return who(o)
	}
	return i18n.T(l, "(unknown)")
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

func links(l i18n.Lang, b *strings.Builder, name, base string) {
	if base != "" {
		b.WriteString(i18n.Sprintf(l, "Review the members, and remove one if you need to:\n%s%s\n\n", base, UsersPath))
		b.WriteString(i18n.Sprintf(l, "What everyone does in the organization is in its audit log:\n%s%s\n\n", base, AuditsPath))
		b.WriteString(i18n.Sprintf(l, "If you belong to several organizations, choose %q first.\n", name))
	} else {
		b.WriteString(i18n.T(l, "Review the members, and remove one if you need to, under Settings, Users in the web UI. What\n"+
			"everyone does in the organization is in its audit log.\n"))
	}
}

// Why an email's recipient gets it (footer).
const (
	becauseAdministrator = "administrator"
	becauseRemoved       = "removed"
	becauseAccount       = "account"
	becauseSummary       = "summary"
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

// footer ends the email (and the sentence before it); because says why else than as an administrator its recipient
// gets it.
func footer(l i18n.Lang, name, because string) string {
	switch because {
	case becauseRemoved:
		return i18n.Sprintf(l, ".\n\nYou get this email because you are an administrator of %q, or were until this change. It is sent whenever\n"+
			"a platform operator gains access to the organization, removes or demotes one of its members, or changes how\n"+
			"one of them signs in; operators can't turn it off.\n", name)
	case becauseAccount:
		return i18n.Sprintf(l, ".\n\nYou get this email because you are an administrator of %q, or it is about your login. It is sent whenever\n"+
			"a platform operator gains access to the organization, removes or demotes one of its members, or changes how\n"+
			"one of them signs in; operators can't turn it off.\n", name)
	case becauseSummary:
		return i18n.Sprintf(l, ".\n\nYou get this email because you are an administrator of %q, or a change in it is about your login, or a platform\n"+
			"operator recently removed you, renamed you or took Administrators from you. It is sent whenever\n"+
			"a platform operator gains access to the organization, removes or demotes one of its members, or changes how\n"+
			"one of them signs in; operators can't turn it off.\n", name)
	}
	return i18n.Sprintf(l, ".\n\nYou get this email because you are an administrator of %q, or a platform operator recently removed you, renamed you or took Administrators from you. It is sent whenever\n"+
		"a platform operator gains access to the organization, removes or demotes one of its members, or changes how\n"+
		"one of them signs in; operators can't turn it off.\n", name)
}

// changeWords name the changes of a KindAccount notice.
var changeWords = map[string]string{
	ChangeLogin:               i18n.Key("login"),
	ChangePassword:            i18n.Key("password"),
	ChangeSecondFactor:        i18n.Key("second factor (authenticator app)"),
	ChangeSecondFactorAddress: i18n.Key("where second-factor codes are sent"),
	ChangeSignInMethod:        i18n.Key("sign-in method"),
	ChangeIdentity:            i18n.Key("linked sign-in identity (Google, Microsoft or another provider)"),
	ChangeToken:               i18n.Key("API token"),
	ChangeSSHKey:              i18n.Key("SSH key"),
	ChangeAgent:               i18n.Key("the agent itself (made, deleted, renamed, turned on or off, or its limits)"),
	ChangeAgentToken:          i18n.Key("AI agent token"),
	ChangeAgentTool:           i18n.Key("tools published to it"),
	ChangeAgentAccess:         i18n.Key("AI agent access of the organization turned on or off"),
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

func changeList(l i18n.Lang, n Notice) string {
	words := make([]string, 0, len(n.Changes))
	for _, c := range n.Changes {
		if w, ok := changeWords[c]; ok {
			words = append(words, i18n.T(l, w))
		} else {
			words = append(words, oneLine(c))
		}
	}
	if len(words) == 0 {
		return i18n.T(l, "their sign-in")
	}
	return strings.Join(words, i18n.T(l, ", "))
}

func addedBy(l i18n.Lang, n Notice) string {
	by := oneLine(n.InvitedBy)
	switch {
	case by == "":
		return ""
	case by == "operator:"+n.Operator:
		return i18n.T(l, "by themselves")
	case strings.HasPrefix(by, "operator:"):
		return i18n.Sprintf(l, "by the platform operator %s", who(strings.TrimPrefix(by, "operator:")))
	case strings.HasPrefix(by, "signup:"):
		return i18n.T(l, "through a signup")
	case strings.HasPrefix(by, "member:"):
		return i18n.Sprintf(l, "invited by the member %q", strings.TrimPrefix(by, "member:"))
	default:
		return i18n.Sprintf(l, "invited by %s", by)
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
