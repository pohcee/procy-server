package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/recordings"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/tenant"
)

// desktopRecordingSettings is the "desktop" of GET and PUT /recordings/settings.
type desktopRecordingSettings struct {
	Mode               recordings.Mode `json:"mode"`
	CanTurnOn          bool            `json:"can_turn_on"`
	Unavailable        string          `json:"unavailable,omitempty"`
	UnavailableMessage string          `json:"unavailable_message"`
	ServerRecords      bool            `json:"server_records"`
	PicturesPerSecond  float64         `json:"pictures_per_second"`
	MaxSessionBytes    int64           `json:"max_session_bytes"`
	MaxOrganization    int64           `json:"max_organization_bytes"`
	UsedBytes          int64           `json:"used_bytes"`
}

// Why desktops can't be recorded (desktopRecordingSettings.Unavailable).
const (
	desktopNoDesktops     = "no_desktops"
	desktopDisabled       = "disabled"
	desktopNoStore        = "no_store"
	desktopStoreChecking  = "store_checking"
	desktopStoreFailed    = "store_failed"
	desktopStoreNotShared = "store_not_shared"
	desktopNodesUpdating  = "nodes_updating"
)

// desktopStoreReady says whether desktops can be recorded on this server now: nil if so.
func (al *APIListener) desktopStoreReady() error {
	d := al.desktopStore
	if d == nil {
		return errors.New("this server has no store for desktop recordings")
	}
	problem, checked := d.Problem()
	switch {
	case !checked:
		return errors.New("this server is still checking its store of desktop recordings")
	case problem != nil:
		return errors.New("this server can't write to its store of desktop recordings (see its log)")
	case d.alone():
		return errors.New("this server doesn't keep desktop recordings where most servers of the cluster do " +
			"(see its log)")
	}
	return nil
}

// desktopUnavailable says why the recording of desktops can't be turned on now: a code and a sentence, both empty if
// it can.
func (al *APIListener) desktopUnavailable(ctx context.Context) (string, string) {
	c := al.config.Recordings
	switch {
	case al.guacd == nil:
		return desktopNoDesktops, "This server opens no remote desktops ([remote_desktop] in its configuration)."
	case c.Disabled:
		return desktopDisabled, "Recording is turned off on this server ([recordings] disabled)."
	case al.desktopStore == nil:
		return desktopNoStore, "The server has no place to keep desktop recordings ([recordings] desktop_store)."
	}
	if code, why := al.desktopFeatureOff(ctx); code != "" {
		return code, why
	}
	problem, checked := al.desktopStore.Problem()
	switch {
	case !checked:
		return desktopStoreChecking, "The server is still checking where it keeps desktop recordings. Try again in a minute."
	case problem != nil:
		return desktopStoreFailed, "The server can't write where it keeps desktop recordings (see its log)."
	}
	nc := al.accessRequestsVersionCheck
	if nc == nil {
		return "", ""
	}
	updating, err := nc.NodesUpdating(ctx, chshare.BuildVersion)
	if err != nil {
		al.Errorf("checking the releases of the servers: %v", err)
		return desktopNodesUpdating, "The releases of the cluster's servers can't be checked now. Try again later."
	}
	if updating {
		return desktopNodesUpdating, "A server of the cluster still runs an earlier release, which can't record desktops. Update it first."
	}
	if _, ok := nc.(desktopStoreIDs); ok {
		unshared, err, checked := al.desktopStore.Unshared() // at most shareCheckEvery old
		if !checked {
			al.checkShared(ctx)
			unshared, err, checked = al.desktopStore.Unshared()
		}
		if !checked && err != nil {
			al.Errorf("comparing the store of desktop recordings with the other servers': %v", err)
			return desktopStoreFailed, "The server can't compare where it keeps desktop recordings with the other servers now. Try again later."
		}
		if len(unshared) > 0 {
			return desktopStoreNotShared, "These servers don't keep desktop recordings in the same place as this one: " +
				strings.Join(unshared, ", ") + "."
		}
	}
	return "", ""
}

// desktopSettings returns the "desktop" of the settings of ctx's organization.
func (al *APIListener) desktopSettings(ctx context.Context, st recordings.Setting) *desktopRecordingSettings {
	l := al.recordings.DesktopLimits()
	out := &desktopRecordingSettings{Mode: st.Desktop(), MaxSessionBytes: l.Session, MaxOrganization: l.Organization,
		PicturesPerSecond: float64(time.Second) / float64(al.recordings.DesktopEvery())}
	out.Unavailable, out.UnavailableMessage = al.desktopUnavailable(ctx)
	out.CanTurnOn = out.Unavailable == ""
	out.ServerRecords = al.guacd != nil && !al.config.Recordings.Disabled && al.recordings.Problem() == nil &&
		al.recordings.DesktopStoreProblem() == nil
	if used, err := al.recordings.DesktopUsed(ctx); err == nil {
		out.UsedBytes = used
	}
	return out
}

// kindsOf reads the kind of GET /recordings: ssh by default, so that a page that doesn't know desktops gets terminals.
func kindsOf(v string) ([]string, error) {
	switch v {
	case "", "ssh":
		return []string{"ssh"}, nil
	case recordings.KindDesktop:
		return []string{recordings.KindDesktop}, nil
	case "all":
		return nil, nil
	}
	return nil, badRecordingQuery("kind")
}

// handleGetRecordingPictures handles GET /recordings/{id}/pictures?from=|at=. It is the replay of a desktop: a viewing
// goes in the audit log.
func (al *APIListener) handleGetRecordingPictures(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := mux.Vars(req)["id"]
	q := req.URL.Query()
	from, at := 0, int64(-1)
	if q.Has("from") && q.Has("at") {
		al.jsonError(w, errors2.APIError{Message: "give either from or at", HTTPStatus: http.StatusBadRequest})
		return
	}
	if v := q.Get("from"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			al.jsonError(w, badRecordingQuery("from"))
			return
		}
		from = n
	}
	if v := q.Get("at"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			al.jsonError(w, badRecordingQuery("at"))
			return
		}
		at = n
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
	page, err := al.recordings.Pictures(ctx, id, from, at)
	if err != nil {
		var apiErr errors2.APIError
		if !errors.As(err, &apiErr) { // not the store's: ErrNoDesktopStore is
			al.Errorf("recording %s: %v", id, err)
			al.jsonErrorResponseWithTitle(w, http.StatusInternalServerError, "The recording can't be read now (see the server's log).")
			return
		}
		al.jsonError(w, err)
		return
	}
	tid, _ := tenant.FromContext(ctx)
	key := viewKey{tid, user.Username, id}
	if from == 0 && at < 0 || al.views.first(key) {
		al.auditLog.Entry(auditlog.ApplicationClientRecording, auditlog.ActionView).
			WithHTTPRequest(req).
			WithID(id).
			WithClientID(rec.ClientID).
			WithRequest(map[string]any{"session_user": rec.Username, "login": rec.Login, "started_at": rec.StartedAt,
				"from": from, "at": at, "kind": rec.Kind}).
			Save()
	}
	al.views.saw(key)
	w.Header().Set("Cache-Control", "no-store")
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(page))
}

// initDesktopRecordings gives the recordings the store of desktops, once it is open.
func (al *APIListener) initDesktopRecordings() {
	if al.recordings == nil || al.desktopStore == nil || al.desktopStore.store == nil {
		return
	}
	blobs := recordings.NewDesktopBlobs(al.recordings.Store(), al.desktopStore.store, nil, al.Logger)
	al.recordings.SetDesktopStore(blobs, al.desktopStoreReady)
}

// desktopOptions are the [recordings] settings of desktops.
func desktopOptions(c chconfig.RecordingsConfig) recordings.DesktopOptions {
	o := recordings.DesktopOptions{Limits: recordings.Limits{Session: int64(c.MaxDesktopSessionMB) << 20,
		Organization: int64(c.MaxDesktopOrganizationMB) << 20}, Memory: int64(c.DesktopMemoryMB) << 20}
	if c.DesktopRate > 0 {
		o.Every = time.Duration(float64(time.Second) / c.DesktopRate)
	}
	return o
}

// deleteOrganizationDesktops deletes the blobs of an organization's desktop recordings before its rows go. Whatever is
// left, the sweeper deletes a day later.
func (al *APIListener) deleteOrganizationDesktops(ctx context.Context, tid tenant.ID) error {
	if al.recordings == nil {
		return nil
	}
	n, err := al.recordings.DeleteOrganizationDesktops(ctx, tid)
	if err != nil {
		return fmt.Errorf("deleting the desktop recordings of %s: %w", tid, err)
	}
	if n > 0 {
		al.Infof("%s: deleted %d parts of desktop recordings with the organization", tid, n)
	}
	return nil
}
