package chserver

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/routes"
)

const paramProfileID = "profile_id"

// maxDeviceProfileRequest is the most a request that writes a profile or settings may have.
const maxDeviceProfileRequest = 256 * 1024

// addDeviceProfileRoutes adds /device-profiles, for administrators, and /clients/{client_id}/settings, which whoever
// sees the device reads and administrators change.
func (al *APIListener) addDeviceProfileRoutes(adminOnly, clientDetails *mux.Router) {
	if al.deviceProfiles == nil {
		return
	}
	one := "/device-profiles/{" + paramProfileID + "}"
	adminOnly.HandleFunc("/device-profiles", al.handleListDeviceProfiles).Methods(http.MethodGet)
	adminOnly.HandleFunc("/device-profiles", al.handlePostDeviceProfile).Methods(http.MethodPost).
		Name(routes.DeviceProfileWriteRouteName + "-new")
	adminOnly.HandleFunc("/device-profiles-order", al.handlePutDeviceProfilesOrder).Methods(http.MethodPut).
		Name(routes.DeviceProfileWriteRouteName + "-order")
	adminOnly.HandleFunc(one, al.handleGetDeviceProfile).Methods(http.MethodGet)
	adminOnly.HandleFunc(one, al.handlePutDeviceProfile).Methods(http.MethodPut).
		Name(routes.DeviceProfileWriteRouteName)
	adminOnly.HandleFunc(one, al.handleDeleteDeviceProfile).Methods(http.MethodDelete)
	clientDetails.HandleFunc("/settings", al.handleGetDeviceSettings).Methods(http.MethodGet)
	clientDetails.Handle("/settings", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handlePutDeviceSettings))).Methods(http.MethodPut).
		Name(routes.DeviceProfileWriteRouteName + "-device")
}

var errProfileNotFound = errors2.APIError{Message: "device profile not found", HTTPStatus: http.StatusNotFound}

// deviceProfileInput is a profile as the API takes it.
type deviceProfileInput struct {
	Name           string                  `json:"name"`
	Description    string                  `json:"description"`
	ClientGroupIDs []string                `json:"client_group_ids"`
	ClientIDs      []string                `json:"client_ids"`
	Settings       deviceprofiles.Settings `json:"settings"`
	// Tunnels are the tunnels its devices get; left out of a PUT, the profile keeps its tunnels.
	Tunnels *[]deviceprofiles.Tunnel `json:"tunnels"`
	// Storage are the copies and cloud drives its devices get; left out of a PUT, the profile keeps them.
	Storage *deviceprofiles.Storage `json:"storage"`
}

// deviceProfileView is a profile as the API answers it. Devices are listed for one profile, NumDevices always.
type deviceProfileView struct {
	deviceprofiles.Profile
	NumDevices int                             `json:"num_devices"`
	Devices    *[]deviceprofiles.ProfileDevice `json:"devices,omitempty"`
	// TunnelDevices is what became of its tunnels on each device; for one profile, like Devices.
	TunnelDevices *[]deviceprofiles.TunnelDevice `json:"tunnel_devices,omitempty"`
	// StorageDevices is what became of its copies and drives on each device; for one profile, like Devices.
	StorageDevices *[]storageDeviceView `json:"storage_devices,omitempty"`
}

// storageDeviceView is a deviceprofiles.StorageDevice with what the device said of it.
type storageDeviceView struct {
	deviceprofiles.StorageDevice
	// Status is as of the copy or drive (/clients/{client_id}/storage); nil without one.
	Status *cloudstorage.ItemStatus `json:"status,omitempty"`
}

// errCodeManagedByProfile is the error code of a change of what a device profile made.
const errCodeManagedByProfile = "managed_by_profile"

// profileNames are the names of the device profiles, by id; empty when they can't be read.
func (al *APIListener) profileNames(ctx context.Context) map[string]string {
	names := map[string]string{}
	if al.deviceProfiles == nil {
		return names
	}
	profiles, err := al.deviceProfiles.Store().List(ctx)
	if err != nil {
		al.Errorf("names of the device profiles: %v", err)
	}
	for _, p := range profiles {
		names[p.ID] = p.Name
	}
	return names
}

type deviceSettingsAudit struct {
	Old any `json:"old"`
	New any `json:"new"`
}

func (al *APIListener) handleListDeviceProfiles(w http.ResponseWriter, req *http.Request) {
	profiles, devices, err := al.deviceProfiles.ProfileDevices(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out := make([]deviceProfileView, 0, len(profiles))
	for _, p := range profiles {
		out = append(out, deviceProfileView{Profile: p, NumDevices: len(devices[p.ID])})
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// writeDeviceProfile answers the profile id with its devices.
func (al *APIListener) writeDeviceProfile(ctx context.Context, w http.ResponseWriter, status int, id string) {
	profiles, devices, err := al.deviceProfiles.ProfileDevices(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	for _, p := range profiles {
		if p.ID != id {
			continue
		}
		list := append([]deviceprofiles.ProfileDevice{}, devices[id]...)
		tunnels := []deviceprofiles.TunnelDevice{}
		if len(p.Tunnels) > 0 {
			all, err := al.deviceProfiles.TunnelDevices(ctx)
			if err != nil {
				al.jsonError(w, err)
				return
			}
			tunnels = append(tunnels, all[id]...)
		}
		storage, err := al.storageDeviceViews(ctx, &p)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		al.writeJSONResponse(w, status, api.NewSuccessPayload(deviceProfileView{Profile: p, NumDevices: len(list), Devices: &list,
			TunnelDevices: &tunnels, StorageDevices: &storage}))
		return
	}
	al.jsonError(w, errProfileNotFound)
}

// storageDeviceViews are the storage devices of p with the statuses of their copies and drives.
func (al *APIListener) storageDeviceViews(ctx context.Context, p *deviceprofiles.Profile) ([]storageDeviceView, error) {
	out := []storageDeviceView{}
	if p.Storage.Empty() || al.storage == nil {
		return out, nil
	}
	all, err := al.deviceProfiles.StorageDevices(ctx)
	if err != nil {
		return nil, err
	}
	v, err := al.newStorageViews(ctx, "")
	if err != nil {
		return nil, err
	}
	locations := map[string]string{}
	for _, c := range p.Storage.Copies {
		locations[c.ID] = c.LocationID
	}
	for _, d := range p.Storage.Drives {
		locations[d.ID] = d.LocationID
	}
	for _, b := range p.Storage.Backups {
		locations[b.ID] = b.LocationID
	}
	for _, d := range all[p.ID] {
		sv := storageDeviceView{StorageDevice: d}
		if d.ID != "" {
			dev := v.device(d.ClientID)
			st := v.hide(locations[d.ItemID], cloudstorage.StatusView(d.Kind, v.status(d.ClientID, d.Kind, d.ID), dev))
			sv.Status = &st
			if d.Problem == "" && !dev.Supported() {
				sv.Problem = deviceprofiles.ProblemUnsupported
			}
		}
		out = append(out, sv)
	}
	return out, nil
}

// checkProfileStorage checks the storage of a profile's input: turned on here, and its locations; old is the profile's
// before, whose entries keep their ids and may keep a location that is gone.
func (al *APIListener) checkProfileStorage(ctx context.Context, s *deviceprofiles.Storage, old *deviceprofiles.Profile) error {
	if s.Empty() {
		return nil
	}
	if !al.deviceProfiles.StorageOn() {
		return errors2.APIError{Message: "storage: cloud storage is turned off on this server", HTTPStatus: http.StatusBadRequest,
			ErrCode: "storage_off"}
	}
	was := map[string]string{} // location by kind and id
	if old != nil {
		for _, c := range old.Storage.Copies {
			was["copies "+c.ID] = c.LocationID
		}
		for _, d := range old.Storage.Drives {
			was["drives "+d.ID] = d.LocationID
		}
		for _, b := range old.Storage.Backups {
			was["backups "+b.ID] = b.LocationID
		}
	}
	check := func(what string, i int, id *string, location string) error {
		before, had := was[what+" "+*id]
		if !had {
			*id = "" // a new one, whatever its id
		}
		if location == "" || had && location == before {
			return nil
		}
		bad := func(message string) error {
			return errors2.APIError{Message: fmt.Sprintf("storage.%s[%d]: location_id: %s", what, i, message), HTTPStatus: http.StatusBadRequest,
				ErrCode: "unknown_location"}
		}
		if location == cloudstorage.SharedID {
			on, err := al.sharedStorageOn(ctx)
			if err == nil && !on {
				err = bad("shared storage is off: an administrator turns it on in the settings")
			}
			return err
		}
		l, err := al.storage.store.GetLocation(ctx, location)
		if err == nil && l == nil {
			err = bad("no such storage location")
		}
		return err
	}
	for i := range s.Copies {
		if err := check("copies", i, &s.Copies[i].ID, s.Copies[i].LocationID); err != nil {
			return err
		}
	}
	for i := range s.Drives {
		if err := check("drives", i, &s.Drives[i].ID, s.Drives[i].LocationID); err != nil {
			return err
		}
	}
	for i := range s.Backups {
		if err := check("backups", i, &s.Backups[i].ID, s.Backups[i].LocationID); err != nil {
			return err
		}
		if l, err := al.storage.store.GetLocation(ctx, s.Backups[i].LocationID); err != nil {
			return err
		} else if l != nil && !l.AddOnly {
			return errors2.APIError{Message: fmt.Sprintf("storage.backups[%d]: location_id: backups need an add-only location", i),
				HTTPStatus: http.StatusBadRequest, ErrCode: "add_only"}
		}
	}
	return nil
}

// profileBackupsScheduled refuses to take away a backup entry of old (to storage s; nil: the profile goes) that a
// schedule runs.
func (al *APIListener) profileBackupsScheduled(ctx context.Context, old *deviceprofiles.Profile, s *deviceprofiles.Storage) error {
	if old == nil || al.scheduleManager == nil {
		return nil
	}
	for _, e := range old.Storage.Backups {
		if s != nil && slices.ContainsFunc(s.Backups, func(n deviceprofiles.StorageBackup) bool { return n.ID == e.ID }) {
			continue
		}
		refs, err := al.scheduleManager.SchedulesUsingBackup(ctx, "", e.ID)
		if err != nil {
			return err
		}
		if len(refs) > 0 {
			return errors2.APIError{Message: fmt.Sprintf("a schedule runs the backup %q: %s", e.Name, refs[0].Name),
				HTTPStatus: http.StatusConflict, ErrCode: "backup_scheduled"}
		}
	}
	return nil
}

// sharedStorageOn reports whether the organization of ctx has shared storage turned on.
func (al *APIListener) sharedStorageOn(ctx context.Context) (bool, error) {
	if al.shared == nil {
		return false, nil
	}
	st, err := al.shared.service.Settings(ctx)
	if err != nil {
		return false, err
	}
	return st.Enabled, nil
}

func (al *APIListener) handleGetDeviceProfile(w http.ResponseWriter, req *http.Request) {
	al.writeDeviceProfile(req.Context(), w, http.StatusOK, mux.Vars(req)[paramProfileID])
}

// deviceProfileFromInput reads the request's profile; its groups and devices must be of the organization. old
// is the profile a PUT changes; nil for a POST.
func (al *APIListener) deviceProfileFromInput(req *http.Request, old *deviceprofiles.Profile) (*deviceprofiles.Profile, error) {
	ctx := req.Context()
	var in deviceProfileInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		return nil, err
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	p := &deviceprofiles.Profile{Name: in.Name, Description: in.Description, ClientGroupIDs: in.ClientGroupIDs, ClientIDs: in.ClientIDs,
		Settings: in.Settings, CreatedAt: now, CreatedBy: user.Username, UpdatedAt: now, UpdatedBy: user.Username}
	switch {
	case in.Tunnels != nil:
		p.Tunnels = *in.Tunnels
	case old != nil:
		p.Tunnels = old.Tunnels
	}
	if in.Tunnels != nil && len(p.Tunnels) > 0 && !al.deviceProfiles.TunnelsOn() {
		return nil, errors2.APIError{Message: "tunnels: tunnels between devices are turned off on this server",
			HTTPStatus: http.StatusBadRequest, ErrCode: "tunnels_off"}
	}
	was := map[string][]string{} // the other end of the tunnels it has
	paths := map[string]string{} // how their connections go
	if old != nil {
		for _, t := range old.Tunnels {
			was[t.ID], paths[t.ID] = t.ClientIDs, t.Path
		}
	}
	for i := range p.Tunnels {
		t := &p.Tunnels[i]
		if was[t.ID] == nil {
			t.ID = "" // a new one, whatever its id
		} else if t.Path == "" {
			t.Path = paths[t.ID] // left out: an old website
		}
	}
	switch {
	case in.Storage != nil:
		if in.Storage.Copies == nil || in.Storage.Drives == nil {
			// a list left out by mistake must not take copies or drives away
			return nil, errors2.APIError{Message: "storage: copies and drives are both needed; [] for none",
				HTTPStatus: http.StatusBadRequest, ErrCode: "invalid_storage"}
		}
		p.Storage = *in.Storage
		if in.Storage.Backups == nil && old != nil {
			p.Storage.Backups = old.Storage.Backups // an old website
		}
		if err := al.checkProfileStorage(ctx, &p.Storage, old); err != nil {
			return nil, err
		}
		if err := al.profileBackupsScheduled(ctx, old, &p.Storage); err != nil {
			return nil, err
		}
	case old != nil:
		p.Storage = old.Storage
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if len(p.ClientGroupIDs) > 0 {
		groups, err := al.clientGroupProvider.GetAll(ctx)
		if err != nil {
			return nil, err
		}
		known := make([]string, 0, len(groups))
		for _, g := range groups {
			known = append(known, g.ID)
		}
		for _, id := range p.ClientGroupIDs {
			if !slices.Contains(known, id) {
				return nil, errors2.APIError{Message: "client_group_ids: no device group " + id, HTTPStatus: http.StatusBadRequest,
					ErrCode: "unknown_group"}
			}
		}
	}
	for _, id := range p.ClientIDs {
		c, err := al.clientService.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if c == nil {
			return nil, errors2.APIError{Message: "client_ids: no device " + id + " in this organization", HTTPStatus: http.StatusBadRequest,
				ErrCode: "unknown_client"}
		}
	}
	for i, t := range p.Tunnels {
		for _, id := range t.ClientIDs {
			if slices.Contains(was[t.ID], id) {
				continue // also one that was deleted meanwhile: the profile can still be changed
			}
			c, err := al.clientService.GetByID(ctx, id)
			if err != nil {
				return nil, err
			}
			if c == nil {
				return nil, errors2.APIError{Message: fmt.Sprintf("tunnels[%d]: client_ids: no device %s in this organization", i, id),
					HTTPStatus: http.StatusBadRequest, ErrCode: "unknown_client"}
			}
		}
	}
	return p, nil
}

func (al *APIListener) auditDeviceProfile(req *http.Request, action, id string, before, after *deviceprofiles.Profile) {
	al.auditLog.Entry(auditlog.ApplicationClientProfile, action).WithHTTPRequest(req).WithID(id).
		WithRequest(deviceSettingsAudit{Old: before, New: after}).Save()
}

func (al *APIListener) handlePostDeviceProfile(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	p, err := al.deviceProfileFromInput(req, nil)
	if err == nil {
		err = al.deviceProfiles.Store().Insert(ctx, p)
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditDeviceProfile(req, auditlog.ActionCreate, p.ID, nil, p)
	al.deviceSettingsChanged(ctx, "")
	al.writeDeviceProfile(ctx, w, http.StatusCreated, p.ID)
}

func (al *APIListener) handlePutDeviceProfile(w http.ResponseWriter, req *http.Request) {
	ctx, id := req.Context(), mux.Vars(req)[paramProfileID]
	old, err := al.deviceProfiles.Store().Get(ctx, id)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if old == nil {
		al.jsonError(w, errProfileNotFound)
		return
	}
	p, err := al.deviceProfileFromInput(req, old)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	p.ID, p.Position, p.CreatedAt, p.CreatedBy = old.ID, old.Position, old.CreatedAt, old.CreatedBy
	found, err := al.deviceProfiles.Store().Update(ctx, p)
	if err == nil && !found {
		err = errProfileNotFound
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditDeviceProfile(req, auditlog.ActionUpdate, id, old, p)
	al.deviceSettingsChanged(ctx, "")
	al.writeDeviceProfile(ctx, w, http.StatusOK, id)
}

func (al *APIListener) handleDeleteDeviceProfile(w http.ResponseWriter, req *http.Request) {
	ctx, id := req.Context(), mux.Vars(req)[paramProfileID]
	old, err := al.deviceProfiles.Store().Get(ctx, id)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	found := false
	if old != nil {
		if err := al.profileBackupsScheduled(ctx, old, nil); err != nil {
			al.jsonError(w, err)
			return
		}
		found, err = al.deviceProfiles.Store().Delete(ctx, id)
	}
	if err == nil && !found {
		err = errProfileNotFound
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditDeviceProfile(req, auditlog.ActionDelete, id, old, nil)
	al.deviceSettingsChanged(ctx, "")
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) handlePutDeviceProfilesOrder(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	var in struct {
		IDs []string `json:"ids"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.deviceProfiles.Store().SetOrder(ctx, in.IDs); err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditLog.Entry(auditlog.ApplicationClientProfile, auditlog.ActionUpdate).WithHTTPRequest(req).
		WithRequest(map[string]any{"order": in.IDs}).Save()
	al.deviceSettingsChanged(ctx, "")
	al.handleListDeviceProfiles(w, req)
}

func (al *APIListener) writeDeviceSettings(ctx context.Context, w http.ResponseWriter, clientID string) {
	v, err := al.deviceProfiles.View(ctx, clientID)
	if err == nil && v == nil {
		err = errDeviceNotFound
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v))
}

var errDeviceNotFound = errors2.APIError{Message: "device not found", HTTPStatus: http.StatusNotFound}

func (al *APIListener) handleGetDeviceSettings(w http.ResponseWriter, req *http.Request) {
	al.writeDeviceSettings(req.Context(), w, mux.Vars(req)[routes.ParamClientID])
}

func (al *APIListener) handlePutDeviceSettings(w http.ResponseWriter, req *http.Request) {
	ctx, id := req.Context(), mux.Vars(req)[routes.ParamClientID]
	var in deviceprofiles.Settings
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	old, err := al.deviceProfiles.Store().GetOwn(ctx, id)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	found, err := al.deviceProfiles.Store().SaveOwn(ctx, deviceprofiles.Own{ClientID: id, Settings: in, UpdatedAt: time.Now().UTC(),
		UpdatedBy: user.Username})
	if err == nil && !found {
		err = errDeviceNotFound
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var before deviceprofiles.Settings
	if old != nil {
		before = old.Settings
	}
	al.auditLog.Entry(auditlog.ApplicationClientSettings, auditlog.ActionUpdate).WithHTTPRequest(req).WithID(id).WithClientID(id).
		WithRequest(deviceSettingsAudit{Old: before, New: in}).Save()
	al.deviceSettingsChanged(ctx, id)
	al.writeDeviceSettings(ctx, w, id)
}
