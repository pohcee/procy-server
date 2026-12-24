package chserver

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/remotesession"
)

// desktopApprovalAPI is a desktop API whose desktops can be recorded (kept in a directory) but the organization
// doesn't record them, where c1 is in the group "site", which needs approval with policy, and sam may do everything
// on it with a fitting approval. Sessions are checked every 200 ms.
type desktopApprovalAPI struct {
	*desktopAPI
	r   *recordedAPI
	dir string
}

func newDesktopApprovalAPI(t *testing.T, policy map[string]any) *desktopApprovalAPI {
	dir := filepath.Join(t.TempDir(), "desktops")
	a := newDesktopAPI(t, func(c *chconfig.Config) {
		c.Recordings.DesktopStore, c.Recordings.DesktopDirectory = chconfig.DesktopStoreDirectory, dir
	})
	a.users.mu.Lock()
	a.users.groups["sam"] = []string{"tunnels", "vault", "commands", "sam"}
	a.users.permissions["sam"] = []string{users.PermissionScheduler, users.PermissionUploads}
	a.users.groups["viewer"] = []string{"viewer", "commands"}
	a.users.permissions["viewer"] = []string{users.PermissionRecordings}
	a.users.mu.Unlock()
	a.al.CloseRemoteSessions()
	a.al.remoteSessions = remotesession.New(remotesession.Options{AuthorizeEvery: 200 * time.Millisecond, Log: a.al.Logger,
		Guacd: a.al.guacd})
	a.al.initRouter()
	a.server = httptest.NewServer(a.al.router)
	t.Cleanup(a.server.Close)
	t.Cleanup(a.al.CloseRemoteSessions)

	var st struct {
		Desktop desktopRecordingSettings `json:"desktop"`
	}
	require.Eventually(t, func() bool {
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings/settings", nil), &st))
		return st.Desktop.CanTurnOn
	}, 30*time.Second, 20*time.Millisecond, "the store passes its check")
	require.Equal(t, recordings.Off, st.Desktop.Mode, "the organization doesn't record desktops")
	a.create("vault", "c1", desktopCredential())
	p, _ := a.dial("root", "") // who trusts the device's certificate
	p.send(openDesktop())
	p.next("", "ready")
	p.send(map[string]any{"type": "disconnect"})
	p.next("", "exit")

	site := cgroups.ParamValues{"c1"}
	require.NoError(t, a.al.clientGroupProvider.Create(storageTestCtx(), &cgroups.ClientGroup{ID: "site",
		Params: &cgroups.ClientParams{ClientID: &site}, AllowedUserGroups: []string{"tunnels"}}))
	a.ok(http.StatusOK, "root", http.MethodPut, "/access-requests/policies/site", policy)
	return &desktopApprovalAPI{desktopAPI: a, r: &recordedAPI{terminalAPI: a.terminalAPI}, dir: dir}
}

func desktopRequest(kind string) map[string]any {
	return map[string]any{"client_id": "c1", "kind": kind, "reason": "look at the screen", "minutes": 60}
}

// openRecordedDesktop opens c1's desktop as sam and waits for its first picture.
func (a *desktopApprovalAPI) openRecordedDesktop() (*page, map[string]any) {
	a.t.Helper()
	p, _ := a.dial("sam", "")
	p.send(openDesktop())
	ready := p.next("", "ready")
	p.next("4.sync,1.1,1.1;")
	return p, ready
}

// With an approval of a recorded desktop, sam may open the device's desktop on the website, recorded although the
// organization doesn't record desktops, and nothing else: no terminal, no tunnel, no VNC, no commands.
func TestRecordedDesktopApproval(t *testing.T) {
	a := newDesktopApprovalAPI(t, map[string]any{"max_minutes": 120})
	id := a.r.ask(desktopRequest(accessrequests.KindRecordedDesktop))
	v := a.r.approve(id, "")
	assert.Equal(t, accessrequests.KindRecordedDesktop, v.Kind)

	plan := a.plan("sam", remotesession.Open{Kind: remotesession.KindRDP})
	assert.True(t, plan.RecordedOnly)
	assert.Equal(t, id, plan.AccessRequestID)
	assert.False(t, plan.CanSave)
	p, ready := a.openRecordedDesktop()
	assert.Equal(t, remotesession.RecordRequired, ready["recording"], "whatever the organization's setting")
	assert.Equal(t, true, ready["recorded_only"])
	assert.Equal(t, remotesession.DesktopRecordedNotice, ready["notice"])
	p.send(map[string]any{"type": "disconnect"})
	p.next("", "exit")

	var list []recordings.Recording
	require.Eventually(t, func() bool {
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet,
			"/recordings?kind=desktop&access_request_id="+id, nil), &list))
		return len(list) == 1 && list[0].State != recordings.StateRecording
	}, 20*time.Second, 50*time.Millisecond)
	assert.Equal(t, id, list[0].AccessRequestID)
	assert.True(t, list[0].Required)

	// the terminal, files and every other way in
	for _, kind := range []string{remotesession.KindSSH, remotesession.KindSFTP, remotesession.KindSMB} {
		_, err := a.prepare("sam", remotesession.Open{Kind: kind})
		requireCode(t, remotesession.CodeAccessRequestRequired, err)
	}
	pt, _ := a.dial("sam", "")
	pt.send(openC1())
	refused := pt.next("", "error")
	assert.Equal(t, remotesession.CodeAccessRequestRequired, refused["code"])
	assert.Contains(t, refused["message"], "is for a recorded remote desktop on the website only")

	a.r.refused("sam", http.MethodGet, "/clients/c1/stored-tunnels", nil)
	a.r.refused("sam", http.MethodPut, "/clients/c1/tunnels?local=8080&remote=127.0.0.1:3389&scheme=rdp", nil)
	a.r.refused("sam", http.MethodPost, "/clients/c1/commands", map[string]any{"command": "ls"})
	a.r.refused("sam", http.MethodPost, "/clients/c1/scripts", map[string]any{"script": "bHM="})
	for _, scheme := range []string{"vnc", "realvnc"} {
		code, got := a.do("sam", http.MethodPut, "/clients/c1/tunnels?local=8080&remote=127.0.0.1:5900&scheme="+scheme, nil)
		assert.Equal(t, http.StatusForbidden, code, got)
		assert.Contains(t, got, accessrequests.ErrCodeRequired)
		assert.Contains(t, got, "VNC sessions aren't recorded", scheme)
	}

	ctx := storageTestCtx()
	sam, err := a.users.GetByUsername(ctx, "sam")
	require.NoError(t, err)
	c1, err := a.al.clientService.GetByID(ctx, "c1")
	require.NoError(t, err)
	groups, err := a.al.clientGroupProvider.GetAll(ctx)
	require.NoError(t, err)
	for _, use := range []clients.Use{{Kind: clients.UseDevice}, {Kind: clients.UseService, Host: "127.0.0.1", Port: 3389},
		{Kind: clients.UseRecordedTerminal, Host: "127.0.0.1", Port: 22}, {Kind: clients.UseSchedule}, {Kind: clients.UsePublicPort}} {
		_, err := a.al.clientService.CheckClientsAccessFor(ctx, []*clientdata.Client{c1}, sam, groups, use)
		assert.True(t, accessrequests.IsRefusal(err), "%+v: %v", use, err)
	}
	_, err = a.al.clientService.CheckClientsAccessFor(ctx, []*clientdata.Client{c1}, sam, groups,
		clients.Use{Kind: clients.UseRecordedDesktop, Host: "127.0.0.1", Port: 3389})
	assert.NoError(t, err)
	for _, svc := range []*accessrequests.Service{nil, {Host: "127.0.0.1", Port: 3389}} {
		_, ok, err := a.al.accessRequests.ApprovedUntil(ctx, accessrequests.Target{Username: "sam", ClientID: "c1", Service: svc})
		require.NoError(t, err)
		assert.False(t, ok, "nothing for agents")
	}

	// another person can't use it
	_, err = a.prepare("tunnels", remotesession.Open{Kind: remotesession.KindRDP})
	requireCode(t, remotesession.CodeAccessRequestRequired, err)
}

// An approval of a recorded terminal doesn't open the desktop.
func TestRecordedTerminalApprovalRefusesADesktop(t *testing.T) {
	a := newDesktopApprovalAPI(t, map[string]any{"max_minutes": 120})
	a.r.approve(a.r.ask(desktopRequest(accessrequests.KindRecordedTerminal)), "")
	p, _ := a.dial("sam", "")
	p.send(openDesktop())
	refused := p.next("", "error")
	assert.Equal(t, remotesession.CodeAccessRequestRequired, refused["code"])
	assert.Contains(t, refused["message"], "is for a recorded terminal in the browser only")
	assert.Empty(t, p.out, "nothing of the desktop was shown")
}

// A recorded session allows both the terminal and the desktop, each recorded.
func TestRecordedSessionApproval(t *testing.T) {
	a := newDesktopApprovalAPI(t, map[string]any{"max_minutes": 120})
	a.r.approve(a.r.ask(desktopRequest(accessrequests.KindRecordedSession)), "")
	assert.True(t, a.plan("sam", remotesession.Open{Kind: remotesession.KindRDP}).RecordedOnly)
	a.r.refused("sam", http.MethodGet, "/clients/c1/stored-tunnels", nil)
	p, ready := a.openRecordedDesktop()
	assert.Equal(t, remotesession.RecordRequired, ready["recording"])
	p.send(map[string]any{"type": "disconnect"})
	p.next("", "exit")
}

// The desktop ends when its approval ends, early or by expiring.
func TestRecordedDesktopEndsWithItsApproval(t *testing.T) {
	a := newDesktopApprovalAPI(t, map[string]any{"max_minutes": 120})
	id := a.r.ask(desktopRequest(accessrequests.KindRecordedDesktop))
	a.r.approve(id, "")
	p, _ := a.openRecordedDesktop()
	a.ok(http.StatusOK, "root", http.MethodPost, "/access-requests/"+id+"/end", nil)
	end := p.next("", "exit")
	assert.Equal(t, remotesession.ReasonAccessEnded, end["reason"])

	// expiring: the approval's end moved to now in the data
	id = a.r.ask(desktopRequest(accessrequests.KindRecordedDesktop))
	a.r.approve(id, "")
	p, _ = a.openRecordedDesktop()
	_, err := a.repos.AccessRequests.End(storageTestCtx(), id, accessrequests.SystemName, accessrequests.EndExpired)
	require.NoError(t, err)
	end = p.next("", "exit")
	assert.Equal(t, remotesession.ReasonAccessEnded, end["reason"])
}

// A recording that fails halfway ends the desktop that only an approval of a recorded desktop opened.
func TestRecordedDesktopApprovalRecordingFailsHalfway(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("needs Unix modes that bind the user")
	}
	a := newDesktopApprovalAPI(t, map[string]any{"max_minutes": 120})
	a.r.approve(a.r.ask(desktopRequest(accessrequests.KindRecordedDesktop)), "")
	p, _ := a.openRecordedDesktop()
	(&recordedDesktopAPI{desktopAPI: a.desktopAPI}).draw(200, 30, 30)
	p.next("4.sync,1.2,1.2;")

	var dirs []string
	_ = filepath.WalkDir(a.dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	for _, d := range dirs {
		require.NoError(t, os.Chmod(d, 0o500))
	}
	t.Cleanup(func() {
		for _, d := range dirs {
			_ = os.Chmod(d, 0o700)
		}
	})
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := range 60 {
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
			}
			(&recordedDesktopAPI{desktopAPI: a.desktopAPI}).draw(i, 100, 100)
		}
	}()
	f := p.next("", "exit")
	assert.Equal(t, remotesession.ReasonRecordingFailed, f["reason"])
}

// Where desktops can't be recorded, nobody may ask for or choose a kind with desktops, and an approval of one opens
// nothing.
func TestRecordedDesktopsUnavailableHere(t *testing.T) {
	a := newDesktopApprovalAPI(t, map[string]any{"max_minutes": 120})
	id := a.r.ask(desktopRequest(accessrequests.KindRecordedDesktop))
	a.r.approve(id, "")
	store := a.al.desktopStore
	a.al.desktopStore = nil // no place for desktop recordings

	var kinds []map[string]any
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "sam", http.MethodGet, "/access-requests/kinds", nil), &kinds))
	got := map[string]bool{}
	for _, k := range kinds {
		got[k["kind"].(string)] = k["available"].(bool)
		if !k["available"].(bool) {
			assert.NotEmpty(t, k["message"], k["kind"])
		}
	}
	assert.Equal(t, map[string]bool{"device": true, "recorded_terminal": true, "recorded_desktop": false, "recorded_session": false}, got)

	for _, kind := range []string{accessrequests.KindRecordedDesktop, accessrequests.KindRecordedSession} {
		code, body := a.do("sam", http.MethodPost, "/access-requests", desktopRequest(kind))
		assert.Equal(t, http.StatusConflict, code, body)
		code, body = a.do("root", http.MethodPut, "/access-requests/policies/site",
			map[string]any{"max_minutes": 120, "recorded_terminal_only": true, "recorded_kind": kind})
		assert.Equal(t, http.StatusConflict, code, body)
		assert.Contains(t, body, errCodeDesktopRecordingUnavailable)
	}
	a.r.ask(desktopRequest(accessrequests.KindRecordedTerminal))

	// opening checks this server's store
	a.al.desktopStore = store
	a.al.recordings.SetDesktopStore(nil, nil)
	p, _ := a.dial("sam", "")
	p.send(openDesktop())
	f := p.next("", "error")
	assert.Equal(t, remotesession.CodeRecordingUnavailable, f["code"])
	assert.Empty(t, p.out)
}

// A group set to recorded desktops: a request is of a recorded desktop, one of a terminal or the device is refused, and
// an approval of the device counts as one of a recorded desktop.
func TestPolicyOfRecordedDesktops(t *testing.T) {
	a := newDesktopApprovalAPI(t, map[string]any{"max_minutes": 120, "recorded_terminal_only": true,
		"recorded_kind": accessrequests.KindRecordedDesktop})
	var policies []map[string]any
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "sam", http.MethodGet, "/access-requests/policies", nil), &policies))
	require.Len(t, policies, 1)
	assert.Equal(t, accessrequests.KindRecordedDesktop, policies[0]["recorded_kind"])
	assert.Equal(t, true, policies[0]["recorded_terminal_only"], "what a website of the last release reads")

	for _, kind := range []string{accessrequests.KindDevice, accessrequests.KindRecordedTerminal, accessrequests.KindRecordedSession} {
		code, got := a.do("sam", http.MethodPost, "/access-requests", desktopRequest(kind))
		assert.Equal(t, http.StatusBadRequest, code, "%s: %s", kind, got)
	}
	id := a.r.ask(map[string]any{"client_id": "c1", "reason": "x", "minutes": 30})
	assert.Equal(t, accessrequests.KindRecordedDesktop, a.r.approve(id, "").Kind)
	_, err := a.prepare("sam", remotesession.Open{})
	requireCode(t, remotesession.CodeAccessRequestRequired, err)
	assert.True(t, a.plan("sam", remotesession.Open{Kind: remotesession.KindRDP}).RecordedOnly)

	var devices []map[string]any
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "sam", http.MethodGet, "/access-requests/devices", nil), &devices))
	require.Len(t, devices, 1)
	assert.Equal(t, accessrequests.KindRecordedDesktop, devices[0]["recorded_kind"])
	assert.Equal(t, accessrequests.KindRecordedDesktop, devices[0]["scope"])

	// a page of the last release sends only the flag: the kind stays
	a.ok(http.StatusOK, "root", http.MethodPut, "/access-requests/policies/site", map[string]any{"max_minutes": 60, "recorded_terminal_only": true})
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "sam", http.MethodGet, "/access-requests/policies", nil), &policies))
	assert.Equal(t, accessrequests.KindRecordedDesktop, policies[0]["recorded_kind"])
	code, got := a.do("root", http.MethodPut, "/access-requests/policies/site",
		map[string]any{"max_minutes": 60, "recorded_terminal_only": false, "recorded_kind": accessrequests.KindRecordedDesktop})
	assert.Equal(t, http.StatusBadRequest, code, got)
	code, got = a.do("root", http.MethodPut, "/access-requests/policies/site",
		map[string]any{"max_minutes": 60, "recorded_terminal_only": true, "recorded_kind": "recorded_everything"})
	assert.Equal(t, http.StatusBadRequest, code, got)
}

// Desktops that aren't recorded are ended with the terminals only when the page asks for them (desktops=true), and
// listed only with kind=all.
func TestEndUnrecordedDesktopsAPI(t *testing.T) {
	a := newDesktopApprovalAPI(t, map[string]any{"max_minutes": 120})
	p, _ := a.dial("root", "")
	p.send(openDesktop())
	f := p.next("", "ready")
	assert.Nil(t, f["recording"], "not recorded")

	a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings",
		map[string]any{"mode": "off", "retention_days": 30, "desktop_mode": "required"})

	var list struct {
		Count    int              `json:"count"`
		Desktops int              `json:"desktops"`
		Sessions []map[string]any `json:"sessions"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings/unrecorded", nil), &list))
	assert.Zero(t, list.Count, "a page that knows only terminals")
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings/unrecorded?kind=all", nil), &list))
	require.Equal(t, 1, list.Count)
	assert.Equal(t, 1, list.Desktops)
	assert.Equal(t, remotesession.KindRDP, list.Sessions[0]["kind"])

	code, got := a.do("root", http.MethodPost, "/recordings/unrecorded/end", nil)
	assert.Equal(t, http.StatusConflict, code, "terminals aren't required, and desktops weren't asked for: %s", got)
	var ended map[string]int
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPost, "/recordings/unrecorded/end?desktops=true", nil), &ended))
	assert.Equal(t, map[string]int{"ended": 1, "ended_terminals": 0, "ended_desktops": 1}, ended)
	end := p.next("", "exit")
	assert.Equal(t, remotesession.ReasonRecordingRequired, end["reason"])
}

// clipboardInstructions is a paste of the browser: a clipboard stream with its text.
var clipboardInstructions = "9.clipboard,1.5,10.text/plain;4.blob,1.5,8.c2VjcmV0;3.end,1.5;"

// noClipboardPassed checks that guacd was told not to copy or paste, that a paste of the browser doesn't reach it, and
// that what it copies doesn't reach the browser, on the desktop's latest connection.
func (a *desktopApprovalAPI) noClipboardPassed(p *page, sync string) {
	a.t.Helper()
	connects := a.guacd.Connects()
	last := connects[len(connects)-1]
	assert.Equal(a.t, "true", last["disable-copy"])
	assert.Equal(a.t, "true", last["disable-paste"])
	before := len(a.guacd.Received())
	p.typed(clipboardInstructions + "3.key,2.65,1.1;")
	require.Eventually(a.t, func() bool {
		r := a.guacd.Received()
		return len(r) > before && r[len(r)-1][0] == "key"
	}, 10*time.Second, 5*time.Millisecond)
	for _, i := range a.guacd.Received()[before:] {
		assert.NotContains(a.t, []string{"clipboard", "blob", "end"}, i[0], "a paste got to guacd: %v", i)
	}
	a.guacd.Send("clipboard", "7", "text/plain")
	a.guacd.Send("blob", "7", "Y29waWVk")
	a.guacd.Send("end", "7")
	a.guacd.Send("sync", sync, sync)
	p.next("4.sync,1." + sync + ",1." + sync + ";")
	assert.NotContains(a.t, p.out, "clipboard")
	assert.NotContains(a.t, p.out, "Y29waWVk")
}

// A desktop of an approval of a recorded desktop has no clipboard, either way: it isn't recorded. Also after it
// resumes.
func TestRecordedDesktopApprovalHasNoClipboard(t *testing.T) {
	a := newDesktopApprovalAPI(t, map[string]any{"max_minutes": 120})
	a.r.approve(a.r.ask(desktopRequest(accessrequests.KindRecordedDesktop)), "")
	p, ready := a.openRecordedDesktop()
	assert.Equal(t, true, ready["no_clipboard"])
	a.noClipboardPassed(p, "5")

	require.NoError(t, p.conn.Close()) // the network went away
	q, _ := a.dial("sam", "")
	q.send(map[string]any{"type": "resume", "session_id": ready["session_id"], "token": ready["resume_token"],
		"desktop": map[string]any{"width": 1024, "height": 768}})
	again := q.next("", "ready")
	assert.Equal(t, true, again["resumed"])
	assert.Equal(t, true, again["no_clipboard"])
	q.next("4.sync,1.1,1.1;")
	a.noClipboardPassed(q, "6")
	q.send(map[string]any{"type": "disconnect"})
	q.next("", "exit")
}

// A desktop recorded because the organization records desktops keeps its clipboard.
func TestRecordedDesktopKeepsItsClipboard(t *testing.T) {
	a := newRecordedDesktopAPI(t)
	p, _ := a.dial("tunnels", "")
	p.send(openDesktop())
	ready := p.next("", "ready")
	assert.Nil(t, ready["no_clipboard"])
	p.next("4.sync,1.1,1.1;")
	connects := a.guacd.Connects()
	assert.Equal(t, "false", connects[len(connects)-1]["disable-copy"])
	assert.Equal(t, "false", connects[len(connects)-1]["disable-paste"])
	p.typed(clipboardInstructions)
	require.Eventually(t, func() bool {
		r := a.guacd.Received()
		return len(r) > 0 && r[len(r)-1][0] == "end"
	}, 10*time.Second, 5*time.Millisecond)
	a.guacd.Send("clipboard", "7", "text/plain")
	a.guacd.Send("blob", "7", "Y29waWVk")
	a.guacd.Send("end", "7")
	p.next("3.end,1.7;")
	assert.Contains(t, p.out, "Y29waWVk")
}
