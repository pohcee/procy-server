package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/tenant"
)

// DoorsService is what the doors API needs of the doors service (*doors.Service).
type DoorsService interface {
	// Statuses is the status of each door of list as the API shows it, in order; other nodes are asked once for all.
	Statuses(ctx context.Context, list []doors.Door) []doors.StatusView
	// Changed syncs the door's entry client and ends the connections the door no longer allows; also for a door
	// that was just deleted. It may wait for the entry client (up to its put_doors timeout): the API calls it in
	// the background (doorChanges).
	Changed(ctx context.Context, doorID string)
}

// doorChanges applies the API's door changes in the background, so that a request doesn't wait for an entry client.
// The changes of one door are applied one at a time: a change made while one is applied is applied once after it,
// for all such changes, and never before it. Changed reads the door as stored when it runs, and the service syncs
// a client one at a time reading its doors as stored, so the last change of a door (or of a client's doors) is
// always what its entry client gets last.
type doorChanges struct {
	life    context.Context // the server's: its end stops what is still to apply
	mu      sync.Mutex
	pending map[doorChangeKey]*doorChange
	wg      sync.WaitGroup
}

// doorChanger applies a change of a door (DoorsService).
type doorChanger interface {
	Changed(ctx context.Context, doorID string)
}

type doorChangeKey struct {
	tid tenant.ID
	id  string
}

type doorChange struct{ again bool }

func newDoorChanges(life context.Context) *doorChanges {
	return &doorChanges{life: life, pending: map[doorChangeKey]*doorChange{}}
}

// add applies a change of the door id of tid through service, in the background.
func (q *doorChanges) add(service doorChanger, tid tenant.ID, id string) {
	k := doorChangeKey{tid, id}
	q.mu.Lock()
	if c, ok := q.pending[k]; ok {
		c.again = true
		q.mu.Unlock()
		return
	}
	c := &doorChange{}
	q.pending[k] = c
	q.wg.Add(1)
	q.mu.Unlock()
	go func() {
		defer q.wg.Done()
		ctx := tenant.WithID(q.life, tid)
		for {
			if ctx.Err() == nil {
				service.Changed(ctx, id)
			}
			q.mu.Lock()
			if c.again && ctx.Err() == nil {
				c.again = false
				q.mu.Unlock()
				continue
			}
			delete(q.pending, k)
			q.mu.Unlock()
			return
		}
	}()
}

// wait waits until every change added so far is applied (tests).
func (q *doorChanges) wait() {
	q.wg.Wait()
}

// doorsAPI serves /doors: the tunnels between devices of the organization, called doors here (share/doors/PROTOCOL.md). Devices take a
// door from here (their client's [doors] from_server); one that doesn't uses it only when its own config has it. The API
// never takes a key.
type doorsAPI struct {
	store   doors.Store
	changes *doorChanges
	// service gives the status with the entry's answer and syncs the entry; nil: the status from what the devices
	// reported only, and nothing is synced
	service DoorsService
}

const paramDoorID = "door_id"

// initDoors sets al.doors with [doors] enabled and doors stored.
// ctx is the server's.
func (al *APIListener) initDoors(ctx context.Context, repos *Repositories, service DoorsService) {
	if al.config.Doors.Enabled && repos.Doors != nil {
		al.doors = &doorsAPI{store: repos.Doors, changes: newDoorChanges(ctx), service: service}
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
	// EntryClientIDs and ExitClientIDs are all the entry and exit devices, in order; their first is
	// entry_client_id and exit_client_id, which may then be left out. Left out of a PUT whose entry_client_id
	// (exit_client_id) is unchanged, the door keeps its others: a client of the API before them doesn't drop them.
	EntryClientIDs []string `json:"entry_client_ids"`
	ExitClientIDs  []string `json:"exit_client_ids"`
	// Path is how its connections go: relay (the default), direct_first or direct. Left out of a PUT, it stays.
	Path *string `json:"path"`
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
	EntryConfig      string    `json:"entry_config"` // TOML for the entry's rport.conf, if it needs it (Devices)
	ExitConfig       string    `json:"exit_config"`
	OpenConnections  int       `json:"open_connections"`
	OpenDirect       int       `json:"open_direct"` // those that go directly between the two devices
	Today            doorToday `json:"today"`
	// Devices is the state of each of its devices: the entries, then the exits, in order.
	Devices []doors.DeviceStatus `json:"devices"`
	// ProfileName is the name of the device profile that made it (profile_id).
	ProfileName string `json:"profile_name,omitempty"`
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

var errDoorNotFound = errors2.APIError{Message: "tunnel not found", HTTPStatus: http.StatusNotFound}

// canSee reports whether user may see d: an administrator, or a user who can access all its devices.
func canSee(user *users.User, d doors.Door, check func(string) bool) bool {
	if user.IsAdmin() {
		return true
	}
	for _, id := range append(d.Entries(), d.Exits()...) {
		if !check(id) {
			return false
		}
	}
	return true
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
	visible := []doors.Door{}
	for _, d := range list {
		if canSee(user, d, check) {
			visible = append(visible, d)
		}
	}
	out := make([]doorView, 0, len(visible))
	for i, s := range al.doorStatuses(ctx, visible) {
		out = append(out, al.doorViewWith(ctx, visible[i], s))
	}
	al.nameProfiles(ctx, out)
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

// doorFromInput reads the request's door and checks it: all its devices must be of the organization. old is the
// door a PUT changes; nil for a POST.
func (al *APIListener) doorFromInput(req *http.Request, old *doors.Door) (*doors.Door, error) {
	var in doorInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		return nil, err
	}
	entries, err := doorMembersInput("entry", in.EntryClientID, in.EntryClientIDs)
	if err != nil {
		return nil, err
	}
	exits, err := doorMembersInput("exit", in.ExitClientID, in.ExitClientIDs)
	if err != nil {
		return nil, err
	}
	if old != nil && entries == nil && in.EntryClientID == old.EntryClientID {
		entries = old.Entries()
	}
	if old != nil && exits == nil && in.ExitClientID == old.ExitClientID {
		exits = old.Exits()
	}
	d := &doors.Door{Name: in.Name, EntryClientID: in.EntryClientID, Listen: in.Listen, Sources: in.Sources,
		ExitClientID: in.ExitClientID, Target: in.Target, Enabled: in.Enabled == nil || *in.Enabled,
		EntryClientIDs: entries, ExitClientIDs: exits}
	switch {
	case in.Path != nil:
		d.Path = *in.Path
	case old != nil:
		d.Path = old.Path
	}
	if len(entries) > 0 {
		d.EntryClientID = entries[0]
	}
	if len(exits) > 0 {
		d.ExitClientID = exits[0]
	}
	if err := d.Validate(); err != nil {
		return nil, err
	}
	check := func(field string, ids []string) error {
		for _, id := range ids {
			c, err := al.clientService.GetByID(req.Context(), id)
			if err != nil {
				return err
			}
			if c == nil {
				return errors2.APIError{Message: field + ": no device " + id + " in this organization", HTTPStatus: http.StatusBadRequest,
					ErrCode: "invalid_door"}
			}
		}
		return nil
	}
	if err := check("entry_client_ids", d.Entries()); err != nil {
		return nil, err
	}
	if err := check("exit_client_ids", d.Exits()); err != nil {
		return nil, err
	}
	return d, nil
}

// doorMembersInput is the list of one role as the input gives it (nil: not given); its single field, when given too,
// must be its first.
func doorMembersInput(role, first string, all []string) ([]string, error) {
	if len(all) == 0 {
		return nil, nil
	}
	if first != "" && first != all[0] {
		return nil, errors2.APIError{Message: fmt.Sprintf("%s_client_id: it must be the first of %s_client_ids", role, role),
			HTTPStatus: http.StatusBadRequest, ErrCode: "invalid_door"}
	}
	return all, nil
}

func (al *APIListener) handlePostDoor(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	d, err := al.doorFromInput(req, nil)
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
	d, err := al.doorFromInput(req, old)
	if err == nil {
		err = al.managedDoor(old)
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	d.ID, d.CreatedAt, d.CreatedBy = old.ID, old.CreatedAt, old.CreatedBy
	d.ProfileID, d.ProfileTunnelID, d.ProfileClientID = old.ProfileID, old.ProfileTunnelID, old.ProfileClientID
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
	if err := al.managedDoor(old); err != nil {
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

// doorChanged tells the service in the background, in the request's tenant: the request doesn't wait for the entry
// client.
func (al *APIListener) doorChanged(ctx context.Context, id string) {
	if al.doors.service == nil {
		return
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil || tid == "" {
		tid = tenant.Default
	}
	al.doors.changes.add(al.doors.service, tid, id)
}

// doorsOfClient are the doors with a device that is about to be deleted, as they are before: the database deletes them
// or takes the device out of them, and the nodes must be told after that (clientDeleted).
func (al *APIListener) doorsOfClient(ctx context.Context, clientID string) ([]doors.Door, error) {
	if al.doors == nil {
		return nil, nil
	}
	list, err := al.doors.store.ListByClient(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("reading the device's tunnels to other devices: %w", err)
	}
	return list, nil
}

// clientDeleted tells the service of each door of a device that was deleted (before: the doors as they were) and
// writes what happened to each in the audit log: the database deleted the door with its last entry or exit, or took
// the device out of it (the next device of its role moved up when it was the first).
func (al *APIListener) clientDeleted(req *http.Request, before []doors.Door) {
	for _, old := range before {
		al.doorChanged(req.Context(), old.ID)
		now, err := al.doors.store.Get(req.Context(), old.ID)
		switch {
		case err != nil:
			al.Errorf("tunnel between devices %s: reading it after its device was deleted: %v", old.ID, err)
		case now == nil:
			al.auditDoor(req, auditlog.ActionDelete, old.ID, old.EntryClientID, doorAuditValues{Old: &old})
		default:
			al.auditDoor(req, auditlog.ActionUpdate, old.ID, now.EntryClientID, doorAuditValues{Old: &old, New: now})
		}
	}
}

// doorStatuses is the status of each door of list, in order.
func (al *APIListener) doorStatuses(ctx context.Context, list []doors.Door) []doors.StatusView {
	if al.doors.service != nil {
		return al.doors.service.Statuses(ctx, list)
	}
	out := make([]doors.StatusView, 0, len(list))
	for _, d := range list {
		views := doors.DoorViews{}
		for _, id := range append(d.Entries(), d.Exits()...) {
			views[id] = doors.ClientViewOf(al.doorClient(ctx, id))
		}
		out = append(out, doors.ComputeDoorStatus(d, views, nil))
	}
	return out
}

// doorView adds d's status, devices and today's counts.
func (al *APIListener) doorView(ctx context.Context, d doors.Door) doorView {
	v := []doorView{al.doorViewWith(ctx, d, al.doorStatuses(ctx, []doors.Door{d})[0])}
	al.nameProfiles(ctx, v)
	return v[0]
}

// nameProfiles adds the names of the device profiles that made doors of list.
func (al *APIListener) nameProfiles(ctx context.Context, list []doorView) {
	if al.deviceProfiles == nil || !slices.ContainsFunc(list, func(v doorView) bool { return v.ProfileID != "" }) {
		return
	}
	names := al.profileNames(ctx)
	for i := range list {
		list[i].ProfileName = names[list[i].ProfileID]
	}
}

// managedDoor refuses a change of a door that a device profile made: the profile would undo it.
func (al *APIListener) managedDoor(d *doors.Door) error {
	if d.ProfileID == "" || al.deviceProfiles == nil {
		return nil
	}
	return errors2.APIError{Message: "this tunnel comes from a device profile; change it there", HTTPStatus: http.StatusConflict,
		ErrCode: errCodeManagedByProfile}
}

func (al *APIListener) doorViewWith(ctx context.Context, d doors.Door, s doors.StatusView) doorView {
	entry := al.doorClient(ctx, d.EntryClientID)
	exit := al.doorClient(ctx, d.ExitClientID)
	v := doorView{Door: d, Status: s.Status, StatusDetail: s.Detail, EntryConfig: s.EntryConfig, ExitConfig: s.ExitConfig,
		OpenConnections: s.Open, OpenDirect: s.OpenDirect, Today: al.doorToday(ctx, d), Devices: s.Devices}
	if v.Devices == nil {
		v.Devices = []doors.DeviceStatus{}
	}
	v.EntryClientIDs, v.ExitClientIDs = d.Entries(), d.Exits()
	ev, xv := doors.ClientViewOf(entry), doors.ClientViewOf(exit)
	v.EntryName, v.EntryFingerprint = ev.Name, ev.DeviceKey
	v.ExitName, v.ExitFingerprint = xv.Name, xv.DeviceKey
	return v
}

func (al *APIListener) doorClient(ctx context.Context, id string) *clientdata.Client {
	c, err := al.clientService.GetByID(ctx, id)
	if err != nil {
		al.Errorf("tunnel between devices: device %s: %v", id, err)
		return nil
	}
	return c
}

// tunnelCounter is a tunnel activity store that counts one tunnel's connections in the database: reading
// them page by page took a minute for a tunnel with 10,000 connections a day.
type tunnelCounter interface {
	TunnelCounts(ctx context.Context, tunnelID string, since time.Time) (tunnelactivity.Counts, error)
}

func (al *APIListener) doorToday(ctx context.Context, d doors.Door) doorToday {
	var t doorToday
	if al.tunnelActivity == nil {
		return t
	}
	now := time.Now().UTC()
	counter, ok := al.tunnelActivity.(tunnelCounter)
	if !ok {
		return t
	}
	c, err := counter.TunnelCounts(ctx, d.ID, now.Truncate(24*time.Hour))
	if err != nil {
		al.Errorf("tunnel between devices %s: today's activity: %v", d.ID, err)
		return t
	}
	return doorToday(c)
}
