package chserver

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/tunnelactivity"
)

// DoorsService is what the doors API needs of the doors service (*doors.Service).
type DoorsService interface {
	// Status is a door's status as the API shows it.
	Status(ctx context.Context, d doors.Door) doors.StatusView
	// Changed syncs the door's entry client and ends the connections the door no longer allows; also for a door
	// that was just deleted.
	Changed(ctx context.Context, doorID string)
}

// doorsAPI serves /doors: the local doors of the organization (share/doors/PROTOCOL.md). A door stores what both
// sites' configs must match; the API never takes a key, and a door is used only when both configs have it.
type doorsAPI struct {
	store doors.Store
	// service gives the status with the entry's answer and syncs the entry; nil: the status from what the devices
	// reported only, and nothing is synced
	service DoorsService
}

const paramDoorID = "door_id"

// initDoors sets al.doors with [doors] enabled and doors stored.
func (al *APIListener) initDoors(repos *Repositories, service DoorsService) {
	if al.config.Doors.Enabled && repos.Doors != nil {
		al.doors = &doorsAPI{store: repos.Doors, service: service}
	}
}

// addDoorRoutes adds /doors. Administrators manage doors; users with the tunnels permission see the doors whose
// two devices they can access.
func (al *APIListener) addDoorRoutes(secureAPI *mux.Router) {
	if al.doors == nil { // [doors] off: no routes, the API answers 404
		return
	}
	read := al.permissionsMiddleware(users.PermissionTunnels)
	one := "/doors/{" + paramDoorID + "}"
	secureAPI.Handle("/doors", read(http.HandlerFunc(al.handleListDoors))).Methods(http.MethodGet)
	secureAPI.Handle("/doors", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handlePostDoor))).Methods(http.MethodPost)
	secureAPI.Handle(one, read(http.HandlerFunc(al.handleGetDoor))).Methods(http.MethodGet)
	secureAPI.Handle(one, al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handlePutDoor))).Methods(http.MethodPut)
	secureAPI.Handle(one, al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleDeleteDoor))).Methods(http.MethodDelete)
}

// doorInput is a door as the API takes it: never an ID or a key.
type doorInput struct {
	Name          string   `json:"name"`
	EntryClientID string   `json:"entry_client_id"`
	Listen        string   `json:"listen"`
	Sources       []string `json:"sources"`
	ExitClientID  string   `json:"exit_client_id"`
	Target        string   `json:"target"`
	Enabled       *bool    `json:"enabled"` // default true
}

// doorToday counts the door's connections since midnight UTC, from the tunnel activity.
type doorToday struct {
	Connections int64 `json:"connections"`
	Denied      int64 `json:"denied"` // attempts
	Failed      int64 `json:"failed"`
	Bytes       int64 `json:"bytes"` // both ways
}

// doorView is a door as the API answers it.
type doorView struct {
	doors.Door
	Status           string    `json:"status"`
	StatusDetail     string    `json:"status_detail"`
	EntryName        string    `json:"entry_name"`
	ExitName         string    `json:"exit_name"`
	EntryFingerprint string    `json:"entry_fingerprint"` // as the device reported it; "" when unknown
	ExitFingerprint  string    `json:"exit_fingerprint"`
	EntryConfig      string    `json:"entry_config"` // TOML for the entry's rport.conf
	ExitConfig       string    `json:"exit_config"`
	OpenConnections  int       `json:"open_connections"`
	Today            doorToday `json:"today"`
}

// doorAuditValues are the values of a change in the audit log.
type doorAuditValues struct {
	Old *doors.Door `json:"old"`
	New *doors.Door `json:"new"`
}

func doorError(err error) error {
	switch {
	case errors.Is(err, doors.ErrListenTaken):
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusConflict, ErrCode: "listen_taken"}
	case errors.Is(err, doors.ErrTooMany):
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusUnprocessableEntity, ErrCode: "too_many"}
	}
	return err
}

var errDoorNotFound = errors2.APIError{Message: "door not found", HTTPStatus: http.StatusNotFound}

// canSee reports whether user may see d: an administrator, or a user who can access both its devices.
func canSee(user *users.User, d doors.Door, check func(string) bool) bool {
	return user.IsAdmin() || (check(d.EntryClientID) && check(d.ExitClientID))
}

// accessCheck returns whether user can access a device, remembering the answers.
func (al *APIListener) accessCheck(ctx context.Context, user *users.User) (func(clientID string) bool, error) {
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	return func(id string) bool {
		ok, done := seen[id]
		if !done {
			ok = al.clientService.CheckClientAccess(ctx, id, user, groups) == nil
			seen[id] = ok
		}
		return ok
	}, nil
}

func (al *APIListener) handleListDoors(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var list []doors.Door
	if clientID := req.URL.Query().Get("filter[client_id]"); clientID != "" {
		list, err = al.doors.store.ListByClient(ctx, clientID)
	} else {
		list, err = al.doors.store.List(ctx)
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	check, err := al.accessCheck(ctx, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out := []doorView{}
	for _, d := range list {
		if canSee(user, d, check) {
			out = append(out, al.doorView(ctx, d))
		}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// visibleDoor is the door of the route, if user may see it.
func (al *APIListener) visibleDoor(req *http.Request, user *users.User) (*doors.Door, error) {
	ctx := req.Context()
	d, err := al.doors.store.Get(ctx, mux.Vars(req)[paramDoorID])
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errDoorNotFound
	}
	check, err := al.accessCheck(ctx, user)
	if err != nil {
		return nil, err
	}
	if !canSee(user, *d, check) {
		return nil, errDoorNotFound
	}
	return d, nil
}

func (al *APIListener) handleGetDoor(w http.ResponseWriter, req *http.Request) {
	user, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	d, err := al.visibleDoor(req, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(al.doorView(req.Context(), *d)))
}

// doorFromInput reads the request's door and checks it: both devices must be of the organization.
func (al *APIListener) doorFromInput(req *http.Request) (*doors.Door, error) {
	var in doorInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		return nil, err
	}
	d := &doors.Door{Name: in.Name, EntryClientID: in.EntryClientID, Listen: in.Listen, Sources: in.Sources,
		ExitClientID: in.ExitClientID, Target: in.Target, Enabled: in.Enabled == nil || *in.Enabled}
	if err := d.Validate(); err != nil {
		return nil, err
	}
	for field, id := range map[string]string{"entry_client_id": d.EntryClientID, "exit_client_id": d.ExitClientID} {
		c, err := al.clientService.GetByID(req.Context(), id)
		if err != nil {
			return nil, err
		}
		if c == nil {
			return nil, errors2.APIError{Message: field + ": no device " + id + " in this organization", HTTPStatus: http.StatusBadRequest,
				ErrCode: "invalid_door"}
		}
	}
	return d, nil
}

func (al *APIListener) handlePostDoor(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	d, err := al.doorFromInput(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	now := time.Now().UTC()
	d.CreatedAt, d.UpdatedAt, d.CreatedBy, d.UpdatedBy = now, now, user.Username, user.Username
	if err := al.doors.store.Insert(ctx, d); err != nil {
		al.jsonError(w, doorError(err))
		return
	}
	al.auditDoor(req, auditlog.ActionCreate, d.ID, d.EntryClientID, doorAuditValues{New: d})
	al.doorChanged(ctx, d.ID)
	al.writeJSONResponse(w, http.StatusCreated, api.NewSuccessPayload(al.doorView(ctx, *d)))
}

func (al *APIListener) handlePutDoor(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	old, err := al.visibleDoor(req, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	d, err := al.doorFromInput(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	d.ID, d.CreatedAt, d.CreatedBy = old.ID, old.CreatedAt, old.CreatedBy
	d.UpdatedAt, d.UpdatedBy = time.Now().UTC(), user.Username
	found, err := al.doors.store.Update(ctx, d)
	if err != nil {
		al.jsonError(w, doorError(err))
		return
	}
	if !found {
		al.jsonError(w, errDoorNotFound)
		return
	}
	al.auditDoor(req, auditlog.ActionUpdate, d.ID, d.EntryClientID, doorAuditValues{Old: old, New: d})
	al.doorChanged(ctx, d.ID)
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(al.doorView(ctx, *d)))
}

func (al *APIListener) handleDeleteDoor(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	old, err := al.visibleDoor(req, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	found, err := al.doors.store.Delete(ctx, old.ID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if !found {
		al.jsonError(w, errDoorNotFound)
		return
	}
	al.auditDoor(req, auditlog.ActionDelete, old.ID, old.EntryClientID, doorAuditValues{Old: old})
	al.doorChanged(ctx, old.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) auditDoor(req *http.Request, action, id, entryClientID string, values doorAuditValues) {
	al.auditLog.Entry(auditlog.ApplicationClientDoor, action).
		WithHTTPRequest(req).
		WithID(id).
		WithClientID(entryClientID).
		WithRequest(values).
		Save()
}

// doorChanged tells the service, with the request's tenant but not its end.
func (al *APIListener) doorChanged(ctx context.Context, id string) {
	if al.doors.service != nil {
		al.doors.service.Changed(context.WithoutCancel(ctx), id)
	}
}

// doorView adds d's status, devices and today's counts.
func (al *APIListener) doorView(ctx context.Context, d doors.Door) doorView {
	entry := al.doorClient(ctx, d.EntryClientID)
	exit := al.doorClient(ctx, d.ExitClientID)
	var s doors.StatusView
	if al.doors.service != nil {
		s = al.doors.service.Status(ctx, d)
	} else {
		s = doors.ComputeStatus(d, doors.ClientViewOf(entry), doors.ClientViewOf(exit), nil, 0)
	}
	v := doorView{Door: d, Status: s.Status, StatusDetail: s.Detail, EntryConfig: s.EntryConfig, ExitConfig: s.ExitConfig,
		OpenConnections: s.Open, Today: al.doorToday(ctx, d)}
	ev, xv := doors.ClientViewOf(entry), doors.ClientViewOf(exit)
	v.EntryName, v.EntryFingerprint = ev.Name, ev.DeviceKey
	v.ExitName, v.ExitFingerprint = xv.Name, xv.DeviceKey
	return v
}

func (al *APIListener) doorClient(ctx context.Context, id string) *clientdata.Client {
	c, err := al.clientService.GetByID(ctx, id)
	if err != nil {
		al.Errorf("door: device %s: %v", id, err)
		return nil
	}
	return c
}

// tunnelCounter is a tunnel activity store that counts one tunnel's connections itself (SQLite).
type tunnelCounter interface {
	TunnelCounts(ctx context.Context, tunnelID string, since time.Time) (tunnelactivity.Counts, error)
}

// doorTodayPages bounds the activity read for one door's counts.
const doorTodayPages = 20

func (al *APIListener) doorToday(ctx context.Context, d doors.Door) doorToday {
	var t doorToday
	if al.tunnelActivity == nil {
		return t
	}
	now := time.Now().UTC()
	if counter, ok := al.tunnelActivity.(tunnelCounter); ok {
		c, err := counter.TunnelCounts(ctx, d.ID, now.Truncate(24*time.Hour))
		if err != nil {
			al.Errorf("door %s: today's activity: %v", d.ID, err)
			return t
		}
		return doorToday(c)
	}
	// a store without counts (Postgres, phase 3b): add up the day's pages
	f := tunnelactivity.Filter{ClientID: d.EntryClientID, TunnelID: d.ID, Since: now.Truncate(24 * time.Hour), Limit: 500}
	for range doorTodayPages {
		page, total, err := al.tunnelActivity.List(ctx, f)
		if err != nil {
			al.Errorf("door %s: today's activity: %v", d.ID, err)
			return t
		}
		for _, c := range page {
			switch c.Status {
			case tunnelactivity.StatusAllowed:
				t.Connections++
			case tunnelactivity.StatusDenied:
				t.Denied += int64(max(c.Attempts, 1))
			case tunnelactivity.StatusFailed:
				t.Failed++
			}
			t.Bytes += c.BytesToDevice + c.BytesToUser
		}
		f.Offset += len(page)
		if len(page) == 0 || int64(f.Offset) >= total {
			break
		}
	}
	return t
}
