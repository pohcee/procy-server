package accessrequests

import (
	"context"
	"net/http"
	"sort"
	"time"

	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/i18n"
)

// Memberships make gating stick. A device that matched a client group that needs approval is a member of it, and keeps
// needing approval under that group's policy also after what the device reports (its name, hostname, addresses,
// version) no longer matches: someone with a shell on it could change those. Its tags and labels are kept by the
// server (a device takes the ones it reports only when it is new), so only someone who may change them on the website
// does (CheckAttributes). It stays a member until an administrator releases it, the policy is turned off, or the group
// is deleted.
//
// A member's credential (client auth ID) holds too: a new client ID that signs in with it is held in the same group
// (the same machine could start the client under a new ID), unless the credential was already shared, when the
// device became a member, with another device that isn't held in any group (by a membership of its own or through
// the credential): then the devices can't be told apart,
// and a credential per device is the remedy. Store.Gating applies it in the same read as the rest, so it holds from
// the device's first check; the sweep records such a device as a member of its own (HoldByAuth) to tell the
// administrators and to be released.
//
// What an administrator changes takes effect at once, as far as it can be told apart from a change by the device:
//   - turning the setting off, or deleting the group: every membership of it ends (with the policy);
//   - editing the group's rules (GroupChanged): a device that matched the old rules by what it reports now and doesn't
//     match the new ones is released; one that already didn't match the old rules (it changed itself) stays held;
//   - tags or labels an administrator changes on the website (AttributesChanged): the device is released from the
//     groups it matched before the change and doesn't after;
//   - everything else that makes a device stop matching (what it reports at a connect) leaves it held, and the sweep
//     records that it no longer matches (Member.LeftAt), for the administrators to review and release.
//
// A released membership is kept (Member.Released), so that the credential rule doesn't hold the device again; matching
// the group again makes it a member again.
//
// Memberships are recorded: by the process that holds the device, at its connect and before a public port
// (PortGuard.Note), so that one that enters and leaves a group between two sweeps is held too; by the sweep for
// every device the server knows (Reconcile); when the setting is turned on or a group changed. They are kept by client
// ID, also after the device is deleted, so a device that comes back with its ID is held again.

// HeldAuditsPerDay is how many audit entries a membership gets a day for no longer matching; a device that flips
// between matching and not doesn't fill the audit log. The administrators are mailed once a day per membership.
const HeldAuditsPerDay = 10

// HeldChange is a membership the sweep found no longer matching (or held by a credential), with whether to record it
// in the audit log and to mail the administrators about it.
type HeldChange struct {
	Member
	Audit, Mail bool
}

// ClientKnown reports whether access requests knew the device clientID: a membership or a request of it.
func (s *Manager) ClientKnown(ctx context.Context, clientID string) (bool, error) {
	return s.o.Store.ClientKnown(ctx, clientID)
}

// GatingAll is what decides the use of every device of the organization of ctx (one read).
func (s *Manager) GatingAll(ctx context.Context) (Gating, error) { return s.gating(ctx, nil) }

// NoteMatching records the memberships of list in the groups that need approval they match now.
func (s *Manager) NoteMatching(ctx context.Context, list []*clientdata.Client, groups []*cgroups.ClientGroup) error {
	m := map[string][]string{}
	for _, c := range list {
		if ids := matching(c, groups); len(ids) > 0 {
			m[c.GetID()] = ids
		}
	}
	if len(m) == 0 {
		return nil
	}
	return s.o.Store.NoteMembers(ctx, m)
}

// Reconcile is the sweep's part: it records the memberships of list (the devices the server knows) and those held by a
// credential (HoldByAuth), and marks those whose device no longer matches the group or matches it again. It returns
// each membership that newly no longer matches (or is newly held by a credential), with whether to record it and mail
// about it today (HeldAuditsPerDay). A membership whose device isn't in list stays as it is.
func (s *Manager) Reconcile(ctx context.Context, list []*clientdata.Client, groups []*cgroups.ClientGroup) ([]HeldChange, error) {
	policies, err := s.o.Store.Policies(ctx)
	if err != nil || len(policies) == 0 {
		return nil, err
	}
	if err := s.NoteMatching(ctx, list, groups); err != nil {
		return nil, err
	}
	left, err := s.o.Store.HoldByAuth(ctx)
	if err != nil {
		return nil, err
	}
	members, err := s.o.Store.Members(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*clientdata.Client, len(list))
	for _, c := range list {
		byID[c.GetID()] = c
	}
	groupByID := make(map[string]*cgroups.ClientGroup, len(groups))
	for _, g := range groups {
		groupByID[g.ID] = g
	}
	stored := make(map[[2]string]Member, len(members))
	for _, m := range members {
		stored[[2]string{m.GroupID, m.ClientID}] = m
		c := byID[m.ClientID]
		if c == nil || m.Released {
			continue
		}
		g := groupByID[m.GroupID]
		in := g != nil && inGroup(c, g)
		switch {
		case !in && m.LeftAt == nil:
			changed, err := s.o.Store.SetLeft(ctx, m.ClientID, m.GroupID, true)
			if err != nil {
				return nil, err
			}
			if changed {
				now := s.o.Now().UTC()
				m.LeftAt = &now
				left = append(left, m)
			}
		case in && m.LeftAt != nil:
			if _, err := s.o.Store.SetLeft(ctx, m.ClientID, m.GroupID, false); err != nil {
				return nil, err
			}
		}
	}
	today := s.o.Now().UTC().Format(time.DateOnly)
	out := make([]HeldChange, 0, len(left))
	for _, m := range left {
		if st, ok := stored[[2]string{m.GroupID, m.ClientID}]; ok {
			m.MailedOn, m.AuditDay, m.AuditCount = st.MailedOn, st.AuditDay, st.AuditCount
		}
		ch := HeldChange{Member: m}
		if m.AuditDay != today {
			m.AuditDay, m.AuditCount = today, 0
		}
		if m.AuditCount < HeldAuditsPerDay {
			ch.Audit = true
			m.AuditCount++
		}
		if m.MailedOn != today {
			ch.Mail = true
			m.MailedOn = today
		}
		if err := s.o.Store.SetNotice(ctx, m); err != nil {
			return out, err
		}
		ch.Member = m
		out = append(out, ch)
	}
	return out, nil
}

// Held returns the memberships whose device no longer matches the group (LeftAt set), for administrators.
func (s *Manager) Held(ctx context.Context) ([]Member, error) {
	members, err := s.o.Store.Members(ctx)
	if err != nil {
		return nil, err
	}
	out := []Member{}
	for _, m := range members {
		if m.LeftAt != nil && !m.Released {
			out = append(out, m)
		}
	}
	return out, nil
}

// Release ends the membership of the device clientID (nil client: gone) in groupID, at an administrator's word. A
// device that still matches the group needs approval anyway: 409.
func (s *Manager) Release(ctx context.Context, groupID, clientID string, client *clientdata.Client, groups []*cgroups.ClientGroup) error {
	if client != nil {
		for _, g := range groups {
			if g.ID == groupID && inGroup(client, g) {
				return conflict("The device matches the client group, so it needs approval anyway. Change the group's rules instead.")
			}
		}
	}
	found, err := s.o.Store.ReleaseMember(ctx, clientID, groupID)
	if err != nil {
		return err
	}
	if !found {
		return apierrors.APIError{HTTPStatus: http.StatusNotFound, Message: "The device isn't held in that client group."}
	}
	return nil
}

// AttributesChanged applies an administrator's change of a device's tags and labels: the device is released from the
// groups that need approval it matched before (before) and doesn't after (after), and joins those it matches after.
// It returns the groups it was released from, for the audit log.
func (s *Manager) AttributesChanged(ctx context.Context, before, after *clientdata.Client, groups []*cgroups.ClientGroup) ([]string, error) {
	policies, err := s.o.Store.Policies(ctx)
	if err != nil || len(policies) == 0 {
		return nil, err
	}
	was, is := set(matching(before, groups)), set(matching(after, groups))
	var released []string
	for _, p := range policies {
		if was[p.GroupID] && !is[p.GroupID] {
			found, err := s.o.Store.ReleaseMember(ctx, after.GetID(), p.GroupID)
			if err != nil {
				return released, err
			}
			if found {
				released = append(released, p.GroupID)
			}
		}
	}
	return released, s.NoteMatching(ctx, []*clientdata.Client{after}, groups)
}

// GroupChanged applies an administrator's change of a group's rules (old, changed) to list: a device that matched the
// old rules and doesn't match the new ones is released; the devices that match the new ones join. A device held in the
// group that didn't match the old rules either (it stopped matching by itself) stays held. It returns the devices
// released, for the audit log.
func (s *Manager) GroupChanged(ctx context.Context, old, changed *cgroups.ClientGroup, list []*clientdata.Client) ([]string, error) {
	policies, err := s.o.Store.Policies(ctx)
	if err != nil {
		return nil, err
	}
	on := false
	for _, p := range policies {
		on = on || p.GroupID == changed.ID
	}
	if !on {
		return nil, nil
	}
	joined := map[string][]string{}
	var released []string
	for _, c := range list {
		was := old != nil && old.Params != nil && inGroup(c, old)
		is := changed.Params != nil && inGroup(c, changed)
		if was && !is {
			found, err := s.o.Store.ReleaseMember(ctx, c.GetID(), changed.ID)
			if err != nil {
				return released, err
			}
			if found {
				released = append(released, c.GetID())
			}
		}
		if is {
			joined[c.GetID()] = []string{changed.ID}
		}
	}
	sort.Strings(released)
	if len(joined) == 0 {
		return released, nil
	}
	return released, s.o.Store.NoteMembers(ctx, joined)
}

// MailHeld tells the administrators, once, of devices that no longer match a group that needs approval and are
// still held in it.
func (s *Manager) MailHeld(ctx context.Context, left []HeldChange, names map[string]string) {
	var mail []HeldChange
	for _, m := range left {
		if m.Mail {
			mail = append(mail, m)
		}
	}
	left = mail
	if s.o.Notify == nil || s.o.Users == nil || len(left) == 0 {
		return
	}
	all, err := s.o.Users.GetAll(ctx)
	if err != nil {
		s.o.Log.Errorf("access requests: listing the administrators: %v", err)
		return
	}
	type email struct{ subject, body string }
	byLang := map[i18n.Lang]email{}
	for _, u := range all {
		if !u.IsAdmin() {
			continue
		}
		to := emailOf(u)
		if to == "" {
			continue
		}
		l := s.lang(ctx, u.Username)
		m, ok := byLang[l]
		if !ok {
			m.subject, m.body = heldMail(l, left, names)
			byLang[l] = m
		}
		if err := s.o.Notify.Mail(context.WithoutCancel(ctx), to, m.subject, m.body); err != nil {
			s.o.Log.Errorf("access requests: emailing an administrator: %v", err)
		}
	}
}

// heldMail is the email in l about the memberships left that no longer match their group.
func heldMail(l i18n.Lang, left []HeldChange, names map[string]string) (subject, body string) {
	lines := make([]string, 0, len(left))
	for _, m := range left {
		name := names[m.ClientID]
		if name == "" {
			name = m.ClientID
		}
		line := i18n.Sprintf(l, "- %s, client group %s", name, m.GroupID)
		if m.ViaAuth {
			line = i18n.Sprintf(l, "- %s, client group %s (a new client ID that signs in with the credential of a device held in the group)", name, m.GroupID)
		}
		lines = append(lines, line)
	}
	sort.Strings(lines)
	subject = oneLine(i18n.N(l, "Access requests: %d device(s) no longer match their client group",
		"Access requests: %d device(s) no longer match their client group", len(left)))
	body = i18n.T(l, "These devices no longer match a client group that needs approved access requests, by what they report "+
		"about themselves, or sign in with the credential of a device held in it. They still need approval under that group. If the change was meant, release them in Procy "+
		"(Client groups, or the device's page); if not, find out who changed the device.") + "\n\n"
	for _, line := range lines {
		body += line + "\n"
	}
	return subject, body
}

func set(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}
