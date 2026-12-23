package accessrequests

import (
	"context"
	"fmt"
	"net/http"
	"sort"

	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
)

// Memberships make gating stick. A device that matched a client group that needs approval is a member of it, and keeps
// needing approval under that group's policy also after what the device reports (its name, hostname, tags in its
// configuration, addresses, version) no longer matches: someone with a shell on it could change those. It stays a
// member until an administrator releases it, the policy is turned off, or the group is deleted.
//
// What an administrator changes takes effect at once, as far as it can be told apart from a change by the device:
//   - turning the setting off, or deleting the group: every membership of it ends (with the policy);
//   - editing the group's rules (GroupChanged): a device that matched the old rules by what it reports now and doesn't
//     match the new ones leaves; one that already didn't match the old rules (it changed itself) stays held;
//   - tags or labels an administrator changes on the website (AttributesChanged): a device that matched before the
//     change and doesn't after leaves;
//   - everything else that makes a device stop matching (what it reports at a connect) leaves it held, and the sweep
//     records that it no longer matches (Member.LeftAt), for the administrators to review and release.
//
// Memberships are recorded: by the process that holds the device, at its connect and before a public port
// (PortGuard.Note), so that one that enters and leaves a group between two sweeps is held too; by the sweep for
// every device the server knows (Reconcile); when the setting is turned on or a group changed. They are kept by client
// ID, also after the device is deleted, so a device that comes back with its ID is held again.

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

// Reconcile is the sweep's part: it records the memberships of list (the devices the server knows), and marks those
// whose device no longer matches the group (newly: returned in left, for the audit log and the administrators'
// email) or matches it again. A membership whose device isn't in list stays as it is.
func (s *Manager) Reconcile(ctx context.Context, list []*clientdata.Client, groups []*cgroups.ClientGroup) (left []Member, err error) {
	policies, err := s.o.Store.Policies(ctx)
	if err != nil || len(policies) == 0 {
		return nil, err
	}
	if err := s.NoteMatching(ctx, list, groups); err != nil {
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
	for _, m := range members {
		c := byID[m.ClientID]
		if c == nil {
			continue
		}
		g := groupByID[m.GroupID]
		in := g != nil && inGroup(c, g)
		switch {
		case !in && m.LeftAt == nil:
			changed, err := s.o.Store.SetLeft(ctx, m.ClientID, m.GroupID, true)
			if err != nil {
				return left, err
			}
			if changed {
				now := s.o.Now().UTC()
				m.LeftAt = &now
				left = append(left, m)
			}
		case in && m.LeftAt != nil:
			if _, err := s.o.Store.SetLeft(ctx, m.ClientID, m.GroupID, false); err != nil {
				return left, err
			}
		}
	}
	return left, nil
}

// Held returns the memberships whose device no longer matches the group (LeftAt set), for administrators.
func (s *Manager) Held(ctx context.Context) ([]Member, error) {
	members, err := s.o.Store.Members(ctx)
	if err != nil {
		return nil, err
	}
	out := []Member{}
	for _, m := range members {
		if m.LeftAt != nil {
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
	found, err := s.o.Store.DeleteMember(ctx, clientID, groupID)
	if err != nil {
		return err
	}
	if !found {
		return apierrors.APIError{HTTPStatus: http.StatusNotFound, Message: "The device isn't held in that client group."}
	}
	return nil
}

// AttributesChanged applies an administrator's change of a device's tags and labels: the device leaves the groups
// that need approval it matched before (before) and doesn't after (after), and joins those it matches after.
func (s *Manager) AttributesChanged(ctx context.Context, before, after *clientdata.Client, groups []*cgroups.ClientGroup) error {
	policies, err := s.o.Store.Policies(ctx)
	if err != nil || len(policies) == 0 {
		return err
	}
	was, is := set(matching(before, groups)), set(matching(after, groups))
	for _, p := range policies {
		if was[p.GroupID] && !is[p.GroupID] {
			if _, err := s.o.Store.DeleteMember(ctx, after.GetID(), p.GroupID); err != nil {
				return err
			}
		}
	}
	return s.NoteMatching(ctx, []*clientdata.Client{after}, groups)
}

// GroupChanged applies an administrator's change of a group's rules (old, changed) to list: a device that matched the
// old rules and doesn't match the new ones leaves; the devices that match the new ones join. A device held in the
// group that didn't match the old rules either stays held.
func (s *Manager) GroupChanged(ctx context.Context, old, changed *cgroups.ClientGroup, list []*clientdata.Client) error {
	policies, err := s.o.Store.Policies(ctx)
	if err != nil {
		return err
	}
	on := false
	for _, p := range policies {
		on = on || p.GroupID == changed.ID
	}
	if !on {
		return nil
	}
	joined := map[string][]string{}
	for _, c := range list {
		was := old != nil && old.Params != nil && inGroup(c, old)
		is := changed.Params != nil && inGroup(c, changed)
		if was && !is {
			if _, err := s.o.Store.DeleteMember(ctx, c.GetID(), changed.ID); err != nil {
				return err
			}
		}
		if is {
			joined[c.GetID()] = []string{changed.ID}
		}
	}
	if len(joined) == 0 {
		return nil
	}
	return s.o.Store.NoteMembers(ctx, joined)
}

// MailHeld tells the administrators, once, of devices that no longer match a group that needs approval and are
// still held in it.
func (s *Manager) MailHeld(ctx context.Context, left []Member, names map[string]string) {
	if s.o.Notify == nil || s.o.Users == nil || len(left) == 0 {
		return
	}
	all, err := s.o.Users.GetAll(ctx)
	if err != nil {
		s.o.Log.Errorf("access requests: listing the administrators: %v", err)
		return
	}
	lines := make([]string, 0, len(left))
	for _, m := range left {
		name := names[m.ClientID]
		if name == "" {
			name = m.ClientID
		}
		lines = append(lines, fmt.Sprintf("- %s, client group %s", name, m.GroupID))
	}
	sort.Strings(lines)
	subject := oneLine(fmt.Sprintf("Access requests: %d device(s) no longer match their client group", len(left)))
	body := "These devices no longer match a client group that needs approved access requests, by what they report " +
		"about themselves. They still need approval under that group. If the change was meant, release them in Procy " +
		"(Client groups, or the device's page); if not, find out who changed the device.\n\n"
	for _, l := range lines {
		body += l + "\n"
	}
	for _, u := range all {
		if !u.IsAdmin() {
			continue
		}
		if to := emailOf(u); to != "" {
			if err := s.o.Notify.Mail(context.WithoutCancel(ctx), to, subject, body); err != nil {
				s.o.Log.Errorf("access requests: emailing an administrator: %v", err)
			}
		}
	}
}

func set(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

