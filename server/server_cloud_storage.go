package chserver

import (
	"context"
	"errors"
	"sync"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// CloudStorageOpts are the parts of cloud storage that a node of a cluster brings.
type CloudStorageOpts struct {
	// Device, on a device process (no vault, no Repositories.CloudStorage), stores what devices report and asks the
	// api processes to send devices their settings. nil: this process sends them itself (Repositories.CloudStorage).
	Device DeviceCloudStorage
	// Google mints the tokens of the locations and checks them; nil: Google's own (cloudstorage.GCS).
	Google cloudstorage.Google
}

// DeviceCloudStorage is what a device process writes of cloud storage (Postgres device functions).
type DeviceCloudStorage interface {
	cloudstorage.ReportStore
	cloudstorage.PushRequests
}

// storageEvents passes the cloud storage events of the client listener to what handles them, which is made after
// the client listener (the service needs the API's vault). Until set, events are dropped: the periodic push catches
// up.
type storageEvents struct {
	mu sync.RWMutex
	to cloudstorage.DeviceEvents
}

func (e *storageEvents) set(to cloudstorage.DeviceEvents) {
	e.mu.Lock()
	e.to = to
	e.mu.Unlock()
}

func (e *storageEvents) get() cloudstorage.DeviceEvents {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.to
}

func (e *storageEvents) Connected(ctx context.Context, clientID string) {
	if to := e.get(); to != nil {
		to.Connected(ctx, clientID)
	}
}

func (e *storageEvents) Report(ctx context.Context, clientID string, r storage.Report) {
	if to := e.get(); to != nil {
		to.Report(ctx, clientID, r)
	}
}

func (e *storageEvents) NeedSecrets(ctx context.Context, clientID string, n storage.NeedSecrets) {
	if to := e.get(); to != nil {
		to.NeedSecrets(ctx, clientID, n)
	}
}

// clientStorage is the cloud storage events for the client listener: nil without [cloud_storage] enabled, or when
// nothing can handle them (no store here and no device store).
func (s *Server) clientStorage(ctx context.Context, o *CloudStorageOpts) cloudstorage.DeviceEvents {
	if !s.config.CloudStorage.Enabled {
		return nil
	}
	if o != nil && o.Device != nil {
		return &cloudstorage.Relay{Reports: o.Device, Requests: o.Device, Meter: s.meter,
			Log: s.Logger.Fork("cloud-storage"), Life: ctx}
	}
	if s.repos.CloudStorage == nil || !s.runsAPIWork() {
		return nil
	}
	s.storageEvents = &storageEvents{}
	return s.storageEvents
}

// cloudStorageAPI is what the API listener needs to make the cloud storage service (a process with the vault and the
// store: a standalone server, the api processes of a cluster).
func (s *Server) cloudStorageAPI(o *CloudStorageOpts) *CloudStorageAPIOptions {
	a := &CloudStorageAPIOptions{Cluster: s.cluster}
	if o != nil {
		a.Google = o.Google
	}
	return a
}

// setupCloudStorage takes the cloud storage service the API listener made, if it did, and passes it the client
// listener's events.
func (s *Server) setupCloudStorage() {
	if s.apiListener == nil {
		return
	}
	s.cloudStorage = s.apiListener.cloudStorageService()
	if s.cloudStorage != nil && s.storageEvents != nil {
		s.storageEvents.set(s.cloudStorage)
	}
}

// runCloudStorage runs the periodic pushes and follows the push requests of device processes.
func (s *Server) runCloudStorage(ctx context.Context) {
	if s.cloudStorage == nil {
		return
	}
	go s.cloudStorage.Run(ctx)
	go s.cloudStorage.RunBackups(ctx)
	s.Infof("cloud storage is on: devices get their settings again every %s", s.config.CloudStorage.PushInterval)
}

// backupMailer mails the alerts of backups to an organization's administrators through the server's notifications
// ([smtp]); without them nothing is sent (the alert waits).
type backupMailer struct{ al *APIListener }

func (m backupMailer) MailAdmins(ctx context.Context, tid tenant.ID, mail func(l i18n.Lang) (string, string)) (int, error) {
	if m.al.notificationsStorage == nil {
		return 0, errors.New("this server sends no email ([smtp])")
	}
	pm := procyStorageMailer{users: m.al.userService.GetAll, d: notifications.NewDispatcher(m.al.notificationsStorage)}
	if m.al.languages != nil {
		pm.lang = m.al.languages.User
	}
	return pm.mailAdmins(ctx, tid, mail)
}

// storageDevices reads devices for the cloud storage service.
type storageDevices struct{ clients clients.ClientService }

func (d storageDevices) Device(ctx context.Context, clientID string) (cloudstorage.Device, error) {
	c, err := d.clients.GetByID(ctx, clientID)
	if err != nil {
		return cloudstorage.Device{}, err
	}
	if c == nil {
		return cloudstorage.Device{}, nil
	}
	version, key := c.GetStorageCapability()
	return cloudstorage.Device{Found: true, Connected: c.IsConnected(), Name: c.GetName(), Kernel: c.GetOSKernel(),
		Version: c.GetVersion(), StorageVersion: version, SecretsKey: key}, nil
}
