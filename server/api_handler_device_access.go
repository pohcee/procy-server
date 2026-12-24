package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/routes"
)

// Who can reach a device, and why (pohcee/procy#107): the explanation of client group rules, the device's access, and
// the changes of groups that go with them. Announced by the capability device_access.

// ErrCodeGroupHasRules: a client group that selects devices by rules other than client IDs can't take or give up one
// device by ID.
const ErrCodeGroupHasRules = "group_has_rules"

// ErrCodeMatchedByPattern: the device stays in the group through a client ID pattern, so removing its ID changes
// nothing.
const ErrCodeMatchedByPattern = "matched_by_pattern"

// previewLimit caps the devices a preview lists.
const previewLimit = 200

type previewRequest struct {
	Params  *cgroups.ClientParams `json:"params"`
	GroupID string                `json:"group_id"`
}

type previewClient struct {
	ID              string               `json:"id"`
	Name            string               `json:"name"`
	Hostname        string               `json:"hostname"`
	ConnectionState string               `json:"connection_state"`
	Rules           []cgroups.RuleResult `json:"rules"`
}

type clientRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type previewResponse struct {
	Total     int             `json:"total"`
	Connected int             `json:"connected"`
	Clients   []previewClient `json:"clients"`
	Truncated bool            `json:"truncated"`
	Leaving   []clientRef     `json:"leaving"`
	// LeavingTotal counts the devices leaving; Leaving lists at most previewLimit of them.
	LeavingTotal int `json:"leaving_total"`
}

// sortByName orders devices by name ignoring case, then by ID.
func sortByName(list []*clientdata.Client) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := strings.ToLower(list[i].GetName()), strings.ToLower(list[j].GetName())
		if a != b {
			return a < b
		}
		return list[i].GetID() < list[j].GetID()
	})
}

// handlePostClientGroupPreview handles POST /client-groups/preview: the devices of the organization that rules would
// select, with each rule's result, and the members of the group being edited that they would drop.
func (al *APIListener) handlePostClientGroupPreview(w http.ResponseWriter, req *http.Request) {
	var in previewRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if err := in.Params.Validate(); err != nil {
		al.jsonErrorResponseWithError(w, http.StatusBadRequest, "Invalid client group.", err)
		return
	}
	params := in.Params
	if params == nil {
		params = &cgroups.ClientParams{}
	}
	ctx := req.Context()
	var existing *cgroups.ClientGroup
	if in.GroupID != "" {
		var err error
		if existing, err = al.clientGroupProvider.Get(ctx, in.GroupID); err != nil {
			al.jsonError(w, err)
			return
		}
	}

	all := al.clientService.GetAll(ctx)
	sortByName(all)
	out := previewResponse{Clients: []previewClient{}, Leaving: []clientRef{}}
	for _, c := range all {
		member, rules := c.ExplainParams(params)
		if member {
			out.Total++
			if c.CalculateConnectionState() == clientdata.Connected {
				out.Connected++
			}
			if len(out.Clients) < previewLimit {
				out.Clients = append(out.Clients, previewClient{ID: c.GetID(), Name: c.GetName(), Hostname: c.GetHostname(),
					ConnectionState: string(c.CalculateConnectionState()), Rules: rules})
			} else {
				out.Truncated = true
			}
		} else if existing != nil && c.BelongsTo(existing) {
			out.LeavingTotal++
			if len(out.Leaving) < previewLimit {
				out.Leaving = append(out.Leaving, clientRef{ID: c.GetID(), Name: c.GetName()})
			}
		}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

type accessVia struct {
	Kind string `json:"kind"` // "client_group" or "device"
	ID   string `json:"id,omitempty"`
}

type accessGroup struct {
	ID                string                   `json:"id"`
	Description       string                   `json:"description"`
	Member            bool                     `json:"member"`
	Held              bool                     `json:"held"`
	NoRules           bool                     `json:"no_rules"`
	ListGroup         bool                     `json:"list_group"`
	Rules             []cgroups.RuleResult     `json:"rules"`
	AllowedUserGroups []string                 `json:"allowed_user_groups"`
	Approval          *accessrequests.Approval `json:"approval"`
}

type accessUserGroup struct {
	Name     string                   `json:"name"`
	Via      []accessVia              `json:"via"`
	Approval *accessrequests.Approval `json:"approval"`
}

type accessYou struct {
	Admin    bool                     `json:"admin"`
	Via      []accessVia              `json:"via"`
	Approval *accessrequests.Approval `json:"approval"`
}

type clientAccess struct {
	ClientID   string            `json:"client_id"`
	AdminsOnly bool              `json:"admins_only"`
	OwnList    []string          `json:"own_list"`
	Groups     []accessGroup     `json:"groups"`
	UserGroups []accessUserGroup `json:"user_groups"`
	You        accessYou         `json:"you"`
}

// isListGroup reports whether p selects devices by client ID only, or has no rules: a group a device can be added
// to by ID.
func isListGroup(p *cgroups.ClientParams) bool {
	if p.HasNoParams() {
		return true
	}
	rest := *p
	rest.ClientID = nil
	return p.ClientID != nil && rest.HasNoParams()
}

// handleGetClientAccess handles GET /clients/{client_id}/access: who can reach the device and why. Administrators see
// everything; anybody else who can see the device sees only what concerns their own user groups.
func (al *APIListener) handleGetClientAccess(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	cid := mux.Vars(req)[routes.ParamClientID]
	client, err := al.clientService.GetByID(ctx, cid)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if client == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("Client with id %q not found.", cid))
		return
	}
	curUser, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	gating := accessrequests.DeviceGating{Policies: map[string]accessrequests.Policy{}, Held: map[string]bool{}}
	if al.accessRequests != nil {
		if gating, err = al.accessRequests.ForDevice(ctx, client, groups); err != nil {
			al.jsonError(w, err)
			return
		}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(explainAccess(client, groups, gating, curUser)))
}

// explainAccess builds the access of client for user (the view of an administrator, or of their own user groups).
func explainAccess(client *clientdata.Client, groups []*cgroups.ClientGroup, gating accessrequests.DeviceGating, user *users.User) clientAccess {
	admin := user.IsAdmin()
	mine := func(name string) bool { return admin || slices.Contains(user.Groups, name) }
	// a non-administrator learns no other user group: not even the name of an approver group they aren't in
	approvalFor := func(a *accessrequests.Approval) *accessrequests.Approval {
		if a == nil || admin || a.ApproverGroup == "" || slices.Contains(user.Groups, a.ApproverGroup) {
			return a
		}
		cp := *a
		cp.ApproverGroup = ""
		return &cp
	}
	required := accessrequests.ApprovalOf(gating.Required)

	out := clientAccess{ClientID: client.GetID(), OwnList: []string{}, Groups: []accessGroup{}, UserGroups: []accessUserGroup{},
		You: accessYou{Admin: admin, Via: []accessVia{}}}
	paths := map[string][]accessVia{}
	var members, held, others []accessGroup
	for _, g := range groups {
		member, rules := client.ExplainMembership(g)
		if member {
			for _, ug := range g.AllowedUserGroups {
				paths[ug] = append(paths[ug], accessVia{Kind: "client_group", ID: g.ID})
			}
		}
		if !admin && (!member || !g.OneOfUserGroupsIsAllowed(user.Groups)) {
			continue
		}
		ag := accessGroup{ID: g.ID, Description: g.Description, Member: member, Held: gating.Held[g.ID],
			NoRules: g.Params.HasNoParams(), ListGroup: isListGroup(g.Params), Rules: rules, AllowedUserGroups: []string{}}
		for _, ug := range g.AllowedUserGroups {
			if mine(ug) {
				ag.AllowedUserGroups = append(ag.AllowedUserGroups, ug)
			}
		}
		if p, ok := gating.Policies[g.ID]; ok {
			ag.Approval = approvalFor(accessrequests.ApprovalOf([]accessrequests.Policy{p}))
		}
		if !admin {
			ag.Rules = ownRulesOnly(rules)
		}
		switch {
		case member:
			members = append(members, ag)
		case ag.Held:
			held = append(held, ag)
		default:
			others = append(others, ag)
		}
	}
	out.Groups = append(append(append(out.Groups, members...), held...), others...)

	for _, ug := range client.GetAllowedUserGroups() {
		paths[ug] = append(paths[ug], accessVia{Kind: "device"})
		if mine(ug) {
			out.OwnList = append(out.OwnList, ug)
		}
	}
	names := make([]string, 0, len(paths))
	for name := range paths {
		names = append(names, name)
	}
	sort.Strings(names)
	out.AdminsOnly = true
	for _, name := range names {
		if name == users.Administrators {
			continue
		}
		out.AdminsOnly = false
		if !mine(name) {
			continue
		}
		out.UserGroups = append(out.UserGroups, accessUserGroup{Name: name, Via: paths[name], Approval: approvalFor(required)})
		if !admin {
			for _, v := range paths[name] {
				if !slices.Contains(out.You.Via, v) {
					out.You.Via = append(out.You.Via, v)
				}
			}
		}
	}
	if !admin && len(out.You.Via) > 0 {
		out.You.Approval = approvalFor(required)
	}
	return out
}

// ownRulesOnly keeps, of each rule shown to someone who isn't an administrator, only the patterns that match one of
// the device's values: the others may name devices, hosts, addresses or credentials they can't see.
func ownRulesOnly(rules []cgroups.RuleResult) []cgroups.RuleResult {
	out := make([]cgroups.RuleResult, 0, len(rules))
	for _, r := range rules {
		kept := []string{}
		for _, p := range r.Patterns {
			pv := cgroups.ParamValues{cgroups.Param(p)}
			for _, v := range r.Values {
				if pv.MatchesOneOf(v) {
					kept = append(kept, p)
					break
				}
			}
		}
		r.Patterns = kept
		out = append(out, r)
	}
	return out
}

type groupClientRequest struct {
	ClientID string `json:"client_id"`
}

// clientGroupWithExtras is the group a change of its devices returns: every field of GET /client-groups/{id}, and the
// devices the change released from access requests' holds.
type clientGroupWithExtras struct {
	ClientGroupPayload
	Released []string `json:"released"`
}

var errGroupNotFound = errors.New("client group not found")

// handlePostClientGroupClient handles POST /client-groups/{group_id}/clients: adds one device by ID to a group that
// selects devices by client ID only (or has no rules yet).
func (al *APIListener) handlePostClientGroupClient(w http.ResponseWriter, req *http.Request) {
	var in groupClientRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	in.ClientID = strings.TrimSpace(in.ClientID)
	if in.ClientID == "" {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "client_id is required.")
		return
	}
	client, err := al.clientService.GetByID(req.Context(), in.ClientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if client == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("Client with id %q not found.", in.ClientID))
		return
	}
	al.changeGroupClients(w, req, in.ClientID, true)
}

// handleDeleteClientGroupClient handles DELETE /client-groups/{group_id}/clients/{client_id}: removes one device's ID
// from a group that selects devices by client ID only. Removing the last leaves an empty list, which matches nothing.
func (al *APIListener) handleDeleteClientGroupClient(w http.ResponseWriter, req *http.Request) {
	al.changeGroupClients(w, req, mux.Vars(req)[routes.ParamClientID], false)
}

func (al *APIListener) changeGroupClients(w http.ResponseWriter, req *http.Request, clientID string, add bool) {
	ctx := req.Context()
	id := mux.Vars(req)[routes.ParamGroupID]
	mutator, ok := al.clientGroupProvider.(cgroups.Mutator)
	if !ok {
		al.jsonErrorResponseWithTitle(w, http.StatusNotImplemented, "This server's client group storage can't change one device.")
		return
	}
	var before, after *cgroups.ClientGroup
	err := mutator.Mutate(ctx, func(groups []*cgroups.ClientGroup) ([]*cgroups.ClientGroup, error) {
		var g *cgroups.ClientGroup
		for _, cur := range groups {
			if cur.ID == id {
				g = cur
			}
		}
		if g == nil {
			return nil, errGroupNotFound
		}
		if g.Params == nil {
			g.Params = &cgroups.ClientParams{}
		}
		if !isListGroup(g.Params) {
			return nil, errors2.APIError{HTTPStatus: http.StatusConflict, ErrCode: ErrCodeGroupHasRules,
				Message: fmt.Sprintf("The client group %s selects devices by rules: change its rules instead.", id)}
		}
		old := *g
		oldParams := *g.Params
		old.Params = &oldParams
		var ids cgroups.ParamValues
		if g.Params.ClientID != nil {
			ids = *g.Params.ClientID
		}
		var next cgroups.ParamValues
		if add {
			if ids.MatchesOneOf(clientID) {
				return nil, nil // already in it
			}
			next = append(slices.Clone(ids), cgroups.Param(clientID))
		} else {
			next = cgroups.ParamValues{}
			for _, p := range ids {
				if !strings.EqualFold(string(p), clientID) {
					next = append(next, p)
				}
			}
			if len(next) > 0 && next.MatchesOneOf(clientID) {
				return nil, errors2.APIError{HTTPStatus: http.StatusConflict, ErrCode: ErrCodeMatchedByPattern,
					Message: fmt.Sprintf("The device stays in %s through a client ID pattern: change the group's rules instead.", id)}
			}
			if len(next) == len(ids) {
				return nil, nil // not in it
			}
		}
		params := *g.Params
		params.ClientID = &next
		g.Params = &params
		before, after = &old, g
		return []*cgroups.ClientGroup{g}, nil
	})
	if errors.Is(err, errGroupNotFound) {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("Client Group[id=%q] not found.", id))
		return
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var released []string
	if after != nil {
		released = al.clientGroupSaved(req, before, after)
	} else if after, err = al.clientGroupProvider.Get(ctx, id); err != nil || after == nil {
		al.jsonError(w, cmpErr(err, errGroupNotFound))
		return
	}
	al.writeGroupWithExtras(w, req, after, released)
}

func cmpErr(err, otherwise error) error {
	if err != nil {
		return err
	}
	return otherwise
}

func (al *APIListener) writeGroupWithExtras(w http.ResponseWriter, req *http.Request, g *cgroups.ClientGroup, released []string) {
	ctx := req.Context()
	curUser, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	g.ClientIDs = nil
	al.clientService.PopulateGroupsWithUserClients(ctx, []*cgroups.ClientGroup{g}, curUser)
	payload, err := al.convertToClientGroupPayload(ctx, g, nil)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if released == nil {
		released = []string{}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(clientGroupWithExtras{ClientGroupPayload: payload, Released: released}))
}

type userGroupClientGroup struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	NumClients  int    `json:"num_clients"`
}

type userGroupAccess struct {
	Members      []string               `json:"members"`
	ClientGroups []userGroupClientGroup `json:"client_groups"`
	Devices      []clientRef            `json:"devices"`
	NumDevices   int                    `json:"num_devices"`
}

// userGroupAccessOf is where the user group name is used in the organization of req.
func (al *APIListener) userGroupAccessOf(req *http.Request, name string) (*userGroupAccess, error) {
	ctx := req.Context()
	all, err := al.userService.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	out := &userGroupAccess{Members: []string{}, ClientGroups: []userGroupClientGroup{}, Devices: []clientRef{}}
	for _, u := range all {
		if slices.Contains(u.Groups, name) {
			out.Members = append(out.Members, u.Username)
		}
	}
	sort.Strings(out.Members)
	devices := al.clientService.GetAll(ctx)
	sortByName(devices)
	reached := map[string]bool{}
	for _, g := range groups {
		if !g.UserGroupIsAllowed(name) {
			continue
		}
		n := 0
		for _, c := range devices {
			if c.BelongsTo(g) {
				n++
				reached[c.GetID()] = true
			}
		}
		out.ClientGroups = append(out.ClientGroups, userGroupClientGroup{ID: g.ID, Description: g.Description, NumClients: n})
	}
	for _, c := range devices {
		if slices.Contains(c.GetAllowedUserGroups(), name) {
			out.Devices = append(out.Devices, clientRef{ID: c.GetID(), Name: c.GetName()})
			reached[c.GetID()] = true
		}
	}
	out.NumDevices = len(reached)
	return out, nil
}

// handleGetUserGroupAccess handles GET /user-groups/{group_name}/access.
func (al *APIListener) handleGetUserGroupAccess(w http.ResponseWriter, req *http.Request) {
	out, err := al.userGroupAccessOf(req, mux.Vars(req)["group_name"])
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

type userGroupMembersRequest struct {
	Users []string `json:"users"`
}

// handlePutUserGroupMembers handles PUT /user-groups/{group_name}/members: sets exactly who is in the user group, in
// the organization of the request. Providers that can (users.GroupMembersSetter: the database ones) change the
// memberships in one transaction; others go user by user through the user service, as the users page does.
func (al *APIListener) handlePutUserGroupMembers(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	name := mux.Vars(req)["group_name"]
	var in userGroupMembersRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if in.Users == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "users is required: the full list of the group's members.")
		return
	}
	if strings.TrimSpace(name) == "" {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "The user group name is missing.")
		return
	}
	if name == users.Administrators && len(in.Users) == 0 {
		al.jsonError(w, users.ErrLastAdministrator)
		return
	}
	var added, removed []string
	var err error
	setter, ok := al.userService.(users.GroupMembersSetter)
	if ok {
		added, removed, err = setter.SetGroupMembers(ctx, name, in.Users)
	}
	if !ok || errors.Is(err, users.ErrGroupMembersUnsupported) {
		added, removed, err = al.setGroupMembersOneByOne(req, name, in.Users)
	}
	for _, u := range added {
		al.auditLog.Entry(auditlog.ApplicationAuthUser, auditlog.ActionUpdate).WithHTTPRequest(req).WithID(u).
			WithRequest(map[string]any{"added_to_group": name}).Save()
	}
	for _, u := range removed {
		al.auditLog.Entry(auditlog.ApplicationAuthUser, auditlog.ActionUpdate).WithHTTPRequest(req).WithID(u).
			WithRequest(map[string]any{"removed_from_group": name}).Save()
	}
	if len(added)+len(removed) > 0 {
		al.auditLog.Entry(auditlog.ApplicationAuthUserGroup, auditlog.ActionUpdate).WithHTTPRequest(req).WithID(name).
			WithRequest(in).WithResponse(map[string]any{"added": added, "removed": removed}).Save()
	}
	if err != nil {
		// one by one, the changes made before the failure stay (and are audit-logged above)
		al.jsonError(w, err)
		return
	}
	al.writeUserGroupAccess(w, req, name)
}

// setGroupMembersOneByOne is SetGroupMembers through the user service, each user re-read just before their change so
// that it keeps the groups they have by then. It returns what it changed also when it fails.
func (al *APIListener) setGroupMembersOneByOne(req *http.Request, name string, wanted []string) (added, removed []string, err error) {
	ctx := req.Context()
	all, err := al.userService.GetAll(ctx)
	if err != nil {
		return nil, nil, err
	}
	var current, existing []string
	for _, u := range all {
		existing = append(existing, u.Username)
		if slices.Contains(u.Groups, name) {
			current = append(current, u.Username)
		}
	}
	toAdd, toRemove, unknown := users.MembersDiff(current, wanted, existing)
	if len(unknown) > 0 {
		return nil, nil, users.ErrUsersNotFound(unknown)
	}
	if name == users.Administrators && len(current)+len(toAdd)-len(toRemove) <= 0 {
		return nil, nil, users.ErrLastAdministrator
	}
	change := func(username string, edit func([]string) []string) error {
		u, err := al.userService.GetByUsername(ctx, username)
		if err != nil {
			return err
		}
		if u == nil {
			return users.ErrUsersNotFound([]string{username})
		}
		groups := edit(slices.Clone(u.Groups))
		if groups == nil {
			groups = []string{}
		}
		return al.userService.Change(al.asOwner(req, username), &users.User{Groups: groups}, username)
	}
	// additions first: Administrators is never left without a member in between
	for _, u := range toAdd {
		if err := change(u, func(g []string) []string {
			if slices.Contains(g, name) {
				return g
			}
			return append(g, name)
		}); err != nil {
			return added, removed, err
		}
		added = append(added, u)
	}
	for _, u := range toRemove {
		if err := change(u, func(g []string) []string {
			return slices.DeleteFunc(g, func(x string) bool { return x == name })
		}); err != nil {
			return added, removed, err
		}
		removed = append(removed, u)
	}
	return added, removed, nil
}

func (al *APIListener) writeUserGroupAccess(w http.ResponseWriter, req *http.Request, name string) {
	out, err := al.userGroupAccessOf(req, name)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

type userGroupClientGroupsRequest struct {
	ClientGroups []string `json:"client_groups"`
}

// handlePutUserGroupClientGroups handles PUT /user-groups/{group_name}/client-groups: sets exactly which client groups
// allow the user group, in one transaction, with an audit entry per group changed.
func (al *APIListener) handlePutUserGroupClientGroups(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	name := mux.Vars(req)["group_name"]
	var in userGroupClientGroupsRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if in.ClientGroups == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "client_groups is required: the full list of the client groups that allow the user group.")
		return
	}
	if strings.TrimSpace(name) == "" {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "The user group name is missing.")
		return
	}
	if len(in.ClientGroups) > 0 {
		if err := al.userService.ExistGroups(ctx, []string{name}); err != nil {
			al.jsonError(w, err)
			return
		}
	}
	mutator, ok := al.clientGroupProvider.(cgroups.Mutator)
	if !ok {
		al.jsonErrorResponseWithTitle(w, http.StatusNotImplemented, "This server's client group storage can't change several groups at once.")
		return
	}
	changed, err := setUserGroupOn(ctx, mutator, name, in.ClientGroups)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	for _, g := range changed {
		al.auditLog.Entry(auditlog.ApplicationClientGroup, auditlog.ActionUpdate).WithHTTPRequest(req).WithRequest(g).
			WithID(g.ID).Save()
	}
	al.writeUserGroupAccess(w, req, name)
}

// setUserGroupOn makes name allowed on exactly the client groups ids (nil: on none) in one Mutate, and returns the
// groups it changed. An unknown ID fails it with 404.
func setUserGroupOn(ctx context.Context, mutator cgroups.Mutator, name string, ids []string) ([]*cgroups.ClientGroup, error) {
	var changed []*cgroups.ClientGroup
	err := mutator.Mutate(ctx, func(groups []*cgroups.ClientGroup) ([]*cgroups.ClientGroup, error) {
		changed = nil
		want := map[string]bool{}
		for _, id := range ids {
			want[id] = true
		}
		for _, g := range groups {
			delete(want, g.ID)
		}
		if len(want) > 0 {
			unknown := make([]string, 0, len(want))
			for id := range want {
				unknown = append(unknown, id)
			}
			sort.Strings(unknown)
			return nil, errors2.APIError{HTTPStatus: http.StatusNotFound,
				Message: fmt.Sprintf("Client groups not found: %s.", strings.Join(unknown, ", "))}
		}
		for _, g := range groups {
			allowed, has := slices.Contains(ids, g.ID), g.UserGroupIsAllowed(name)
			switch {
			case allowed && !has:
				g.AllowedUserGroups = append(g.AllowedUserGroups, name)
			case !allowed && has:
				g.AllowedUserGroups = slices.DeleteFunc(g.AllowedUserGroups, func(ug string) bool { return ug == name })
			default:
				continue
			}
			if g.AllowedUserGroups == nil {
				g.AllowedUserGroups = []string{}
			}
			changed = append(changed, g)
		}
		return changed, nil
	})
	return changed, err
}

// forgetUserGroup removes the deleted user group name from the allowed user groups of every client group and device
// of the organization of req (obsolete devices too: one that comes back mustn't bring the name), with an audit entry
// for each.
func (al *APIListener) forgetUserGroup(req *http.Request, name string) error {
	ctx := req.Context()
	mutator, ok := al.clientGroupProvider.(cgroups.Mutator)
	if !ok {
		return errors.New("the client group storage can't change several groups at once")
	}
	changed, err := setUserGroupOn(ctx, mutator, name, nil)
	if err != nil {
		return err
	}
	for _, g := range changed {
		al.auditLog.Entry(auditlog.ApplicationClientGroup, auditlog.ActionUpdate).WithHTTPRequest(req).WithRequest(g).
			WithID(g.ID).Save()
	}
	forgetter, ok := al.clientService.(interface {
		ForgetUserGroup(ctx context.Context, name string) (map[string][]string, error)
	})
	if !ok {
		return errors.New("the client service can't change the devices' own lists")
	}
	changedDevices, err := forgetter.ForgetUserGroup(ctx, name)
	ids := make([]string, 0, len(changedDevices))
	for id := range changedDevices {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		al.auditLog.Entry(auditlog.ApplicationClientACL, auditlog.ActionUpdate).WithHTTPRequest(req).WithID(id).
			WithRequest(clientACLRequest{AllowedUserGroups: changedDevices[id]}).Save()
	}
	return err
}
