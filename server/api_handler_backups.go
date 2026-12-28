package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/jobs/schedule"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/library"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/random"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// Backups (/backups): the JSON shapes are in server/cloudstorage/API.md.

const paramBackupID = "backup_id"

// Backup actions (POST /backups/{backup_id}/{action}).
const (
	backupRun    = "run"
	backupPause  = "pause"
	backupResume = "resume"
	backupAccept = "accept"
)

// Audit applications of backups.
const (
	auditApplicationBackup    = auditlog.ApplicationStorageBackup
	auditApplicationBackupSet = auditlog.ApplicationStorageBackupSet
	auditActionAccept         = "accept"
)

var (
	errBackupNotFound  = errors2.APIError{Message: "backup not found", HTTPStatus: http.StatusNotFound}
	errBackupClientOld = errors2.APIError{Message: "the device's Procy client is too old for backups: update it to 0.50.0 or later",
		HTTPStatus: http.StatusConflict, ErrCode: "client_too_old"}
	errBackupClientMove = errors2.APIError{Message: "client_id: a backup's device can't change", HTTPStatus: http.StatusBadRequest,
		ErrCode: cloudstorage.ErrCodeInvalid}
)

func (al *APIListener) addBackupRoutes(secureAPI *mux.Router) {
	if al.storage == nil || al.storage.backups == nil {
		return
	}
	admin := al.wrapAdminAccessMiddleware
	one := "/backups/{" + paramBackupID + "}"
	secureAPI.HandleFunc("/backups", al.handleListBackups).Methods(http.MethodGet)
	secureAPI.Handle("/backups", admin(http.HandlerFunc(al.handlePostBackup))).Methods(http.MethodPost)
	secureAPI.HandleFunc(one, al.handleGetBackup).Methods(http.MethodGet)
	secureAPI.Handle(one, admin(http.HandlerFunc(al.handlePutBackup))).Methods(http.MethodPut)
	secureAPI.Handle(one, admin(http.HandlerFunc(al.handleDeleteBackup))).Methods(http.MethodDelete)
	secureAPI.HandleFunc(one+"/runs", al.handleListBackupRuns).Methods(http.MethodGet)
	secureAPI.HandleFunc(one+"/sets", al.handleListBackupSets).Methods(http.MethodGet)
	for _, action := range []string{backupRun, backupPause, backupResume, backupAccept} {
		secureAPI.Handle(one+"/"+action, admin(al.handleBackupAction(action))).Methods(http.MethodPost)
	}
}

// backupInput is a backup as the API takes it: left out of a PUT, a field keeps its value.
type backupInput struct {
	Name        *string   `json:"name"`
	ClientID    *string   `json:"client_id"`
	LocationID  *string   `json:"location_id"`
	Prefix      *string   `json:"prefix"`
	SourcePath  *string   `json:"source_path"`
	Pattern     *string   `json:"pattern"`
	SettleS     *int      `json:"settle_s"`
	RateKbps    *int      `json:"rate_kbps"`
	Skip        *[]string `json:"skip"`
	KeepWeekly  *int      `json:"keep_weekly"`
	KeepLatest  *int      `json:"keep_latest"`
	AlertAfterH *int      `json:"alert_after_h"`
	Paused      *bool     `json:"paused"`
}

func setIf[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// backupKept is what of a backup is still in the bucket.
type backupKept struct {
	Sets  int   `json:"sets"`
	Bytes int64 `json:"bytes"`
}

// backupView is a backup as the API answers it.
type backupView struct {
	cloudstorage.Backup
	ClientName   string                   `json:"client_name"`
	LocationName string                   `json:"location_name"`
	State        string                   `json:"state"`
	Message      string                   `json:"message"`
	Supported    bool                     `json:"supported"`
	Connected    bool                     `json:"connected"`
	LastRun      *cloudstorage.BackupRun  `json:"last_run"`
	LastSet      *cloudstorage.BackupSet  `json:"last_set"`
	Kept         backupKept               `json:"kept"`
	Schedules    []library.Reference      `json:"schedules"`
	Status       *cloudstorage.ItemStatus `json:"status"`
	ProfileName  string                   `json:"profile_name,omitempty"`
}

// States of a backup in the API.
const (
	backupStateUnsupported = "unsupported"
	backupStatePaused      = "paused"
	backupStateRunning     = "running"
	backupStateWaiting     = "waiting_device"
	backupStateSmaller     = "smaller"
	backupStateError       = "error"
	backupStateLate        = "late"
	backupStateNeverRan    = "never_ran"
	backupStateOK          = "ok"
)

// backupState is the first state of b that applies (API.md), and since when it is late.
func backupState(b *cloudstorage.Backup, dev cloudstorage.Device, last *cloudstorage.BackupRun, sets []cloudstorage.BackupSet,
	now time.Time,
) (state, msg string, lateSince *time.Time) {
	var newest *cloudstorage.BackupSet
	var lastDone *time.Time
	for i := range sets {
		s := &sets[i]
		if s.State == cloudstorage.SetDeleted {
			continue
		}
		if newest == nil {
			newest = s
		}
		if lastDone == nil || s.CompletedAt.After(*lastDone) {
			at := s.CompletedAt
			lastDone = &at
		}
	}
	lateSince = cloudstorage.LateSince(b, lastDone, now)
	switch {
	case dev.StorageVersion < storage.VersionBackup:
		return backupStateUnsupported, "Update the Procy client to 0.50.0", lateSince
	case b.Paused:
		return backupStatePaused, "", nil
	case last != nil && cloudstorage.RunOpen(last.State) && dev.Connected:
		return backupStateRunning, last.Message, lateSince
	case last != nil && cloudstorage.RunOpen(last.State):
		return backupStateWaiting, "", lateSince
	case newest != nil && newest.State == cloudstorage.SetSmaller && !newest.Accepted:
		return backupStateSmaller, "", lateSince
	case last != nil && last.State == cloudstorage.RunFailed:
		return backupStateError, last.Message, lateSince
	case lateSince != nil:
		return backupStateLate, "", lateSince
	case last == nil:
		return backupStateNeverRan, "", nil
	}
	return backupStateOK, "", nil
}

func (al *APIListener) backupView(ctx context.Context, v *storageViews, b cloudstorage.Backup) (backupView, error) {
	store := al.storage.backups
	dev := v.device(b.ClientID)
	out := backupView{Backup: b, ClientName: dev.Name, LocationName: v.locationName(b.LocationID),
		Supported: dev.StorageVersion >= storage.VersionBackup, Connected: dev.Connected, ProfileName: v.profiles[b.ProfileID],
		Schedules: []library.Reference{}}
	if out.Skip == nil {
		out.Skip = []string{}
	}
	runs, err := store.ListRuns(ctx, b.ID, 1)
	if err != nil {
		return out, err
	}
	if len(runs) > 0 {
		out.LastRun = &runs[0]
	}
	sets, err := store.ListSets(ctx, b.ID)
	if err != nil {
		return out, err
	}
	for i := range sets {
		s := sets[i]
		if s.State == cloudstorage.SetDeleted {
			continue
		}
		out.Kept.Sets++
		out.Kept.Bytes += s.Bytes
		if out.LastSet == nil && (s.State == cloudstorage.SetComplete || s.State == cloudstorage.SetSmaller) {
			out.LastSet = &s
		}
	}
	out.State, out.Message, out.LateSince = backupState(&b, dev, out.LastRun, sets, time.Now())
	if st := v.status(b.ClientID, cloudstorage.KindCopy, b.ID); st != nil {
		is := cloudstorage.StatusView(cloudstorage.KindCopy, st, dev)
		out.Status = &is
	}
	if al.scheduleManager != nil {
		if refs, err := al.scheduleManager.SchedulesUsingBackup(ctx, b.ID, b.ProfileItemID); err == nil {
			out.Schedules = refs
		}
	}
	return out, nil
}

// visibleBackup reads the backup of the request: 404 also when the user can't see its device.
func (al *APIListener) visibleBackup(req *http.Request) (*cloudstorage.Backup, error) {
	ctx := req.Context()
	b, err := al.storage.backups.GetBackup(ctx, mux.Vars(req)[paramBackupID])
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, errBackupNotFound
	}
	if err := al.checkVisibleClient(req, b.ClientID); err != nil {
		return nil, errBackupNotFound
	}
	return b, nil
}

// checkVisibleClient refuses a device the user can't see (400, as an unknown one).
func (al *APIListener) checkVisibleClient(req *http.Request, clientID string) error {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		return err
	}
	if user.IsAdmin() {
		return nil
	}
	check, err := al.accessCheck(ctx, user)
	if err != nil {
		return err
	}
	if !check(clientID) {
		return storageInvalid("client_id", "no such device")
	}
	return nil
}

func (al *APIListener) writeBackup(w http.ResponseWriter, req *http.Request, status int, b cloudstorage.Backup) {
	ctx := req.Context()
	v, err := al.newStorageViews(ctx, b.ClientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out, err := al.backupView(ctx, v, b)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, status, api.NewSuccessPayload(out))
}

func (al *APIListener) handleListBackups(w http.ResponseWriter, req *http.Request) {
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
	list, err := al.storage.backups.ListBackups(ctx, req.URL.Query().Get("client_id"))
	if err != nil {
		al.jsonError(w, err)
		return
	}
	v, err := al.newStorageViews(ctx, "")
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out := make([]backupView, 0, len(list))
	for _, b := range list {
		if !user.IsAdmin() && !check(b.ClientID) {
			continue
		}
		bv, err := al.backupView(ctx, v, b)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		out = append(out, bv)
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

func (al *APIListener) handleGetBackup(w http.ResponseWriter, req *http.Request) {
	b, err := al.visibleBackup(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeBackup(w, req, http.StatusOK, *b)
}

// backupFromInput reads the request's backup over old (nil for a POST).
func (al *APIListener) backupFromInput(req *http.Request, old *cloudstorage.Backup) (*cloudstorage.Backup, error) {
	var in backupInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		return nil, err
	}
	b := &cloudstorage.Backup{KeepWeekly: cloudstorage.DefaultKeepWeekly, KeepLatest: cloudstorage.DefaultKeepLatest,
		AlertAfterH: cloudstorage.DefaultAlertAfterH}
	if old != nil {
		*b = *old
		b.Skip = append([]string{}, old.Skip...)
		if in.ClientID != nil && *in.ClientID != old.ClientID {
			return nil, errBackupClientMove
		}
	}
	setIf(&b.Name, in.Name)
	setIf(&b.ClientID, in.ClientID)
	setIf(&b.LocationID, in.LocationID)
	setIf(&b.SourcePath, in.SourcePath)
	setIf(&b.Pattern, in.Pattern)
	setIf(&b.SettleS, in.SettleS)
	setIf(&b.RateKbps, in.RateKbps)
	setIf(&b.Skip, in.Skip)
	setIf(&b.KeepWeekly, in.KeepWeekly)
	setIf(&b.KeepLatest, in.KeepLatest)
	setIf(&b.AlertAfterH, in.AlertAfterH)
	setIf(&b.Paused, in.Paused)
	b.SetDefaults()
	if old == nil {
		if b.ClientID == "" {
			return nil, storageInvalid("client_id", "required")
		}
		if err := al.checkVisibleClient(req, b.ClientID); err != nil {
			return nil, err
		}
	}
	switch {
	case in.Prefix != nil:
		b.Prefix = *in.Prefix
	case old == nil:
		b.Name = strings.TrimSpace(b.Name)
		b.Prefix = al.defaultBackupPrefix(req, b)
	}
	if err := b.Validate(); err != nil {
		return nil, err
	}
	return b, nil
}

// defaultBackupPrefix is "<device name>/<name>/", with " 2", " 3"… added to the name while that overlaps another item
// of the location. The store checks again when it writes.
func (al *APIListener) defaultBackupPrefix(req *http.Request, b *cloudstorage.Backup) string {
	device := b.ClientID
	if cl, err := al.clientService.GetByID(req.Context(), b.ClientID); err == nil && cl != nil && cl.GetName() != "" {
		device = cl.GetName()
	}
	clean := func(p string) string {
		p = strings.Map(func(r rune) rune {
			if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
				return '-'
			}
			return r
		}, strings.TrimSpace(p))
		if p == "." || p == ".." {
			return ""
		}
		return p
	}
	parts := []string{}
	for _, p := range []string{clean(device), clean(b.Name)} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	base := strings.Join(parts, "/")
	others := al.locationPlacements(req.Context(), b.LocationID)
	p := cloudstorage.PlacementOfBackup(b)
	for n := 1; n <= maxDefaultPrefixTries; n++ {
		p.Prefix = base + "/"
		if n > 1 {
			p.Prefix = fmt.Sprintf("%s %d/", base, n)
		}
		if len(cloudstorage.Overlapping(p, others)) == 0 {
			return p.Prefix
		}
	}
	return base + "/"
}

// writeBackupError answers an error of writing a backup.
func (al *APIListener) writeBackupError(ctx context.Context, w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, cloudstorage.ErrNoLocation):
		al.jsonError(w, storageInvalid("location_id", "no such storage location"))
	case errors.Is(err, cloudstorage.ErrNoDevice):
		al.jsonError(w, storageInvalid("client_id", "no such device"))
	default:
		al.writeStorageError(ctx, w, err)
	}
}

func (al *APIListener) handlePostBackup(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	b, err := al.backupFromInput(req, nil)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	now := time.Now().UTC()
	b.CreatedAt, b.UpdatedAt, b.CreatedBy, b.UpdatedBy = now, now, user.Username, user.Username
	if err := al.storage.backups.InsertBackup(ctx, b); err != nil {
		al.writeBackupError(ctx, w, err)
		return
	}
	al.auditStorage(req, auditApplicationBackup, auditlog.ActionCreate, b.ID, b.ClientID, storageAuditValues{New: b})
	al.storageChanged(ctx, b.ClientID)
	al.writeBackup(w, req, http.StatusCreated, *b)
}

func (al *APIListener) handlePutBackup(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	old, err := al.visibleBackup(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.managedStorage(old.ProfileMark); err != nil {
		al.jsonError(w, err)
		return
	}
	b, err := al.backupFromInput(req, old)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	b.UpdatedAt, b.UpdatedBy = time.Now().UTC(), user.Username
	found, err := al.storage.backups.UpdateBackupFrom(ctx, b, old.UpdatedAt)
	if err != nil {
		al.writeBackupError(ctx, w, err)
		return
	}
	if !found {
		al.jsonError(w, errors2.APIError{Message: "the backup was changed meanwhile: try again", HTTPStatus: http.StatusConflict})
		return
	}
	al.auditStorage(req, auditApplicationBackup, auditlog.ActionUpdate, b.ID, b.ClientID, storageAuditValues{Old: old, New: b})
	al.storageChanged(ctx, b.ClientID)
	if cur, err := al.storage.backups.GetBackup(ctx, b.ID); err == nil && cur != nil {
		b = cur
	}
	al.writeBackup(w, req, http.StatusOK, *b)
}

// backupSchedulesPayload is the answer of 409 backup_scheduled.
type backupSchedulesPayload struct {
	api.ErrorPayload
	Schedules []library.Reference `json:"schedules"`
}

func (al *APIListener) handleDeleteBackup(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	old, err := al.visibleBackup(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.managedStorage(old.ProfileMark); err != nil {
		al.jsonError(w, err)
		return
	}
	if al.scheduleManager != nil {
		refs, err := al.scheduleManager.SchedulesUsingBackup(ctx, old.ID, "")
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if len(refs) > 0 {
			al.writeJSONResponse(w, http.StatusConflict, backupSchedulesPayload{
				ErrorPayload: api.NewErrAPIPayloadFromMessage("backup_scheduled", "a schedule runs this backup",
					"delete the schedule, or change it to another backup, first"),
				Schedules: refs})
			return
		}
	}
	found, err := al.storage.backups.DeleteBackup(ctx, old.ID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if !found {
		al.jsonError(w, errBackupNotFound)
		return
	}
	al.auditStorage(req, auditApplicationBackup, auditlog.ActionDelete, old.ID, old.ClientID, storageAuditValues{Old: old})
	al.storageChanged(ctx, old.ClientID)
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) handleListBackupRuns(w http.ResponseWriter, req *http.Request) {
	b, err := al.visibleBackup(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	runs, err := al.storage.backups.ListRuns(req.Context(), b.ID, 100)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if runs == nil {
		runs = []cloudstorage.BackupRun{}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(runs))
}

func (al *APIListener) handleListBackupSets(w http.ResponseWriter, req *http.Request) {
	b, err := al.visibleBackup(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	sets, err := al.storage.backups.ListSets(req.Context(), b.ID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(sets))
}

// handleBackupAction runs a backup now, pauses or resumes it, or accepts its smaller sets.
func (al *APIListener) handleBackupAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		user, err := al.getUserModelForAuth(ctx)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		b, err := al.visibleBackup(req)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		store := al.storage.backups
		now := time.Now().UTC()
		var auditAction string
		switch action {
		case backupRun:
			dev, err := storageDevices{al.clientService}.Device(ctx, b.ClientID)
			if err != nil {
				al.jsonError(w, err)
				return
			}
			if dev.StorageVersion < storage.VersionBackup {
				al.jsonError(w, errBackupClientOld)
				return
			}
			r := &cloudstorage.BackupRun{BackupID: b.ID, ClientID: b.ClientID, RequestedAt: now, RequestedBy: user.Username}
			if err := store.RequestRun(ctx, r); err != nil {
				al.jsonError(w, err)
				return
			}
			auditAction = auditlog.ActionRun
		case backupPause, backupResume:
			if _, err := store.SetPaused(ctx, b.ID, action == backupPause, now, user.Username); err != nil {
				al.jsonError(w, err)
				return
			}
			auditAction = auditlog.ActionPause
			if action == backupResume {
				auditAction = auditlog.ActionResume
			}
		case backupAccept:
			ok, err := store.Accept(ctx, b.ID)
			if err != nil {
				al.jsonError(w, err)
				return
			}
			if !ok {
				al.jsonError(w, cloudstorage.ErrNothingToAccept)
				return
			}
			if _, err := store.ApplyRetention(ctx, b.ID, "", cloudstorage.Stamp(now)); err != nil {
				al.jsonError(w, err)
				return
			}
			auditAction = auditActionAccept
			go al.storage.service.DeleteDue(context.WithoutCancel(ctx))
		}
		al.auditStorage(req, auditApplicationBackup, auditAction, b.ID, b.ClientID, nil)
		if action != backupAccept {
			al.storage.service.ChangedNow(requestTenant(ctx), b.ClientID)
		}
		cur, err := store.GetBackup(ctx, b.ID)
		if err != nil || cur == nil {
			al.jsonError(w, errBackupNotFound)
			return
		}
		al.writeBackup(w, req, http.StatusOK, *cur)
	}
}

// ---- what the cloud storage service tells of backups

// backupHooks ends the jobs of scheduled runs, and writes the sets the server deleted to the audit log.
type backupHooks struct{ al *APIListener }

var _ cloudstorage.BackupHooks = backupHooks{}

func (h backupHooks) RunEnded(ctx context.Context, _ *cloudstorage.Backup, r *cloudstorage.BackupRun) error {
	if r.JobJID == "" || h.al.jobProvider == nil {
		return nil
	}
	job, err := h.al.jobProvider.GetByJID(ctx, r.ClientID, r.JobJID)
	if err != nil || job == nil {
		return err // a job that is gone needs nothing
	}
	if job.Status != models.JobStatusRunning {
		return nil // told already
	}
	endBackupJob(job, r)
	return h.al.jobProvider.SaveJob(ctx, job)
}

// endBackupJob makes job say how run r ended.
func endBackupJob(job *models.Job, r *cloudstorage.BackupRun) {
	at := time.Now().UTC()
	if r.FinishedAt != nil {
		at = *r.FinishedAt
	}
	job.FinishedAt = &at
	summary := cloudstorage.RunSummary(r)
	job.Result = &models.JobResult{StdOut: summary, Summary: summary}
	if r.State == cloudstorage.RunFailed {
		job.Status, job.Error = models.JobStatusFailed, r.Message
		return
	}
	job.Status = models.JobStatusSuccessful
}

func (h backupHooks) SetDeleted(ctx context.Context, b *cloudstorage.Backup, s *cloudstorage.BackupSet) {
	if h.al.auditLog == nil {
		return
	}
	e := h.al.auditLog.Entry(auditApplicationBackupSet, auditlog.ActionDelete).WithContext(context.WithoutCancel(ctx)).
		WithID(s.ID).WithClientID(b.ClientID).WithRequest(map[string]any{"backup_id": b.ID, "set": s.Name, "bucket": s.Bucket,
		"prefix": s.Prefix, "objects": s.Files, "bytes": s.Bytes})
	e.Username = "procy"
	e.Save()
}

// ---- schedules of type backup

// skippedRun is how a schedule's job of backup b ends when a run of it still goes at now: successful ("skipped"),
// unless that run was asked for more than alert_after_h hours before (24 when alerts are off): failed then, as the
// backup is stuck.
func skippedRun(ctx context.Context, store cloudstorage.BackupStore, b *cloudstorage.Backup, now time.Time) (string, string) {
	limit := time.Duration(b.AlertAfterH) * time.Hour
	if limit <= 0 {
		limit = 24 * time.Hour
	}
	runs, err := store.ListRuns(ctx, b.ID, 1)
	if err == nil && len(runs) > 0 && cloudstorage.RunOpen(runs[0].State) && now.Sub(runs[0].RequestedAt) > limit {
		return models.JobStatusFailed, fmt.Sprintf("skipped: the run asked for at %s is still going after more than %d hours",
			runs[0].RequestedAt.UTC().Format(time.RFC3339), int(limit.Hours()))
	}
	return models.JobStatusSuccessful, "skipped: a run of the backup is still going"
}

// backupSchedules runs the schedules of type backup (schedule.Backups).
type backupSchedules struct{ al *APIListener }

var _ schedule.Backups = backupSchedules{}

func (bs backupSchedules) store() cloudstorage.BackupStore {
	if bs.al.storage == nil {
		return nil
	}
	return bs.al.storage.backups
}

// backupsOf are the backups schedule s runs.
func (bs backupSchedules) backupsOf(ctx context.Context, s *schedule.Schedule) ([]cloudstorage.Backup, error) {
	store := bs.store()
	if store == nil {
		return nil, errors.New("backups are not available")
	}
	if s.Details.BackupID != "" {
		b, err := store.GetBackup(ctx, s.Details.BackupID)
		if err != nil || b == nil {
			return nil, err
		}
		return []cloudstorage.Backup{*b}, nil
	}
	all, err := store.ListBackups(ctx, "")
	if err != nil {
		return nil, err
	}
	var out []cloudstorage.Backup
	for _, b := range all {
		if b.ProfileItemID != "" && b.ProfileItemID == s.Details.ProfileBackupID {
			out = append(out, b)
		}
	}
	return out, nil
}

func (bs backupSchedules) Check(ctx context.Context, s *schedule.Schedule) error {
	if bs.store() == nil {
		return errors2.APIError{Message: "backups are not available", HTTPStatus: http.StatusBadRequest}
	}
	if s.Details.BackupID != "" {
		b, err := bs.store().GetBackup(ctx, s.Details.BackupID)
		if err != nil {
			return err
		}
		if b == nil {
			return errors2.APIError{Message: "backup_id: no such backup", HTTPStatus: http.StatusBadRequest}
		}
		return nil
	}
	if bs.al.deviceProfiles != nil {
		ok, err := bs.al.deviceProfiles.HasBackupEntry(ctx, s.Details.ProfileBackupID)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
	}
	return errors2.APIError{Message: "profile_backup_id: no such backup of a device profile", HTTPStatus: http.StatusBadRequest}
}

func (bs backupSchedules) Run(ctx context.Context, s *schedule.Schedule) error {
	backups, err := bs.backupsOf(ctx, s)
	if err != nil {
		return err
	}
	if len(backups) == 0 {
		return errors.New("the schedule's backup no longer exists, or no device has it")
	}
	jp := bs.al.jobProvider
	if jp == nil {
		return errors.New("jobs are not available")
	}
	mjid, err := random.UUID4()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	sid := s.ID
	mj := &models.MultiJob{MultiJobSummary: models.MultiJobSummary{JID: mjid, StartedAt: now, CreatedBy: s.CreatedBy, ScheduleID: &sid},
		ClientIDs: []string{}, Command: "backup"}
	for _, b := range backups {
		mj.ClientIDs = append(mj.ClientIDs, b.ClientID)
	}
	if err := jp.SaveMultiJob(ctx, mj); err != nil {
		return err
	}
	for i := range backups {
		bs.start(ctx, s, mjid, &backups[i], now)
	}
	return nil
}

// start makes the job of backup b in multi-job mjid and asks for a run, or says in the job why not.
func (bs backupSchedules) start(ctx context.Context, s *schedule.Schedule, mjid string, b *cloudstorage.Backup, now time.Time) {
	al := bs.al
	jid, err := random.UUID4()
	if err != nil {
		return
	}
	sid := s.ID
	dev, err := storageDevices{al.clientService}.Device(ctx, b.ClientID)
	if err != nil {
		al.Errorf("backup schedule %s: device %s: %v", s.ID, b.ClientID, err)
	}
	job := &models.Job{JID: jid, Status: models.JobStatusRunning, ClientID: b.ClientID, ClientName: dev.Name,
		Command: "backup " + b.Name, StartedAt: now, CreatedBy: s.CreatedBy, MultiJobID: &mjid, ScheduleID: &sid}
	end := func(status, summary string) {
		job.Status, job.FinishedAt = status, &now
		job.Result = &models.JobResult{StdOut: summary, Summary: summary}
		if status == models.JobStatusFailed {
			job.Error = summary
		}
	}
	switch {
	case b.Paused:
		end(models.JobStatusFailed, "the backup is paused")
	case dev.Found && dev.StorageVersion < storage.VersionBackup:
		end(models.JobStatusFailed, "the device's Procy client is too old for backups: update it to 0.50.0 or later")
	}
	// the job first: a run that ends at once finds it
	if err := al.jobProvider.CreateJob(ctx, job); err != nil {
		al.Errorf("backup schedule %s: the job of backup %s: %v", s.ID, b.ID, err)
		return
	}
	if job.Status != models.JobStatusRunning {
		return
	}
	r := &cloudstorage.BackupRun{BackupID: b.ID, ClientID: b.ClientID, RequestedAt: now, RequestedBy: "schedule", ScheduleID: s.ID,
		JobID: mjid, JobJID: jid}
	err = al.storage.backups.RequestRun(ctx, r)
	switch {
	case errors.Is(err, cloudstorage.ErrBackupRunning):
		end(skippedRun(ctx, al.storage.backups, b, now))
	case err != nil:
		end(models.JobStatusFailed, "the run couldn't be asked for: "+err.Error())
	default:
		tid, _ := tenant.FromContext(ctx)
		al.storage.service.ChangedNow(tid, b.ClientID)
		return
	}
	if err := al.jobProvider.SaveJob(ctx, job); err != nil {
		al.Errorf("backup schedule %s: the job of backup %s: %v", s.ID, b.ID, err)
	}
}
