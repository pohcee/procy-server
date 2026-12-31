package chserver

import (
	"context"
	"sync/atomic"

	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/share/tenant"
)

// settingsEvents tells the services that send devices their settings (device profiles, direct connections), which are
// made after the client listener, of the devices that connect here. Without them (a device process) it does nothing: the
// api processes hear of connects on the change feed.
type settingsEvents struct {
	to     atomic.Pointer[deviceprofiles.Service]
	direct atomic.Pointer[directconn.Service]
}

func (e *settingsEvents) Connected(ctx context.Context, clientID string) {
	if e == nil {
		return
	}
	if to := e.to.Load(); to != nil {
		to.Connected(ctx, clientID)
	}
}

// DirectConnected is Connected for a device that takes direct connections.
func (e *settingsEvents) DirectConnected(ctx context.Context, clientID string) {
	if e == nil {
		return
	}
	if to := e.direct.Load(); to != nil {
		to.Connected(ctx, clientID)
	}
}

// setupDeviceProfiles passes the client listener's events to the services the API listener made, if it did.
func (s *Server) setupDeviceProfiles() {
	if s.apiListener != nil && s.apiListener.deviceProfiles != nil {
		s.settingsEvents.to.Store(s.apiListener.deviceProfiles)
	}
	if d := s.directService(); d != nil {
		s.settingsEvents.direct.Store(d)
	}
}

// settingsServices are the services that follow the devices on the change feed.
func (s *Server) settingsServices() watchers {
	ws := watchers{}
	if s.apiListener != nil && s.apiListener.deviceProfiles != nil {
		ws = append(ws, s.apiListener.deviceProfiles)
	}
	if d := s.directService(); d != nil {
		ws = append(ws, d)
	}
	return ws
}

func (s *Server) runDeviceProfiles(ctx context.Context) {
	if s.apiListener != nil && s.apiListener.deviceProfiles != nil {
		go s.apiListener.deviceProfiles.Run(ctx)
	}
	if d := s.directService(); d != nil {
		go d.Run(ctx)
	}
}

// initDeviceProfiles makes the device profiles service, in a process that serves the API (not a device process). ctx
// is the server's.
func (al *APIListener) initDeviceProfiles(ctx context.Context, repos *Repositories, c cluster.Coordinator) {
	if repos.DeviceProfiles == nil || al.dispatcher == nil || al.config.Storage.Role == chconfig.StorageRoleDevice {
		return
	}
	var tunnels *deviceprofiles.Tunnels
	if al.doors != nil {
		tunnels = &deviceprofiles.Tunnels{Store: al.doors.store, PerEntry: al.config.Doors.MaxPerClient, Changed: al.profileDoorChanged,
			Audit: al.auditProfileDoor}
	}
	var items *deviceprofiles.StorageItems
	if al.storage != nil {
		items = &deviceprofiles.StorageItems{Store: al.storage.store, SharedOn: al.sharedStorageOn, Check: al.sharedStorageInTheWay,
			Changed: al.storageChanged, Audit: al.auditProfileStorage}
		if al.storage.backups != nil {
			items.Backups = al.storage.backups
		}
	}
	svc, err := deviceprofiles.NewService(ctx, deviceprofiles.Options{Store: repos.DeviceProfiles,
		Devices: settingsDevices{al.clientService}, Groups: al.clientGroupProvider, Pusher: al.dispatcher, Cluster: c, Tunnels: tunnels, Storage: items,
		MonitoringOff: !al.config.Monitoring.Enabled, Log: al.Logger.Fork("device-settings")})
	if err != nil {
		al.Errorf("device profiles are off: %v", err)
		return
	}
	al.deviceProfiles = svc
}

// profileDoorChanged applies a change of a tunnel that a device profile made.
func (al *APIListener) profileDoorChanged(ctx context.Context, id string) {
	if al.doors.service != nil {
		al.doors.service.Changed(ctx, id)
	}
}

// auditProfileDoor records what a device profile did with a tunnel, without a user: who changed the profile (or the
// device) has an entry of their own.
func (al *APIListener) auditProfileDoor(ctx context.Context, before, after *doors.Door) {
	action, d := auditlog.ActionUpdate, after
	switch {
	case before == nil:
		action = auditlog.ActionCreate
	case after == nil:
		action, d = auditlog.ActionDelete, before
	}
	al.auditLog.Entry(auditlog.ApplicationClientDoor, action).WithContext(ctx).WithID(d.ID).WithClientID(d.EntryClientID).
		WithRequest(doorAuditValues{Old: before, New: after}).Save()
}

// sharedStorageInTheWay returns cloudstorage.ErrPrefixOverlap when the folder of shared storage in location id overlaps p.
func (al *APIListener) sharedStorageInTheWay(ctx context.Context, id string, p cloudstorage.Placement) error {
	if id == cloudstorage.SharedID || al.shared == nil {
		return nil
	}
	return al.shared.service.OverlapsLocation(ctx, id, p)
}

// auditProfileStorage is auditProfileDoor for a copy or cloud drive.
func (al *APIListener) auditProfileStorage(ctx context.Context, before, after any) {
	action, it := auditlog.ActionUpdate, after
	values := storageAuditValues{Old: before, New: after}
	switch {
	case before == nil:
		action = auditlog.ActionCreate
	case after == nil:
		action, it = auditlog.ActionDelete, before
	}
	application, id, clientID := auditlog.ApplicationClientStorageCopy, "", ""
	switch v := it.(type) {
	case *cloudstorage.Copy:
		id, clientID = v.ID, v.ClientID
	case *cloudstorage.Drive:
		application, id, clientID = auditlog.ApplicationClientStorageDrive, v.ID, v.ClientID
	case *cloudstorage.Backup:
		application, id, clientID = auditlog.ApplicationStorageBackup, v.ID, v.ClientID
	}
	al.auditLog.Entry(application, action).WithContext(ctx).WithID(id).WithClientID(clientID).WithRequest(values).Save()
}

// deviceSettingsChanged looks at a device's settings soon ("": at those of every device of the organization), after a
// change that may concern them.
func (al *APIListener) deviceSettingsChanged(ctx context.Context, clientID string) {
	if al.deviceProfiles == nil {
		return
	}
	if tid, err := tenant.FromContext(ctx); err == nil {
		al.deviceProfiles.Changed(tid, clientID)
	}
}

// settingsDevices reads devices for the device profiles service.
type settingsDevices struct{ clients clients.ClientService }

func (d settingsDevices) Device(ctx context.Context, clientID string) (*deviceprofiles.Device, error) {
	c, err := d.clients.GetByID(ctx, clientID)
	if err != nil || c == nil {
		return nil, err
	}
	return settingsDevice(c), nil
}

func (d settingsDevices) Devices(ctx context.Context) ([]deviceprofiles.Device, error) {
	all := d.clients.GetAll(ctx)
	out := make([]deviceprofiles.Device, 0, len(all))
	for _, c := range all {
		out = append(out, *settingsDevice(c))
	}
	return out, nil
}

func settingsDevice(c *clientdata.Client) *deviceprofiles.Device {
	version, at := c.GetSettingsCapability()
	return &deviceprofiles.Device{ID: c.GetID(), Name: c.GetName(), Connected: c.IsConnected(), SettingsVersion: version,
		ConnectedAt: at, Subject: c.GroupSubject()}
}
