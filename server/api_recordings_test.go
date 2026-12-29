package chserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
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

// newRecordingAPI is a terminal API with a user "viewer" who may replay recordings of the devices they can access
// (c1 to c3, through the group commands), and "blind", who may replay recordings but access no device.
func newRecordingAPI(t *testing.T, change ...func(*chconfig.Config)) *terminalAPI {
	a := newTerminalAPI(t, change...)
	a.users.mu.Lock()
	a.users.groups["viewer"] = []string{"viewer", "commands"}
	a.users.permissions["viewer"] = []string{users.PermissionRecordings}
	a.users.groups["blind"] = []string{"blind"}
	a.users.permissions["blind"] = []string{users.PermissionRecordings}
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
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "blind", http.MethodGet, "/recordings", nil), &list))
	assert.Empty(t, list, "only of devices one can access")
	var values recordings.Values
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "viewer", http.MethodGet, "/recordings/values", nil), &values))
	assert.Equal(t, recordings.Values{Usernames: []string{"tunnels"}, Devices: []recordings.Device{{ID: "c1", Name: "name of c1"}}}, values)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "blind", http.MethodGet, "/recordings/values", nil), &values))
	assert.Equal(t, recordings.Values{Usernames: []string{}, Devices: []recordings.Device{}}, values, "only of devices one can access")
	code, _ = a.do("tunnels", http.MethodGet, "/recordings/values", nil)
	assert.Equal(t, http.StatusForbidden, code)
	for _, path := range []string{"", "/events", "/index"} {
		code, _ = a.do("blind", http.MethodGet, "/recordings/"+r.ID+path, nil)
		assert.Equal(t, http.StatusNotFound, code, path)
	}
	assert.Equal(t, "tunnels", r.Username)
	assert.Equal(t, "deploy", r.Login)
	assert.Equal(t, "name of c1", r.ClientName)
	assert.Equal(t, ready["session_id"], r.SessionID)
	assert.True(t, r.Required)
	assert.Equal(t, "exited", r.EndReason)
	var one recordings.Recording
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "viewer", http.MethodGet, "/recordings/"+r.ID, nil), &one))
	assert.Equal(t, recordings.IntegrityVerified, one.Integrity)
	var index struct {
		Chunks []recordings.ChunkTime `json:"chunks"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "viewer", http.MethodGet, "/recordings/"+r.ID+"/index", nil), &index))
	assert.Len(t, index.Chunks, one.Chunks)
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

	// downloading: administrators only, and in the audit log
	code, _ = a.do("viewer", http.MethodPost, "/recordings/"+r.ID+"/download", map[string]any{"format": "cast"})
	assert.Equal(t, http.StatusForbidden, code, "replaying isn't downloading")
	code, _ = a.do("root", http.MethodPost, "/recordings/"+r.ID+"/download", map[string]any{"format": "mp3"})
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = a.do("root", http.MethodPost, "/recordings/no-such-recording/download", map[string]any{"format": "cast"})
	assert.Equal(t, http.StatusNotFound, code)
	a.ok(http.StatusNoContent, "root", http.MethodPost, "/recordings/"+r.ID+"/download", map[string]any{"format": "cast"})

	code, _ = a.do("viewer", http.MethodDelete, "/recordings/"+r.ID, nil)
	assert.Equal(t, http.StatusForbidden, code, "replaying isn't deleting")
	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/recordings/"+r.ID, nil)
	code, _ = a.do("viewer", http.MethodGet, "/recordings/"+r.ID, nil)
	assert.Equal(t, http.StatusNotFound, code)

	assert.Equal(t, []string{
		"organization.recordings update root",
		"client.remote_session.recording start tunnels",
		"client.remote_session.recording view viewer",
		"client.remote_session.recording download root",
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
	assert.True(t, a.al.statusCapabilities().SessionRecording, "the settings say that it doesn't record")
	var st recordingSettings
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings/settings", nil), &st))
	assert.False(t, st.ServerRecords)
	assert.Empty(t, a.plan("tunnels", remotesession.Open{}).Record, "off: as before")

	// an organization that requires recording gets no terminal from a server that doesn't record
	a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "required", "retention_days": 30})
	_, err := a.prepare("tunnels", remotesession.Open{})
	requireCode(t, remotesession.CodeRecordingUnavailable, err)
	assert.Contains(t, err.Error(), "doesn't record")
}

func TestRecordingSettingChanges(t *testing.T) {
	a := newRecordingAPI(t, func(c *chconfig.Config) { c.Recordings.MinRetentionDays = 30 })
	code, _ := a.do("root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "on", "retention_days": 7})
	assert.Equal(t, http.StatusBadRequest, code, "under the server's minimum")
	a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "on", "retention_days": 90})

	code, body := a.do("root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "on", "retention_days": 30})
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, body, "confirmation_required")
	var st recordingSettings
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings",
		map[string]any{"mode": "on", "retention_days": 30, "confirm": true}), &st))
	assert.Equal(t, 30, st.RetentionDays)
	assert.Equal(t, 90, st.EffectiveRetentionDays, "kept as before for 7 days")
	require.NotNil(t, st.RetentionShortenedUntil)
	assert.Equal(t, 30, st.MinRetentionDays)
	assert.Equal(t, "unlocked", st.Vault)

	code, body = a.do("root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "off", "retention_days": 30})
	assert.Equal(t, http.StatusConflict, code, "turning recording off")
	assert.Contains(t, body, "confirmation_required")
	a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "off", "retention_days": 30, "confirm": true})

	entries := a.recordingAudit()
	require.Len(t, entries, 3)
	assert.Contains(t, entries[1].Response, `"retention_shortened":true`)
	assert.Contains(t, entries[2].Response, `"recording_turned_off":true`)

	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/vault-admin/sesame", nil)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings/settings", nil), &st))
	assert.Equal(t, "locked", st.Vault)
}

// An organization that saved its Administrators group before the permission recordings existed: its administrators
// replay all the same.
func TestAdministratorsReplayWithAnOlderGroup(t *testing.T) {
	a := newRecordingAPI(t)
	a.users.mu.Lock()
	a.users.saved = map[string][]string{users.Administrators: {users.PermissionTunnels, users.PermissionVault}}
	a.users.mu.Unlock()
	a.ok(http.StatusOK, "root", http.MethodGet, "/recordings", nil)
	code, _ := a.do("tunnels", http.MethodGet, "/recordings", nil)
	assert.Equal(t, http.StatusForbidden, code)
}

func TestEndUnrecordedTerminals(t *testing.T) {
	a := newRecordingAPI(t)
	target := newSSHTarget(t, map[string]string{"deploy": "s3cret-pw"})
	a.device.addr = target.addr
	a.create("vault", "c1", password("deploy", "s3cret-pw"))
	p, _ := a.dial("tunnels", "")
	p.send(openC1())
	p.next("", "ready")
	p.next("ready> ")

	a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "required", "retention_days": 90})
	var open struct {
		Count    int                  `json:"count"`
		Sessions []unrecordedTerminal `json:"sessions"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings/unrecorded", nil), &open))
	assert.Equal(t, 1, open.Count)
	require.Len(t, open.Sessions, 1)
	assert.Equal(t, "tunnels", open.Sessions[0].Username)
	assert.Equal(t, "name of c1", open.Sessions[0].ClientName)
	code, _ := a.do("tunnels", http.MethodGet, "/recordings/unrecorded", nil)
	assert.Equal(t, http.StatusForbidden, code, "administrators only")

	var ended struct {
		Ended int `json:"ended"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPost, "/recordings/unrecorded/end", nil), &ended))
	assert.Equal(t, 1, ended.Ended)
	exit := p.next("", "exit")
	assert.Equal(t, remotesession.ReasonRecordingRequired, exit["reason"])
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings/unrecorded", nil), &open))
	assert.Zero(t, open.Count)
}

// A node ends its unrecorded terminals that an administrator ended through another node.
func TestEndUnrecordedTerminalsOfOtherNodes(t *testing.T) {
	every := endUnrecordedEvery
	endUnrecordedEvery = 50 * time.Millisecond
	t.Cleanup(func() { endUnrecordedEvery = every })
	a := newRecordingAPI(t)
	target := newSSHTarget(t, map[string]string{"deploy": "s3cret-pw"})
	a.device.addr = target.addr
	a.create("vault", "c1", password("deploy", "s3cret-pw"))
	p, _ := a.dial("tunnels", "")
	p.send(openC1())
	p.next("", "ready")
	p.next("ready> ")

	a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "required", "retention_days": 90})
	_, err := a.al.recordings.EndUnrecorded(storageTestCtx()) // as another node does it: only the setting changes here
	require.NoError(t, err)
	exit := p.next("", "exit")
	assert.Equal(t, remotesession.ReasonRecordingRequired, exit["reason"])
}

// A recordings.db that can't be opened doesn't stop the server: it runs without recordings, and refuses only the
// terminals of organizations that require recording, by the copy of the modes next to the file, or all of them when
// that copy can't be read.
func TestDamagedRecordingsDatabase(t *testing.T) {
	for _, c := range []struct {
		name    string
		modes   string // the copy next to recordings.db; "" for none
		refused bool
		record  string
	}{
		{name: "required", modes: `{"modes":{"default":{"mode":"required"}}}`, refused: true},
		{name: "on", modes: `{"modes":{"default":{"mode":"on"}}}`, record: remotesession.RecordOn},
		{name: "never chosen", modes: `{"modes":{}}`},
		{name: "no copy", refused: true},
		{name: "damaged copy", modes: `{"mo`, refused: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newRecordingAPI(t, func(config *chconfig.Config) {
				dir := config.Server.DataDir
				require.NoError(t, os.WriteFile(filepath.Join(dir, "recordings.db"), []byte(strings.Repeat("not a database ", 500)), 0o600))
				if c.modes != "" {
					require.NoError(t, os.WriteFile(filepath.Join(dir, "recording-modes.json"), []byte(c.modes), 0o600))
				}
			})
			var st recordingSettings
			require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/recordings/settings", nil), &st))
			assert.NotEmpty(t, st.Problem)
			assert.False(t, st.ServerRecords)
			assert.True(t, a.al.statusCapabilities().SessionRecording, "the settings show the problem")

			p, err := a.prepare("tunnels", remotesession.Open{})
			if c.refused {
				assert.Equal(t, recordings.Required, st.Mode)
				requireCode(t, remotesession.CodeRecordingUnavailable, err)
				assert.Contains(t, err.Error(), "can't open its recordings database")
			} else {
				require.NoError(t, err)
				assert.Equal(t, c.record, p.Record)
			}
			assert.Equal(t, c.modes == "" || c.modes == `{"mo`, st.ModeUnknown)

			code, _ := a.do("root", http.MethodPut, "/recordings/settings", map[string]any{"mode": "off", "retention_days": 30, "confirm": true})
			assert.Equal(t, http.StatusServiceUnavailable, code, "nothing can be changed")
			code, _ = a.do("root", http.MethodGet, "/recordings", nil)
			assert.Equal(t, http.StatusServiceUnavailable, code)

			log, err := os.ReadFile(a.log)
			require.NoError(t, err)
			assert.Contains(t, string(log), "RECORDINGS ARE UNAVAILABLE")
		})
	}
}

// A recordings.db that was moved away gets the organization's mode back from the copy at startup, before the first
// terminal, with an audit entry.
func TestModeRestoredAtStartup(t *testing.T) {
	a := newRecordingAPI(t, func(config *chconfig.Config) {
		require.NoError(t, os.WriteFile(filepath.Join(config.Server.DataDir, "recording-modes.json"),
			[]byte(`{"modes":{"default":{"mode":"required","changed_at":"2026-12-01T00:00:00Z"}}}`), 0o600))
	})
	assert.Equal(t, remotesession.RecordRequired, a.plan("tunnels", remotesession.Open{}).Record)
	entries := a.recordingAudit()
	require.Len(t, entries, 1)
	assert.Equal(t, "organization.recordings update _system", actions(entries)[0])
	assert.JSONEq(t, `{"reason":"restored_from_copy","mode_before":"","mode":"required"}`, entries[0].Response)
	log, err := os.ReadFile(a.log)
	require.NoError(t, err)
	assert.Contains(t, string(log), "RECORDING MODE RESTORED")
}

// A copy of the modes that can't be written shows in the settings; recording still works.
func TestModeCopyProblemInTheSettings(t *testing.T) {
	a := newRecordingAPI(t, func(config *chconfig.Config) {
		// a directory where the copy goes: it can't be replaced
		require.NoError(t, os.MkdirAll(filepath.Join(config.Server.DataDir, "recording-modes.json", "x"), 0o700))
	})
	var st recordingSettings
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings/settings", nil), &st))
	assert.NotEmpty(t, st.ModeCopyProblem)
	assert.True(t, st.ServerRecords)
	assert.Empty(t, st.Problem)
}

// The ender of unrecorded terminals logs a setting it can't read once, not every round.
func TestEndUnrecordedLogsAnErrorOnce(t *testing.T) {
	a := newRecordingAPI(t)
	target := newSSHTarget(t, map[string]string{"deploy": "s3cret-pw"})
	a.device.addr = target.addr
	a.create("vault", "c1", password("deploy", "s3cret-pw"))
	p, _ := a.dial("tunnels", "")
	p.send(openC1())
	p.next("", "ready")
	p.next("ready> ")

	// the service's own ender ticks every 10 s: not during this test
	a.al.recordings = recordings.NewService(recordings.NewUnavailableStore(errors.New("disk I/O error")), nil, recordings.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.al.endUnrecordedTerminals(ctx, 10*time.Millisecond)
	}()
	time.Sleep(300 * time.Millisecond)
	cancel()
	<-done
	log, err := os.ReadFile(a.log)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(log), "reading the recording setting of default"))
}
