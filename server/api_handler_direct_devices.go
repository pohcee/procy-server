package chserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/query"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// initDirectDevices makes the service that sends devices their settings for direct connections, in a process that serves
// the API. ctx is the server's.
func (al *APIListener) initDirectDevices(ctx context.Context, repos *Repositories, c cluster.Coordinator) {
	if al.direct == nil || al.dispatcher == nil || al.config.Storage.Role == chconfig.StorageRoleDevice {
		return
	}
	svc, err := directconn.NewService(ctx, directconn.Options{Store: repos.DirectConnections, Clients: directClients{al.clientService},
		Sender: al.dispatcher, STUN: al.config.Direct.STUNServers, Cluster: c, Uses: al.directDoors, Log: al.Logger.Fork("direct")})
	if err != nil {
		al.Errorf("direct connections are off: %v", err)
		return
	}
	al.direct.service = svc
}

// directDoors are the devices at the ends of the tunnels between devices that may go directly.
func (al *APIListener) directDoors(ctx context.Context) (map[string]bool, error) {
	if al.doors == nil {
		return nil, nil
	}
	list, err := al.doors.store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, d := range list {
		if !d.Enabled || d.Path != session.PathDirect && d.Path != session.PathDirectFirst {
			continue
		}
		for _, id := range append(d.Entries(), d.Exits()...) {
			out[id] = true
		}
	}
	return out, nil
}

// directStatus is how likely a direct connection with a device is.
type directStatus struct {
	ClientID string `json:"client_id"`
	directconn.Outlook
}

// directStatuses are those of the devices that use direct connections, by their ID.
func (al *APIListener) directStatuses(ctx context.Context) (map[string]directconn.Outlook, error) {
	list, err := directClients{al.clientService}.Clients(ctx)
	if err != nil {
		return nil, err
	}
	devices, err := al.direct.store.Devices(ctx)
	if err != nil {
		return nil, err
	}
	reports, err := al.direct.store.Reports(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]directconn.Device{}
	for _, d := range devices {
		byID[d.ClientID] = d
	}
	used, now, out := al.direct.service.InUse(ctx), time.Now(), map[string]directconn.Outlook{}
	for i := range list {
		d := byID[list[i].ID]
		d.ClientID = list[i].ID
		if used(d) {
			out[d.ClientID] = directconn.OutlookOf(&list[i], reports[d.ClientID], now)
		}
	}
	return out, nil
}

// handleListDirectStatus handles GET /direct-status: of the devices that the user can access and that use direct
// connections. It asks no device.
func (al *APIListener) handleListDirectStatus(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	check, err := al.accessCheck(ctx, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	all, err := al.directStatuses(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out := []directStatus{}
	for id, o := range all {
		if user.IsAdmin() || check(id) {
			out = append(out, directStatus{id, o})
		}
	}
	slices.SortFunc(out, func(a, b directStatus) int { return strings.Compare(a.ClientID, b.ClientID) })
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// filterDirect keeps the devices whose direct connections are in one of the states of the filter.
func (al *APIListener) filterDirect(ctx context.Context, list []*clientdata.CalculatedClient, f query.FilterOption) ([]*clientdata.CalculatedClient, error) {
	var all map[string]directconn.Outlook
	if al.direct != nil && al.direct.service != nil {
		var err error
		if all, err = al.directStatuses(ctx); err != nil {
			return nil, err
		}
	}
	return slices.DeleteFunc(slices.Clone(list), func(c *clientdata.CalculatedClient) bool {
		o, ok := all[c.GetID()]
		return !ok || !slices.Contains(f.Values, o.State)
	}), nil
}

// directTried has the device's status brought up to date soon.
func (al *APIListener) directTried(ctx context.Context, clientID string) {
	if al.direct.service != nil {
		al.direct.service.Tried(ctx, clientID)
	}
}

// directService is the API listener's; nil: none.
func (s *Server) directService() *directconn.Service {
	if s.apiListener == nil || s.apiListener.direct == nil {
		return nil
	}
	return s.apiListener.direct.service
}

// directClients reads devices for the service.
type directClients struct{ clients clients.ClientService }

func (d directClients) Client(ctx context.Context, clientID string) (*directconn.Client, error) {
	c, err := d.clients.GetByID(ctx, clientID)
	if err != nil || c == nil {
		return nil, err
	}
	return directClient(c), nil
}

func (d directClients) Clients(ctx context.Context) ([]directconn.Client, error) {
	all := d.clients.GetAll(ctx)
	out := make([]directconn.Client, 0, len(all))
	for _, c := range all {
		out = append(out, *directClient(c))
	}
	return out, nil
}

func directClient(c *clientdata.Client) *directconn.Client {
	version, at := c.GetDirectCapability()
	return &directconn.Client{ID: c.GetID(), Name: c.GetName(), Connected: c.IsConnected(), Version: version, ConnectedAt: at}
}

// directChanged sends a device its settings soon ("": every device of the organization).
func (al *APIListener) directChanged(ctx context.Context, clientID string) {
	if al.direct == nil || al.direct.service == nil {
		return
	}
	if tid, err := tenant.FromContext(ctx); err == nil {
		al.direct.service.Changed(tid, clientID)
	}
}

func (al *APIListener) stunServers() []string {
	return append([]string{}, al.config.Direct.STUNServers...)
}

// addDirectDeviceRoutes adds the direct tunnels of devices. Administrators manage them; users with the tunnels permission
// see those of the devices that they can access.
func (al *APIListener) addDirectDeviceRoutes(secureAPI, clientDetails *mux.Router) {
	if al.direct.service == nil {
		return
	}
	read := func(h http.HandlerFunc) http.Handler { return al.permissionsMiddleware(users.PermissionTunnels)(h) }
	admin := func(h http.HandlerFunc) http.Handler { return al.wrapAdminAccessMiddleware(h) }
	secureAPI.HandleFunc("/direct-status", al.handleListDirectStatus).Methods(http.MethodGet)
	secureAPI.Handle("/direct-tunnels", read(al.handleListDirectTunnels)).Methods(http.MethodGet)
	clientDetails.Handle("/direct", read(al.handleGetDirectDevice)).Methods(http.MethodGet)
	clientDetails.Handle("/direct", admin(al.handlePutDirectDevice)).Methods(http.MethodPut)
	clientDetails.Handle("/direct/check", read(al.handleGetDirectCheck)).Methods(http.MethodGet)
	clientDetails.Handle("/direct/check", read(al.handlePostDirectCheck)).Methods(http.MethodPost)
	clientDetails.Handle("/direct/test", admin(al.handlePostDirectTest)).Methods(http.MethodPost)
}

// directDeviceView is what is set of a device, and how it is.
type directDeviceView struct {
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	Connected  bool   `json:"connected"`
	directconn.Device
	Forwarded *introduce.Forwarded `json:"forwarded"` // nil: none
	// Supported: its Procy client takes direct connections.
	Supported bool `json:"supported"`
	// Relayable: also through the server, and it can measure the speed.
	Relayable bool `json:"relayable"`
	// Check is the last check, or what is known without one.
	Check directconn.Check `json:"check"`
	// Outlook is whether connections with the device are likely to be direct.
	Outlook directconn.Outlook `json:"outlook"`
	// State is what the device said last; nil: never.
	State   *introduce.State `json:"state"`
	StateAt *time.Time       `json:"state_at"`

	UpdatedAt *time.Time `json:"updated_at"`
	UpdatedBy string     `json:"updated_by"`
}

func directView(c *directconn.Client, org directconn.Setting, d directconn.Device, r directconn.Report) directDeviceView {
	v := directDeviceView{ClientID: c.ID, ClientName: c.Name, Connected: c.Connected, Device: d, Supported: c.Version >= introduce.DeviceVersion,
		Relayable: c.Version >= introduce.RelayVersion,
		Check:     directconn.Last(c, org, d, r), State: r.State, UpdatedBy: d.UpdatedBy,
		Outlook: directconn.OutlookOf(c, r, time.Now())}
	if d.Forwarded.UDPPort != 0 {
		v.Forwarded = &d.Forwarded
	}
	if r.State != nil {
		v.StateAt = &r.StateAt
	}
	if !d.UpdatedAt.IsZero() {
		v.UpdatedAt = &d.UpdatedAt
	}
	return v
}

// handleListDirectTunnels handles GET /direct-tunnels: the devices with a direct tunnel for web pages or a forwarded
// port.
func (al *APIListener) handleListDirectTunnels(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	check, err := al.accessCheck(ctx, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	devices, err := al.direct.store.Devices(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	org, err := al.direct.store.Get(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	reports, err := al.direct.store.Reports(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out := []directDeviceView{}
	for _, d := range devices {
		if !user.IsAdmin() && !check(d.ClientID) {
			continue
		}
		c, err := directClients{al.clientService}.Client(ctx, d.ClientID)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if c != nil {
			out = append(out, directView(c, org, d, reports[d.ClientID]))
		}
	}
	slices.SortFunc(out, func(a, b directDeviceView) int {
		return strings.Compare(strings.ToLower(a.ClientName)+"\x00"+a.ClientID, strings.ToLower(b.ClientName)+"\x00"+b.ClientID)
	})
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// directDevice reads the device of the route; without it, the request is answered.
func (al *APIListener) directDevice(w http.ResponseWriter, req *http.Request) (v directDeviceView, ok bool) {
	ctx, id := req.Context(), mux.Vars(req)[routes.ParamClientID]
	c, err := directClients{al.clientService}.Client(ctx, id)
	if err == nil && c == nil {
		err = errors2.APIError{Message: "device not found", HTTPStatus: http.StatusNotFound}
	}
	var org directconn.Setting
	var d directconn.Device
	var reports map[string]directconn.Report
	if err == nil {
		org, err = al.direct.store.Get(ctx)
	}
	if err == nil {
		d, err = al.direct.store.Device(ctx, id)
	}
	if err == nil {
		reports, err = al.direct.store.Reports(ctx, id)
	}
	if err != nil {
		al.jsonError(w, err)
		return v, false
	}
	return directView(c, org, d, reports[id]), true
}

func (al *APIListener) handleGetDirectDevice(w http.ResponseWriter, req *http.Request) {
	if v, ok := al.directDevice(w, req); ok {
		al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v))
	}
}

// directDeviceInput is what a PUT changes: a part that is left out stays, null removes it.
type directDeviceInput struct {
	Tunnel    json.RawMessage `json:"tunnel"`
	Forwarded json.RawMessage `json:"forwarded"`
}

func (in directDeviceInput) apply(d *directconn.Device) error {
	bad := func(err error) error {
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusBadRequest, ErrCode: "invalid_direct"}
	}
	if in.Tunnel != nil {
		var w *directconn.Web
		if err := json.Unmarshal(in.Tunnel, &w); err != nil {
			return bad(errors.New("tunnel: it can't be read"))
		}
		if w != nil { // whose it is can't be said, and a choice that is left out stays
			w.Application = ""
			if d.Web != nil {
				w.Application = d.Web.Application
				if w.Path == "" {
					w.Path = d.Web.Path
				}
			}
		}
		d.Web = w
	}
	if in.Forwarded != nil {
		d.Forwarded = introduce.Forwarded{}
		if err := json.Unmarshal(in.Forwarded, &d.Forwarded); err != nil {
			return bad(errors.New("forwarded: it can't be read"))
		}
	}
	if err := d.Validate(); err != nil {
		return bad(err)
	}
	return nil
}

// directAuditValues are the values of a change in the audit log.
type directAuditValues struct {
	Old directconn.Device `json:"old"`
	New directconn.Device `json:"new"`
}

// handlePutDirectDevice handles PUT /clients/{client_id}/direct (administrators).
func (al *APIListener) handlePutDirectDevice(w http.ResponseWriter, req *http.Request) {
	ctx, id := req.Context(), mux.Vars(req)[routes.ParamClientID]
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var in directDeviceInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	old, err := al.direct.store.Device(ctx, id)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	d := old
	d.ClientID = id
	if err := in.apply(&d); err != nil {
		al.jsonError(w, err)
		return
	}
	d, err = al.direct.store.SetDevice(ctx, d, user.Username)
	if errors.Is(err, directconn.ErrNoDevice) {
		err = errors2.APIError{Message: "device not found", HTTPStatus: http.StatusNotFound}
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditLog.Entry(auditlog.ApplicationClientDirect, auditlog.ActionUpdate).WithHTTPRequest(req).WithID(id).WithClientID(id).
		WithRequest(directAuditValues{Old: old, New: d}).Save()
	al.directChanged(ctx, id)
	al.handleGetDirectDevice(w, req)
}

// handleGetDirectCheck handles GET /clients/{client_id}/direct/check: the last check, at once.
func (al *APIListener) handleGetDirectCheck(w http.ResponseWriter, req *http.Request) {
	if v, ok := al.directDevice(w, req); ok {
		al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v.Check))
	}
}

// handlePostDirectCheck handles POST /clients/{client_id}/direct/check: a new check, which takes some seconds.
func (al *APIListener) handlePostDirectCheck(w http.ResponseWriter, req *http.Request) {
	id := mux.Vars(req)[routes.ParamClientID]
	if !al.directTestAllowed(w, req, id) {
		return
	}
	c, err := al.direct.service.Check(req.Context(), id)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(c))
}

// directTestAllowed bounds the checks and tests of a device; false: the request is answered.
func (al *APIListener) directTestAllowed(w http.ResponseWriter, req *http.Request, clientID string) bool {
	tid, err := tenant.FromContext(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return false
	}
	if !al.direct.device.allow(string(tid)+"\x00"+clientID, al.direct.now()) {
		w.Header().Set("Retry-After", "60")
		al.jsonErrorResponseWithErrCode(w, http.StatusTooManyRequests, directRateLimited, "too many checks of this device; try again in a minute")
		return false
	}
	return true
}

// directTestInput has the offers of the administrator's browser, one for each connection.
type directTestInput struct {
	Offers []string `json:"offers"`
}

// directTestResult has the device's answer, or why there is none.
type directTestResult struct {
	Answers []string `json:"answers"`
	Code    string   `json:"code,omitempty"`
}

// handlePostDirectTest handles POST /clients/{client_id}/direct/test {"offers": [...]} (administrators): the device answers
// the offers of a browser that reaches nothing on it, and only sees whether a connection can be made and how fast it is.
func (al *APIListener) handlePostDirectTest(w http.ResponseWriter, req *http.Request) {
	id := mux.Vars(req)[routes.ParamClientID]
	var in directTestInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if len(in.Offers) == 0 || len(in.Offers) > introduce.MaxOffers {
		al.jsonError(w, errors2.APIError{Message: fmt.Sprintf("offers: from 1 to %d", introduce.MaxOffers), HTTPStatus: http.StatusBadRequest})
		return
	}
	if !al.directTestAllowed(w, req, id) {
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), directTimeout)
	defer cancel()
	res := directTestResult{Answers: []string{}}
	a, err := al.direct.service.Offer(ctx, id, in.Offers)
	switch {
	case errors.Is(err, dispatch.ErrDirectUnsupported):
		res.Code = directUpdate
	case errors.Is(err, dispatch.ErrClientNotConnected):
		res.Code = directOffline
	case err != nil:
		al.Infof("direct connections: test with device %q: %v", id, err)
		res.Code = directUnavailable
	case a.Status != http.StatusOK:
		var e struct {
			Code string `json:"code"`
		}
		if json.Unmarshal(a.Body, &e) != nil || e.Code == "" {
			e.Code = directUnavailable
		}
		res.Code = e.Code
	default:
		var o introduce.OfferResponse
		if json.Unmarshal(a.Body, &o) != nil || len(o.Answers) != len(in.Offers) {
			res.Code = directUnavailable
		} else {
			res.Answers = o.Answers
			al.directTried(req.Context(), id)
		}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(res))
}
