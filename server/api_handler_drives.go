package chserver

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/drivelist"
	"github.com/pohcee/procy-server/server/drives"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/tenant"
)

// Drives: folders of devices on the computers of users. They are opened over the websocket of browser terminals
// (remoteSessionBackend); here are the list of open ones, and disconnecting them.

const driveStoreTimeout = 10 * time.Second

// addDriveRoutes adds the routes of open drives. clientDetails checks the access to the client.
func (al *APIListener) addDriveRoutes(secureAPI, clientDetails *mux.Router) {
	may := al.permissionsMiddleware(users.PermissionTunnels)
	secureAPI.Handle("/drives", may(http.HandlerFunc(al.handleListDrives))).Methods(http.MethodGet)
	clientDetails.Handle("/drives", may(http.HandlerFunc(al.handleListDrives))).Methods(http.MethodGet)
	clientDetails.Handle("/drives/{"+routes.ParamDriveID+"}", may(http.HandlerFunc(al.handleDeleteDrive))).Methods(http.MethodDelete)
}

// shareDrives keeps the list that the processes of a cluster share up to date, until ctx ends.
func (al *APIListener) shareDrives(ctx context.Context, store drivelist.Store) {
	if store == nil {
		return
	}
	al.driveStore = store
	go func() {
		ticker := time.NewTicker(drivelist.ReportEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				al.reportDrives(ctx)
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (al *APIListener) reportDrives(ctx context.Context) {
	mine := map[tenant.ID][]drivelist.Drive{}
	for _, d := range al.remoteSessions.Drives("") {
		mine[d.Owner.Tenant] = append(mine[d.Owner.Tenant], driveOf(d.Info, d.Owner))
	}
	for id, list := range mine {
		tenantCtx, cancel := context.WithTimeout(tenant.WithID(ctx, id), driveStoreTimeout)
		end, err := al.driveStore.Report(tenantCtx, list)
		cancel()
		if err != nil {
			al.Errorf("Failed to report open drives: %v", err)
		}
		for _, d := range end {
			al.remoteSessions.EndDrive(id, d)
		}
		al.forgetEndedDrives(ctx, id, list)
	}
}

// forgetEndedDrives removes those that have ended while they were reported, and so were added again.
func (al *APIListener) forgetEndedDrives(ctx context.Context, id tenant.ID, reported []drivelist.Drive) {
	open := map[string]bool{}
	for _, d := range al.remoteSessions.Drives(id) {
		open[d.SessionID] = true
	}
	for _, d := range reported {
		if !open[d.ID] {
			al.removeDrive(ctx, d.ID, id)
		}
	}
}

func (al *APIListener) removeDrive(ctx context.Context, driveID string, id tenant.ID) {
	ctx, cancel := context.WithTimeout(tenant.WithID(ctx, id), driveStoreTimeout)
	defer cancel()
	if err := al.driveStore.Remove(ctx, driveID); err != nil {
		al.Errorf("Failed to remove a drive from the list: %v", err) // it isn't listed for long
	}
}

func driveOf(s remotesession.Info, owner remotesession.Owner) drivelist.Drive {
	d := s.Drive
	return drivelist.Drive{
		ID: s.SessionID, ClientID: s.ClientID, Kind: s.Kind, Host: s.Target.Host, Port: s.Target.Port,
		Share: d.Share, Path: d.Path, Account: s.Username, User: owner.Username, Computer: d.Computer, MountedAs: d.MountedAs,
		ReadOnly: d.ReadOnly, Encrypted: d.Encrypted, StartedAt: s.StartedAt.UTC(),
		BytesRead: d.BytesRead, BytesWritten: d.BytesWritten, UnsavedFiles: d.UnsavedFiles, UnsavedBytes: d.UnsavedBytes,
	}
}

func (al *APIListener) driveStoreContext(owner remotesession.Owner) (context.Context, context.CancelFunc) {
	return context.WithTimeout(tenant.WithID(context.Background(), owner.Tenant), driveStoreTimeout)
}

func (al *APIListener) driveStarted(s remotesession.Info, owner remotesession.Owner) {
	if al.driveStore == nil {
		return
	}
	ctx, cancel := al.driveStoreContext(owner)
	defer cancel()
	if _, err := al.driveStore.Report(ctx, []drivelist.Drive{driveOf(s, owner)}); err != nil {
		al.Errorf("Failed to report a drive: %v", err) // it is tried again soon
	}
}

func (al *APIListener) driveEnded(id string, owner remotesession.Owner) {
	if al.driveStore == nil {
		return
	}
	al.removeDrive(context.Background(), id, owner.Tenant)
}

// openDrives returns the drives of the organization, those of this process as they are now.
func (al *APIListener) openDrives(ctx context.Context) ([]drivelist.Drive, error) {
	id, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	list := []drivelist.Drive{}
	mine := map[string]int{}
	for _, d := range al.remoteSessions.Drives(id) {
		mine[d.SessionID] = len(list)
		list = append(list, driveOf(d.Info, d.Owner))
	}
	if al.driveStore == nil {
		return list, nil
	}
	all, err := al.driveStore.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range all {
		if _, ok := mine[d.ID]; !ok {
			list = append(list, d)
		}
	}
	slices.SortStableFunc(list, func(a, b drivelist.Drive) int { return a.StartedAt.Compare(b.StartedAt) })
	return list, nil
}

// handleListDrives serves GET /clients/{client_id}/drives, and GET /drives for all clients that the user has access to.
func (al *APIListener) handleListDrives(w http.ResponseWriter, req *http.Request) {
	list, err := al.openDrives(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if clientID := mux.Vars(req)[routes.ParamClientID]; clientID != "" {
		list = slices.DeleteFunc(list, func(d drivelist.Drive) bool { return d.ClientID != clientID })
	} else if list, err = al.ofUserClients(req.Context(), list); err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(list))
}

// ofUserClients returns the drives of clients that the user of ctx has access to.
func (al *APIListener) ofUserClients(ctx context.Context, list []drivelist.Drive) ([]drivelist.Drive, error) {
	if len(list) == 0 {
		return list, nil
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		return nil, err
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, d := range list {
		if _, ok := allowed[d.ClientID]; ok {
			continue
		}
		err := al.clientService.CheckClientAccess(ctx, d.ClientID, user, groups)
		var refused errors2.APIError
		if err != nil && (!errors.As(err, &refused) || refused.HTTPStatus >= 500) {
			return nil, err
		}
		allowed[d.ClientID] = err == nil
	}
	return slices.DeleteFunc(list, func(d drivelist.Drive) bool { return !allowed[d.ClientID] }), nil
}

// handleDeleteDrive serves DELETE /clients/{client_id}/drives/{drive_id}. The computer doesn't open the drive again by
// itself.
func (al *APIListener) handleDeleteDrive(w http.ResponseWriter, req *http.Request) {
	ctx, vars := req.Context(), mux.Vars(req)
	clientID, driveID := vars[routes.ParamClientID], vars[routes.ParamDriveID]
	owner, err := al.sessionOwner(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	list, err := al.openDrives(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	i := slices.IndexFunc(list, func(d drivelist.Drive) bool { return d.ID == driveID && d.ClientID == clientID })
	if i < 0 {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, "This drive isn't connected any more.")
		return
	}
	if list[i].User != owner.Username {
		user, err := al.getUserModelForAuth(ctx)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if !user.IsAdmin() {
			al.jsonErrorResponseWithTitle(w, http.StatusForbidden, "Only "+list[i].User+" or an administrator can disconnect this drive.")
			return
		}
	}
	if !al.remoteSessions.EndDrive(owner.Tenant, driveID) && al.driveStore != nil {
		if err := al.driveStore.RequestEnd(ctx, driveID); err != nil {
			al.jsonError(w, err)
			return
		}
	}
	al.auditLog.Entry(auditlog.ApplicationClientDrive, auditlog.ActionDelete).WithHTTPRequest(req).
		WithClientID(clientID).WithID(driveID).WithRequest(list[i]).Save()
	w.WriteHeader(http.StatusNoContent)
}

// Changed implements remotesession.Backend: names and sizes go to the audit log, contents never do.
func (b *remoteSessionBackend) Changed(s remotesession.Info, changes []drives.Change) {
	type change struct {
		Op   string `json:"op"`
		Path string `json:"path"`
		To   string `json:"to,omitempty"`
		Size *int64 `json:"size,omitempty"`
		// Damaged: it broke off, and the old contents are gone or may be.
		Damaged bool `json:"damaged,omitempty"`
	}
	list := make([]change, len(changes))
	for i, c := range changes {
		list[i] = change{Op: c.Op, Path: c.Path, To: c.To, Damaged: c.Damaged}
		if c.Op == "put" {
			list[i].Size = &c.Size
		}
	}
	b.audit(auditlog.ApplicationClientDrive, auditlog.ActionChange, s.ClientID).WithID(s.SessionID).WithRequest(map[string]any{
		"share": s.Drive.Share, "path": s.Drive.Path, "files": list,
	}).Save()
}
