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
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/share/tenant"
)

// initRecordings sets al.recordings if browser terminals run here and their recordings can be stored, and starts the
// sweeper, which ends with ctx.
func (al *APIListener) initRecordings(ctx context.Context, repos *Repositories) {
	if al.remoteSessions == nil || repos.Recordings == nil || al.config.Recordings.Disabled {
		return
	}
	c := al.config.Recordings
	al.recordings = recordings.NewService(repos.Recordings, al.vaultManager, recordings.Options{
		Limits:               recordings.Limits{Session: int64(c.MaxSessionMB) << 20, Organization: int64(c.MaxOrganizationMB) << 20},
		MaxRetentionDays:     c.MaxRetentionDays,
		DefaultRetentionDays: c.DefaultRetentionDays,
		Log:                  al.Logger,
		Expired: func(ctx context.Context, n int) {
			e := al.auditLog.Entry(auditlog.ApplicationClientRecording, auditlog.ActionDelete).WithContext(ctx)
			if e != nil {
				e.Username = "_system"
			}
			e.WithResponse(map[string]any{"reason": "retention", "count": n}).Save()
		},
	})
	al.views = &recentViews{seen: map[viewKey]time.Time{}}
	go al.recordings.Run(ctx)
}

// addRecordingRoutes adds the routes of recordings, if this server records.
func (al *APIListener) addRecordingRoutes(secureAPI, adminOnly *mux.Router) {
	if al.recordings == nil {
		return
	}
	secureAPI.HandleFunc("/recordings/settings", al.handleGetRecordingSettings).Methods(http.MethodGet)
	adminOnly.HandleFunc("/recordings/settings", al.handlePutRecordingSettings).Methods(http.MethodPut)
	view := al.permissionsMiddleware(users.PermissionRecordings)
	secureAPI.Handle("/recordings", view(http.HandlerFunc(al.handleListRecordings))).Methods(http.MethodGet)
	secureAPI.Handle("/recordings/{id}", view(http.HandlerFunc(al.handleGetRecording))).Methods(http.MethodGet)
	secureAPI.Handle("/recordings/{id}/events", view(http.HandlerFunc(al.handleGetRecordingEvents))).Methods(http.MethodGet)
	adminOnly.HandleFunc("/recordings/{id}", al.handleDeleteRecording).Methods(http.MethodDelete)
}

// recordingSettings is what GET and PUT /recordings/settings return.
type recordingSettings struct {
	recordings.Setting
	MaxRetentionDays     int   `json:"max_retention_days"`
	MaxSessionBytes      int64 `json:"max_session_bytes"`
	MaxOrganizationBytes int64 `json:"max_organization_bytes"`
	UsedBytes            int64 `json:"used_bytes"`
}

func (al *APIListener) recordingSettings(ctx context.Context, st recordings.Setting) (recordingSettings, error) {
	used, err := al.recordings.Used(ctx)
	if err != nil {
		return recordingSettings{}, err
	}
	l := al.recordings.Limits()
	return recordingSettings{Setting: st, MaxRetentionDays: al.recordings.MaxRetentionDays(), MaxSessionBytes: l.Session,
		MaxOrganizationBytes: l.Organization, UsedBytes: used}, nil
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
	if err == nil {
		var out recordingSettings
		if out, err = al.recordingSettings(ctx, st); err == nil {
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
	st, err := al.recordings.PutSetting(ctx, in.Mode, in.RetentionDays, user.Username)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditLog.Entry(auditlog.ApplicationOrganizationRecordings, auditlog.ActionUpdate).
		WithHTTPRequest(req).
		WithRequest(in).
		WithResponse(map[string]any{"mode_before": before.Mode, "retention_days_before": before.RetentionDays}).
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
	f := recordings.Filter{ClientID: q.Get("client_id"), Username: q.Get("username")}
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
	list, count, err := al.recordings.List(req.Context(), f)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, &api.SuccessPayload{Data: list, Meta: api.NewMeta(count)})
}

// handleGetRecording handles GET /recordings/{id}.
func (al *APIListener) handleGetRecording(w http.ResponseWriter, req *http.Request) {
	r, err := al.recordings.Get(req.Context(), mux.Vars(req)["id"])
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(r))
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
	rec, err := al.recordings.Get(ctx, id)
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

// handleDeleteRecording handles DELETE /recordings/{id} (administrators).
func (al *APIListener) handleDeleteRecording(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := mux.Vars(req)["id"]
	rec, err := al.recordings.Get(ctx, id)
	if err == nil {
		err = al.recordings.Delete(ctx, id)
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditLog.Entry(auditlog.ApplicationClientRecording, auditlog.ActionDelete).
		WithHTTPRequest(req).
		WithID(id).
		WithClientID(rec.ClientID).
		WithRequest(map[string]any{"session_user": rec.Username, "login": rec.Login, "started_at": rec.StartedAt}).
		Save()
	w.WriteHeader(http.StatusNoContent)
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
	if b.al.recordings == nil || kind != remotesession.KindSSH {
		return "", nil
	}
	mode, err := b.al.recordings.Check(ctx)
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
	r, err := b.al.recordings.Start(ctx, recordings.Start{
		SessionID: s.SessionID, ClientID: s.ClientID, ClientName: name, Username: b.owner.Username, Login: s.Username,
		Kind: s.Kind, Host: s.Target.Host, Port: s.Target.Port, Cols: cols, Rows: rows, Required: required,
	})
	var unavailable *recordings.Unavailable
	if errors.As(err, &unavailable) {
		return nil, &remotesession.Error{Code: remotesession.CodeRecordingUnavailable, Message: unavailable.Message}
	}
	if err != nil {
		return nil, err
	}
	b.audit(auditlog.ApplicationClientRecording, auditlog.ActionStart, s.ClientID).WithID(r.ID()).
		WithRequest(map[string]any{"session_id": s.SessionID, "required": required}).Save()
	return sessionRecorder{r}, nil
}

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
	}
	return sentence("The recording could not be stored.")
}
