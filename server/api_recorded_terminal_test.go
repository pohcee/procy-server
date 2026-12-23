package chserver

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/share/query"
)

// recordedAPI is a terminal API where c1 is in the group "site", which needs approval (recorded terminals only if
// recordedOnly), and sam may do everything on it with a fitting approval: tunnels, commands, the vault, uploads,
// schedules. Sessions are checked every 200 ms.
type recordedAPI struct {
	*terminalAPI
}

func newRecordedAPI(t *testing.T, recordedOnly bool) *recordedAPI {
	a := newTerminalAPI(t)
	a.users.mu.Lock()
	a.users.groups["sam"] = []string{"tunnels", "vault", "commands", "sam"}
	a.users.permissions["sam"] = []string{users.PermissionScheduler, users.PermissionUploads}
	a.users.groups["viewer"] = []string{"viewer", "commands"}
	a.users.permissions["viewer"] = []string{users.PermissionRecordings}
	a.users.mu.Unlock()
	a.al.CloseRemoteSessions()
	a.al.remoteSessions = remotesession.New(remotesession.Options{AuthorizeEvery: 200 * time.Millisecond, Log: a.al.Logger})
	a.al.initRouter()
	a.server = httptest.NewServer(a.al.router)
	t.Cleanup(a.server.Close)

	a.device.addr = newSSHTarget(t, map[string]string{"deploy": "pw"}).addr
	a.create("vault", "c1", password("deploy", "pw")) // before the group needs approval
	p, _ := a.dial("root", "")                        // who trusts the device's host key
	p.send(openC1())
	p.next("", "ready")
	p.typed("exit\r")
	p.next("", "exit")

	site := cgroups.ParamValues{"c1"}
	require.NoError(t, a.al.clientGroupProvider.Create(storageTestCtx(), &cgroups.ClientGroup{ID: "site",
		Params: &cgroups.ClientParams{ClientID: &site}, AllowedUserGroups: []string{"tunnels"}}))
	a.ok(http.StatusOK, "root", http.MethodPut, "/access-requests/policies/site",
		map[string]any{"max_minutes": 120, "recorded_terminal_only": recordedOnly})
	return &recordedAPI{terminalAPI: a}
}

// GetAll lists the users, for the emails to approvers.
func (g *groupUsers) GetAll(ctx context.Context) ([]*users.User, error) {
	g.mu.Lock()
	names := slices.Sorted(maps.Keys(g.groups))
	g.mu.Unlock()
	var all []*users.User
	for _, name := range names {
		if u, err := g.GetByUsername(ctx, name); err == nil && u != nil {
			all = append(all, u)
		}
	}
	return all, nil
}

// ask files sam's request and returns its id.
func (a *recordedAPI) ask(body map[string]any) string {
	a.t.Helper()
	code, got := a.do("sam", http.MethodPost, "/access-requests", body)
	if code != http.StatusCreated {
		log, _ := os.ReadFile(a.log)
		require.FailNow(a.t, "asking", "%d %s\n%s", code, got, log)
	}
	var v struct {
		Data accessrequests.View `json:"data"`
	}
	require.NoError(a.t, json.Unmarshal([]byte(got), &v))

	return v.Data.ID
}

func (a *recordedAPI) approve(id, kind string) *accessrequests.View {
	a.t.Helper()
	root, err := a.users.GetByUsername(storageTestCtx(), "root")
	require.NoError(a.t, err)
	v, err := a.al.accessRequests.Decide(storageTestCtx(), accessrequests.Actor{User: root, SignedIn: true}, id,
		accessrequests.Decision{Approve: true, Kind: kind})
	require.NoError(a.t, err)
	return v
}

func (a *recordedAPI) refused(user, method, path string, body any) {
	a.t.Helper()
	code, got := a.do(user, method, path, body)
	assert.Equal(a.t, http.StatusForbidden, code, "%s %s: %s", method, path, got)
	assert.Contains(a.t, got, accessrequests.ErrCodeRequired, "%s %s", method, path)
}

func (a *recordedAPI) openTerminal() (*page, map[string]any) {
	a.t.Helper()
	p, _ := a.dial("sam", "")
	p.send(openC1())
	ready := p.next("", "ready")
	p.next("ready> ")
	return p, ready
}

func recordedRequest(minutes int) map[string]any {
	return map[string]any{"client_id": "c1", "kind": accessrequests.KindRecordedTerminal, "reason": "look at the logs", "minutes": minutes}
}

// With an approval of a recorded terminal, sam may open the device's terminal in the browser, recorded (the
// organization doesn't record), with the approval in the recording, and nothing else.
func TestRecordedTerminalApproval(t *testing.T) {
	a := newRecordedAPI(t, false)
	id := a.ask(recordedRequest(60))
	v := a.approve(id, "")
	assert.Equal(t, accessrequests.KindRecordedTerminal, v.Kind)

	// the terminal: recorded, without the files panel, a saved password used, nothing saved
	plan := a.plan("sam", remotesession.Open{})
	assert.True(t, plan.RecordedOnly)
	assert.Equal(t, id, plan.AccessRequestID)
	assert.False(t, plan.CanSave)
	assert.False(t, plan.CanAcceptHostKey)
	assert.NotEmpty(t, plan.NoNewHostKey)
	p, ready := a.openTerminal()
	assert.Equal(t, true, ready["recorded_only"])
	assert.Nil(t, ready["files_token"], "no files panel")
	assert.Equal(t, "required", ready["recording"], "whatever the organization's mode: %v", ready)
	p.send(map[string]any{"type": "add_key", "key_id": 1})
	added := p.next("", "key_added", "error")
	assert.NotEqual(t, "added", added["result"], added)
	p.typed("exit\r")
	p.next("", "exit")

	var list []recordings.Recording
	require.Eventually(t, func() bool {
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings?access_request_id="+id, nil), &list))
		return len(list) == 1 && list[0].State == recordings.StateComplete
	}, 10*time.Second, 50*time.Millisecond)
	assert.Equal(t, id, list[0].AccessRequestID)
	assert.Equal(t, "sam", list[0].Username)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings?access_request_id=other", nil), &list))
	assert.Empty(t, list)

	// every other way in
	for _, kind := range []string{remotesession.KindRDP, remotesession.KindSFTP, remotesession.KindSMB} {
		_, err := a.prepare("sam", remotesession.Open{Kind: kind})
		requireCode(t, remotesession.CodeAccessRequestRequired, err)
	}
	a.refused("sam", http.MethodGet, "/clients/c1/stored-tunnels", nil)
	a.refused("sam", http.MethodPut, "/clients/c1/tunnels?local=8080&remote=127.0.0.1:22&scheme=ssh", nil)
	a.refused("sam", http.MethodPost, "/clients/c1/commands", map[string]any{"command": "ls"})
	a.refused("sam", http.MethodPost, "/clients/c1/scripts", map[string]any{"script": "bHM="})
	a.refused("sam", http.MethodGet, "/clients/c1/credentials", nil)
	code, got := a.do("sam", http.MethodPost, "/commands", map[string]any{"command": "ls", "client_ids": []string{"c1"}})
	assert.Equal(t, http.StatusForbidden, code, got)
	code, got = a.do("sam", http.MethodPost, "/scripts", map[string]any{"script": "bHM=", "client_ids": []string{"c1"}})
	assert.Equal(t, http.StatusForbidden, code, got)
	code, got = a.do("sam", http.MethodPost, "/schedules", map[string]any{"name": "n", "schedule": "0 1 * * *", "type": "command",
		"client_ids": []string{"c1"}, "command": "ls"})
	assert.Equal(t, http.StatusForbidden, code, got)

	ctx := storageTestCtx()
	sam, err := a.users.GetByUsername(ctx, "sam")
	require.NoError(t, err)
	c1, err := a.al.clientService.GetByID(ctx, "c1")
	require.NoError(t, err)
	groups, err := a.al.clientGroupProvider.GetAll(ctx)
	require.NoError(t, err)
	err = a.al.uploads.Access().CheckClientsAccess(ctx, []*clientdata.Client{c1}, sam, groups)
	assert.True(t, accessrequests.IsRefusal(err), "uploads: %v", err)
	for _, use := range []clients.Use{{Kind: clients.UseDevice}, {Kind: clients.UseService, Host: "127.0.0.1", Port: 22},
		{Kind: clients.UseSchedule}, {Kind: clients.UsePublicPort}, {Kind: clients.UseKind(99)}} {
		_, err := a.al.clientService.CheckClientsAccessFor(ctx, []*clientdata.Client{c1}, sam, groups, use)
		assert.True(t, accessrequests.IsRefusal(err), "%+v: %v", use, err)
	}
	_, err = a.al.clientService.CheckClientsAccessFor(ctx, []*clientdata.Client{c1}, sam, groups,
		clients.Use{Kind: clients.UseRecordedTerminal, Host: "127.0.0.1", Port: 22})
	assert.NoError(t, err)
	ok, err := a.al.mayKeepForDevice(ctx, sam, "c1")
	require.NoError(t, err)
	assert.False(t, ok, "no vault values of the device, no saved password")
	err = a.backend("sam").TrustHost(ctx, "c1", remotesession.Target{Host: "127.0.0.1", Port: 22}, remotesession.HostKey{}, "")
	requireCode(t, remotesession.CodeHostKeyRejected, err)
	for _, svc := range []*accessrequests.Service{nil, {Host: "127.0.0.1", Port: 22}} {
		_, ok, err = a.al.accessRequests.ApprovedUntil(ctx, accessrequests.Target{Username: "sam", ClientID: "c1", Service: svc})
		require.NoError(t, err)
		assert.False(t, ok, "an approval of a recorded terminal is none of the device or a service, for agents")
	}
}

// A terminal that runs on an approval of a recorded terminal ends when the approval ends.
func TestRecordedTerminalEndsWithItsApproval(t *testing.T) {
	a := newRecordedAPI(t, false)
	id := a.ask(recordedRequest(60))
	a.approve(id, "")
	p, _ := a.openTerminal()
	a.ok(http.StatusOK, "sam", http.MethodPost, "/access-requests/"+id+"/end", nil)
	end := p.next("", "exit")
	assert.Equal(t, remotesession.ReasonAccessEnded, end["reason"])
}

// A terminal opened with an approval of the device ends when that approval ends and only one of a recorded terminal
// remains: it wasn't recorded, and had the files panel.
func TestWiderTerminalEndsWhenOnlyARecordedApprovalRemains(t *testing.T) {
	a := newRecordedAPI(t, false)
	device := a.ask(map[string]any{"client_id": "c1", "reason": "update", "minutes": 60})
	a.approve(device, "")
	a.approve(a.ask(recordedRequest(60)), "")
	p, ready := a.openTerminal()
	assert.Nil(t, ready["recorded_only"], "the wider approval wins")
	assert.NotEmpty(t, ready["files_token"])
	a.ok(http.StatusOK, "sam", http.MethodPost, "/access-requests/"+device+"/end", nil)
	end := p.next("", "exit")
	assert.Equal(t, remotesession.ReasonAccessEnded, end["reason"])

	p, ready = a.openTerminal()
	assert.Equal(t, true, ready["recorded_only"], "now recorded")
	p.typed("exit\r")
	p.next("", "exit")
}

// A recording that can't start doesn't let the terminal start: here the vault is locked.
func TestRecordedTerminalNeedsItsRecording(t *testing.T) {
	a := newRecordedAPI(t, false)
	a.approve(a.ask(recordedRequest(60)), "")
	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/vault-admin/sesame", nil)
	_, err := a.prepare("sam", remotesession.Open{Username: "deploy", Password: "pw"})
	requireCode(t, remotesession.CodeRecordingUnavailable, err)

	a.al.recordings = nil
	_, err = a.prepare("sam", remotesession.Open{Username: "deploy", Password: "pw"})
	requireCode(t, remotesession.CodeRecordingUnavailable, err)
}

// A group that requires recorded terminals: an approval of the device counts as one of a recorded terminal, a request
// is of a recorded terminal, and one of the device is refused.
func TestPolicyRequiresRecordedTerminal(t *testing.T) {
	a := newRecordedAPI(t, true)
	code, got := a.do("sam", http.MethodPost, "/access-requests", map[string]any{"client_id": "c1", "kind": "device", "reason": "x", "minutes": 30})
	assert.Equal(t, http.StatusBadRequest, code, got)
	id := a.ask(map[string]any{"client_id": "c1", "reason": "x", "minutes": 30})
	v := a.approve(id, "")
	assert.Equal(t, accessrequests.KindRecordedTerminal, v.Kind)
	plan := a.plan("sam", remotesession.Open{})
	assert.True(t, plan.RecordedOnly)
	a.refused("sam", http.MethodGet, "/clients/c1/stored-tunnels", nil)

	var policies []map[string]any
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "sam", http.MethodGet, "/access-requests/policies", nil), &policies))
	require.Len(t, policies, 1)
	assert.Equal(t, true, policies[0]["recorded_terminal_only"])
	var devices []map[string]any
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "sam", http.MethodGet, "/access-requests/devices", nil), &devices))
	require.Len(t, devices, 1)
	assert.Equal(t, "recorded_terminal", devices[0]["scope"])
	assert.Equal(t, true, devices[0]["recorded_terminal_only"])
}

// The approver may narrow a request of the device to a recorded terminal, never widen; and nothing but the device is
// asked for or approved while a server of an earlier release runs.
func TestNarrowingAndEarlierNodes(t *testing.T) {
	a := newRecordedAPI(t, false)
	id := a.ask(recordedRequest(30))
	root, err := a.users.GetByUsername(storageTestCtx(), "root")
	require.NoError(t, err)
	_, err = a.al.accessRequests.Decide(storageTestCtx(), accessrequests.Actor{User: root, SignedIn: true}, id,
		accessrequests.Decision{Approve: true, Kind: accessrequests.KindDevice})
	assert.Error(t, err, "never wider")
	_, err = a.al.accessRequests.Decide(storageTestCtx(), accessrequests.Actor{User: root, SignedIn: true}, id,
		accessrequests.Decision{Approve: true, Kind: "everything"})
	assert.Error(t, err)

	device := a.ask(map[string]any{"client_id": "c1", "reason": "update", "minutes": 30})
	v := a.approve(device, accessrequests.KindRecordedTerminal)
	assert.Equal(t, accessrequests.KindRecordedTerminal, v.Kind, "narrowed")
	a.refused("sam", http.MethodGet, "/clients/c1/stored-tunnels", nil)
	assert.True(t, a.plan("sam", remotesession.Open{}).RecordedOnly)

	a.al.accessRequestsVersionCheck = fakeNodes{updating: true}
	code, got := a.do("sam", http.MethodPost, "/access-requests", recordedRequest(30))
	assert.Equal(t, http.StatusConflict, code, got)
	assert.Contains(t, got, publicports.ErrCodeNodesUpdating)
	other := a.ask(map[string]any{"client_id": "c1", "reason": "other", "minutes": 30})
	code, got = a.do("root", http.MethodPost, "/access-requests/"+other+"/approve", map[string]any{"kind": accessrequests.KindRecordedTerminal})
	assert.Equal(t, http.StatusConflict, code, got)
	code, got = a.do("root", http.MethodPut, "/access-requests/policies/site", map[string]any{"max_minutes": 120, "recorded_terminal_only": true})
	assert.Equal(t, http.StatusConflict, code, got)
}

// The server says it knows approvals of a recorded terminal, for the website to offer them.
func TestRecordedTerminalCapability(t *testing.T) {
	a := newRecordedAPI(t, false)
	code, got := a.do("sam", http.MethodGet, "/status", nil)
	require.Equal(t, http.StatusOK, code, got)
	assert.Contains(t, got, `"recorded_terminal_access":true`)
}

// Turning "recorded terminal only" on rewrites the running and waiting requests of the device in the data, recorded in
// the audit log; turning it off again doesn't widen them: people ask again.
func TestRequiringRecordedNarrowsInTheData(t *testing.T) {
	a := newRecordedAPI(t, false)
	running := a.ask(map[string]any{"client_id": "c1", "reason": "update", "minutes": 60})
	a.approve(running, "")
	a.ok(http.StatusOK, "root", http.MethodPut, "/access-requests/policies/site", map[string]any{"max_minutes": 120, "recorded_terminal_only": true})

	r, err := a.repos.AccessRequests.Get(storageTestCtx(), running)
	require.NoError(t, err)
	assert.Equal(t, accessrequests.KindRecordedTerminal, r.Kind, "in the data")
	var narrowed []string
	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(t, err)
	for _, e := range entries {
		if e.Application == ApplicationClientAccessRequest && e.Action == accessrequests.ActionNarrow {
			narrowed = append(narrowed, e.ID+" "+e.Username)
		}
	}
	assert.Equal(t, []string{running + " " + accessrequests.SystemName}, narrowed)

	a.ok(http.StatusOK, "root", http.MethodPut, "/access-requests/policies/site", map[string]any{"max_minutes": 120, "recorded_terminal_only": false})
	a.refused("sam", http.MethodGet, "/clients/c1/stored-tunnels", nil)
	assert.True(t, a.plan("sam", remotesession.Open{}).RecordedOnly, "still a recorded terminal only")

	// a request of the device asked now is of the device again
	a.approve(a.ask(map[string]any{"client_id": "c1", "reason": "again", "minutes": 60}), "")
	assert.Equal(t, http.StatusOK, func() int { code, _ := a.do("sam", http.MethodGet, "/clients/c1/stored-tunnels", nil); return code }())
}

// The sweep narrows what a device brings into a group that requires recorded terminals (here written as a node of
// an earlier release would).
func TestSweepNarrows(t *testing.T) {
	a := newRecordedAPI(t, true)
	ctx := storageTestCtx()
	r := &accessrequests.Request{ID: "old-1", ClientID: "c1", RequestedBy: "sam", Reason: "x", Minutes: 60, Kind: accessrequests.KindDevice}
	require.NoError(t, a.repos.AccessRequests.Create(ctx, r))
	_, err := a.repos.AccessRequests.Approve(ctx, r.ID, "root", 60, "", accessrequests.PendingFor, "")
	require.NoError(t, err)
	require.NoError(t, a.al.sweepAccessRequests(ctx))
	got, err := a.repos.AccessRequests.Get(ctx, r.ID)
	require.NoError(t, err)
	assert.Equal(t, accessrequests.KindRecordedTerminal, got.Kind)
}
