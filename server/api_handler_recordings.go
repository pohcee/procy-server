package chserver

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/remotedesktop/canvas"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/tenant"
)

// initRecordings sets al.recordings if browser terminals run here and the settings of recordings can be read, and starts
// the sweeper and the ender of terminals that aren't recorded, which end with ctx. With [recordings] disabled, the
// service records nothing, and refuses the terminals of organizations that require recording.
func (al *APIListener) initRecordings(ctx context.Context, repos *Repositories) {
	if al.remoteSessions == nil || repos.Recordings == nil {
		return
	}
	c := al.config.Recordings
	al.recordings = recordings.NewService(repos.Recordings, al.vaultManager, recordings.Options{
		Limits: recordings.Limits{Session: int64(c.MaxSessionMB) << 20, Organization: int64(c.MaxOrganizationMB) << 20,
			SessionOutput: int64(c.MaxSessionOutputMB) << 20},
		MaxRetentionDays:     c.MaxRetentionDays,
		DefaultRetentionDays: c.DefaultRetentionDays,
		MinRetentionDays:     c.MinRetentionDays,
		Disabled:             c.Disabled,
		Mirror:               repos.RecordingModes,
		Log:                  al.Logger,
		Meter:                al.meter,
		Desktop:              desktopOptions(c),
		Expired: func(ctx context.Context, n int) {
			e := al.auditLog.Entry(auditlog.ApplicationClientRecording, auditlog.ActionDelete).WithContext(ctx)
			if e != nil {
				e.Username = "_system"
			}
			e.WithResponse(map[string]any{"reason": "retention", "count": n}).Save()
		},
		Restored: func(ctx context.Context, from, to recordings.Mode) {
			e := al.auditLog.Entry(auditlog.ApplicationOrganizationRecordings, auditlog.ActionUpdate).WithContext(ctx)
			if e != nil {
				e.Username = "_system"
			}
			e.WithResponse(map[string]any{"reason": "restored_from_copy", "mode_before": from, "mode": to}).Save()
		},
	})
	al.views = &recentViews{seen: map[viewKey]time.Time{}}
	// before any route exists: a recordings.db that was replaced gets its modes back before the first terminal
	if err := al.recordings.SyncMirror(ctx); err != nil {
		al.Errorf("COPYING THE RECORDING MODES next to the recordings failed: %v", err)
	}
	sweepCtx, stop := context.WithCancel(ctx)
	var work sync.WaitGroup
	work.Add(2)
	go func() {
		defer work.Done()
		al.recordings.Run(sweepCtx)
	}()
	every := endUnrecordedEvery // read here, not in the goroutine: tests change it between listeners
	go func() {
		defer work.Done()
		al.endUnrecordedTerminals(sweepCtx, every)
	}()
	al.stopRecordings = func() {
		stop()
		done := make(chan struct{})
		go func() {
			work.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(recordingsStopWait):
			al.Errorf("the sweeps of recordings didn't stop within %v", recordingsStopWait)
		}
	}
	al.initDesktopStore(ctx)
}

// recordingsStopWait bounds how long the server waits, when it closes, for a sweep that is running.
const recordingsStopWait = 5 * time.Second

// endUnrecordedEvery is how often a server ends the terminals that an administrator ended for not being recorded.
var endUnrecordedEvery = 10 * time.Second

// endUnrecordedTerminals ends, on this server, the terminals and remote desktops that an administrator ended on any
// server for not being recorded (POST /recordings/unrecorded/end), until ctx ends.
func (al *APIListener) endUnrecordedTerminals(ctx context.Context, every time.Duration) {
	failed := map[tenant.ID]string{}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		type ofKind struct {
			tid     tenant.ID
			desktop bool
		}
		seen := map[ofKind]bool{}
		for _, t := range append(al.remoteSessions.Terminals(""), al.remoteSessions.Desktops("")...) {
			tid, desktop := t.Owner.Tenant, t.Kind == remotesession.KindRDP
			key := ofKind{tid, desktop}
			if t.Recorded || seen[key] {
				continue
			}
			seen[key] = true
			read, end := al.recordings.EndUnrecordedBefore, al.remoteSessions.EndUnrecorded
			if desktop {
				read, end = al.recordings.EndUnrecordedDesktopsBefore, al.remoteSessions.EndUnrecordedDesktops
			}
			before, err := read(tenant.WithID(ctx, tid))
			if err != nil {
				// once per error, not every round
				if msg := err.Error(); failed[tid] != msg {
					failed[tid] = msg
					al.Errorf("reading the recording setting of %s: %v", tid, err)
				}
				continue
			}
			delete(failed, tid)
			if !before.IsZero() {
				end(tid, before)
			}
		}
	}
}

// addRecordingRoutes adds the routes of recordings, if this server records.
func (al *APIListener) addRecordingRoutes(secureAPI, adminOnly *mux.Router) {
	if al.recordings == nil {
		return
	}
	secureAPI.HandleFunc("/recordings/settings", al.handleGetRecordingSettings).Methods(http.MethodGet)
	adminOnly.HandleFunc("/recordings/settings", al.handlePutRecordingSettings).Methods(http.MethodPut)
	adminOnly.HandleFunc("/recordings/unrecorded", al.handleListUnrecorded).Methods(http.MethodGet)
	adminOnly.HandleFunc("/recordings/unrecorded/end", al.handleEndUnrecorded).Methods(http.MethodPost)
	view := al.recordingsViewers
	secureAPI.Handle("/recordings", view(http.HandlerFunc(al.handleListRecordings))).Methods(http.MethodGet)
	secureAPI.Handle("/recordings/values", view(http.HandlerFunc(al.handleRecordingValues))).Methods(http.MethodGet)
	secureAPI.Handle("/recordings/{id}", view(http.HandlerFunc(al.handleGetRecording))).Methods(http.MethodGet)
	secureAPI.Handle("/recordings/{id}/index", view(http.HandlerFunc(al.handleGetRecordingIndex))).Methods(http.MethodGet)
	secureAPI.Handle("/recordings/{id}/events", view(http.HandlerFunc(al.handleGetRecordingEvents))).Methods(http.MethodGet)
	secureAPI.Handle("/recordings/{id}/pictures", view(http.HandlerFunc(al.handleGetRecordingPictures))).Methods(http.MethodGet)
	adminOnly.HandleFunc("/recordings/{id}", al.handleDeleteRecording).Methods(http.MethodDelete)
	adminOnly.HandleFunc("/recordings/{id}/download", al.handleDownloadRecording).Methods(http.MethodPost)
}

// recordingsViewers lets administrators and members of a group with the permission recordings through. Administrators
// pass also when their group was saved before the permission existed, as they could add it to their group anyway.
func (al *APIListener) recordingsViewers(next http.Handler) http.Handler {
	withPermission := al.permissionsMiddleware(users.PermissionRecordings)(next)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if user, err := al.getUserModelForAuth(req.Context()); err == nil && user.IsAdmin() {
			next.ServeHTTP(w, req)
			return
		}
		withPermission.ServeHTTP(w, req)
	})
}

// recordingSettings is what GET and PUT /recordings/settings return.
type recordingSettings struct {
	recordings.Setting
	// EffectiveRetentionDays is how long recordings are kept now: more than RetentionDays until
	// RetentionShortenedUntil after a shortening.
	EffectiveRetentionDays  int        `json:"effective_retention_days"`
	RetentionShortenedUntil *time.Time `json:"retention_shortened_until"`
	MinRetentionDays        int        `json:"min_retention_days"`
	MaxRetentionDays        int        `json:"max_retention_days"`
	MaxSessionBytes         int64      `json:"max_session_bytes"`
	MaxSessionOutputBytes   int64      `json:"max_session_output_bytes"`
	MaxOrganizationBytes    int64      `json:"max_organization_bytes"`
	UsedBytes               int64      `json:"used_bytes"`
	// Vault is "unlocked", "locked" or "not_set_up": recordings are made and replayed only while it is unlocked.
	Vault string `json:"vault"`
	// ServerRecords is false on a server where recording is disabled, or where its database can't be opened: it
	// refuses terminals that must be recorded.
	ServerRecords bool `json:"server_records"`
	// Problem says why recordings are unavailable on this server (its database can't be opened); empty if they aren't.
	Problem string `json:"problem,omitempty"`
	// ModeUnknown: with a Problem, the organization's mode can't be known either; its terminals are refused as if
	// recording were required.
	ModeUnknown bool `json:"mode_unknown,omitempty"`
	// ModeCopyProblem: the copy of the modes next to the recordings database couldn't be written (it is tried again
	// every minute). Recording works; if the database were lost now, an older copy would decide which terminals are
	// refused. Empty when the copy is up to date, or there is none (Postgres).
	ModeCopyProblem string `json:"mode_copy_problem,omitempty"`
	// Desktop is the recording of remote desktops; its presence tells that the server can record them.
	Desktop *desktopRecordingSettings `json:"desktop"`
}

// Vault states of recordingSettings.
const (
	vaultUnlocked = "unlocked"
	vaultLocked   = "locked"
	vaultNotSetUp = "not_set_up"
)

func (al *APIListener) recordingSettings(ctx context.Context, st recordings.Setting) (recordingSettings, error) {
	problem := al.recordings.Problem()
	used, err := al.recordings.Used(ctx)
	if err != nil && problem == nil {
		return recordingSettings{}, err
	}
	l := al.recordings.Limits()
	out := recordingSettings{Setting: st, MinRetentionDays: al.recordings.MinRetentionDays(),
		MaxRetentionDays: al.recordings.MaxRetentionDays(), MaxSessionBytes: l.Session, MaxSessionOutputBytes: l.SessionOutput,
		MaxOrganizationBytes: l.Organization, UsedBytes: used, Vault: al.vaultState(ctx), ServerRecords: !al.recordings.Disabled()}
	if al.recordings.MirrorProblem() != nil {
		out.ModeCopyProblem = "the server can't write the copy of the recording modes next to its recordings database " +
			"(see the server's log); it tries again every minute"
	}
	if problem != nil {
		out.ServerRecords = false
		out.Problem = "the server can't open the recordings database: nothing is recorded or replayed until an " +
			"administrator of the server restores it (see the server's log)"
	}
	out.Desktop = al.desktopSettings(ctx, st)
	days, until := st.EffectiveRetentionDays(al.recordings.Now())
	out.EffectiveRetentionDays = days
	if !until.IsZero() {
		out.RetentionShortenedUntil = &until
	}
	return out, nil
}

// vaultState says whether the vault of ctx's organization can encrypt recordings.
func (al *APIListener) vaultState(ctx context.Context) string {
	if al.vaultManager == nil {
		return vaultNotSetUp
	}
	st, err := al.vaultManager.Status(ctx)
	switch {
	case err != nil:
		return vaultLocked
	case st.InitStatus != vault.DbStatusInit:
		return vaultNotSetUp
	case st.LockStatus != vault.StatusUnlocked:
		return vaultLocked
	}
	return vaultUnlocked
}

var errRecordingsSystemTenant = errors2.APIError{Message: "the platform operators have no terminal sessions to record",
	HTTPStatus: http.StatusNotFound}

// handleGetRecordingSettings handles GET /recordings/settings (every member: the terminal says whether it records).
func (al *APIListener) handleGetRecordingSettings(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	if al.inSystemTenant(ctx) {
		al.jsonError(w, errRecordingsSystemTenant)
		return
	}
	st, err := al.recordings.Setting(ctx)
	unknown := false
	if err != nil && al.recordings.Problem() != nil {
		// refused as if required, see recordings.Service.Setting
		st, err, unknown = recordings.Setting{Mode: recordings.Required, RetentionDays: al.recordings.MaxRetentionDays()}, nil, true
	}
	if err == nil {
		var out recordingSettings
		if out, err = al.recordingSettings(ctx, st); err == nil {
			out.ModeUnknown = unknown
			al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
			return
		}
	}
	al.jsonError(w, err)
}

// handlePutRecordingSettings handles PUT /recordings/settings (administrators).
func (al *APIListener) handlePutRecordingSettings(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	if al.inSystemTenant(ctx) {
		al.jsonError(w, errRecordingsSystemTenant)
		return
	}
	var in struct {
		Mode          string `json:"mode"`
		RetentionDays int    `json:"retention_days"`
		// DesktopMode nil leaves the desktops' mode as it is: a page that doesn't know it changes nothing there.
		DesktopMode *string `json:"desktop_mode,omitempty"`
		// Confirm is needed to turn recording off or to shorten the retention.
		Confirm bool `json:"confirm"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	before, err := al.recordings.Setting(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if in.DesktopMode != nil {
		// desktop recordings are turned on by the operators (a server with operators): only off, or as it is
		if err := al.desktopModeAllowed(ctx, *in.DesktopMode, before.Desktop()); err != nil {
			var off errFeatureOff
			if errors.As(err, &off) {
				al.writeFeatureOff(w, off)
				return
			}
			al.jsonError(w, err)
			return
		}
	}
	st, change, err := al.recordings.PutSettings(ctx, recordings.SettingChange{Mode: in.Mode, RetentionDays: in.RetentionDays,
		DesktopMode: in.DesktopMode, By: user.Username, Confirmed: in.Confirm, CanRecordDesktops: func() error {
			if _, why := al.desktopUnavailable(ctx); why != "" {
				return errors.New(why)
			}
			return nil
		}})
	if err != nil {
		al.jsonError(w, err)
		return
	}
	response := map[string]any{"mode_before": before.Mode, "retention_days_before": before.RetentionDays,
		"desktop_mode_before": before.Desktop()}
	if change.TurnedOff {
		response["recording_turned_off"] = true
	}
	if change.DesktopTurnedOff {
		response["desktop_recording_turned_off"] = true
	}
	if change.Shortened {
		response["retention_shortened"] = true
		response["deletes_from"] = change.DeletesFrom
	}
	al.auditLog.Entry(auditlog.ApplicationOrganizationRecordings, auditlog.ActionUpdate).
		WithHTTPRequest(req).
		WithRequest(in).
		WithResponse(response).
		Save()
	out, err := al.recordingSettings(ctx, st)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

func badRecordingQuery(name string) error {
	return errors2.APIError{Message: "invalid " + name, HTTPStatus: http.StatusBadRequest}
}

// handleListRecordings handles GET /recordings?client_id=&username=&since=&until=&limit=&offset=.
func (al *APIListener) handleListRecordings(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	kinds, err := kindsOf(q.Get("kind"))
	if err != nil {
		al.jsonError(w, err)
		return
	}
	f := recordings.Filter{ClientID: q.Get("client_id"), Username: q.Get("username"),
		AccessRequestID: q.Get("access_request_id"), Kinds: kinds}
	for name, into := range map[string]*time.Time{"since": &f.Since, "until": &f.Until} {
		if v := q.Get(name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				al.jsonError(w, badRecordingQuery(name))
				return
			}
			*into = t
		}
	}
	for name, into := range map[string]*int{"limit": &f.Limit, "offset": &f.Offset} {
		if v := q.Get(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				al.jsonError(w, badRecordingQuery(name))
				return
			}
			*into = n
		}
	}
	all, devices, err := al.recordingDevices(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if !all {
		f.ClientIDs = devices
	}
	list, count, err := al.recordings.List(req.Context(), f)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, &api.SuccessPayload{Data: list, Meta: api.NewMeta(count)})
}

// handleRecordingValues handles GET /recordings/values: what the recordings the user may see can be filtered by.
func (al *APIListener) handleRecordingValues(w http.ResponseWriter, req *http.Request) {
	all, devices, err := al.recordingDevices(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if all {
		devices = nil
	}
	v, err := al.recordings.Values(req.Context(), devices)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v))
}

// recordingDevices returns true if the user of ctx may see the recordings of every device (administrators, also of
// devices that are gone), or else the devices whose recordings they may see: those they can access now.
func (al *APIListener) recordingDevices(ctx context.Context) (all bool, devices []string, err error) {
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		return false, nil, err
	}
	if user.IsAdmin() {
		return true, nil, nil
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return false, nil, err
	}
	devices = []string{}
	for _, c := range al.clientService.GetUserClients(ctx, groups, user) {
		devices = append(devices, c.GetID())
	}
	return false, devices, nil
}

// viewableRecording returns the recording id if the user of ctx may see it: administrators all, others those of
// devices they can access now. Any other is not found.
func (al *APIListener) viewableRecording(ctx context.Context, id string, verify bool) (recordings.Recording, error) {
	get := al.recordings.Get
	if verify {
		get = al.recordings.Verify
	}
	rec, err := get(ctx, id)
	if errors.Is(err, recordings.ErrVaultLocked) {
		rec, err = al.recordings.Get(ctx, id) // without its integrity
	}
	if err != nil {
		return recordings.Recording{}, err
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		return recordings.Recording{}, err
	}
	if user.IsAdmin() {
		return rec, nil
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return recordings.Recording{}, err
	}
	err = al.clientService.CheckClientAccess(ctx, rec.ClientID, user, groups)
	var refused errors2.APIError
	switch {
	case err == nil:
		return rec, nil
	case errors.As(err, &refused) && refused.HTTPStatus < 500:
		return recordings.Recording{}, recordings.ErrNotFound
	}
	return recordings.Recording{}, err
}

// handleGetRecording handles GET /recordings/{id}, with whether it matches its seal.
func (al *APIListener) handleGetRecording(w http.ResponseWriter, req *http.Request) {
	r, err := al.viewableRecording(req.Context(), mux.Vars(req)["id"], true)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(r))
}

// handleGetRecordingIndex handles GET /recordings/{id}/index: where each chunk starts, to seek. No output: not a
// viewing.
func (al *APIListener) handleGetRecordingIndex(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := mux.Vars(req)["id"]
	rec, err := al.viewableRecording(ctx, id, false)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if rec.IsDesktop() {
		parts, err := al.recordings.DesktopParts(ctx, id)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]any{"parts": parts}))
		return
	}
	times, err := al.recordings.Times(ctx, id)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]any{"chunks": times}))
}

// handleGetRecordingEvents handles GET /recordings/{id}/events?from=. It is the replay: a viewing goes in the audit log.
func (al *APIListener) handleGetRecordingEvents(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := mux.Vars(req)["id"]
	from := 0
	if v := req.URL.Query().Get("from"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			al.jsonError(w, badRecordingQuery("from"))
			return
		}
		from = n
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	rec, err := al.viewableRecording(ctx, id, false)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	page, err := al.recordings.Events(ctx, id, from)
	if err != nil {
		var apiErr errors2.APIError
		if !errors.As(err, &apiErr) {
			al.Errorf("recording %s: %v", id, err)
			err = errors2.APIError{Message: "the recording can't be read", HTTPStatus: http.StatusInternalServerError}
		}
		al.jsonError(w, err)
		return
	}
	tid, _ := tenant.FromContext(ctx)
	if from == 0 || al.views.first(viewKey{tid, user.Username, id}) {
		al.auditLog.Entry(auditlog.ApplicationClientRecording, auditlog.ActionView).
			WithHTTPRequest(req).
			WithID(id).
			WithClientID(rec.ClientID).
			WithRequest(map[string]any{"session_user": rec.Username, "login": rec.Login, "started_at": rec.StartedAt, "from": from}).
			Save()
	}
	al.views.saw(viewKey{tid, user.Username, id})
	w.Header().Set("Cache-Control", "no-store")
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(page))
}

// downloadFormat is the file a download makes of a recording of a kind: a terminal's as an asciinema .cast, a
// desktop's as a WebM video.
func downloadFormat(kind string) string {
	if kind == recordings.KindDesktop {
		return "webm"
	}
	return "cast"
}

// handleDownloadRecording handles POST /recordings/{id}/download {"format": "cast"|"webm"} (administrators). The page
// makes the file itself from the replay (/events, /pictures); this says that it does, for the audit log, before it
// starts. A downloaded file leaves the retention and access of recordings, hence administrators only.
func (al *APIListener) handleDownloadRecording(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := mux.Vars(req)["id"]
	var in struct {
		Format string `json:"format"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	rec, err := al.viewableRecording(ctx, id, false)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if in.Format != downloadFormat(rec.Kind) {
		al.jsonError(w, badRecordingQuery("format"))
		return
	}
	if rec.State == recordings.StateRecording {
		// the file would end where the recording is now
		al.jsonError(w, errors2.APIError{Message: "the recording can be downloaded once the session ends", HTTPStatus: http.StatusConflict})
		return
	}
	al.auditLog.Entry(auditlog.ApplicationClientRecording, auditlog.ActionDownload).
		WithHTTPRequest(req).
		WithID(id).
		WithClientID(rec.ClientID).
		WithRequest(map[string]any{"session_user": rec.Username, "login": rec.Login, "started_at": rec.StartedAt,
			"kind": rec.Kind, "format": in.Format}).
		Save()
	w.WriteHeader(http.StatusNoContent)
}

// handleDeleteRecording handles DELETE /recordings/{id} (administrators).
func (al *APIListener) handleDeleteRecording(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := mux.Vars(req)["id"]
	rec, err := al.recordings.Get(ctx, id)
	if err == nil {
		err = al.recordings.Delete(ctx, id)
	}
	status := http.StatusNoContent
	if errors.Is(err, recordings.ErrDeleting) {
		err, status = nil, http.StatusAccepted
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditLog.Entry(auditlog.ApplicationClientRecording, auditlog.ActionDelete).
		WithHTTPRequest(req).
		WithID(id).
		WithClientID(rec.ClientID).
		WithRequest(map[string]any{"session_user": rec.Username, "login": rec.Login, "started_at": rec.StartedAt,
			"kind": rec.Kind}).
		Save()
	w.WriteHeader(status)
}

// unrecordedTerminal is an open terminal, or remote desktop, that isn't recorded (GET /recordings/unrecorded).
type unrecordedTerminal struct {
	SessionID  string    `json:"session_id"`
	Kind       string    `json:"kind"` // ssh or rdp
	ClientID   string    `json:"client_id"`
	ClientName string    `json:"client_name"`
	Username   string    `json:"username"`
	StartedAt  time.Time `json:"started_at"`
}

// handleListUnrecorded handles GET /recordings/unrecorded?kind= (administrators): the organization's open terminals
// that aren't recorded, on this server, and with kind=all its remote desktops too (a page that doesn't know desktops
// gets terminals). Other nodes of a cluster have their own.
func (al *APIListener) handleListUnrecorded(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	open := al.remoteSessions.Terminals(tid)
	switch req.URL.Query().Get("kind") {
	case "", "ssh":
	case "all":
		open = append(open, al.remoteSessions.Desktops(tid)...)
	default:
		al.jsonError(w, badRecordingQuery("kind"))
		return
	}
	list := []unrecordedTerminal{}
	terminals, desktops := 0, 0
	for _, t := range open {
		if t.Recorded {
			continue
		}
		name := ""
		if client, err := al.activeClient(ctx, t.ClientID); err == nil && client != nil {
			name = client.GetName()
		}
		if t.Kind == remotesession.KindRDP {
			desktops++
		} else {
			terminals++
		}
		list = append(list, unrecordedTerminal{SessionID: t.SessionID, Kind: t.Kind, ClientID: t.ClientID, ClientName: name,
			Username: t.Owner.Username, StartedAt: t.StartedAt})
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]any{
		"count": len(list), "terminals": terminals, "desktops": desktops, "sessions": list,
		"this_server_only": al.config.Storage.IsPostgres()}))
}

// handleEndUnrecorded handles POST /recordings/unrecorded/end?desktops= (administrators, organizations that require
// recording): it ends the open terminals that aren't recorded, here at once and on the other nodes of a cluster within
// endUnrecordedEvery. With desktops=true it ends the remote desktops that aren't recorded too, where they are required
// to be (their own setting); only then, so that a page that says terminals ends terminals only.
func (al *APIListener) handleEndUnrecorded(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	withDesktops := false
	if v := req.URL.Query().Get("desktops"); v != "" {
		if withDesktops, err = strconv.ParseBool(v); err != nil {
			al.jsonError(w, badRecordingQuery("desktops"))
			return
		}
	}
	terminalsBefore, terr := al.recordings.EndUnrecorded(ctx)
	var desktopsBefore time.Time
	derr := errNotAsked
	if withDesktops {
		desktopsBefore, derr = al.recordings.EndUnrecordedDesktops(ctx)
	}
	switch {
	case terr != nil && !isConflict(terr):
		al.jsonError(w, terr)
		return
	case derr != nil && derr != errNotAsked && !isConflict(derr):
		al.jsonError(w, derr)
		return
	case terr != nil && derr == errNotAsked:
		al.jsonError(w, terr)
		return
	case terr != nil && derr != nil:
		al.jsonError(w, errors2.APIError{HTTPStatus: http.StatusConflict,
			Message: "the organization requires neither terminals nor remote desktops to be recorded: nothing is ended for not being recorded"})
		return
	}
	terminals, desktops := 0, 0
	response := map[string]any{}
	if terr == nil {
		terminals = al.remoteSessions.EndUnrecorded(tid, terminalsBefore)
		response["ended_unrecorded_terminals"], response["started_before"] = terminals, terminalsBefore
	}
	if derr == nil {
		desktops = al.remoteSessions.EndUnrecordedDesktops(tid, desktopsBefore)
		response["ended_unrecorded_desktops"], response["desktops_started_before"] = desktops, desktopsBefore
	}
	al.auditLog.Entry(auditlog.ApplicationOrganizationRecordings, auditlog.ActionDelete).
		WithHTTPRequest(req).
		WithResponse(response).
		Save()
	out := map[string]any{"ended": terminals + desktops}
	if withDesktops {
		out["ended_terminals"], out["ended_desktops"] = terminals, desktops
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// errNotAsked: the desktops weren't asked to be ended.
var errNotAsked = errors.New("not asked")

func isConflict(err error) bool {
	var ae errors2.APIError
	return errors.As(err, &ae) && ae.HTTPStatus == http.StatusConflict
}

// viewWindow: requests of one user for one recording within it are one viewing.
const viewWindow = 30 * time.Minute

type viewKey struct {
	tenant    tenant.ID
	username  string
	recording string
}

// recentViews remembers who replayed what lately, in this process.
type recentViews struct {
	mu   sync.Mutex
	seen map[viewKey]time.Time
}

// first is true unless k was seen within viewWindow.
func (v *recentViews) first(k viewKey) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	at, ok := v.seen[k]
	return !ok || time.Since(at) > viewWindow
}

func (v *recentViews) saw(k viewKey) {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := time.Now()
	v.seen[k] = now
	if len(v.seen) > 10000 {
		for key, at := range v.seen {
			if now.Sub(at) > viewWindow {
				delete(v.seen, key)
			}
		}
	}
}

// recordMode returns how a new terminal of the organization of ctx is recorded (remotesession.Plan.Record). It refuses
// a session that must be recorded and can't be.
func (b *remoteSessionBackend) recordMode(ctx context.Context, kind string) (string, error) {
	if b.al.recordings == nil || kind != remotesession.KindSSH && kind != remotesession.KindRDP {
		return "", nil
	}
	check := b.al.recordings.Check
	if kind == remotesession.KindRDP {
		check = b.al.recordings.CheckDesktop
	}
	mode, err := check(ctx)
	var unavailable *recordings.Unavailable
	if errors.As(err, &unavailable) {
		return "", &remotesession.Error{Code: remotesession.CodeRecordingUnavailable, Message: unavailable.Message}
	}
	if err != nil {
		return "", err
	}
	switch mode {
	case recordings.On:
		return remotesession.RecordOn, nil
	case recordings.Required:
		return remotesession.RecordRequired, nil
	}
	return "", nil
}

// Record starts the recording of a terminal (remotesession.Backend).
func (b *remoteSessionBackend) Record(ctx context.Context, s remotesession.Info, cols, rows int, required bool) (remotesession.Recorder, error) {
	if b.al.recordings == nil {
		return nil, &remotesession.Error{Code: remotesession.CodeRecordingUnavailable, Message: "This server doesn't record sessions."}
	}
	name := ""
	if client, err := b.al.activeClient(ctx, s.ClientID); err == nil && client != nil {
		name = client.GetName()
	}
	start := recordings.Start{
		SessionID: s.SessionID, ClientID: s.ClientID, ClientName: name, Username: b.owner.Username, Login: s.Username,
		Kind: s.Kind, Host: s.Target.Host, Port: s.Target.Port, Cols: cols, Rows: rows, Required: required,
		AccessRequestID: s.AccessRequestID,
	}
	var out remotesession.Recorder
	var id string
	var err error
	if s.Kind == remotesession.KindRDP {
		var r *recordings.DesktopRecorder
		if r, err = b.al.recordings.StartDesktop(ctx, start); err == nil {
			out, id = desktopSessionRecorder{r}, r.ID()
			go b.auditDesktopFailure(r, s.ClientID, required)
		}
	} else {
		var r *recordings.Recorder
		if r, err = b.al.recordings.Start(ctx, start); err == nil {
			out, id = sessionRecorder{r}, r.ID()
		}
	}
	var unavailable *recordings.Unavailable
	if errors.As(err, &unavailable) {
		return nil, &remotesession.Error{Code: remotesession.CodeRecordingUnavailable, Message: unavailable.Message}
	}
	if err != nil {
		return nil, err
	}
	b.audit(auditlog.ApplicationClientRecording, auditlog.ActionStart, s.ClientID).WithID(id).
		WithRequest(map[string]any{"session_id": s.SessionID, "required": required, "access_request_id": s.AccessRequestID,
			"kind": recordingKind(s.Kind)}).Save()
	return out, nil
}

// auditDesktopFailure notes in the audit log a desktop recording that failed before its session ended: the session
// went on unrecorded, or ended.
func (b *remoteSessionBackend) auditDesktopFailure(r *recordings.DesktopRecorder, clientID string, required bool) {
	select {
	case <-r.Failed():
	case <-r.Done():
		return
	}
	reason := "failed"
	switch err := r.Err(); {
	case errors.Is(err, canvas.ErrBehind):
		reason = recordings.ReasonBehind
	case errors.Is(err, recordings.ErrSessionFull), errors.Is(err, recordings.ErrOrganizationFull):
		reason = "limit"
	}
	b.audit(auditlog.ApplicationClientRecording, auditlog.ActionFailed, clientID).WithID(r.ID()).
		WithResponse(map[string]any{"reason": reason, "required": required, "message": personal(r.Err()).Error()}).Save()
}

// recordingKind is the kind of the recording of a session's kind.
func recordingKind(kind string) string {
	if kind == remotesession.KindRDP {
		return recordings.KindDesktop
	}
	return kind
}

// desktopSessionRecorder makes the errors of a desktop recorder fit for the person at the desktop.
type desktopSessionRecorder struct{ r *recordings.DesktopRecorder }

func (s desktopSessionRecorder) Output(p []byte) error       { return personal(s.r.Output(p)) }
func (s desktopSessionRecorder) Resize(cols, rows int) error { return personal(s.r.Resize(cols, rows)) }
func (s desktopSessionRecorder) Failed() <-chan struct{}     { return s.r.Failed() }
func (s desktopSessionRecorder) Err() error                  { return personal(s.r.Err()) }
func (s desktopSessionRecorder) Close(reason string)         { s.r.Close(reason) }
func (s desktopSessionRecorder) Reset() error                { return personal(s.r.Reset()) }
func (s desktopSessionRecorder) MovePointer(x, y int)        { s.r.MovePointer(x, y) }

// sessionRecorder makes the errors of a recorder fit for the person in the terminal.
type sessionRecorder struct{ r *recordings.Recorder }

func (s sessionRecorder) Output(p []byte) error       { return personal(s.r.Output(p)) }
func (s sessionRecorder) Resize(cols, rows int) error { return personal(s.r.Resize(cols, rows)) }
func (s sessionRecorder) Failed() <-chan struct{}     { return s.r.Failed() }
func (s sessionRecorder) Err() error                  { return personal(s.r.Err()) }
func (s sessionRecorder) Close(reason string)         { s.r.Close(reason) }

// sentence is an error that is shown to the person as it is.
type sentence string

func (s sentence) Error() string { return string(s) }

func personal(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, recordings.ErrSessionFull):
		return sentence("The recording has reached its size limit.")
	case errors.Is(err, recordings.ErrOrganizationFull):
		return sentence("The organization's recordings have used all the storage they may.")
	case errors.Is(err, recordings.ErrEnded):
		return sentence("The recording has ended.")
	case errors.Is(err, canvas.ErrBehind):
		return sentence("The recording could not keep up with the desktop.")
	case errors.Is(err, canvas.ErrUnsupported), errors.Is(err, canvas.ErrInvalid), errors.Is(err, canvas.ErrLimit):
		return sentence("The desktop shows something that can't be recorded.")
	}
	return sentence("The recording could not be stored.")
}
