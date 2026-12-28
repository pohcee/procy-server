package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/tenant"
)

// CloudStorageAPIOptions are what the API's cloud storage service needs besides what the listener has (its vault,
// credentials, dispatcher, meter and clients).
type CloudStorageAPIOptions struct {
	// Google mints tokens and checks locations; nil: Google's own (cloudstorage.GCS).
	Google cloudstorage.Google
	// Cluster runs the periodic push under a lease per tenant; nil: cluster.Standalone.
	Cluster cluster.Coordinator
	// SharedGoogle mints the tokens of shared storage; nil: Google's own (sharedstorage.GCS).
	SharedGoogle sharedstorage.Google
	// Procy is Procy storage (server/procystorage); nil: not offered.
	Procy sharedstorage.Procy
	// ProcyEnabled says whether the operator turned Procy storage on for an organization (operator-enabled feature
	// procy_storage); nil: always.
	ProcyEnabled func(ctx context.Context, tid tenant.ID) (bool, error)
	// Buckets is the server's own access to buckets (backups, add-only locations, locations without a key); nil:
	// Google's own (cloudstorage.GCS). CustomerTokens replaces the tokens of [cloud_storage] customer_account (tests).
	Buckets        cloudstorage.Buckets
	CustomerTokens gcs.TokenSource
}

// storageAPI serves /storage and /clients/{id}/storage: cloud storage locations, copies and cloud drives
// (docs/superpowers/specs/2026-12-25-cloud-storage-design.md of the umbrella repository). The JSON shapes are in
// server/cloudstorage/API.md.
type storageAPI struct {
	store   cloudstorage.Store
	service *cloudstorage.Service
	// backups: nil when the store keeps none
	backups cloudstorage.BackupStore
}

// initCloudStorage sets al.storage with [cloud_storage] enabled and a store, in a process that serves the API (not a
// device process): it makes the service that sends devices their settings. ctx is the server's.
// It can't fail with what the listener has; should it, cloud storage is off and says why in the log.
func (al *APIListener) initCloudStorage(ctx context.Context, repos *Repositories, o *CloudStorageAPIOptions) {
	cfg := al.config.CloudStorage
	if !cfg.Enabled || repos.CloudStorage == nil || al.config.Storage.Role == chconfig.StorageRoleDevice {
		return
	}
	if o == nil {
		o = &CloudStorageAPIOptions{}
	}
	if o.Google == nil {
		o.Google = cloudstorage.GCS{}
	}
	so := cloudstorage.Options{
		Store:           repos.CloudStorage,
		Vault:           al.vaultManager,
		Devices:         storageDevices{al.clientService},
		Pusher:          al.dispatcher,
		Google:          o.Google,
		Meter:           al.meter,
		Cluster:         o.Cluster,
		TokenLifetime:   cfg.TokenLifetime,
		PushInterval:    cfg.PushInterval,
		StatusRetention: cfg.StatusRetention,
		Log:             al.Logger.Fork("cloud-storage"),
	}
	if al.credentials != nil {
		so.Credentials = al.credentials
	}
	if c, ok := repos.CloudStorage.(cloudstorage.PushClaimer); ok {
		so.Claimer = c
	}
	if b, ok := repos.CloudStorage.(interface {
		Backups() *cloudstorage.BackupSQL
	}); ok {
		so.Backups = b.Backups()
		so.BackupHooks = backupHooks{al: al}
		so.BackupMailer = backupMailer{al: al}
		so.BackupLink = func(ctx context.Context, id string) string {
			return backupPage(al.webUIBase(ctx), id)
		}
	}
	so.Buckets = o.Buckets
	if cfg.CustomerAccount != "" {
		tokens := o.CustomerTokens
		if tokens == nil {
			src, err := procystorage.Credentials(cfg.ProcyCredentials)
			if err != nil {
				al.Errorf("cloud storage: locations without a key are off: the server's own credentials: %v", err)
			} else {
				tokens = &cloudstorage.ImpersonatedSource{Source: src, Account: cfg.CustomerAccount}
			}
		}
		if tokens != nil {
			own := []string{}
			for _, b := range []string{cfg.ProcyBucket, cfg.ProcyUsageLogsBucket, al.config.Recordings.DesktopBucket} {
				if b != "" {
					own = append(own, b)
				}
			}
			so.Procy = &cloudstorage.ProcyAccount{Email: cfg.CustomerAccount, Tokens: tokens, Own: own}
		}
	}
	var svc *cloudstorage.Service
	var shared *sharedstorage.Service
	sharedGoogle := o.SharedGoogle
	if sharedGoogle == nil {
		// the server's own requests to the Procy bucket are left out of what the organization is billed for
		sharedGoogle = sharedstorage.GCS{UserAgent: procystorage.Config{AgentKey: procystorage.AgentKey(al.config.API.JWTSecret)}.UserAgent()}
	}
	if repos.SharedStorage != nil {
		var err error
		shared, err = sharedstorage.NewService(sharedstorage.Options{Store: repos.SharedStorage, Locations: repos.CloudStorage,
			Vault: al.vaultManager, Google: sharedGoogle, Procy: o.Procy, ProcyEnabled: o.ProcyEnabled,
			Changed: func(ctx context.Context) {
				if svc != nil {
					svc.SharedChanged(ctx)
				}
			},
			Log: al.Logger.Fork("shared-storage")})
		if err != nil {
			al.Errorf("shared storage is off: %v", err)
		} else {
			so.Shared = shared
		}
	}
	svc, err := cloudstorage.NewService(ctx, so)
	if err != nil {
		al.Errorf("cloud storage is off: %v", err)
		return
	}
	al.storage = &storageAPI{store: repos.CloudStorage, service: svc, backups: so.Backups}
	if so.Backups != nil && al.scheduleManager != nil {
		al.scheduleManager.SetBackups(backupSchedules{al: al})
	}
	if shared != nil {
		al.shared = &sharedStorageAPI{service: shared}
	}
}

// cloudStorageService is the API's cloud storage service; nil without cloud storage.
func (al *APIListener) cloudStorageService() *cloudstorage.Service {
	if al.storage == nil {
		return nil
	}
	return al.storage.service
}

// Route parameters.
const (
	paramLocationID = "location_id"
	paramCopyID     = "copy_id"
	paramDriveID    = "drive_id"
)

// addStorageRoutes adds the cloud storage routes. Administrators manage copies and drives; storage locations need
// the vault permission too (their keys are kept in it); whoever can see a device sees its copies and drives.
func (al *APIListener) addStorageRoutes(secureAPI, clientDetails *mux.Router) {
	if al.storage == nil { // [cloud_storage] off: no routes, the API answers 404
		return
	}
	admin := al.wrapAdminAccessMiddleware
	vault := func(h http.HandlerFunc) http.Handler {
		return admin(al.permissionsMiddleware(users.PermissionVault)(h))
	}
	loc := "/storage/locations/{" + paramLocationID + "}"
	secureAPI.HandleFunc("/storage", al.handleGetStorage).Methods(http.MethodGet)
	secureAPI.Handle("/storage/locations", admin(http.HandlerFunc(al.handleListLocations))).Methods(http.MethodGet)
	secureAPI.Handle("/storage/locations", vault(al.handlePostLocation)).Methods(http.MethodPost)
	secureAPI.Handle(loc, admin(http.HandlerFunc(al.handleGetLocation))).Methods(http.MethodGet)
	secureAPI.Handle(loc, vault(al.handlePutLocation)).Methods(http.MethodPut)
	secureAPI.Handle(loc, vault(al.handleDeleteLocation)).Methods(http.MethodDelete)
	secureAPI.Handle(loc+"/check", vault(al.handleCheckLocation)).Methods(http.MethodPost)

	clientDetails.HandleFunc("/storage", al.handleGetClientStorage).Methods(http.MethodGet)
	copies, cp := "/storage/copies", "/storage/copies/{"+paramCopyID+"}"
	clientDetails.HandleFunc(copies, al.handleListCopies).Methods(http.MethodGet)
	clientDetails.Handle(copies, admin(http.HandlerFunc(al.handlePostCopy))).Methods(http.MethodPost)
	clientDetails.HandleFunc(cp, al.handleGetCopy).Methods(http.MethodGet)
	clientDetails.Handle(cp, admin(http.HandlerFunc(al.handlePutCopy))).Methods(http.MethodPut)
	clientDetails.Handle(cp, admin(http.HandlerFunc(al.handleDeleteCopy))).Methods(http.MethodDelete)
	for _, action := range []string{copyRun, copyPause, copyResume, copyContinue} {
		clientDetails.Handle(cp+"/"+action, admin(al.handleCopyAction(action))).Methods(http.MethodPost)
	}
	drives, dr := "/storage/drives", "/storage/drives/{"+paramDriveID+"}"
	clientDetails.HandleFunc(drives, al.handleListCloudDrives).Methods(http.MethodGet)
	clientDetails.Handle(drives, admin(http.HandlerFunc(al.handlePostCloudDrive))).Methods(http.MethodPost)
	clientDetails.HandleFunc(dr, al.handleGetCloudDrive).Methods(http.MethodGet)
	clientDetails.Handle(dr, admin(http.HandlerFunc(al.handlePutCloudDrive))).Methods(http.MethodPut)
	clientDetails.Handle(dr, admin(http.HandlerFunc(al.handleDeleteCloudDrive))).Methods(http.MethodDelete)
}

// ---- errors

var (
	errLocationNotFound = errors2.APIError{Message: "storage location not found", HTTPStatus: http.StatusNotFound}
	errCopyNotFound     = errors2.APIError{Message: "copy not found", HTTPStatus: http.StatusNotFound}
	errDriveNotFound    = errors2.APIError{Message: "cloud drive not found", HTTPStatus: http.StatusNotFound}
)

func storageInvalid(field, format string, args ...any) error {
	return errors2.APIError{Message: field + ": " + fmt.Sprintf(format, args...), HTTPStatus: http.StatusBadRequest,
		ErrCode: cloudstorage.ErrCodeInvalid}
}

func storageError(err error) error {
	if errors.Is(err, cloudstorage.ErrMountTaken) {
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusConflict, ErrCode: "mount_taken"}
	}
	return err
}

// writeStorageError answers an error of writing a copy or drive: 409 prefix_overlap with the items in the way, or
// as jsonError does.
func (al *APIListener) writeStorageError(ctx context.Context, w http.ResponseWriter, err error) {
	var overlap *cloudstorage.PrefixOverlapError
	if !errors.As(err, &overlap) {
		al.jsonError(w, storageError(err))
		return
	}
	names := al.clientNames(ctx)
	used := make([]locationUse, 0, len(overlap.UsedBy))
	for _, u := range overlap.UsedBy {
		used = append(used, locationUse{Use: u, ClientName: names(u.ClientID)})
	}
	al.writeJSONResponse(w, http.StatusConflict, usedByPayload{
		ErrorPayload: api.NewErrAPIPayloadFromMessage("prefix_overlap", overlap.Error(),
			"choose another folder (prefix), or make both download-only copies or read-only cloud drives"),
		UsedBy: used})
}

// ---- locations

// locationInput is a storage location as the API takes it. Key is the service account key (JSON) of access "key";
// left out (or "") of a PUT of a location that has one, the location keeps it.
type locationInput struct {
	Name   string `json:"name"`
	Bucket string `json:"bucket"`
	Prefix string `json:"prefix"`
	Access string `json:"access"`
	Key    string `json:"key"`
	// AddOnly left out of a PUT: unchanged (off when access becomes "device")
	AddOnly *bool `json:"add_only"`
}

// locationUse is a copy or drive that uses a location, as the API shows it.
type locationUse struct {
	cloudstorage.Use
	ClientName string `json:"client_name"`
}

// locationView is a storage location as the API answers it: never its key.
type locationView struct {
	cloudstorage.Location
	HasKey bool          `json:"has_key"`
	UsedBy []locationUse `json:"used_by"`
}

// locationAudit is a location in the audit log: never its key.
type locationAudit struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Bucket   string `json:"bucket"`
	Prefix   string `json:"prefix"`
	Access   string `json:"access"`
	AddOnly  bool   `json:"add_only,omitempty"`
	KeyEmail string `json:"key_email,omitempty"`
	// KeyChanged: a new key was given.
	KeyChanged bool `json:"key_changed,omitempty"`
}

func auditOfLocation(l *cloudstorage.Location, keyChanged bool) *locationAudit {
	if l == nil {
		return nil
	}
	return &locationAudit{ID: l.ID, Name: l.Name, Bucket: l.Bucket, Prefix: l.Prefix, Access: l.Access, AddOnly: l.AddOnly,
		KeyEmail: l.KeyEmail, KeyChanged: keyChanged}
}

func (al *APIListener) locationView(ctx context.Context, l cloudstorage.Location) (locationView, error) {
	uses, err := al.storage.store.LocationUses(ctx, l.ID)
	if err != nil {
		return locationView{}, err
	}
	v := locationView{Location: l, HasKey: l.Secret != "", UsedBy: make([]locationUse, 0, len(uses))}
	if l.Access == cloudstorage.AccessProcy {
		v.KeyEmail = al.storage.service.ProcyEmail()
	}
	names := al.clientNames(ctx)
	for _, u := range uses {
		v.UsedBy = append(v.UsedBy, locationUse{Use: u, ClientName: names(u.ClientID)})
	}
	return v, nil
}

// clientNames returns the names of devices, remembering them.
func (al *APIListener) clientNames(ctx context.Context) func(id string) string {
	seen := map[string]string{}
	return func(id string) string {
		if n, ok := seen[id]; ok {
			return n
		}
		n := ""
		if c, err := al.clientService.GetByID(ctx, id); err == nil && c != nil {
			n = c.GetName()
		}
		seen[id] = n
		return n
	}
}

func (al *APIListener) handleListLocations(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	list, err := al.storage.store.ListLocations(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out := make([]locationView, 0, len(list))
	for _, l := range list {
		v, err := al.locationView(ctx, l)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		out = append(out, v)
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

func (al *APIListener) location(req *http.Request) (*cloudstorage.Location, error) {
	l, err := al.storage.store.GetLocation(req.Context(), mux.Vars(req)[paramLocationID])
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, errLocationNotFound
	}
	return l, nil
}

func (al *APIListener) handleGetLocation(w http.ResponseWriter, req *http.Request) {
	l, err := al.location(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	v, err := al.locationView(req.Context(), *l)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v))
}

// locationFromInput reads the request's location; old is the one a PUT changes (nil for a POST). A given key is
// checked and encrypted with the vault (which must be unlocked); keyChanged reports a new key.
func (al *APIListener) locationFromInput(req *http.Request, old *cloudstorage.Location) (l *cloudstorage.Location, keyChanged bool, err error) {
	var in locationInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		return nil, false, err
	}
	l = &cloudstorage.Location{Name: in.Name, Kind: cloudstorage.KindGCS, Bucket: in.Bucket, Prefix: in.Prefix, Access: in.Access}
	if l.Access == "" {
		l.Access = storage.AccessKey
	}
	switch {
	case in.AddOnly != nil:
		l.AddOnly = *in.AddOnly
	case old != nil && l.Access != storage.AccessDevice:
		l.AddOnly = old.AddOnly
	}
	if l.Access == cloudstorage.AccessProcy && al.storage.service.ProcyEmail() == "" {
		return nil, false, cloudstorage.ErrProcyUnavailable
	}
	if err := l.Validate(); err != nil {
		return nil, false, err
	}
	key := strings.TrimSpace(in.Key)
	switch l.Access {
	case storage.AccessDevice, cloudstorage.AccessProcy:
		if key != "" {
			return nil, false, storageInvalid("key", `only for access "key"`)
		}
		if l.Access == cloudstorage.AccessProcy && (old == nil || old.Access != l.Access || old.Bucket != l.Bucket) {
			if err := al.storage.service.CheckProcyLocation(req.Context(), l); err != nil {
				return nil, false, procyLocationError(err)
			}
		}
	case storage.AccessKey:
		if key == "" {
			if old == nil || old.Secret == "" {
				return nil, false, storageInvalid("key", "the service account key (JSON) is required")
			}
			l.Secret, l.KeyEmail = old.Secret, old.KeyEmail
			return l, false, nil
		}
		email, err := cloudstorage.ParseKey([]byte(key))
		if err != nil {
			return nil, false, storageInvalid("key", "%v", err)
		}
		enc, err := al.vaultManager.Encrypt(req.Context(), []byte(key))
		if err != nil {
			return nil, false, err
		}
		l.Secret, l.KeyEmail = enc, email
		keyChanged = true
	}
	return l, keyChanged, nil
}

func (al *APIListener) handlePostLocation(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	l, keyChanged, err := al.locationFromInput(req, nil)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if al.shared != nil {
		if err := al.shared.service.OverlapsShared(ctx, *l); err != nil {
			al.writeStorageError(ctx, w, err)
			return
		}
	}
	now := time.Now().UTC()
	l.CreatedAt, l.UpdatedAt, l.CreatedBy, l.UpdatedBy = now, now, user.Username, user.Username
	if err := al.storage.store.InsertLocation(ctx, l); err != nil {
		al.writeLocationError(w, err)
		return
	}
	al.auditStorage(req, auditlog.ApplicationStorageLocation, auditlog.ActionCreate, l.ID, "",
		storageAuditValues{New: auditOfLocation(l, keyChanged)})
	v, err := al.locationView(ctx, *l)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusCreated, api.NewSuccessPayload(v))
}

func (al *APIListener) handlePutLocation(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	old, err := al.location(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	l, keyChanged, err := al.locationFromInput(req, old)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	l.ID, l.CreatedAt, l.CreatedBy = old.ID, old.CreatedAt, old.CreatedBy
	l.UpdatedAt, l.UpdatedBy = time.Now().UTC(), user.Username
	// shared storage writes and deletes everywhere in its folder: never in an add-only location
	if (l.Bucket != old.Bucket || l.Prefix != old.Prefix || l.Access != old.Access || l.AddOnly && !old.AddOnly) &&
		al.sharedBlocksLocation(ctx, w, *old) {
		return
	}
	if al.shared != nil {
		if err := al.shared.service.OverlapsShared(ctx, *l); err != nil {
			al.writeStorageError(ctx, w, err)
			return
		}
	}
	// in use, its bucket and folder stay (checked with the update): a copy that mirrors or syncs both ways would find
	// its whole destination gone and delete on the other side
	found, err := al.storage.store.UpdateLocation(ctx, l)
	var addOnly *cloudstorage.AddOnlyInUseError
	if errors.As(err, &addOnly) {
		names := al.clientNames(ctx)
		used := make([]locationUse, 0, len(addOnly.UsedBy))
		for _, u := range addOnly.UsedBy {
			used = append(used, locationUse{Use: u, ClientName: names(u.ClientID)})
		}
		al.writeJSONResponse(w, http.StatusConflict, usedByPayload{
			ErrorPayload: api.NewErrAPIPayloadFromMessage("location_in_use", addOnly.Error(),
				"change or delete the items in the way first"), UsedBy: used})
		return
	}
	if errors.Is(err, cloudstorage.ErrLocationInUse) {
		al.writeLocationInUse(ctx, w, *old, "the bucket or folder of a storage location in use can't change",
			"make a new location, or delete the copies and cloud drives that use this one first")
		return
	}
	if err != nil {
		al.writeLocationError(w, err)
		return
	}
	if !found {
		al.jsonError(w, errLocationNotFound)
		return
	}
	al.auditStorage(req, auditlog.ApplicationStorageLocation, auditlog.ActionUpdate, l.ID, "",
		storageAuditValues{Old: auditOfLocation(old, false), New: auditOfLocation(l, keyChanged)})
	al.storage.service.LocationChanged(ctx, l.ID)
	if al.shared != nil {
		if uses, err := al.shared.service.UsesLocation(ctx, l.ID); err == nil && uses {
			al.storage.service.SharedChanged(ctx) // a new key: new tokens for the devices in shared storage
		}
	}
	v, err := al.locationView(ctx, *l)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v))
}

// writeLocationError answers an error of writing a location: 409 location_overlap with the other location, or as
// jsonError does.
func (al *APIListener) writeLocationError(w http.ResponseWriter, err error) {
	var overlap *cloudstorage.LocationOverlapError
	if !errors.As(err, &overlap) {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusConflict, usedByPayload{
		ErrorPayload: api.NewErrAPIPayloadFromMessage(cloudstorage.ErrCodeLocationOverlap, overlap.Error(),
			"choose another bucket or folder for one of the two"),
		UsedBy: []locationUse{{Use: cloudstorage.Use{Kind: "location", ID: overlap.ID}}}})
}

// usedByPayload is the answer of a 409 location_in_use or prefix_overlap: the usual error, and the copies and drives
// in the way.
type usedByPayload struct {
	api.ErrorPayload
	UsedBy []locationUse `json:"used_by"`
}

// writeLocationInUse answers 409 location_in_use with what uses l.
func (al *APIListener) writeLocationInUse(ctx context.Context, w http.ResponseWriter, l cloudstorage.Location, title, detail string) {
	v, err := al.locationView(ctx, l)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusConflict, usedByPayload{
		ErrorPayload: api.NewErrAPIPayloadFromMessage("location_in_use", title, detail), UsedBy: v.UsedBy})
}

func (al *APIListener) handleDeleteLocation(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	old, err := al.location(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if al.sharedBlocksLocation(ctx, w, *old) {
		return
	}
	found, err := al.storage.store.DeleteLocation(ctx, old.ID)
	if errors.Is(err, cloudstorage.ErrLocationInUse) {
		al.writeLocationInUse(ctx, w, *old, err.Error(), "delete or move the copies and cloud drives that use it first")
		return
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if !found {
		al.jsonError(w, errLocationNotFound)
		return
	}
	al.auditStorage(req, auditlog.ApplicationStorageLocation, auditlog.ActionDelete, old.ID, "",
		storageAuditValues{Old: auditOfLocation(old, false)})
	al.storage.service.LocationChanged(ctx, old.ID)
	w.WriteHeader(http.StatusNoContent)
}

// checkDeviceView is the answer of a check of a location devices reach with their own access.
type checkDeviceView struct {
	Device bool `json:"device"`
}

// handleCheckLocation checks what the key of a location may do in its bucket and folder: list, write and delete a
// small object, and the bucket's soft delete. A location of access "device" can't be checked here.
func (al *APIListener) handleCheckLocation(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	l, err := al.location(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if l.Access == storage.AccessDevice {
		al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(checkDeviceView{Device: true}))
		return
	}
	if l.Access == storage.AccessKey && !l.AddOnly {
		// the vault's own error (locked) as before
		if _, err := al.vaultManager.Decrypt(ctx, l.Secret); err != nil {
			al.jsonError(w, err)
			return
		}
	}
	res := al.storage.service.CheckLocation(ctx, l)
	al.auditStorage(req, auditlog.ApplicationStorageLocation, auditlog.ActionCheck, l.ID, "", res)
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(res))
}

// procyLocationError is the API's error of the check of a location without a key.
func procyLocationError(err error) error {
	var nm *cloudstorage.NotMarkedError
	if errors.As(err, &nm) {
		return errors2.APIError{Message: nm.Error(), Err: errors.New(nm.Command()), HTTPStatus: http.StatusForbidden,
			ErrCode: "bucket_not_marked"}
	}
	var apiErr errors2.APIError
	if errors.As(err, &apiErr) {
		return err
	}
	return storageInvalid("bucket", "%v", err)
}

// ---- audit

// storageAuditValues are the values of a change in the audit log (never a secret).
type storageAuditValues struct {
	Old any `json:"old,omitempty"`
	New any `json:"new,omitempty"`
}

func (al *APIListener) auditStorage(req *http.Request, application, action, id, clientID string, values any) {
	e := al.auditLog.Entry(application, action).WithHTTPRequest(req).WithID(id).WithRequest(values)
	if clientID != "" {
		e = e.WithClientID(clientID)
	}
	e.Save()
}

// managedStorage refuses a change of a copy or drive that a device profile made: the profile would undo it.
func (al *APIListener) managedStorage(m cloudstorage.ProfileMark) error {
	if m.ProfileID == "" || al.deviceProfiles == nil {
		return nil
	}
	return errors2.APIError{Message: "this comes from a device profile; change it there", HTTPStatus: http.StatusConflict,
		ErrCode: errCodeManagedByProfile}
}

// ---- device view, copies and drives

// copyView is a copy as the API answers it.
type copyView struct {
	cloudstorage.Copy
	ClientName   string                  `json:"client_name"`
	LocationName string                  `json:"location_name"`
	Status       cloudstorage.ItemStatus `json:"status"`
	// ProfileName is the name of the device profile that made it (profile_id).
	ProfileName string `json:"profile_name,omitempty"`
}

// driveView is a cloud drive as the API answers it.
type driveView struct {
	cloudstorage.Drive
	ClientName   string                  `json:"client_name"`
	LocationName string                  `json:"location_name"`
	Status       cloudstorage.ItemStatus `json:"status"`
	// ProfileName is the name of the device profile that made it (profile_id).
	ProfileName string `json:"profile_name,omitempty"`
}

// clientStorageView is GET /clients/{id}/storage.
type clientStorageView struct {
	Device cloudstorage.DeviceView `json:"device"`
	Copies []copyView              `json:"copies"`
	Drives []driveView             `json:"drives"`
}

// storageLocationRef is a location as GET /storage shows it to everyone (no key, no audit fields).
type storageLocationRef struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Bucket string `json:"bucket"`
	Prefix string `json:"prefix"`
	Access string `json:"access"`
}

// storageOverview is GET /storage: every copy and drive the user can see, the locations they use (all of them for
// administrators), and their devices.
type storageOverview struct {
	Locations []storageLocationRef      `json:"locations"`
	Copies    []copyView                `json:"copies"`
	Drives    []driveView               `json:"drives"`
	Devices   []cloudstorage.DeviceView `json:"devices"`
}

// storageViews builds the views of copies and drives with their statuses and names.
type storageViews struct {
	al        *APIListener
	ctx       context.Context //nolint:containedctx // one request's
	locations map[string]cloudstorage.Location
	statuses  map[string]map[string]*cloudstorage.Status // client → StatusKey → status
	devices   map[string]cloudstorage.Device
	// sharedName is the name of shared storage ("" without)
	sharedName string
	// sharedProcy: shared storage is in Procy storage (its items' statuses are hidden)
	sharedProcy bool
	profiles    map[string]string // names of the device profiles, by id
}

func (al *APIListener) newStorageViews(ctx context.Context, clientID string) (*storageViews, error) {
	locs, err := al.storage.store.ListLocations(ctx)
	if err != nil {
		return nil, err
	}
	sts, err := al.storage.store.ListStatus(ctx, clientID)
	if err != nil {
		return nil, err
	}
	v := &storageViews{al: al, ctx: ctx, locations: map[string]cloudstorage.Location{},
		statuses: map[string]map[string]*cloudstorage.Status{}, devices: map[string]cloudstorage.Device{}, profiles: al.profileNames(ctx)}
	for _, l := range locs {
		v.locations[l.ID] = l
	}
	if al.shared != nil {
		if st, err := al.shared.service.Settings(ctx); err == nil {
			v.sharedName = st.Name
		}
		v.sharedProcy = al.shared.service.InProcy(ctx)
	}
	for i := range sts {
		s := &sts[i]
		if v.statuses[s.ClientID] == nil {
			v.statuses[s.ClientID] = map[string]*cloudstorage.Status{}
		}
		v.statuses[s.ClientID][cloudstorage.StatusKey(s.Kind, s.ID)] = s
	}
	return v, nil
}

func (v *storageViews) device(id string) cloudstorage.Device {
	if d, ok := v.devices[id]; ok {
		return d
	}
	d, err := storageDevices{v.al.clientService}.Device(v.ctx, id)
	if err != nil {
		d = cloudstorage.Device{}
	}
	v.devices[id] = d
	return d
}

func (v *storageViews) status(clientID, kind, id string) *cloudstorage.Status {
	return v.statuses[clientID][cloudstorage.StatusKey(kind, id)]
}

func (v *storageViews) copy(c cloudstorage.Copy) copyView {
	dev := v.device(c.ClientID)
	return copyView{Copy: c, ClientName: dev.Name, LocationName: v.locationName(c.LocationID), ProfileName: v.profiles[c.ProfileID],
		Status: v.hide(c.LocationID, cloudstorage.StatusView(cloudstorage.KindCopy, v.status(c.ClientID, cloudstorage.KindCopy, c.ID), dev))}
}

func (v *storageViews) drive(d cloudstorage.Drive) driveView {
	dev := v.device(d.ClientID)
	return driveView{Drive: d, ClientName: dev.Name, LocationName: v.locationName(d.LocationID), ProfileName: v.profiles[d.ProfileID],
		Status: v.hide(d.LocationID, cloudstorage.StatusView(cloudstorage.KindDrive, v.status(d.ClientID, cloudstorage.KindDrive, d.ID), dev))}
}

// hide hides Google's words and service accounts in the status of an item in shared storage while it is in Procy
// storage: reports stored by a device process weren't hidden when they came in (cloudstorage.HideProcyStatus).
func (v *storageViews) hide(locationID string, st cloudstorage.ItemStatus) cloudstorage.ItemStatus {
	if locationID != cloudstorage.SharedID || !v.sharedProcy {
		return st
	}
	return cloudstorage.HideProcyStatus(st)
}

func (v *storageViews) locationName(id string) string {
	if id == cloudstorage.SharedID {
		return v.sharedName
	}
	return v.locations[id].Name
}

func (v *storageViews) deviceView(id string) cloudstorage.DeviceView {
	return cloudstorage.DeviceViewOf(id, v.device(id), v.status(id, cloudstorage.KindDevice, id))
}

func (al *APIListener) handleGetStorage(w http.ResponseWriter, req *http.Request) {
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
	visible := func(clientID string) bool { return user.IsAdmin() || check(clientID) }
	copies, err := al.storage.store.ListCopies(ctx, "")
	if err != nil {
		al.jsonError(w, err)
		return
	}
	drives, err := al.storage.store.ListDrives(ctx, "")
	if err != nil {
		al.jsonError(w, err)
		return
	}
	v, err := al.newStorageViews(ctx, "")
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out := storageOverview{Locations: []storageLocationRef{}, Copies: []copyView{}, Drives: []driveView{},
		Devices: []cloudstorage.DeviceView{}}
	used, devices := map[string]bool{}, map[string]bool{}
	for _, c := range copies {
		if visible(c.ClientID) {
			out.Copies = append(out.Copies, v.copy(c))
			used[c.LocationID], devices[c.ClientID] = true, true
		}
	}
	for _, d := range drives {
		if visible(d.ClientID) {
			out.Drives = append(out.Drives, v.drive(d))
			used[d.LocationID], devices[d.ClientID] = true, true
		}
	}
	for _, l := range v.locations {
		if user.IsAdmin() || used[l.ID] {
			out.Locations = append(out.Locations, storageLocationRef{ID: l.ID, Name: l.Name, Kind: l.Kind, Bucket: l.Bucket,
				Prefix: l.Prefix, Access: l.Access})
		}
	}
	sort.Slice(out.Locations, func(i, j int) bool { return out.Locations[i].Name < out.Locations[j].Name })
	ids := make([]string, 0, len(devices))
	for id := range devices {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		out.Devices = append(out.Devices, v.deviceView(id))
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

func (al *APIListener) handleGetClientStorage(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	clientID := mux.Vars(req)["client_id"]
	copies, err := al.storage.store.ListCopies(ctx, clientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	drives, err := al.storage.store.ListDrives(ctx, clientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	v, err := al.newStorageViews(ctx, clientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out := clientStorageView{Device: v.deviceView(clientID), Copies: make([]copyView, 0, len(copies)),
		Drives: make([]driveView, 0, len(drives))}
	for _, c := range copies {
		out.Copies = append(out.Copies, v.copy(c))
	}
	for _, d := range drives {
		out.Drives = append(out.Drives, v.drive(d))
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// ---- copies

// copyInput is a copy as the API takes it. Left out: source_kind "folder", prefix "<device name>/<last part of the
// source>/" (" 2", " 3"… added to the last part while that overlaps another item of the location), direction
// "upload", deletions "keep" (one way), conflicts "keep_both" (both ways), interval_s 300, skip the default patterns
// ([] for none), max_delete_pct 25, paused false; left out of a PUT, prefix, skip, max_delete_pct and paused stay.
type copyInput struct {
	LocationID   string    `json:"location_id"`
	SourceKind   string    `json:"source_kind"`
	SourcePath   string    `json:"source_path"`
	CredentialID int64     `json:"credential_id"`
	Prefix       *string   `json:"prefix"`
	Direction    string    `json:"direction"`
	Deletions    string    `json:"deletions"`
	Conflicts    string    `json:"conflicts"`
	IntervalS    int       `json:"interval_s"`
	WindowFrom   string    `json:"window_from"`
	WindowTo     string    `json:"window_to"`
	RateKbps     int       `json:"rate_kbps"`
	Skip         *[]string `json:"skip"`
	MaxDeletePct *int      `json:"max_delete_pct"`
	Paused       *bool     `json:"paused"` // left out: false for a new copy, unchanged by a PUT
}

// Copy actions (POST /clients/{id}/storage/copies/{copy_id}/{action}).
const (
	copyRun      = "run"
	copyPause    = "pause"
	copyResume   = "resume"
	copyContinue = "continue"
)

func (al *APIListener) copyFromInput(req *http.Request, clientID string, old *cloudstorage.Copy) (*cloudstorage.Copy, error) {
	var in copyInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		return nil, err
	}
	c := &cloudstorage.Copy{ClientID: clientID, LocationID: in.LocationID, SourceKind: in.SourceKind, SourcePath: in.SourcePath,
		CredentialID: in.CredentialID, Direction: in.Direction, Deletions: in.Deletions, Conflicts: in.Conflicts,
		IntervalS: in.IntervalS, WindowFrom: in.WindowFrom, WindowTo: in.WindowTo, RateKbps: in.RateKbps,
		MaxDeletePct: cloudstorage.DefaultMaxDeletePct, Skip: cloudstorage.DefaultSkip()}
	if in.Paused != nil {
		c.Paused = *in.Paused
	} else if old != nil {
		c.Paused = old.Paused
	}
	c.SetDefaults()
	switch { // left out of a PUT: unchanged
	case in.Skip != nil:
		c.Skip = *in.Skip
	case old != nil:
		c.Skip = old.Skip
	}
	switch {
	case in.MaxDeletePct != nil:
		c.MaxDeletePct = *in.MaxDeletePct
	case old != nil:
		c.MaxDeletePct = old.MaxDeletePct
	}
	if c.SourceKind == storage.SourceShare {
		if err := al.checkShareCredential(req, clientID, c.CredentialID); err != nil {
			return nil, err
		}
	}
	switch {
	case in.Prefix != nil:
		c.Prefix = *in.Prefix
	case old != nil:
		c.Prefix = old.Prefix // a renamed device must not move its copy's target
	default:
		c.Prefix = al.defaultCopyPrefix(req, c)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// checkShareCredential checks that id is an smb credential of the device that names a share, which the user can see.
func (al *APIListener) checkShareCredential(req *http.Request, clientID string, id int64) error {
	if id <= 0 {
		return storageInvalid("credential_id", "a saved shared drive (an smb credential of the device) is required")
	}
	if al.credentials == nil {
		return storageInvalid("credential_id", "this server keeps no saved shared drives")
	}
	user, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		return err
	}
	c, err := al.credentials.Get(req.Context(), clientID, id, user)
	if err != nil {
		if errors.Is(err, credentials.ErrNotFound) {
			return storageInvalid("credential_id", "no such saved credential of this device")
		}
		return err
	}
	if c.Type != credentials.TypeSMB || c.Settings.Share == "" {
		return storageInvalid("credential_id", "not a saved shared drive: an smb credential that names a share is required")
	}
	return nil
}

// defaultCopyPrefix is "<device name>/<last part of the source>/" (the share's name for the root of a share), with
// what a folder name in a bucket can't have left out; while that overlaps another copy or drive of the location
// (cloudstorage.Overlapping), " 2", " 3"… is added to its last part. The store checks again when it writes.
func (al *APIListener) defaultCopyPrefix(req *http.Request, c *cloudstorage.Copy) string {
	device := c.ClientID
	if cl, err := al.clientService.GetByID(req.Context(), c.ClientID); err == nil && cl != nil && cl.GetName() != "" {
		device = cl.GetName()
	}
	src := strings.TrimRight(strings.ReplaceAll(c.SourcePath, `\`, "/"), "/")
	last := path.Base(src)
	if last == "." || last == "/" || last == "" || strings.HasSuffix(last, ":") {
		last = ""
	}
	if last == "" && c.SourceKind == storage.SourceShare && al.credentials != nil {
		if user, err := al.getUserModelForAuth(req.Context()); err == nil {
			if cr, err := al.credentials.Get(req.Context(), c.ClientID, c.CredentialID, user); err == nil {
				last = cr.Settings.Share
			}
		}
	}
	parts := []string{}
	for _, p := range []string{device, last} {
		p = strings.Map(func(r rune) rune {
			if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
				return '-'
			}
			return r
		}, strings.TrimSpace(p))
		if p != "" && p != "." && p != ".." {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	base := strings.Join(parts, "/")
	if c.LocationID == cloudstorage.SharedID {
		base = "devices/" + base // each device into its own folder of shared storage
	}
	others := al.locationPlacements(req.Context(), c.LocationID)
	p := cloudstorage.PlacementOfCopy(c)
	for n := 1; n <= maxDefaultPrefixTries; n++ {
		p.Prefix = base + "/"
		if n > 1 {
			p.Prefix = fmt.Sprintf("%s %d/", base, n)
		}
		if len(cloudstorage.Overlapping(p, others)) == 0 {
			return p.Prefix
		}
	}
	return base + "/" // the store refuses it: 409 prefix_overlap
}

// maxDefaultPrefixTries is how many default folders of a copy are tried ("x/", "x 2/" … "x 100/").
const maxDefaultPrefixTries = 100

// locationPlacements are the copies and drives of a location (none when they can't be read: the store checks again).
func (al *APIListener) locationPlacements(ctx context.Context, locationID string) []cloudstorage.Placement {
	var out []cloudstorage.Placement
	if copies, err := al.storage.store.ListCopies(ctx, ""); err == nil {
		for i := range copies {
			if copies[i].LocationID == locationID {
				out = append(out, cloudstorage.PlacementOfCopy(&copies[i]))
			}
		}
	}
	if drives, err := al.storage.store.ListDrives(ctx, ""); err == nil {
		for i := range drives {
			if drives[i].LocationID == locationID {
				out = append(out, cloudstorage.PlacementOfDrive(&drives[i]))
			}
		}
	}
	if al.storage.backups != nil {
		if backups, err := al.storage.backups.ListBackups(ctx, ""); err == nil {
			for i := range backups {
				if backups[i].LocationID == locationID {
					out = append(out, cloudstorage.PlacementOfBackup(&backups[i]))
				}
			}
		}
	}
	return out
}

func (al *APIListener) copyOf(req *http.Request) (*cloudstorage.Copy, error) {
	vars := mux.Vars(req)
	c, err := al.storage.store.GetCopy(req.Context(), vars["client_id"], vars[paramCopyID])
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, errCopyNotFound
	}
	return c, nil
}

func (al *APIListener) handleListCopies(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	clientID := mux.Vars(req)["client_id"]
	list, err := al.storage.store.ListCopies(ctx, clientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	v, err := al.newStorageViews(ctx, clientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out := make([]copyView, 0, len(list))
	for _, c := range list {
		out = append(out, v.copy(c))
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

func (al *APIListener) writeCopy(w http.ResponseWriter, req *http.Request, status int, c cloudstorage.Copy) {
	v, err := al.newStorageViews(req.Context(), c.ClientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, status, api.NewSuccessPayload(v.copy(c)))
}

func (al *APIListener) handleGetCopy(w http.ResponseWriter, req *http.Request) {
	c, err := al.copyOf(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeCopy(w, req, http.StatusOK, *c)
}

func (al *APIListener) handlePostCopy(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	c, err := al.copyFromInput(req, mux.Vars(req)["client_id"], nil)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.checkSharedItem(ctx, c.LocationID, cloudstorage.PlacementOfCopy(c)); err != nil {
		al.writeStorageError(ctx, w, err)
		return
	}
	now := time.Now().UTC()
	c.CreatedAt, c.UpdatedAt, c.CreatedBy, c.UpdatedBy = now, now, user.Username, user.Username
	if err := al.storage.store.InsertCopy(ctx, c); err != nil {
		al.writeStorageError(ctx, w, err)
		return
	}
	al.auditStorage(req, auditlog.ApplicationClientStorageCopy, auditlog.ActionCreate, c.ID, c.ClientID, storageAuditValues{New: c})
	al.storageChanged(ctx, c.ClientID)
	al.writeCopy(w, req, http.StatusCreated, *c)
}

func (al *APIListener) handlePutCopy(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	old, err := al.copyOf(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.managedStorage(old.ProfileMark); err != nil {
		al.jsonError(w, err)
		return
	}
	c, err := al.copyFromInput(req, old.ClientID, old)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	c.ID, c.CreatedAt, c.CreatedBy, c.ProfileMark = old.ID, old.CreatedAt, old.CreatedBy, old.ProfileMark
	c.RunRequestedAt, c.ContinueRequestedAt = old.RunRequestedAt, old.ContinueRequestedAt
	c.UpdatedAt, c.UpdatedBy = time.Now().UTC(), user.Username
	if err := al.checkSharedItem(ctx, c.LocationID, cloudstorage.PlacementOfCopy(c)); err != nil {
		al.writeStorageError(ctx, w, err)
		return
	}
	found, err := al.storage.store.UpdateCopy(ctx, c)
	if err != nil {
		al.writeStorageError(ctx, w, err)
		return
	}
	if !found {
		al.jsonError(w, errCopyNotFound)
		return
	}
	al.auditStorage(req, auditlog.ApplicationClientStorageCopy, auditlog.ActionUpdate, c.ID, c.ClientID,
		storageAuditValues{Old: old, New: c})
	al.storageChanged(ctx, c.ClientID)
	al.writeCopy(w, req, http.StatusOK, *c)
}

func (al *APIListener) handleDeleteCopy(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	old, err := al.copyOf(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.managedStorage(old.ProfileMark); err != nil {
		al.jsonError(w, err)
		return
	}
	found, err := al.storage.store.DeleteCopy(ctx, old.ClientID, old.ID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if !found {
		al.jsonError(w, errCopyNotFound)
		return
	}
	al.auditStorage(req, auditlog.ApplicationClientStorageCopy, auditlog.ActionDelete, old.ID, old.ClientID,
		storageAuditValues{Old: old})
	al.storageChanged(ctx, old.ClientID)
	w.WriteHeader(http.StatusNoContent)
}

// handleCopyAction runs a copy now, pauses or resumes it, or lets a held run go on (continue).
func (al *APIListener) handleCopyAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		user, err := al.getUserModelForAuth(ctx)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		auditAction := auditlog.ActionUpdate
		var c *cloudstorage.Copy
		// again when someone, or its device profile, changed the copy meanwhile: that change stays
		for try, done := 0, false; !done; try++ {
			if c, err = al.copyOf(req); err != nil {
				al.jsonError(w, err)
				return
			}
			if try == 5 {
				al.jsonError(w, errors2.APIError{Message: "the copy was changed meanwhile: try again", HTTPStatus: http.StatusConflict})
				return
			}
			now, was := time.Now().UTC(), c.UpdatedAt
			switch action {
			case copyRun:
				c.RunRequestedAt, auditAction = &now, auditlog.ActionRun
			case copyContinue:
				c.ContinueRequestedAt, auditAction = &now, auditlog.ActionContinue
			case copyPause:
				c.Paused, auditAction = true, auditlog.ActionPause
			case copyResume:
				c.Paused, auditAction = false, auditlog.ActionResume
			}
			c.UpdatedAt, c.UpdatedBy = now, user.Username
			if done, err = al.storage.store.UpdateCopyFrom(ctx, c, was); err != nil {
				al.writeStorageError(ctx, w, err)
				return
			}
		}
		al.auditStorage(req, auditlog.ApplicationClientStorageCopy, auditAction, c.ID, c.ClientID, nil)
		tid := requestTenant(ctx)
		al.storage.service.ChangedNow(tid, c.ClientID)
		al.writeCopy(w, req, http.StatusOK, *c)
	}
}

// ---- drives

// driveInput is a cloud drive as the API takes it. Left out: mount, on Windows the first free drive letter from Z:
// down (required elsewhere); cache_max_mb 10240, cache_min_free_mb 1024, cache_age_h 168, save_after_s 5, fresh_s
// 60; all_users true.
type driveInput struct {
	LocationID     string `json:"location_id"`
	Prefix         string `json:"prefix"`
	Mount          string `json:"mount"`
	ReadOnly       bool   `json:"read_only"`
	CacheMaxMB     int    `json:"cache_max_mb"`
	CacheMinFreeMB *int   `json:"cache_min_free_mb"` // 0 is kept: no minimum
	CacheAgeH      int    `json:"cache_age_h"`
	SaveAfterS     int    `json:"save_after_s"`
	FreshS         int    `json:"fresh_s"`
	AllUsers       *bool  `json:"all_users"`
}

func (al *APIListener) driveFromInput(req *http.Request, clientID string, old *cloudstorage.Drive) (*cloudstorage.Drive, error) {
	var in driveInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		return nil, err
	}
	d := &cloudstorage.Drive{ClientID: clientID, LocationID: in.LocationID, Prefix: in.Prefix, Mount: strings.TrimSpace(in.Mount),
		ReadOnly: in.ReadOnly, CacheMaxMB: in.CacheMaxMB, CacheMinFreeMB: cloudstorage.DefaultCacheMinFreeMB, CacheAgeH: in.CacheAgeH,
		SaveAfterS: in.SaveAfterS, FreshS: in.FreshS, AllUsers: in.AllUsers == nil || *in.AllUsers}
	d.SetDefaults()
	if in.CacheMinFreeMB != nil {
		d.CacheMinFreeMB = *in.CacheMinFreeMB
	}
	if d.Mount == "" {
		m, err := al.freeDriveLetter(req.Context(), clientID, old)
		if err != nil {
			return nil, err
		}
		d.Mount = m
	}
	if err := d.Validate(); err != nil {
		return nil, err
	}
	return d, nil
}

// freeDriveLetter is the first drive letter from Z: down that no other cloud drive of a Windows device has; other
// devices must be given a folder.
func (al *APIListener) freeDriveLetter(ctx context.Context, clientID string, old *cloudstorage.Drive) (string, error) {
	if old != nil && cloudstorage.IsDriveLetter(old.Mount) {
		return old.Mount, nil
	}
	c, err := al.clientService.GetByID(ctx, clientID)
	if err != nil {
		return "", err
	}
	if c == nil || !strings.EqualFold(c.GetOSKernel(), "windows") {
		return "", storageInvalid("mount", "an empty folder (such as /mnt/archive) is required")
	}
	list, err := al.storage.store.ListDrives(ctx, clientID)
	if err != nil {
		return "", err
	}
	taken := map[string]bool{}
	for _, d := range list {
		taken[strings.ToUpper(d.Mount)] = true
	}
	for l := 'Z'; l >= 'D'; l-- {
		if m := string(l) + ":"; !taken[m] {
			return m, nil
		}
	}
	return "", storageInvalid("mount", "no free drive letter: give one, or a folder")
}

func (al *APIListener) driveOf(req *http.Request) (*cloudstorage.Drive, error) {
	vars := mux.Vars(req)
	d, err := al.storage.store.GetDrive(req.Context(), vars["client_id"], vars[paramDriveID])
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errDriveNotFound
	}
	return d, nil
}

func (al *APIListener) writeDrive(w http.ResponseWriter, req *http.Request, status int, d cloudstorage.Drive) {
	v, err := al.newStorageViews(req.Context(), d.ClientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, status, api.NewSuccessPayload(v.drive(d)))
}

func (al *APIListener) handleListCloudDrives(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	clientID := mux.Vars(req)["client_id"]
	list, err := al.storage.store.ListDrives(ctx, clientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	v, err := al.newStorageViews(ctx, clientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out := make([]driveView, 0, len(list))
	for _, d := range list {
		out = append(out, v.drive(d))
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

func (al *APIListener) handleGetCloudDrive(w http.ResponseWriter, req *http.Request) {
	d, err := al.driveOf(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeDrive(w, req, http.StatusOK, *d)
}

func (al *APIListener) handlePostCloudDrive(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	d, err := al.driveFromInput(req, mux.Vars(req)["client_id"], nil)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.checkSharedItem(ctx, d.LocationID, cloudstorage.PlacementOfDrive(d)); err != nil {
		al.writeStorageError(ctx, w, err)
		return
	}
	now := time.Now().UTC()
	d.CreatedAt, d.UpdatedAt, d.CreatedBy, d.UpdatedBy = now, now, user.Username, user.Username
	if err := al.storage.store.InsertDrive(ctx, d); err != nil {
		al.writeStorageError(ctx, w, err)
		return
	}
	al.auditStorage(req, auditlog.ApplicationClientStorageDrive, auditlog.ActionCreate, d.ID, d.ClientID, storageAuditValues{New: d})
	al.storageChanged(ctx, d.ClientID)
	al.writeDrive(w, req, http.StatusCreated, *d)
}

func (al *APIListener) handlePutCloudDrive(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	old, err := al.driveOf(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.managedStorage(old.ProfileMark); err != nil {
		al.jsonError(w, err)
		return
	}
	d, err := al.driveFromInput(req, old.ClientID, old)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	d.ID, d.CreatedAt, d.CreatedBy, d.ProfileMark = old.ID, old.CreatedAt, old.CreatedBy, old.ProfileMark
	d.UpdatedAt, d.UpdatedBy = time.Now().UTC(), user.Username
	if err := al.checkSharedItem(ctx, d.LocationID, cloudstorage.PlacementOfDrive(d)); err != nil {
		al.writeStorageError(ctx, w, err)
		return
	}
	found, err := al.storage.store.UpdateDrive(ctx, d)
	if err != nil {
		al.writeStorageError(ctx, w, err)
		return
	}
	if !found {
		al.jsonError(w, errDriveNotFound)
		return
	}
	al.auditStorage(req, auditlog.ApplicationClientStorageDrive, auditlog.ActionUpdate, d.ID, d.ClientID,
		storageAuditValues{Old: old, New: d})
	al.storageChanged(ctx, d.ClientID)
	al.writeDrive(w, req, http.StatusOK, *d)
}

func (al *APIListener) handleDeleteCloudDrive(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	old, err := al.driveOf(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.managedStorage(old.ProfileMark); err != nil {
		al.jsonError(w, err)
		return
	}
	found, err := al.storage.store.DeleteDrive(ctx, old.ClientID, old.ID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if !found {
		al.jsonError(w, errDriveNotFound)
		return
	}
	al.auditStorage(req, auditlog.ApplicationClientStorageDrive, auditlog.ActionDelete, old.ID, old.ClientID,
		storageAuditValues{Old: old})
	al.storageChanged(ctx, old.ClientID)
	w.WriteHeader(http.StatusNoContent)
}

// storageChanged sends the device its settings soon (debounced, in the background).
func (al *APIListener) storageChanged(ctx context.Context, clientID string) {
	al.storage.service.Changed(requestTenant(ctx), clientID)
}

// requestTenant is the tenant of a request; the default one without.
func requestTenant(ctx context.Context) tenant.ID {
	tid, err := tenant.FromContext(ctx)
	if err != nil || tid == "" {
		return tenant.Default
	}
	return tid
}

// backupPage is the website's page of backup id, linked from alerts ("" without a website base).
func backupPage(base, id string) string {
	if base == "" {
		return ""
	}
	return strings.TrimSuffix(base, "/") + "/backups/view?id=" + url.QueryEscape(id)
}
