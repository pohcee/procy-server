package chserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/mux"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// Applications that set up their direct tunnels themselves (directconn.Application). An administrator approves one once; from
// then on it signs its requests to the routes below /direct/{organization}, which take no other sign-in.

const (
	directDeviceRoute = directRoutePrefix + "{organization}/devices/{device}"
	directKeysRoute   = directRoutePrefix + "{organization}/keys"
	// directPerApplication is how many requests of one application are taken per minute and server node.
	directPerApplication = 1200
)

func (al *APIListener) addDirectApplicationRoutes(public, adminOnly *mux.Router) {
	public.HandleFunc(directDeviceRoute, al.handleApplicationDevice).Methods(http.MethodGet, http.MethodPut)
	public.HandleFunc(directKeysRoute, al.handleApplicationKeys).Methods(http.MethodPut)
	adminOnly.HandleFunc("/organization/direct/applications", al.handleApproveApplication).Methods(http.MethodPost)
	adminOnly.HandleFunc("/organization/direct/applications/{application}", al.handlePutApplication).Methods(http.MethodPut)
	adminOnly.HandleFunc("/organization/direct/applications/{application}", al.handleDeleteApplication).Methods(http.MethodDelete)
}

// application checks who sends a request below /direct/{organization}; ok is false when it is answered.
func (al *APIListener) application(w http.ResponseWriter, req *http.Request, device, act string) (ctx context.Context, st directconn.Setting, a directconn.Application, ok bool) {
	w.Header().Set("Cache-Control", "no-store")
	refuse := func() (context.Context, directconn.Setting, directconn.Application, bool) {
		directError(w, http.StatusForbidden, directRefused, "the token isn't signed by an application that may do this")
		return nil, st, a, false
	}
	token, has := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	if req.Header.Get("Origin") != "" || !has { // for servers: a page must never hold such a token
		return refuse()
	}
	d, org := al.direct, mux.Vars(req)["organization"]
	ctx = tenant.WithID(req.Context(), tenant.ID(org))
	st, err := d.store.Get(ctx)
	if err != nil {
		al.Errorf("direct connections: reading the setting: %v", err)
		directError(w, http.StatusServiceUnavailable, directUnavailable, "try again later")
		return nil, st, a, false
	}
	var found *directconn.Application
	for i := range st.Applications {
		keys, err := st.Applications[i].Verifier()
		if err != nil || !st.Applications[i].Enabled {
			continue
		}
		if _, err = keys.VerifyManage(token, st.Applications[i].ID, device, act, d.now()); err == nil {
			found = &st.Applications[i]
			break
		}
	}
	if found == nil {
		return refuse()
	}
	if !d.applications.allow(org+"\x00"+found.ID, d.now()) {
		directTooMany(w)
		return nil, st, a, false
	}
	return ctx, st, *found, true
}

func applicationUser(a directconn.Application) string { return a.Name + " (application)" }

// auditApplication records a change that an application made, without where it came from.
func (al *APIListener) auditApplication(ctx context.Context, what string, a directconn.Application) *auditlog.Entry {
	e := al.auditLog.Entry(what, auditlog.ActionUpdate).WithContext(ctx)
	if e != nil {
		e.Username = applicationUser(a)
	}
	return e
}

// applicationDevice is a device as an application sees it.
type applicationDevice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
	// Supported: its Procy client takes direct connections; Relayable: also those through the server.
	Supported bool `json:"supported"`
	Relayable bool `json:"relayable"`
	// Tunnel is the one that this application made. Taken: there is another.
	Tunnel *applicationTunnel `json:"tunnel"`
	Taken  bool               `json:"taken"`
	// Applied: the device has the tunnel as it is here.
	Applied bool   `json:"applied"`
	State   string `json:"state"`
	Reason  string `json:"reason"`
}

type applicationTunnel struct {
	Target  string `json:"target"`
	Enabled bool   `json:"enabled"`
	Path    string `json:"path"`
}

func viewFor(a directconn.Application, c *directconn.Client, st directconn.Setting, d directconn.Device, r directconn.Report) applicationDevice {
	v := applicationDevice{ID: c.ID, Name: c.Name, Connected: c.Connected, Supported: c.Version >= introduce.DeviceVersion,
		Relayable: c.Version >= introduce.RelayVersion}
	switch {
	case d.Web == nil:
		v.State, v.Reason = directconn.ResultUnavailable, directconn.ReasonNotSetUp
	case d.Web.Application != a.ID:
		v.Taken = true
		v.State, v.Reason = directconn.ResultUnavailable, directconn.ReasonNotSetUp
	default:
		check := directconn.Last(c, st, d, r)
		v.Tunnel = &applicationTunnel{d.Web.Target, d.Web.Enabled, d.Web.Path}
		v.Applied = c.Connected && r.State != nil && r.State.Target == d.Target() && !r.StateAt.Before(d.UpdatedAt.Truncate(time.Second))
		v.State, v.Reason = check.Result, check.Reason
	}
	return v
}

// namedDevice finds a device by its ID, or by its name if only one has it.
func (al *APIListener) namedDevice(ctx context.Context, name string) (c *directconn.Client, code string, err error) {
	clients := directClients{al.clientService}
	if c, err = clients.Client(ctx, name); err != nil || c != nil {
		return c, "", err
	}
	all, err := clients.Clients(ctx)
	if err != nil {
		return nil, "", err
	}
	for i := range all {
		if all[i].Name != name {
			continue
		}
		if c != nil {
			return nil, "ambiguous", nil
		}
		c = &all[i]
	}
	if c == nil {
		return nil, "not_found", nil
	}
	return c, "", nil
}

// handleApplicationDevice handles GET and PUT /direct/{organization}/devices/{device}: an application looks at a device, or
// sets its tunnel there: {"enabled", "target", "path"}.
func (al *APIListener) handleApplicationDevice(w http.ResponseWriter, req *http.Request) {
	name, act := mux.Vars(req)["device"], introduce.ActRead
	if req.Method == http.MethodPut {
		act = introduce.ActWrite
	}
	ctx, st, a, ok := al.application(w, req, name, act)
	if !ok {
		return
	}
	failed := func(err error) {
		al.Errorf("direct connections: application %q: %v", a.ID, err)
		directError(w, http.StatusServiceUnavailable, directUnavailable, "try again later")
	}
	c, code, err := al.namedDevice(ctx, name)
	switch {
	case err != nil:
		failed(err)
		return
	case code == "ambiguous":
		directError(w, http.StatusConflict, code, "several devices have this name: use the ID")
		return
	case c == nil:
		directError(w, http.StatusNotFound, code, "there is no such device")
		return
	}
	d, err := al.direct.store.Device(ctx, c.ID)
	if err != nil {
		failed(err)
		return
	}
	if act == introduce.ActWrite {
		if d, ok = al.applicationTunnel(ctx, w, req, a, d); !ok {
			return
		}
	}
	reports, err := al.direct.store.Reports(ctx, c.ID)
	if err != nil {
		failed(err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(viewFor(a, c, st, d, reports[c.ID]))
}

// applicationTunnel makes or changes the application's tunnel on the device; ok is false when the request is answered.
func (al *APIListener) applicationTunnel(ctx context.Context, w http.ResponseWriter, req *http.Request, a directconn.Application, old directconn.Device) (directconn.Device, bool) {
	refuse := func(status int, code, message string) (directconn.Device, bool) {
		directError(w, status, code, message)
		return old, false
	}
	in := applicationTunnel{Enabled: true}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxDirectSetting)).Decode(&in); err != nil {
		return refuse(http.StatusBadRequest, directBadRequest, "the request can't be read")
	}
	if old.Web != nil && old.Web.Application != a.ID {
		return refuse(http.StatusConflict, "taken", "somebody else set up this device's tunnel")
	}
	web := directconn.Web{Name: a.Name, Application: a.ID}
	if old.Web != nil {
		web = *old.Web
	}
	web.Enabled = in.Enabled
	if in.Target != "" {
		web.Target = in.Target
	}
	if in.Path != "" {
		web.Path = in.Path
	}
	if in.Enabled && !slices.Contains(a.Targets, web.Target) {
		return refuse(http.StatusForbidden, "target_not_allowed", "the administrator didn't approve this target")
	}
	d := old
	d.Web = &web
	if err := d.Validate(); err != nil {
		return refuse(http.StatusBadRequest, directBadRequest, err.Error())
	}
	if !a.Allows(d.Web.Path) {
		return refuse(http.StatusForbidden, "path_not_allowed", "the administrator approved direct connections only")
	}
	if old.Web != nil && *old.Web == *d.Web {
		return old, true
	}
	out, err := al.direct.store.SetDevice(ctx, d, applicationUser(a))
	if errors.Is(err, directconn.ErrNoDevice) {
		return refuse(http.StatusNotFound, "not_found", "there is no such device")
	}
	if err != nil {
		al.Errorf("direct connections: application %q: %v", a.ID, err)
		return refuse(http.StatusServiceUnavailable, directUnavailable, "try again later")
	}
	al.auditApplication(ctx, auditlog.ApplicationClientDirect, a).WithID(d.ClientID).WithClientID(d.ClientID).
		WithRequest(directAuditValues{Old: old, New: out}).Save()
	al.directChanged(ctx, d.ClientID)
	return out, true
}

// handleApplicationKeys handles PUT /direct/{organization}/keys {"keys": [...]}: an application replaces its keys, with a
// token signed by one that it has.
func (al *APIListener) handleApplicationKeys(w http.ResponseWriter, req *http.Request) {
	ctx, old, a, ok := al.application(w, req, "", introduce.ActKeys)
	if !ok {
		return
	}
	var in struct {
		Keys []directconn.Key `json:"keys"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxDirectSetting)).Decode(&in); err != nil {
		directError(w, http.StatusBadRequest, directBadRequest, "the request can't be read")
		return
	}
	a.Keys = in.Keys
	st, err := old.WithApplication(a)
	if err != nil {
		directError(w, http.StatusBadRequest, directBadRequest, err.Error())
		return
	}
	if st, err = al.direct.store.Set(ctx, st, applicationUser(a)); err != nil {
		al.Errorf("direct connections: application %q: %v", a.ID, err)
		directError(w, http.StatusServiceUnavailable, directUnavailable, "try again later")
		return
	}
	al.auditApplication(ctx, auditlog.ApplicationOrganizationDirect, a).WithID(a.ID).
		WithRequest(map[string]any{"old": old.Application(a.ID), "new": st.Application(a.ID)}).Save()
	al.directChanged(ctx, "")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": st.Application(a.ID).Keys})
}

// changeApplications makes a change of an administrator to the applications, and answers with the setting.
func (al *APIListener) changeApplications(w http.ResponseWriter, req *http.Request, id, action string,
	change func(ctx context.Context, old directconn.Setting, by string) (directconn.Setting, error)) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	old, err := al.direct.store.Get(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	st, err := change(ctx, old, user.Username)
	if err == nil {
		st, err = al.direct.store.Set(ctx, st, user.Username)
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditLog.Entry(auditlog.ApplicationOrganizationDirect, action).WithHTTPRequest(req).WithID(id).
		WithRequest(map[string]any{"old": old.Application(id), "new": st.Application(id)}).Save()
	al.directChanged(ctx, "")
	al.writeDirectSetting(w, req, st)
}

// handleApproveApplication handles POST /organization/direct/applications (administrators): an Application, as it asked to
// be approved. One with the same ID is replaced, and keeps its tunnels.
func (al *APIListener) handleApproveApplication(w http.ResponseWriter, req *http.Request) {
	var a directconn.Application
	if err := parseRequestBody(http.MaxBytesReader(w, req.Body, maxDirectSetting), &a); err != nil {
		al.jsonError(w, err)
		return
	}
	al.changeApplications(w, req, strings.TrimSpace(a.ID), auditlog.ActionCreate, func(_ context.Context, old directconn.Setting, by string) (directconn.Setting, error) {
		a.Enabled, a.ApprovedAt, a.ApprovedBy = true, time.Now().UTC().Truncate(time.Second), by
		st, err := old.WithApplication(a)
		if err != nil {
			err = errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusBadRequest, ErrCode: "invalid_direct"}
		}
		return st, err
	})
}

func noApplication() error {
	return errors2.APIError{Message: "application not found", HTTPStatus: http.StatusNotFound}
}

// handlePutApplication handles PUT /organization/direct/applications/{application} {"enabled", "path"} (administrators). Off,
// nobody gets in through its tunnels, and it can change nothing.
func (al *APIListener) handlePutApplication(w http.ResponseWriter, req *http.Request) {
	id := mux.Vars(req)["application"]
	var in struct {
		Enabled *bool   `json:"enabled"`
		Path    *string `json:"path"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	al.changeApplications(w, req, id, auditlog.ActionUpdate, func(ctx context.Context, old directconn.Setting, by string) (directconn.Setting, error) {
		found := old.Application(id)
		if found == nil {
			return old, noApplication()
		}
		a := *found
		if in.Enabled != nil {
			a.Enabled = *in.Enabled
		}
		if in.Path != nil {
			a.Path = *in.Path
		}
		st, err := old.WithApplication(a)
		if err != nil {
			return old, errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusBadRequest, ErrCode: "invalid_direct"}
		}
		if !st.Application(id).Allows(session.PathRelay) {
			err = al.eachTunnelOf(ctx, id, by, func(d *directconn.Device) { d.Web.Path = session.PathDirect })
		}
		return st, err
	})
}

// handleDeleteApplication handles DELETE /organization/direct/applications/{application} (administrators), with its tunnels.
func (al *APIListener) handleDeleteApplication(w http.ResponseWriter, req *http.Request) {
	id := mux.Vars(req)["application"]
	al.changeApplications(w, req, id, auditlog.ActionDelete, func(ctx context.Context, old directconn.Setting, by string) (directconn.Setting, error) {
		if old.Application(id) == nil {
			return old, noApplication()
		}
		return old.WithoutApplication(id), al.eachTunnelOf(ctx, id, by, func(d *directconn.Device) { d.Web = nil })
	})
}

// eachTunnelOf changes the tunnels that the application made.
func (al *APIListener) eachTunnelOf(ctx context.Context, id, by string, change func(d *directconn.Device)) error {
	devices, err := al.direct.store.Devices(ctx)
	if err != nil {
		return err
	}
	for _, d := range devices {
		if d.Web == nil || d.Web.Application != id {
			continue
		}
		was, now := *d.Web, *d.Web
		d.Web = &now
		if change(&d); d.Web != nil && *d.Web == was {
			continue
		}
		if _, err := al.direct.store.SetDevice(ctx, d, by); err != nil && !errors.Is(err, directconn.ErrNoDevice) {
			return err
		}
	}
	return nil
}
