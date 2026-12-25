package accessrequests

import (
	"cmp"
	"context"

	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
)

// DeviceGating is what access requests decide about one device, for the explanation of who can reach it (GET
// /clients/{client_id}/access).
type DeviceGating struct {
	// Policies are the organization's policies by client group ID.
	Policies map[string]Policy
	// Required are the policies a person who isn't an administrator needs an approval under to use the device: those
	// of the groups it is in and of those it is held in. Approval is decided per device, whichever way the person
	// reaches it.
	Required []Policy
	// Held are the groups that hold the device although it doesn't match them now (a membership; see members.go).
	Held map[string]bool
}

// Approval summarizes policies as one requirement: the shortest longest approval, the approver group when every
// policy names the same one ("" when only administrators can approve them all), and the recorded kind they allow
// together ("" when not restricted to recorded sessions).
type Approval struct {
	ApproverGroup string `json:"approver_group"`
	MaxMinutes    int    `json:"max_minutes"`
	RecordedOnly  bool   `json:"recorded_only"`
	RecordedKind  string `json:"recorded_kind"`
}

// ApprovalOf returns the requirement of policies, nil for none.
func ApprovalOf(policies []Policy) *Approval {
	if len(policies) == 0 {
		return nil
	}
	a := &Approval{MaxMinutes: maxOf(policies), ApproverGroup: policies[0].ApproverGroup}
	for _, p := range policies[1:] {
		if p.ApproverGroup != a.ApproverGroup {
			a.ApproverGroup = ""
		}
	}
	if kind, restricted := RequiredKind(policies); restricted {
		a.RecordedOnly, a.RecordedKind = true, cmp.Or(kind, KindNone)
	}
	return a
}

// ForDevice returns the DeviceGating of client among groups (the organization's), in the organization of ctx. With
// the setting off it is empty. Policies that can't be read: PolicyReader.
func (s *Manager) ForDevice(ctx context.Context, client *clientdata.Client, groups []*cgroups.ClientGroup) (DeviceGating, error) {
	out := DeviceGating{Policies: map[string]Policy{}, Held: map[string]bool{}}
	g, err := s.gating(ctx, []string{client.GetID()})
	if err != nil {
		return out, err
	}
	for _, p := range g.Policies {
		out.Policies[p.GroupID] = p
	}
	out.Required = requiring(g, client, groups)
	byID := make(map[string]*cgroups.ClientGroup, len(groups))
	for _, grp := range groups {
		byID[grp.ID] = grp
	}
	for _, id := range g.Held[client.GetID()] {
		if grp := byID[id]; grp == nil || !inGroup(client, grp) {
			out.Held[id] = true
		}
	}
	return out, nil
}
