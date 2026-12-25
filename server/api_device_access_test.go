package chserver

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/enums"
	"github.com/pohcee/procy-server/share/models"
)

// newDeviceAccessFixture is newAccessFixture with web-01 (tags ci and linux, label site=lab-east) and web-02 (tag
// ci, label site=dc-1), and the client groups ci (tag ci, open to vendors) and lab (label site=lab-*).
func newDeviceAccessFixture(t *testing.T) (*accessFixture, *clientdata.Client) {
	t.Helper()
	web1 := clients.New(t).ID("web-01").Logger(testLog).Build()
	web1.Name = "Web 01"
	web1.SetAttributes(models.Attributes{Tags: []string{"ci", "linux"}, Labels: map[string]string{"site": "lab-east"}})
	web2 := clients.New(t).ID("web-02").Logger(testLog).Build()
	web2.Name = "Web 02"
	web2.SetAttributes(models.Attributes{Tags: []string{"ci"}, Labels: map[string]string{"site": "dc-1"}})
	f := newAccessFixtureWith(t, web1, web2)
	f.al.userService = users.NewAPIService(f.users, false, 0, -1) // the fixture's mock doesn't change users
	ci := json.RawMessage(`["ci"]`)
	gp := f.al.clientGroupProvider
	require.NoError(t, gp.Create(f.ctx, &cgroups.ClientGroup{ID: "ci", Params: &cgroups.ClientParams{Tag: &ci},
		AllowedUserGroups: []string{"vendors"}}))
	require.NoError(t, gp.Create(f.ctx, &cgroups.ClientGroup{ID: "lab", Params: &cgroups.ClientParams{
		Label: cgroups.LabelParams{"site": {"lab-*"}}}, AllowedUserGroups: []string{"site-approvers"}}))
	return f, web1
}

func decodeData[T any](t *testing.T, w interface{ Bytes() []byte }) T {
	t.Helper()
	var out struct {
		Data T `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Bytes(), &out), string(w.Bytes()))
	return out.Data
}

func TestClientGroupPreview(t *testing.T) {
	f, _ := newDeviceAccessFixture(t)

	w := f.do(t, "root", http.MethodPost, "/client-groups/preview", `{"params":{"tag":["ci"],"label":{"site":["lab-*"]}}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got := decodeData[previewResponse](t, w.Body)
	assert.Equal(t, 1, got.Total)
	assert.Equal(t, 1, got.Connected)
	require.Len(t, got.Clients, 1)
	assert.Equal(t, "web-01", got.Clients[0].ID)
	assert.Equal(t, "Web 01", got.Clients[0].Name)
	assert.Equal(t, "connected", got.Clients[0].ConnectionState)
	assert.Equal(t, []cgroups.RuleResult{
		{Rule: "tag", Operator: "or", Patterns: []string{"ci"}, Values: []string{"ci", "linux"}, Matched: true, MatchedValues: []string{"ci"}},
		{Rule: "label", Key: "site", Patterns: []string{"lab-*"}, Values: []string{"lab-east"}, Matched: true, MatchedValues: []string{"lab-east"}},
	}, got.Clients[0].Rules)
	assert.False(t, got.Truncated)
	assert.Empty(t, got.Leaving)

	// sorted by name, every device of the organization
	w = f.do(t, "root", http.MethodPost, "/client-groups/preview", `{"params":{"client_id":["*"]}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got = decodeData[previewResponse](t, w.Body)
	assert.Equal(t, 4, got.Total)
	ids := []string{}
	for _, c := range got.Clients {
		ids = append(ids, c.ID)
	}
	assert.Equal(t, []string{"c1", "c2", "web-01", "web-02"}, ids)

	// a group without rules matches nothing
	for _, body := range []string{`{"params":{}}`, `{}`} {
		w = f.do(t, "root", http.MethodPost, "/client-groups/preview", body)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.JSONEq(t, `{"data":{"total":0,"connected":0,"clients":[],"truncated":false,"leaving":[],"leaving_total":0}}`, w.Body.String())
	}

	// the members of the group being edited that the new rules drop
	w = f.do(t, "root", http.MethodPost, "/client-groups/preview", `{"params":{"tag":{"and":["ci","linux"]}},"group_id":"ci"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got = decodeData[previewResponse](t, w.Body)
	assert.Equal(t, 1, got.Total)
	assert.Equal(t, []clientRef{{ID: "web-02", Name: "Web 02"}}, got.Leaving)

	// the same validation as saving
	w = f.do(t, "root", http.MethodPost, "/client-groups/preview", `{"params":{"tag":{"xor":["ci"]}}}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), `the operator must be \"and\" or \"or\"`)

	// capitals were accepted and then matched nothing (pohcee/procy#112)
	w = f.do(t, "root", http.MethodPost, "/client-groups/preview", `{"params":{"tag":{"AND":["ci"]}}}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "in lower case")
	w = f.do(t, "root", http.MethodPost, "/client-groups/preview", `{"params":{"label":{}}}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = f.do(t, "root", http.MethodPut, "/client-groups/x", `{"id":"x","params":{"label":{}}}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, "saving refuses it too")

	w = f.do(t, "vendor", http.MethodPost, "/client-groups/preview", `{"params":{"client_id":["*"]}}`)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestClientGroupPreviewTruncates(t *testing.T) {
	more := make([]*clientdata.Client, 0, previewLimit+5)
	for i := 0; i < previewLimit+5; i++ {
		more = append(more, clients.New(t).ID("d"+string(rune('a'+i%26))+string(rune('a'+i/26))).Logger(testLog).Build())
	}
	f := newAccessFixtureWith(t, more...)
	w := f.do(t, "root", http.MethodPost, "/client-groups/preview", `{"params":{"client_id":["d*"]}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got := decodeData[previewResponse](t, w.Body)
	assert.Equal(t, previewLimit+5, got.Total)
	assert.Len(t, got.Clients, previewLimit)
	assert.True(t, got.Truncated)
}

func TestClientAccessForAdministrators(t *testing.T) {
	f, _ := newDeviceAccessFixture(t)
	w := f.do(t, "root", http.MethodPost, "/clients/web-01/acl", `{"allowed_user_groups":["site-approvers"]}`)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())

	w = f.do(t, "root", http.MethodGet, "/clients/web-01/access", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got := decodeData[clientAccess](t, w.Body)
	assert.Equal(t, "web-01", got.ClientID)
	assert.False(t, got.AdminsOnly)
	assert.Equal(t, []string{"site-approvers"}, got.OwnList)
	ids := []string{}
	for _, g := range got.Groups {
		ids = append(ids, g.ID)
	}
	assert.Equal(t, []string{"ci", "lab", "site"}, ids, "members first, then the others")
	assert.True(t, got.Groups[0].Member)
	assert.False(t, got.Groups[0].ListGroup)
	assert.False(t, got.Groups[2].Member)
	assert.True(t, got.Groups[2].ListGroup, "a group of client IDs")
	assert.Equal(t, []cgroups.RuleResult{{Rule: "client_id", Patterns: []string{"c1"}, Values: []string{"web-01"}, MatchedValues: []string{}}},
		got.Groups[2].Rules, "why not")
	assert.Nil(t, got.Groups[0].Approval)
	assert.Equal(t, []accessUserGroup{
		{Name: "site-approvers", Via: []accessVia{{Kind: "client_group", ID: "lab"}, {Kind: "device"}}},
		{Name: "vendors", Via: []accessVia{{Kind: "client_group", ID: "ci"}}},
	}, got.UserGroups)
	assert.Equal(t, accessYou{Admin: true, Via: []accessVia{}}, got.You)

	// a device only administrators reach
	w = f.do(t, "root", http.MethodGet, "/clients/c1/access", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.False(t, decodeData[clientAccess](t, w.Body).AdminsOnly, "c1 is in site, open to vendors")
	require.Equal(t, http.StatusOK, f.do(t, "root", http.MethodPut, "/user-groups/vendors/client-groups", `{"client_groups":[]}`).Code)
	w = f.do(t, "root", http.MethodGet, "/clients/c1/access", "")
	got = decodeData[clientAccess](t, w.Body)
	assert.True(t, got.AdminsOnly)
	assert.Empty(t, got.UserGroups)

	w = f.do(t, "root", http.MethodGet, "/clients/unknown/access", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestClientAccessWithApprovals(t *testing.T) {
	f, web1 := newDeviceAccessFixture(t)
	f.turnOn(t) // site, approver group site-approvers, 120 minutes
	w := f.do(t, "root", http.MethodPut, "/access-requests/policies/lab", `{"approver_group":"site-approvers","max_minutes":60}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	w = f.do(t, "root", http.MethodGet, "/clients/web-01/access", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got := decodeData[clientAccess](t, w.Body)
	byID := map[string]accessGroup{}
	for _, g := range got.Groups {
		byID[g.ID] = g
	}
	assert.Equal(t, "site-approvers", byID["lab"].Approval.ApproverGroup)
	assert.Equal(t, 60, byID["lab"].Approval.MaxMinutes)
	assert.Nil(t, byID["ci"].Approval)
	require.Len(t, got.UserGroups, 2)
	for _, ug := range got.UserGroups {
		require.NotNil(t, ug.Approval, "approval is per device, whichever way: %s", ug.Name)
		assert.Equal(t, 60, ug.Approval.MaxMinutes)
	}

	// a vendor sees their own path; the approver group they aren't in stays unnamed
	w = f.do(t, "vendor", http.MethodGet, "/clients/web-01/access", "")
	require.Equal(t, http.StatusOK, w.Code, "readable without an approval: %s", w.Body.String())
	got = decodeData[clientAccess](t, w.Body)
	assert.Equal(t, []string{"ci"}, groupIDsOf(got.Groups), "only member groups that allow their user groups")
	assert.Equal(t, []string{"vendors"}, got.Groups[0].AllowedUserGroups)
	assert.Equal(t, []accessUserGroup{{Name: "vendors", Via: []accessVia{{Kind: "client_group", ID: "ci"}},
		Approval: got.You.Approval}}, got.UserGroups)
	assert.False(t, got.You.Admin)
	assert.Equal(t, []accessVia{{Kind: "client_group", ID: "ci"}}, got.You.Via)
	require.NotNil(t, got.You.Approval)
	assert.Empty(t, got.You.Approval.ApproverGroup)
	assert.NotContains(t, w.Body.String(), "site-approvers")

	// the approver, in both user groups, sees both and the approver group
	w = f.do(t, "approver", http.MethodGet, "/clients/web-01/access", "")
	got = decodeData[clientAccess](t, w.Body)
	assert.Equal(t, []string{"ci", "lab"}, groupIDsOf(got.Groups))
	assert.Equal(t, "site-approvers", got.You.Approval.ApproverGroup)

	// a device that stops matching by itself stays held, and says so
	web1.SetAttributes(models.Attributes{Tags: []string{"ci"}, Labels: map[string]string{"site": "dc-2"}})
	w = f.do(t, "root", http.MethodGet, "/clients/web-01/access", "")
	got = decodeData[clientAccess](t, w.Body)
	byID = map[string]accessGroup{}
	for _, g := range got.Groups {
		byID[g.ID] = g
	}
	assert.False(t, byID["lab"].Member)
	assert.True(t, byID["lab"].Held)
	assert.Equal(t, []string{"ci", "lab", "site"}, groupIDsOf(got.Groups), "held after the members")
	assert.Equal(t, 60, got.UserGroups[0].Approval.MaxMinutes, "a held group's policy still applies")
	w = f.do(t, "vendor", http.MethodGet, "/clients/web-01/access", "")
	assert.NotContains(t, w.Body.String(), `"lab"`)
}

func groupIDsOf(groups []accessGroup) []string {
	out := []string{}
	for _, g := range groups {
		out = append(out, g.ID)
	}
	return out
}

func TestNonAdministratorsSeeOnlyTheirOwn(t *testing.T) {
	f, _ := newDeviceAccessFixture(t)
	w := f.do(t, "root", http.MethodPost, "/clients/c2/acl", `{"allowed_user_groups":["vendors","site-approvers"]}`)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	w = f.do(t, "root", http.MethodPut, "/client-groups/site", `{"id":"site","params":{"client_id":["c1","secret-*"]},"allowed_user_groups":["vendors","others"]}`)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())

	w = f.do(t, "vendor", http.MethodGet, "/clients/c2/access", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got := decodeData[clientAccess](t, w.Body)
	assert.Equal(t, []string{"vendors"}, got.OwnList)
	assert.Empty(t, got.Groups)
	assert.Equal(t, []accessVia{{Kind: "device"}}, got.You.Via)
	assert.Nil(t, got.You.Approval)
	assert.NotContains(t, w.Body.String(), "site-approvers")

	w = f.do(t, "vendor", http.MethodGet, "/clients/c1/access", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got = decodeData[clientAccess](t, w.Body)
	require.Len(t, got.Groups, 1)
	assert.Equal(t, []string{"vendors"}, got.Groups[0].AllowedUserGroups)
	assert.Equal(t, []string{"c1"}, got.Groups[0].Rules[0].Patterns, "patterns naming other devices are left out")
	assert.NotContains(t, w.Body.String(), "others")
	assert.NotContains(t, w.Body.String(), "secret")

	w = f.do(t, "vendor", http.MethodGet, "/clients/web-02/access", "")
	assert.Equal(t, http.StatusOK, w.Code, "web-02 is in ci, open to vendors")
	w = f.do(t, "approver", http.MethodGet, "/clients/web-02/access", "")
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestAddAndRemoveGroupClient(t *testing.T) {
	f, _ := newDeviceAccessFixture(t)

	w := f.do(t, "root", http.MethodPost, "/client-groups/site/clients", `{"client_id":"web-01"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got := decodeData[clientGroupWithExtras](t, w.Body)
	assert.Equal(t, &cgroups.ParamValues{"c1", "web-01"}, got.Params.ClientID)
	assert.Equal(t, []string{"c1", "web-01"}, *got.ClientIDs)
	assert.Equal(t, 2, *got.NumClients)
	assert.Equal(t, []string{"vendors"}, []string(*got.AllowedUserGroups))
	assert.Equal(t, []string{}, got.Released)
	assert.Contains(t, f.audit.applications(), auditlog.ApplicationClientGroup)

	w = f.do(t, "root", http.MethodPost, "/client-groups/site/clients", `{"client_id":"web-01"}`)
	require.Equal(t, http.StatusOK, w.Code, "adding again changes nothing")
	assert.Equal(t, &cgroups.ParamValues{"c1", "web-01"}, decodeData[clientGroupWithExtras](t, w.Body).Params.ClientID)

	for _, id := range []string{"c1", "web-01"} {
		w = f.do(t, "root", http.MethodDelete, "/client-groups/site/clients/"+id, "")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}
	g, err := f.al.clientGroupProvider.Get(f.ctx, "site")
	require.NoError(t, err)
	assert.Equal(t, &cgroups.ParamValues{}, g.Params.ClientID, "the last removed leaves an empty list: no device")
	w = f.do(t, "root", http.MethodGet, "/clients/c1/access", "")
	assert.False(t, decodeData[clientAccess](t, w.Body).Groups[0].Member)
	w = f.do(t, "root", http.MethodDelete, "/client-groups/site/clients/c1", "")
	assert.Equal(t, http.StatusOK, w.Code, "removing what isn't there changes nothing")

	// a group without rules becomes a list
	require.NoError(t, f.al.clientGroupProvider.Create(f.ctx, &cgroups.ClientGroup{ID: "empty", Params: &cgroups.ClientParams{}, AllowedUserGroups: []string{}}))
	w = f.do(t, "root", http.MethodPost, "/client-groups/empty/clients", `{"client_id":"c2"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, &cgroups.ParamValues{"c2"}, decodeData[clientGroupWithExtras](t, w.Body).Params.ClientID)

	// a group of rules: no
	w = f.do(t, "root", http.MethodPost, "/client-groups/ci/clients", `{"client_id":"c2"}`)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Equal(t, ErrCodeGroupHasRules, accessErrCode(t, w))
	w = f.do(t, "root", http.MethodDelete, "/client-groups/ci/clients/web-01", "")
	assert.Equal(t, ErrCodeGroupHasRules, accessErrCode(t, w))

	// a device in it by a pattern
	w = f.do(t, "root", http.MethodPut, "/client-groups/site", `{"id":"site","params":{"client_id":["web-*","c1"]},"allowed_user_groups":[]}`)
	require.Equal(t, http.StatusNoContent, w.Code)
	w = f.do(t, "root", http.MethodDelete, "/client-groups/site/clients/web-01", "")
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Equal(t, ErrCodeMatchedByPattern, accessErrCode(t, w))

	assert.Equal(t, http.StatusNotFound, f.do(t, "root", http.MethodPost, "/client-groups/nope/clients", `{"client_id":"c2"}`).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "root", http.MethodPost, "/client-groups/site/clients", `{"client_id":"nope"}`).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "root", http.MethodPost, "/client-groups/site/clients", `{}`).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodPost, "/client-groups/site/clients", `{"client_id":"c2"}`).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodDelete, "/client-groups/site/clients/c1", "").Code)
}

// Removing a device from a group that needs approval releases it, as editing the group's rules does.
func TestRemoveGroupClientReleasesTheDevice(t *testing.T) {
	f := newAccessFixture(t)
	f.turnOn(t)
	w := f.do(t, "root", http.MethodPost, "/client-groups/site/clients", `{"client_id":"c2"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = f.do(t, "vendor", http.MethodGet, "/clients/c2/stored-tunnels", "")
	assert.Equal(t, http.StatusForbidden, w.Code, "c2 now needs approval")

	w = f.do(t, "root", http.MethodDelete, "/client-groups/site/clients/c2", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"c2"}, decodeData[clientGroupWithExtras](t, w.Body).Released)
	w = f.do(t, "vendor", http.MethodGet, "/clients/c2/stored-tunnels", "")
	assert.Equal(t, http.StatusOK, w.Code, "released at once")
	assert.Contains(t, f.audit.applications(), ApplicationClientAccessRequest)
}

func TestUserGroupAccess(t *testing.T) {
	f, _ := newDeviceAccessFixture(t)
	w := f.do(t, "root", http.MethodGet, "/user-groups/vendors/access", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"members":["approver","vendor"],
		"client_groups":[{"id":"ci","description":"","num_clients":2},{"id":"site","description":"","num_clients":1}],
		"devices":[{"id":"c2","name":"Random Rport Client"}],"num_devices":4}}`, w.Body.String())

	w = f.do(t, "root", http.MethodGet, "/user-groups/nobody/access", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"members":[],"client_groups":[],"devices":[],"num_devices":0}}`, w.Body.String())
	assert.Equal(t, http.StatusForbidden, f.do(t, "vendor", http.MethodGet, "/user-groups/vendors/access", "").Code)
}

func TestPutUserGroupMembers(t *testing.T) {
	f, _ := newDeviceAccessFixture(t)
	w := f.do(t, "root", http.MethodPut, "/user-groups/site-approvers/members", `{"users":["vendor","root"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"root", "vendor"}, decodeData[userGroupAccess](t, w.Body).Members)
	for name, want := range map[string][]string{"vendor": {"vendors", "site-approvers"}, "approver": {"vendors"},
		"root": {"Administrators", "site-approvers"}} {
		u, err := f.users.GetByUsername(f.ctx, name)
		require.NoError(t, err)
		assert.ElementsMatch(t, want, u.Groups, name)
	}
	assert.Contains(t, f.audit.applications(), auditlog.ApplicationAuthUserGroup)

	w = f.do(t, "root", http.MethodPut, "/user-groups/site-approvers/members", `{"users":["nobody","vendor"]}`)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "nobody")
	w = f.do(t, "root", http.MethodPut, "/user-groups/Administrators/members", `{"users":[]}`)
	assert.Equal(t, http.StatusConflict, w.Code)
	w = f.do(t, "root", http.MethodPut, "/user-groups/vendors/members", `{}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = f.do(t, "vendor", http.MethodPut, "/user-groups/vendors/members", `{"users":["vendor"]}`)
	assert.Equal(t, http.StatusForbidden, w.Code)

	// a new group is made by its first member
	w = f.do(t, "root", http.MethodPut, "/user-groups/ops/members", `{"users":["approver"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = f.do(t, "root", http.MethodPut, "/user-groups/ops/members", `{"users":[]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Empty(t, decodeData[userGroupAccess](t, w.Body).Members)
}

func TestPutUserGroupClientGroups(t *testing.T) {
	f, _ := newDeviceAccessFixture(t)
	w := f.do(t, "root", http.MethodPut, "/user-groups/vendors/client-groups", `{"client_groups":["lab"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got := decodeData[userGroupAccess](t, w.Body)
	assert.Equal(t, []userGroupClientGroup{{ID: "lab", NumClients: 1}}, got.ClientGroups)
	for id, want := range map[string][]string{"ci": {}, "lab": {"site-approvers", "vendors"}, "site": {}} {
		g, err := f.al.clientGroupProvider.Get(f.ctx, id)
		require.NoError(t, err)
		assert.Equal(t, want, []string(g.AllowedUserGroups), id)
	}
	n := 0
	for _, a := range f.audit.applications() {
		if a == auditlog.ApplicationClientGroup {
			n++
		}
	}
	assert.Equal(t, 3, n, "an entry per group changed")

	// all or nothing
	w = f.do(t, "root", http.MethodPut, "/user-groups/vendors/client-groups", `{"client_groups":["ci","nope"]}`)
	assert.Equal(t, http.StatusNotFound, w.Code)
	g, err := f.al.clientGroupProvider.Get(f.ctx, "ci")
	require.NoError(t, err)
	assert.Empty(t, g.AllowedUserGroups)

	w = f.do(t, "root", http.MethodPut, "/user-groups/unknown-group/client-groups", `{"client_groups":["ci"]}`)
	assert.Equal(t, http.StatusNotFound, w.Code, "only existing user groups")
	w = f.do(t, "root", http.MethodPut, "/user-groups/vendors/client-groups", `{}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = f.do(t, "vendor", http.MethodPut, "/user-groups/vendors/client-groups", `{"client_groups":[]}`)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestDeleteUserGroupRemovesItsAccess(t *testing.T) {
	f, _ := newDeviceAccessFixture(t)
	w := f.do(t, "root", http.MethodDelete, "/user-groups/vendors", "")
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	for _, id := range []string{"ci", "site"} {
		g, err := f.al.clientGroupProvider.Get(f.ctx, id)
		require.NoError(t, err)
		assert.Empty(t, g.AllowedUserGroups, id)
	}
	c2, err := f.al.clientService.GetByID(f.ctx, "c2")
	require.NoError(t, err)
	assert.Empty(t, c2.GetAllowedUserGroups())
	apps := f.audit.applications()
	assert.Contains(t, apps, auditlog.ApplicationClientACL)
	assert.Contains(t, apps, auditlog.ApplicationClientGroup)

	// a new group of the same name starts without access
	require.Equal(t, http.StatusOK, f.do(t, "root", http.MethodPut, "/user-groups/vendors/members", `{"users":["vendor"]}`).Code)
	w = f.do(t, "root", http.MethodGet, "/user-groups/vendors/access", "")
	assert.JSONEq(t, `{"data":{"members":["vendor"],"client_groups":[],"devices":[],"num_devices":0}}`, w.Body.String())
}

// plainUsers hides users.GroupMembersSetter: the user service of a provider that sets members one user at a time.
type plainUsers struct{ UserService }

func TestPutUserGroupMembersOneByOne(t *testing.T) {
	f, _ := newDeviceAccessFixture(t)
	f.al.userService = plainUsers{f.al.userService}
	w := f.do(t, "root", http.MethodPut, "/user-groups/site-approvers/members", `{"users":["vendor","root"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"root", "vendor"}, decodeData[userGroupAccess](t, w.Body).Members)
	u, err := f.users.GetByUsername(f.ctx, "approver")
	require.NoError(t, err)
	assert.Equal(t, []string{"vendors"}, u.Groups, "only the group changes")
	assert.Equal(t, http.StatusNotFound, f.do(t, "root", http.MethodPut, "/user-groups/site-approvers/members", `{"users":["nobody"]}`).Code)
	assert.Equal(t, http.StatusConflict, f.do(t, "root", http.MethodPut, "/user-groups/Administrators/members", `{"users":[]}`).Code)
}

// staticUsers is the user service of a server with one static user and password.
type staticUsers struct{ UserService }

func (staticUsers) GetProviderType() enums.ProviderSource { return enums.ProviderSourceStatic }

func TestUserGroupRoutesRefuseStaticUsers(t *testing.T) {
	f, _ := newDeviceAccessFixture(t)
	f.al.userService = staticUsers{f.al.userService}
	for _, r := range [][3]string{
		{http.MethodGet, "/user-groups/vendors/access", ""},
		{http.MethodPut, "/user-groups/vendors/members", `{"users":["vendor"]}`},
		{http.MethodPut, "/user-groups/vendors/client-groups", `{"client_groups":[]}`},
	} {
		w := f.do(t, "root", r[0], r[1], r[2])
		assert.Equal(t, http.StatusBadRequest, w.Code, r[1])
		assert.Contains(t, w.Body.String(), "static user-password", r[1])
	}
}

func TestNonAdministratorsSeeNoOtherPatterns(t *testing.T) {
	f, web1 := newDeviceAccessFixture(t)
	web1.Hostname = "web-01.lab"
	w := f.do(t, "root", http.MethodPut, "/client-groups/ci",
		`{"id":"ci","params":{"tag":["ci","payroll"],"hostname":["web-*","payroll-db"],"client_auth_id":["*","cred-other"],"label":{"site":["lab-*","vault-*"]}},"allowed_user_groups":["vendors"]}`)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	w = f.do(t, "vendor", http.MethodGet, "/clients/web-01/access", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	for _, secret := range []string{"payroll", "cred-other", "vault-"} {
		assert.NotContains(t, w.Body.String(), secret)
	}
	got := decodeData[clientAccess](t, w.Body)
	require.Len(t, got.Groups, 1)
	for _, r := range got.Groups[0].Rules {
		assert.True(t, r.Matched, r.Rule)
		assert.NotEmpty(t, r.Patterns, r.Rule)
	}
	w = f.do(t, "root", http.MethodGet, "/clients/web-01/access", "")
	assert.Contains(t, w.Body.String(), "payroll-db", "administrators see every pattern")
}

func TestDeleteUserGroupCleansObsoleteDevices(t *testing.T) {
	old := clients.New(t).ID("old-01").AllowedUserGroups([]string{"vendors", "others"}).DisconnectedDuration(2 * time.Hour).Logger(testLog).Build()
	f := newAccessFixtureWith(t, old)
	f.al.userService = users.NewAPIService(f.users, false, 0, -1)
	require.Equal(t, http.StatusNoContent, f.do(t, "root", http.MethodDelete, "/user-groups/vendors", "").Code)
	assert.Equal(t, []string{"others"}, old.GetAllowedUserGroups())
}
