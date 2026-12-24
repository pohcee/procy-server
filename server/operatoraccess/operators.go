package operatoraccess

import (
	"fmt"
	"strings"
)

// SystemOrganization is the platform operators' own tenant. Its notices (Postgres migration 2440) tell the operators
// of an operator added (KindAdded: directly, by accepting an invitation, or a member given Administrators), invited
// (KindInvited) or removed (KindRemoved: the membership, or Administrators taken). Their Actor is who made the change:
// an operator, "cli:<user>" for the server's command line, the login itself for an invitation accepted, or "" when an
// older server made it.
const SystemOrganization = "_system"

// ChangeAdministrators, the Changes of a notice of the operators, says that only the Administrators group of a member
// of SystemOrganization changed (given or taken), not the membership.
const ChangeAdministrators = "administrators"

// OperatorsPath is the web UI's Operators page (its member list, in SystemOrganization).
const OperatorsPath = UsersPath

// cliPrefix starts the Actor of a change of the server's command line.
const cliPrefix = "cli:"

// operatorPowers is what an operator may do.
const operatorPowers = "they manage every organization on this server: they can create, suspend and change\n" +
	"organizations, add administrators to any of them, and see their members, devices and activity."

func forOperators(n Notice) bool { return n.Organization == SystemOrganization }

func groupOnly(n Notice) bool {
	for _, c := range n.Changes {
		if c == ChangeAdministrators {
			return true
		}
	}
	return false
}

func accepted(n Notice) bool { return n.Kind == KindAdded && n.Actor != "" && n.Actor == n.Operator }

// changedBy names who made the change.
func changedBy(n Notice) string {
	actor := oneLine(n.Actor)
	switch {
	case strings.HasPrefix(actor, cliPrefix):
		return fmt.Sprintf("the server's command line (system user %q)", strings.TrimPrefix(actor, cliPrefix))
	case actor == "":
		return "someone the server didn't record (a server of an older version, or a change made in the database directly)"
	}
	return who(actor)
}

// inviter names who made the invitation an operator accepted ("" when unknown).
func inviter(n Notice) string {
	by := oneLine(n.InvitedBy)
	switch {
	case strings.HasPrefix(by, "operator:"+cliPrefix):
		return "the server's command line"
	case strings.HasPrefix(by, "operator:"):
		return who(strings.TrimPrefix(by, "operator:"))
	case strings.HasPrefix(by, "member:"):
		return who(strings.TrimPrefix(by, "member:"))
	case by != "":
		return who(by)
	}
	return ""
}

// operatorsMail is the email to the operators about n, a notice of SystemOrganization.
func operatorsMail(n Notice, base string) (subject, body string) {
	operator := who(n.Operator)
	by := changedBy(n)
	var lead, means, undo string
	switch n.Kind {
	case KindInvited:
		subject = fmt.Sprintf("%s was invited to become a platform operator", oneLine(n.Operator))
		lead = fmt.Sprintf("%s invited %s to become a platform operator of this service.\nThey become one when they accept.", by, operator)
		means = "when they accept, " + operatorPowers
		undo = "revoke the invitation"
	case KindRemoved:
		subject = fmt.Sprintf("%s is no longer a platform operator", oneLine(n.Operator))
		if groupOnly(n) {
			lead = fmt.Sprintf("%s took the Administrators group from %s, who stays a member of the platform operators'\n"+
				"organization but is no longer a platform operator.", by, operator)
			means = "they can no longer use the operator console or the operator API."
			undo = "give them the Administrators group again (the user API of the platform operators' organization),\n" +
				"or remove them and add them again"
		} else {
			lead = fmt.Sprintf("%s removed %s as a platform operator of this service.", by, operator)
			means = "they can no longer use the operator console or the operator API, and their sessions and API\n" +
				"tokens there end. Their account and their memberships of organizations stay."
			undo = "add them again with Add operator"
		}
	default:
		subject = fmt.Sprintf("%s is now a platform operator", oneLine(n.Operator))
		switch {
		case accepted(n):
			lead = fmt.Sprintf("%s accepted the invitation to become a platform operator of this service.", operator)
			if i := inviter(n); i != "" {
				lead = fmt.Sprintf("%s accepted the invitation of %s to become a platform operator of this service.", operator, i)
			}
		case groupOnly(n):
			lead = fmt.Sprintf("%s gave %s, a member of the platform operators' organization, the Administrators group:\n"+
				"they are now a platform operator of this service.", by, operator)
		default:
			lead = fmt.Sprintf("%s added %s as a platform operator of this service.", by, operator)
		}
		means = operatorPowers
		undo = "remove them"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Hello,\n\n%s\n\n", lead)
	fmt.Fprintf(&b, "Who:     %s\n", oneLine(n.Operator))
	if accepted(n) {
		b.WriteString("By:      themselves, accepting the invitation\n")
	} else {
		fmt.Fprintf(&b, "By:      %s\n", by)
	}
	if !n.CreatedAt.IsZero() {
		fmt.Fprintf(&b, "When:    %s\n", n.CreatedAt.UTC().Format("2006-01-02 15:04 MST"))
	}
	if r := oneLine(n.Reason); r != "" {
		fmt.Fprintf(&b, "Reason:  %q\n", r)
	}
	fmt.Fprintf(&b, "\nWhat this means: %s\n\n", means)
	operatorsLinks(&b, orgName(n), base, "To undo it, "+undo+" on the Operators page")
	if contact := oneLine(n.Actor); isEmail(contact) && contact != oneLine(n.Operator) {
		fmt.Fprintf(&b, "\nIf you didn't expect this, ask %s about it.\n", contact)
	}
	operatorsFooter(&b, n.Kind == KindRemoved)
	return subject, b.String()
}

// operatorsSummary is the one email about ns, notices of SystemOrganization, oldest first: of one transaction, or
// (stale) those older than StaleAfter when they are first handled.
func operatorsSummary(ns []Notice, base string, stale bool) (subject, body string) {
	var items []string
	removed := false
	for _, n := range ns {
		removed = removed || n.Kind == KindRemoved
		items = append(items, fmt.Sprintf("- %s: %s", n.CreatedAt.UTC().Format("2006-01-02 15:04 MST"), operatorsLine(n)))
	}
	changes := fmt.Sprintf("%d changes", len(items))
	if len(items) == 1 {
		changes = "1 change"
	}
	subject = "Platform operators added or removed: " + changes
	var b strings.Builder
	if stale {
		fmt.Fprintf(&b, "Hello,\n\nthe platform operators of this service changed. These changes were made more than %d days ago,\n"+
			"but the server couldn't tell you then. Each is in the operators' audit log.\n\n", int(StaleAfter.Hours()/24))
	} else {
		b.WriteString("Hello,\n\nthe platform operators of this service changed, at once. Each change is in the operators' audit log.\n\n")
	}
	for _, it := range items {
		b.WriteString(it)
		b.WriteString("\n")
	}
	b.WriteString("\n")
	name := SystemOrganization
	if len(ns) > 0 {
		name = orgName(ns[0])
	}
	operatorsLinks(&b, name, base, "To undo any of it, use the Operators page")
	operatorsFooter(&b, removed)
	return subject, b.String()
}

func operatorsLine(n Notice) string {
	operator := who(n.Operator)
	var s string
	switch {
	case n.Kind == KindInvited:
		s = fmt.Sprintf("%s invited %s to become a platform operator", changedBy(n), operator)
	case n.Kind == KindRemoved && groupOnly(n):
		s = fmt.Sprintf("%s took the Administrators group from %s, who is no longer a platform operator", changedBy(n), operator)
	case n.Kind == KindRemoved:
		s = fmt.Sprintf("%s removed the platform operator %s", changedBy(n), operator)
	case accepted(n):
		s = fmt.Sprintf("%s accepted the invitation to become a platform operator", operator)
	case groupOnly(n):
		s = fmt.Sprintf("%s gave %s the Administrators group: now a platform operator", changedBy(n), operator)
	default:
		s = fmt.Sprintf("%s added %s as a platform operator", changedBy(n), operator)
	}
	if r := oneLine(n.Reason); r != "" {
		s += fmt.Sprintf(", reason %q", r)
	}
	return s
}

// operatorsLinks points to the Operators page; sentence says what to do there.
func operatorsLinks(b *strings.Builder, name, base, sentence string) {
	if base == "" {
		fmt.Fprintf(b, "%s of the web UI. The operators' audit log records who did what.\n", sentence)
		return
	}
	fmt.Fprintf(b, "%s:\n%s%s\n\n", sentence, base, OperatorsPath)
	fmt.Fprintf(b, "If you belong to organizations too, choose %q first. The operators' audit log records who did what.\n", name)
}

func operatorsFooter(b *strings.Builder, removed bool) {
	because := "you are a platform operator of this service"
	if removed {
		because += ", or were until this change"
	}
	fmt.Fprintf(b, "\nYou get this email because %s. Every other operator gets it whenever an\n"+
		"operator is added, invited or removed, on the website, through the API or on the server's command line;\n"+
		"operators can't turn it off.\n", because)
}
