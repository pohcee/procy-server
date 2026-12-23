package chserver

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/share/query"
)

// newRecordingAPI is a terminal API with a user "viewer" who may replay recordings.
func newRecordingAPI(t *testing.T, change ...func(*chconfig.Config)) *terminalAPI {
	a := newTerminalAPI(t, change...)
	a.users.mu.Lock()
	a.users.groups["viewer"] = []string{"viewer"}
	a.users.permissions["viewer"] = []string{users.PermissionRecordings}
	a.users.mu.Unlock()
	return a
}

func (a *terminalAPI) recordingAudit() []*auditlog.Entry {
	a.t.Helper()
	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{
		Sorts: []query.SortOption{{Column: "timestamp", IsASC: true}}, Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(a.t, err)
	var res []*auditlog.Entry
	for _, e := range entries {
		if e.Application == auditlog.ApplicationClientRecording || e.Application == auditlog.ApplicationOrganizationRecordings {
			res = append(res, e)
		}
	}
	return res
}

func actions(entries []*auditlog.Entry) (res []string) {
	for _, e := range entries {
		res = append(res, e.Application+" "+e.Action+" "+e.Username)
	}
	return res
}

type eventsPage struct {
	Events []struct {
		T    int64  `json:"t"`
		O    string `json:"o"`
		Cols int    `json:"cols"`
		Rows int    `json:"rows"`
	} `json:"events"`
	Next *int `json:"next"`
	Done bool `json:"done"`
}

func TestRecordedTerminal(t *testing.T) {
	a := newRecordingAPI(t)
	target := newSSHTarget(t, map[string]string{"deploy": "s3cret-pw"})
	a.device.addr = target.addr
	a.create("vault", "c1", password("deploy", "s3cret-pw"))

	// the setting: everybody reads it, administrators change it
	var st recordingSettings
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/recordings/settings", nil), &st))
	assert.Equal(t, recordings.Off, st.Mode, "off by default")
	assert.Equal(t, recordings.DefaultRetentionDays, st.RetentionDays)
	assert.EqualValues(t, recordings.DefaultMaxOrganizationBytes, st.MaxOrganizationBytes)
	code, _ := a.do("tunnels", http.MethodPut, "/recordings/settings", map[string]any{"mode": "required", "retention_days": 30})
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = a.do("root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "sometimes", "retention_days": 30})
	assert.Equal(t, http.StatusBadRequest, code)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings",
		map[string]any{"mode": "required", "retention_days": 30}), &st))
	assert.Equal(t, recordings.Required, st.Mode)
	assert.Equal(t, "root", st.UpdatedBy)

	p, status := a.dial("tunnels", "")
	require.Equal(t, http.StatusSwitchingProtocols, status)
	p.send(openC1())
	ready := p.next("", "ready")
	assert.Equal(t, remotesession.RecordRequired, ready["recording"])
	p.next("ready> ")
	p.typed("shown-on-screen exit\r")
	p.next("", "exit")

	// replaying needs its own permission
	code, _ = a.do("tunnels", http.MethodGet, "/recordings", nil)
	assert.Equal(t, http.StatusForbidden, code)
	var list []recordings.Recording
	require.Eventually(t, func() bool {
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "viewer", http.MethodGet, "/recordings?client_id=c1", nil), &list))
		return len(list) == 1 && list[0].State == recordings.StateComplete
	}, 10*time.Second, 20*time.Millisecond)
	r := list[0]
	assert.Equal(t, "tunnels", r.Username)
	assert.Equal(t, "deploy", r.Login)
	assert.Equal(t, "name of c1", r.ClientName)
	assert.Equal(t, ready["session_id"], r.SessionID)
	assert.True(t, r.Required)
	assert.Equal(t, "exited", r.EndReason)
	code, body := a.do("viewer", http.MethodGet, "/recordings?since=yesterday", nil)
	assert.Equal(t, http.StatusBadRequest, code, body)

	code, _ = a.do("tunnels", http.MethodGet, "/recordings/"+r.ID+"/events", nil)
	assert.Equal(t, http.StatusForbidden, code)
	var page eventsPage
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "viewer", http.MethodGet, "/recordings/"+r.ID+"/events", nil), &page))
	assert.True(t, page.Done)
	var shown strings.Builder
	for _, e := range page.Events {
		b, err := base64.StdEncoding.DecodeString(e.O)
		require.NoError(t, err)
		shown.Write(b)
	}
	assert.Equal(t, p.out, shown.String(), "what was shown, as it was shown")
	assert.Equal(t, 80, page.Events[0].Cols)
	a.ok(http.StatusOK, "viewer", http.MethodGet, "/recordings/"+r.ID+"/events?from=1", nil) // the same viewing

	code, _ = a.do("viewer", http.MethodDelete, "/recordings/"+r.ID, nil)
	assert.Equal(t, http.StatusForbidden, code, "replaying isn't deleting")
	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/recordings/"+r.ID, nil)
	code, _ = a.do("viewer", http.MethodGet, "/recordings/"+r.ID, nil)
	assert.Equal(t, http.StatusNotFound, code)

	assert.Equal(t, []string{
		"organization.recordings update root",
		"client.remote_session.recording start tunnels",
		"client.remote_session.recording view viewer",
		"client.remote_session.recording delete root",
	}, actions(a.recordingAudit()))
	for _, e := range a.recordingAudit() {
		assert.NotContains(t, e.Request+e.Response, "shown-on-screen", "never what was shown")
	}
	assert.NotContains(t, a.seen.String(), "s3cret-pw")
}

func TestRequiredRecordingRefusesBeforeSignIn(t *testing.T) {
	a := newRecordingAPI(t)
	a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "required", "retention_days": 30})
	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/vault-admin/sesame", nil)

	_, err := a.prepare("tunnels", remotesession.Open{})
	requireCode(t, remotesession.CodeRecordingUnavailable, err)
	assert.Contains(t, err.Error(), "vault is locked")

	// desktops aren't recorded, so they aren't held up
	rdp, err := a.prepare("tunnels", remotesession.Open{Kind: remotesession.KindRDP})
	var e *remotesession.Error
	if errors.As(err, &e) {
		assert.NotEqual(t, remotesession.CodeRecordingUnavailable, e.Code)
	} else if assert.NoError(t, err) {
		assert.Empty(t, rdp.Record)
	}

	// "on" goes on unrecorded
	a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "on", "retention_days": 30})
	p := a.plan("tunnels", remotesession.Open{})
	assert.Equal(t, remotesession.RecordOn, p.Record)
}

func TestTerminalWithoutRecordingIsUnchanged(t *testing.T) {
	a := newRecordingAPI(t)
	target := newSSHTarget(t, map[string]string{"deploy": "s3cret-pw"})
	a.device.addr = target.addr
	a.create("vault", "c1", password("deploy", "s3cret-pw"))
	assert.Empty(t, a.plan("tunnels", remotesession.Open{}).Record)

	p, _ := a.dial("tunnels", "")
	p.send(openC1())
	ready := p.next("", "ready")
	_, ok := ready["recording"]
	assert.False(t, ok)
	p.next("ready> ")
	p.typed("x exit\r")
	p.next("", "exit")
	var list []recordings.Recording
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings", nil), &list))
	assert.Empty(t, list)
	assert.Empty(t, a.recordingAudit())
}

func TestRecordingsDisabled(t *testing.T) {
	a := newRecordingAPI(t, func(c *chconfig.Config) { c.Recordings.Disabled = true })
	code, _ := a.do("root", http.MethodGet, "/recordings/settings", nil)
	assert.Equal(t, http.StatusNotFound, code)
	assert.Empty(t, a.plan("tunnels", remotesession.Open{}).Record)
	assert.False(t, a.al.statusCapabilities().SessionRecording)
}
