package cloudstorage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// BackupStore keeps backups, their runs, sets, objects and alerts (tenant from ctx). Get* return nil, nil for an
// unknown id. The conditions of each change are checked in the same transaction as the change, with the backup's
// row locked, so that two processes never both act on one run, set or alert.
type BackupStore interface {
	// ListBackups lists the backups of clientID; all with "".
	ListBackups(ctx context.Context, clientID string) ([]Backup, error)
	GetBackup(ctx context.Context, id string) (*Backup, error)
	// InsertBackup validates b, gives it an ID when it has none and stores it: ErrNoDevice, ErrNoLocation,
	// ErrBackupNeedsAddOnly, ErrProfileHas, a *PrefixOverlapError.
	InsertBackup(ctx context.Context, b *Backup) error
	// UpdateBackup stores b's settings (not its client, runs or alert state) over the backup of its ID; as Insert. A
	// change of its location, folder, source folder or pattern ends its open run (RunFailed).
	UpdateBackup(ctx context.Context, b *Backup) (bool, error)
	// UpdateBackupFrom is UpdateBackup of a backup whose UpdatedAt is still was.
	UpdateBackupFrom(ctx context.Context, b *Backup, was time.Time) (bool, error)
	// SetPaused pauses or resumes a backup; resuming sets ResumedAt (at) and closes a late incident, pausing ends its
	// open run (RunFailed; its job is closed through EndedJobs).
	SetPaused(ctx context.Context, id string, paused bool, at time.Time, by string) (*Backup, error)
	// DeleteBackup deletes a backup with its runs, sets, objects, alerts and status (not anything in the bucket).
	DeleteBackup(ctx context.Context, id string) (bool, error)

	// RequestRun records r (BackupID, RequestedAt, RequestedBy, ScheduleID, JobID, JobJID) as a new run in state
	// RunRequested and sets the backup's RunRequestedAt: ErrBackupRunning while another run is open, ErrBackupPaused
	// when it is paused.
	RequestRun(ctx context.Context, r *BackupRun) error
	GetRun(ctx context.Context, id string) (*BackupRun, error)
	// ListRuns lists the runs of a backup, newest first, at most limit.
	ListRuns(ctx context.Context, backupID string, limit int) ([]BackupRun, error)
	// OpenRuns lists the runs of the tenant that are still going (RunOpen).
	OpenRuns(ctx context.Context) ([]BackupRun, error)
	// UpdateRun stores r's state, set, counts, times and message over the run of its ID if its state is one of from
	// and, when claim isn't nil, it is claimed until claim (ClaimRun). False when not.
	UpdateRun(ctx context.Context, r *BackupRun, from []string, claim *time.Time) (bool, error)
	// ClaimRun makes an open run RunVerifying, claimed until until, if it is in one of from and not claimed by another
	// process (a claim that ended at now or before is none).
	ClaimRun(ctx context.Context, id string, from []string, until, now time.Time) (bool, error)
	// PostponeRun keeps a run claimed until claim in RunVerifying with msg, to be checked again from retry (a check
	// that failed for a passing reason). False when the claim isn't held any more.
	PostponeRun(ctx context.Context, id string, claim time.Time, msg string, retry time.Time) (bool, error)
	// EndedJobs lists the ended runs whose schedule's job wasn't told yet; JobDone marks one told.
	EndedJobs(ctx context.Context) ([]BackupRun, error)
	JobDone(ctx context.Context, runID string) error

	// RecordSet records s, with its objects, as a set of its backup and makes its run (claimed until claim)
	// RunSucceeded, in one transaction. It sets s.State (SetSmaller when s is smaller than usual, IsSmaller) and
	// queues the alerts (smaller; again after a late incident). dup: the backup has the set (same place and name)
	// already; nothing new was recorded. ok false: the run isn't claimed until claim any more; nothing was done.
	RecordSet(ctx context.Context, runID string, claim time.Time, s *BackupSet, objects []BackupObject) (ok, dup bool, err error)
	// ListSets lists the sets of a backup, newest first.
	ListSets(ctx context.Context, backupID string) ([]BackupSet, error)
	// SetObjects lists what was recorded of a set; SetObjectsPage the first limit of them (by name, generation).
	SetObjects(ctx context.Context, setID string) ([]BackupObject, error)
	SetObjectsPage(ctx context.Context, setID string, limit int) ([]BackupObject, error)
	// ApplyRetention decides what of the backup's sets in its current location and folder is kept (Retain, with its
	// settings as they are in the same transaction; set pin, the one just recorded, is kept) and marks the rest
	// SetDeleting, due at now. It returns what it decided.
	ApplyRetention(ctx context.Context, backupID, pin string, now time.Time) (Retention, error)
	// Accept accepts the backup's smaller sets; false when it has none.
	Accept(ctx context.Context, backupID string) (bool, error)
	// SetsToDelete lists the deleting sets of the tenant that are due at now and not claimed.
	SetsToDelete(ctx context.Context, now time.Time) ([]BackupSet, error)
	// ClaimSetDeletion claims a deleting set until until. It decides again first (ApplyRetention's rule with the
	// backup's settings and sets now): a set that would be kept now, or whose place isn't the backup's any more, is
	// made complete again (nil), unless files of it were deleted already (Partial): its deletion is finished then.
	// Nil when another process holds it, or it isn't deleting.
	ClaimSetDeletion(ctx context.Context, setID string, until, now time.Time) (*BackupSet, error)
	// SharedObjects lists the objects of a set that another set complete or smaller (of any backup, in the same
	// bucket) has recorded too: they aren't deleted with it. Sets being deleted don't count: what they share goes.
	SharedObjects(ctx context.Context, setID string) ([]BackupObject, error)
	// ObjectDeleted forgets an object of a set (deleted, or not the recorded generation any more).
	ObjectDeleted(ctx context.Context, setID string, o BackupObject) error
	// ObjectGone forgets an object deleted from the bucket in its set and in the other sets being deleted in the same
	// bucket that have it (they are partial then: never complete again).
	ObjectGone(ctx context.Context, setID string, o BackupObject) error
	// EndSetDeletion ends the deletion of a set claimed until claim: SetDeleted when no object is left, else it is due
	// again at retry with msg. False when the claim isn't held any more.
	EndSetDeletion(ctx context.Context, setID string, claim time.Time, msg string, retry, now time.Time) (deleted bool, err error)

	// MarkLate opens a late incident (LateSince) of a backup that has none and isn't paused, and queues its alert;
	// false when it had one.
	MarkLate(ctx context.Context, backupID string, since, now time.Time) (bool, error)
	// PendingAlerts lists the alerts not sent yet and not claimed at now, oldest first.
	PendingAlerts(ctx context.Context, now time.Time) ([]BackupAlert, error)
	// ClaimAlert claims an alert not sent until until, if no other process holds it at now; false when not.
	ClaimAlert(ctx context.Context, id string, until, now time.Time) (bool, error)
	// AlertSent marks an alert sent.
	AlertSent(ctx context.Context, id string, at time.Time) error
}

// BackupSQL is the BackupStore of both databases (SQLite and Postgres, statements rebound to the driver). InTx runs a
// transaction of the tenant of ctx; CheckRefs is the store's check of a backup's device and location (with the
// location locked), its overlap with the location's other items, and that the location is add-only.
type BackupSQL struct {
	InTx      func(ctx context.Context, label string, fn func(tx *sqlx.Tx, tid tenant.ID) error) error
	CheckRefs func(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID, locationID string, p Placement) error
}

var _ BackupStore = (*BackupSQL)(nil)

// Columns of the backup tables.
const (
	BackupColumns = `id, client_id, location_id, name, prefix, source_path, pattern, settle_s, rate_kbps, skip, keep_weekly,
		keep_latest, alert_after_h, paused, run_requested_at, resumed_at, late_since, created_at, created_by, updated_at,
		updated_by, profile_id, profile_item_id, profile_folder`
	BackupRunColumns = `id, backup_id, client_id, requested_at, requested_by, schedule_id, job_id, job_jid, state, set_name,
		made_at, files, bytes, started_at, finished_at, message, claim_until, job_done, verifying_since`
	BackupSetColumns = `id, backup_id, run_id, name, location_id, bucket, prefix, made_at, completed_at, files, bytes, state,
		kept_as, accepted, smaller, deleted_at, message, retry_at, claim_until, attempts`
	BackupObjectColumns = `name, generation, size`
	BackupAlertColumns  = `id, backup_id, kind, set_name, created_at, sent_at, claim_until`
)

// Stamp is t as the backup tables keep it: UTC, in microseconds (what Postgres keeps), so that a time read back is
// Equal to the one written.
func Stamp(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }

func stampPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	s := Stamp(*t)
	return &s
}

// backupRow is a Backup as stored: Skip as JSON text.
type backupRow struct {
	Backup
	SkipJSON string `db:"skip"`
}

func toBackupRow(b *Backup) (backupRow, error) {
	skip := b.Skip
	if skip == nil {
		skip = []string{}
	}
	j, err := json.Marshal(skip)
	if err != nil {
		return backupRow{}, err
	}
	r := backupRow{Backup: *b, SkipJSON: string(j)}
	r.RunRequestedAt, r.ResumedAt, r.LateSince = stampPtr(b.RunRequestedAt), stampPtr(b.ResumedAt), stampPtr(b.LateSince)
	r.CreatedAt, r.UpdatedAt = Stamp(b.CreatedAt), Stamp(b.UpdatedAt)
	return r, nil
}

func (r backupRow) toBackup() (Backup, error) {
	b := r.Backup
	b.Skip = []string{}
	if r.SkipJSON != "" {
		if err := json.Unmarshal([]byte(r.SkipJSON), &b.Skip); err != nil {
			return Backup{}, fmt.Errorf("cloud storage: skip of backup %s: %w", b.ID, err)
		}
	}
	b.CreatedAt, b.UpdatedAt = b.CreatedAt.UTC(), b.UpdatedAt.UTC()
	b.RunRequestedAt, b.ResumedAt, b.LateSince = utcPtr(b.RunRequestedAt), utcPtr(b.ResumedAt), utcPtr(b.LateSince)
	return b, nil
}

func utcRun(r BackupRun) BackupRun {
	r.RequestedAt = r.RequestedAt.UTC()
	r.MadeAt, r.StartedAt, r.FinishedAt, r.ClaimUntil = utcPtr(r.MadeAt), utcPtr(r.StartedAt), utcPtr(r.FinishedAt), utcPtr(r.ClaimUntil)
	return r
}

func utcSet(s BackupSet) BackupSet {
	s.MadeAt, s.CompletedAt = s.MadeAt.UTC(), s.CompletedAt.UTC()
	s.DeletedAt, s.RetryAt, s.ClaimUntil = utcPtr(s.DeletedAt), utcPtr(s.RetryAt), utcPtr(s.ClaimUntil)
	return s
}

func (s *BackupSQL) selectBackups(ctx context.Context, tx *sqlx.Tx, where string, args ...any) ([]Backup, error) {
	var rows []backupRow
	if err := tx.SelectContext(ctx, &rows, tx.Rebind("SELECT tenant_id, "+BackupColumns+" FROM storage_backups WHERE "+where+
		" ORDER BY client_id, name, id"), args...); err != nil {
		return nil, err
	}
	out := make([]Backup, 0, len(rows))
	for _, r := range rows {
		b, err := r.toBackup()
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

func (s *BackupSQL) getBackup(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (*Backup, error) {
	list, err := s.selectBackups(ctx, tx, "tenant_id = ? AND id = ?", string(tid), id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// lockBackup locks a backup's row until the end of tx (in SQLite, the database's write lock, as the first statement
// must be a write) and reports whether the tenant has it.
func lockBackup(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (bool, error) {
	res, err := tx.ExecContext(ctx, tx.Rebind("UPDATE storage_backups SET id = id WHERE tenant_id = ? AND id = ?"), string(tid), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *BackupSQL) ListBackups(ctx context.Context, clientID string) ([]Backup, error) {
	var out []Backup
	err := s.InTx(ctx, "list backups", func(tx *sqlx.Tx, tid tenant.ID) (err error) {
		if clientID == "" {
			out, err = s.selectBackups(ctx, tx, "tenant_id = ?", string(tid))
		} else {
			out, err = s.selectBackups(ctx, tx, "tenant_id = ? AND client_id = ?", string(tid), clientID)
		}
		return err
	})
	if out == nil {
		out = []Backup{}
	}
	return out, err
}

func (s *BackupSQL) GetBackup(ctx context.Context, id string) (*Backup, error) {
	var out *Backup
	err := s.InTx(ctx, "get backup", func(tx *sqlx.Tx, tid tenant.ID) (err error) {
		out, err = s.getBackup(ctx, tx, tid, id)
		return err
	})
	return out, err
}

func (s *BackupSQL) InsertBackup(ctx context.Context, b *Backup) error {
	in := *b
	if err := in.Validate(); err != nil {
		return err
	}
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	err := s.InTx(ctx, "insert backup", func(tx *sqlx.Tx, tid tenant.ID) error {
		in.TenantID = tid
		r, err := toBackupRow(&in)
		if err != nil {
			return err
		}
		err = s.CheckRefs(ctx, tx, tid, in.ClientID, in.LocationID, PlacementOfBackup(&in))
		if err := backupProfileHas(ctx, tx, tid, in.ClientID, in.ProfileMark, err); err != nil {
			return err
		}
		_, err = tx.NamedExecContext(ctx, `INSERT INTO storage_backups (tenant_id, `+BackupColumns+`) VALUES (:tenant_id, :id,
			:client_id, :location_id, :name, :prefix, :source_path, :pattern, :settle_s, :rate_kbps, :skip, :keep_weekly,
			:keep_latest, :alert_after_h, :paused, :run_requested_at, :resumed_at, :late_since, :created_at, :created_by,
			:updated_at, :updated_by, :profile_id, :profile_item_id, :profile_folder)`, r)
		if err == nil {
			in = r.Backup
		}
		return err
	})
	if err != nil {
		return err
	}
	in.Skip = append([]string{}, in.Skip...)
	*b = in
	return nil
}

// backupProfileHas returns ErrProfileHas when clientID has the backup of mark already, else err (what CheckRefs said:
// the one it has would count as in the way).
func backupProfileHas(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID string, mark ProfileMark, err error) error {
	var overlap *PrefixOverlapError
	if mark.ProfileID == "" || err != nil && !errors.As(err, &overlap) {
		return err
	}
	var n int
	if e := tx.GetContext(ctx, &n, tx.Rebind(`SELECT count(*) FROM storage_backups WHERE tenant_id = ? AND profile_id = ?
		AND profile_item_id = ? AND client_id = ?`), string(tid), mark.ProfileID, mark.ProfileItemID, clientID); e != nil {
		return e
	}
	if n > 0 {
		return ErrProfileHas
	}
	return err
}

func (s *BackupSQL) UpdateBackup(ctx context.Context, b *Backup) (bool, error) {
	return s.updateBackup(ctx, b, nil)
}

func (s *BackupSQL) UpdateBackupFrom(ctx context.Context, b *Backup, was time.Time) (bool, error) {
	return s.updateBackup(ctx, b, &was)
}

func (s *BackupSQL) updateBackup(ctx context.Context, b *Backup, was *time.Time) (bool, error) {
	in := *b
	if err := in.Validate(); err != nil {
		return false, err
	}
	var stored *Backup
	err := s.InTx(ctx, "update backup", func(tx *sqlx.Tx, tid tenant.ID) error {
		stored = nil
		ok, err := lockBackup(ctx, tx, tid, in.ID)
		if err != nil || !ok {
			return err
		}
		old, err := s.getBackup(ctx, tx, tid, in.ID)
		if err != nil || old == nil || old.ClientID != in.ClientID {
			return err
		}
		if was != nil && !old.UpdatedAt.Equal(Stamp(*was)) {
			return nil
		}
		if err := s.CheckRefs(ctx, tx, tid, in.ClientID, in.LocationID, PlacementOfBackup(&in)); err != nil {
			return err
		}
		if old.LocationID != in.LocationID || old.Prefix != in.Prefix || old.SourcePath != in.SourcePath || old.Pattern != in.Pattern {
			if err := endOpenRuns(ctx, tx, tid, in.ID, "the backup's location, folder, source folder or pattern changed during the run",
				in.UpdatedAt); err != nil {
				return err
			}
		}
		in.TenantID = tid
		r, err := toBackupRow(&in)
		if err != nil {
			return err
		}
		if _, err := tx.NamedExecContext(ctx, `UPDATE storage_backups SET location_id = :location_id, name = :name,
			prefix = :prefix, source_path = :source_path, pattern = :pattern, settle_s = :settle_s, rate_kbps = :rate_kbps,
			skip = :skip, keep_weekly = :keep_weekly, keep_latest = :keep_latest, alert_after_h = :alert_after_h,
			updated_at = :updated_at, updated_by = :updated_by, profile_folder = :profile_folder
			WHERE tenant_id = :tenant_id AND id = :id`, r); err != nil {
			return err
		}
		stored, err = s.getBackup(ctx, tx, tid, in.ID)
		return err
	})
	if err != nil || stored == nil {
		return false, err
	}
	*b = *stored
	return true, nil
}

func (s *BackupSQL) SetPaused(ctx context.Context, id string, paused bool, at time.Time, by string) (*Backup, error) {
	var out *Backup
	err := s.InTx(ctx, "pause backup", func(tx *sqlx.Tx, tid tenant.ID) error {
		out = nil
		ok, err := lockBackup(ctx, tx, tid, id)
		if err != nil || !ok {
			return err
		}
		q := "UPDATE storage_backups SET paused = ?, updated_at = ?, updated_by = ? WHERE tenant_id = ? AND id = ?"
		args := []any{paused, Stamp(at), by, string(tid), id}
		if !paused {
			q = `UPDATE storage_backups SET paused = ?, updated_at = ?, updated_by = ?, resumed_at = ?, late_since = NULL
				WHERE tenant_id = ? AND id = ? AND paused = ?`
			args = []any{false, Stamp(at), by, Stamp(at), string(tid), id, true}
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind(q), args...); err != nil {
			return err
		}
		if paused {
			if err := endOpenRuns(ctx, tx, tid, id, "the backup was paused", at); err != nil {
				return err
			}
		}
		out, err = s.getBackup(ctx, tx, tid, id)
		return err
	})
	return out, err
}

// endOpenRuns ends the open run of backup id as failed with msg (at).
func endOpenRuns(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id, msg string, at time.Time) error {
	cond, args := openStates()
	_, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE storage_backup_runs SET state = ?, message = ?, finished_at = ?, claim_until = NULL
		WHERE tenant_id = ? AND backup_id = ? AND `+cond), append([]any{RunFailed, msg, Stamp(at), string(tid), id}, args...)...)
	return err
}

func (s *BackupSQL) DeleteBackup(ctx context.Context, id string) (bool, error) {
	found := false
	err := s.InTx(ctx, "delete backup", func(tx *sqlx.Tx, tid tenant.ID) error {
		found = false
		b, err := s.lockedBackup(ctx, tx, tid, id)
		if err != nil || b == nil {
			return err
		}
		// what a backup has goes with it (in SQLite, without enforced foreign keys, here)
		if _, err := tx.ExecContext(ctx, tx.Rebind(`DELETE FROM storage_backup_objects WHERE tenant_id = ? AND set_id IN
			(SELECT id FROM storage_backup_sets WHERE tenant_id = ? AND backup_id = ?)`), string(tid), string(tid), id); err != nil {
			return err
		}
		for _, table := range []string{"storage_backup_sets", "storage_backup_runs", "storage_backup_alerts"} {
			if _, err := tx.ExecContext(ctx, tx.Rebind("DELETE FROM "+table+" WHERE tenant_id = ? AND backup_id = ?"), string(tid), id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind("DELETE FROM storage_status WHERE tenant_id = ? AND client_id = ? AND kind = ? AND id = ?"),
			string(tid), b.ClientID, KindCopy, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, tx.Rebind("DELETE FROM storage_backups WHERE tenant_id = ? AND id = ?"), string(tid), id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		found = n > 0
		return err
	})
	return found && err == nil, err
}

// lockedBackup locks a backup (lockBackup) and reads it; nil when the tenant hasn't it.
func (s *BackupSQL) lockedBackup(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (*Backup, error) {
	ok, err := lockBackup(ctx, tx, tid, id)
	if err != nil || !ok {
		return nil, err
	}
	return s.getBackup(ctx, tx, tid, id)
}

// ---- runs

func selectRuns(ctx context.Context, tx *sqlx.Tx, where string, args ...any) ([]BackupRun, error) {
	var out []BackupRun
	if err := tx.SelectContext(ctx, &out, tx.Rebind("SELECT tenant_id, "+BackupRunColumns+" FROM storage_backup_runs WHERE "+where), args...); err != nil {
		return nil, err
	}
	for i := range out {
		out[i] = utcRun(out[i])
	}
	return out, nil
}

func getRun(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (*BackupRun, error) {
	list, err := selectRuns(ctx, tx, "tenant_id = ? AND id = ?", string(tid), id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func openStates() (string, []any) {
	return "state IN (?, ?, ?)", []any{RunRequested, RunRunning, RunVerifying}
}

func (s *BackupSQL) RequestRun(ctx context.Context, r *BackupRun) error {
	in := *r
	in.RequestedAt = Stamp(in.RequestedAt)
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	in.State = RunRequested
	return s.InTx(ctx, "request backup run", func(tx *sqlx.Tx, tid tenant.ID) error {
		b, err := s.lockedBackup(ctx, tx, tid, in.BackupID)
		if err != nil {
			return err
		}
		if b == nil {
			return ErrNoBackup
		}
		if b.Paused {
			return ErrBackupPaused
		}
		cond, args := openStates()
		var open int
		if err := tx.GetContext(ctx, &open, tx.Rebind("SELECT count(*) FROM storage_backup_runs WHERE tenant_id = ? AND backup_id = ? AND "+cond),
			append([]any{string(tid), in.BackupID}, args...)...); err != nil {
			return err
		}
		if open > 0 {
			return ErrBackupRunning
		}
		if b.RunRequestedAt != nil && !in.RequestedAt.After(*b.RunRequestedAt) {
			// the device acts on a new value only
			in.RequestedAt = Stamp(b.RunRequestedAt.Add(time.Microsecond))
		}
		in.TenantID, in.ClientID = tid, b.ClientID
		if _, err := tx.NamedExecContext(ctx, `INSERT INTO storage_backup_runs (tenant_id, `+BackupRunColumns+`) VALUES (:tenant_id,
			:id, :backup_id, :client_id, :requested_at, :requested_by, :schedule_id, :job_id, :job_jid, :state, :set_name,
			:made_at, :files, :bytes, :started_at, :finished_at, :message, :claim_until, :job_done, :verifying_since)`, in); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind("UPDATE storage_backups SET run_requested_at = ? WHERE tenant_id = ? AND id = ?"),
			in.RequestedAt, string(tid), in.BackupID); err != nil {
			return err
		}
		*r = in
		return nil
	})
}

func (s *BackupSQL) GetRun(ctx context.Context, id string) (*BackupRun, error) {
	var out *BackupRun
	err := s.InTx(ctx, "get backup run", func(tx *sqlx.Tx, tid tenant.ID) (err error) {
		out, err = getRun(ctx, tx, tid, id)
		return err
	})
	return out, err
}

func (s *BackupSQL) ListRuns(ctx context.Context, backupID string, limit int) ([]BackupRun, error) {
	var out []BackupRun
	err := s.InTx(ctx, "list backup runs", func(tx *sqlx.Tx, tid tenant.ID) (err error) {
		out, err = selectRuns(ctx, tx, "tenant_id = ? AND backup_id = ? ORDER BY requested_at DESC, id LIMIT ?", string(tid), backupID, limit)
		return err
	})
	if out == nil {
		out = []BackupRun{}
	}
	return out, err
}

func (s *BackupSQL) OpenRuns(ctx context.Context) ([]BackupRun, error) {
	var out []BackupRun
	err := s.InTx(ctx, "open backup runs", func(tx *sqlx.Tx, tid tenant.ID) (err error) {
		cond, args := openStates()
		out, err = selectRuns(ctx, tx, "tenant_id = ? AND "+cond+" ORDER BY requested_at, id", append([]any{string(tid)}, args...)...)
		return err
	})
	return out, err
}

// lockedRun locks the backup of run id and reads the run; nil when there is none.
func (s *BackupSQL) lockedRun(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (*BackupRun, error) {
	// a write first (SQLite takes its lock with it)
	res, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE storage_backups SET id = id WHERE tenant_id = ? AND id =
		(SELECT backup_id FROM storage_backup_runs WHERE tenant_id = ? AND id = ?)`), string(tid), string(tid), id)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return nil, err
	}
	return getRun(ctx, tx, tid, id)
}

func (s *BackupSQL) UpdateRun(ctx context.Context, r *BackupRun, from []string, claim *time.Time) (bool, error) {
	done := false
	err := s.InTx(ctx, "update backup run", func(tx *sqlx.Tx, tid tenant.ID) error {
		done = false
		cur, err := s.lockedRun(ctx, tx, tid, r.ID)
		if err != nil || cur == nil || !slices.Contains(from, cur.State) {
			return err
		}
		if claim != nil && (cur.ClaimUntil == nil || !cur.ClaimUntil.Equal(Stamp(*claim))) {
			return nil
		}
		var claimUntil *time.Time
		if r.State == RunVerifying {
			claimUntil = cur.ClaimUntil
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE storage_backup_runs SET state = ?, set_name = ?, made_at = ?, files = ?,
			bytes = ?, started_at = ?, finished_at = ?, message = ?, claim_until = ? WHERE tenant_id = ? AND id = ?`),
			r.State, r.Set, stampPtr(r.MadeAt), r.Files, r.Bytes, stampPtr(r.StartedAt), stampPtr(r.FinishedAt),
			truncate(r.Message, maxMessage), claimUntil, string(tid), r.ID); err != nil {
			return err
		}
		done = true
		return nil
	})
	return done && err == nil, err
}

func (s *BackupSQL) ClaimRun(ctx context.Context, id string, from []string, until, now time.Time) (bool, error) {
	done := false
	err := s.InTx(ctx, "claim backup run", func(tx *sqlx.Tx, tid tenant.ID) error {
		done = false
		cur, err := s.lockedRun(ctx, tx, tid, id)
		if err != nil || cur == nil || !slices.Contains(from, cur.State) {
			return err
		}
		if cur.State == RunVerifying && cur.ClaimUntil != nil && cur.ClaimUntil.After(now) {
			return nil
		}
		since := cur.VerifyingSince
		if cur.State != RunVerifying || since == nil {
			since = stampPtr(&now)
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind("UPDATE storage_backup_runs SET state = ?, claim_until = ?, verifying_since = ? WHERE tenant_id = ? AND id = ?"),
			RunVerifying, Stamp(until), since, string(tid), id); err != nil {
			return err
		}
		done = true
		return nil
	})
	return done && err == nil, err
}

func (s *BackupSQL) PostponeRun(ctx context.Context, id string, claim time.Time, msg string, retry time.Time) (bool, error) {
	done := false
	err := s.InTx(ctx, "postpone backup run", func(tx *sqlx.Tx, tid tenant.ID) error {
		done = false
		cur, err := s.lockedRun(ctx, tx, tid, id)
		if err != nil || cur == nil || cur.State != RunVerifying || cur.ClaimUntil == nil || !cur.ClaimUntil.Equal(Stamp(claim)) {
			return err
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind("UPDATE storage_backup_runs SET message = ?, claim_until = ? WHERE tenant_id = ? AND id = ?"),
			truncate(msg, maxMessage), Stamp(retry), string(tid), id); err != nil {
			return err
		}
		done = true
		return nil
	})
	return done && err == nil, err
}

func (s *BackupSQL) EndedJobs(ctx context.Context) ([]BackupRun, error) {
	var out []BackupRun
	err := s.InTx(ctx, "backup runs with open jobs", func(tx *sqlx.Tx, tid tenant.ID) (err error) {
		out, err = selectRuns(ctx, tx, "tenant_id = ? AND job_jid <> '' AND job_done = ? AND state NOT IN (?, ?, ?) ORDER BY requested_at, id",
			string(tid), false, RunRequested, RunRunning, RunVerifying)
		return err
	})
	return out, err
}

func (s *BackupSQL) JobDone(ctx context.Context, runID string) error {
	return s.InTx(ctx, "backup run job done", func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, tx.Rebind("UPDATE storage_backup_runs SET job_done = ? WHERE tenant_id = ? AND id = ?"), true, string(tid), runID)
		return err
	})
}

// ---- sets

func selectSets(ctx context.Context, tx *sqlx.Tx, where string, args ...any) ([]BackupSet, error) {
	var out []BackupSet
	if err := tx.SelectContext(ctx, &out, tx.Rebind("SELECT tenant_id, "+BackupSetColumns+" FROM storage_backup_sets WHERE "+where), args...); err != nil {
		return nil, err
	}
	for i := range out {
		out[i] = utcSet(out[i])
	}
	return out, nil
}

func (s *BackupSQL) ListSets(ctx context.Context, backupID string) ([]BackupSet, error) {
	var out []BackupSet
	err := s.InTx(ctx, "list backup sets", func(tx *sqlx.Tx, tid tenant.ID) (err error) {
		out, err = selectSets(ctx, tx, "tenant_id = ? AND backup_id = ? ORDER BY completed_at DESC, name DESC", string(tid), backupID)
		return err
	})
	if out == nil {
		out = []BackupSet{}
	}
	return out, err
}

func (s *BackupSQL) SetObjects(ctx context.Context, setID string) ([]BackupObject, error) {
	var out []BackupObject
	err := s.InTx(ctx, "list backup objects", func(tx *sqlx.Tx, tid tenant.ID) error {
		return tx.SelectContext(ctx, &out, tx.Rebind("SELECT "+BackupObjectColumns+" FROM storage_backup_objects WHERE tenant_id = ? AND set_id = ? ORDER BY name, generation"),
			string(tid), setID)
	})
	return out, err
}

func (s *BackupSQL) SetObjectsPage(ctx context.Context, setID string, limit int) ([]BackupObject, error) {
	var out []BackupObject
	err := s.InTx(ctx, "list backup objects", func(tx *sqlx.Tx, tid tenant.ID) error {
		return tx.SelectContext(ctx, &out, tx.Rebind("SELECT "+BackupObjectColumns+
			" FROM storage_backup_objects WHERE tenant_id = ? AND set_id = ? ORDER BY name, generation LIMIT ?"), string(tid), setID, limit)
	})
	return out, err
}

func retainSet(s BackupSet) RetainSet {
	return RetainSet{ID: s.ID, Name: s.Name, MadeAt: s.MadeAt, CompletedAt: s.CompletedAt, Bytes: s.Bytes, Smaller: s.Smaller,
		Accepted: s.Accepted}
}

func (s *BackupSQL) RecordSet(ctx context.Context, runID string, claim time.Time, set *BackupSet, objects []BackupObject) (bool, bool, error) {
	in := *set
	in.MadeAt, in.CompletedAt = Stamp(in.MadeAt), Stamp(in.CompletedAt)
	if in.MadeAt.After(in.CompletedAt) {
		in.MadeAt = in.CompletedAt // the device's clock is ahead: never a time to come
	}
	var ok, dup bool
	err := s.InTx(ctx, "record backup set", func(tx *sqlx.Tx, tid tenant.ID) error {
		ok, dup = false, false
		run, err := s.lockedRun(ctx, tx, tid, runID)
		if err != nil || run == nil || run.State != RunVerifying || run.ClaimUntil == nil || !run.ClaimUntil.Equal(Stamp(claim)) {
			return err
		}
		b, err := s.getBackup(ctx, tx, tid, run.BackupID)
		if err != nil || b == nil {
			return err
		}
		others, err := selectSets(ctx, tx, "tenant_id = ? AND backup_id = ? AND bucket = ? AND prefix = ?", string(tid), b.ID, in.Bucket, in.Prefix)
		if err != nil {
			return err
		}
		var before []RetainSet
		var existing *BackupSet
		for i := range others {
			switch {
			case others[i].Name == in.Name:
				existing = &others[i]
			case others[i].State == SetComplete || others[i].State == SetSmaller:
				before = append(before, retainSet(others[i]))
			}
		}
		finish := func(msg string) error {
			_, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE storage_backup_runs SET state = ?, set_name = ?, made_at = ?, files = ?, bytes = ?,
				finished_at = ?, message = ?, claim_until = NULL WHERE tenant_id = ? AND id = ?`),
				RunSucceeded, in.Name, in.MadeAt, in.Files, in.Bytes, in.CompletedAt, msg, string(tid), runID)
			return err
		}
		if existing != nil && existing.State == SetDeleting {
			// the server deletes it (the backup doesn't keep it): it isn't recorded again, nor taken as copied
			dup, ok = true, true
			*set = *existing
			_, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE storage_backup_runs SET state = ?, set_name = ?, made_at = ?, files = ?, bytes = ?,
				finished_at = ?, message = ?, claim_until = NULL WHERE tenant_id = ? AND id = ?`),
				RunFailed, in.Name, in.MadeAt, in.Files, in.Bytes, in.CompletedAt, MsgSetDeleting, string(tid), runID)
			return err
		}
		if existing != nil && existing.State != SetDeleted {
			dup, ok = true, true
			*set = *existing
			return finish("this set was copied by an earlier run")
		}
		in.TenantID, in.BackupID, in.RunID, in.LocationID = tid, b.ID, runID, b.LocationID
		in.Smaller = IsSmaller(in.Bytes, before)
		in.State, in.Accepted, in.KeptAs, in.Message, in.DeletedAt, in.RetryAt, in.ClaimUntil, in.Attempts = SetComplete, false, "", "", nil, nil, nil, 0
		if in.Smaller {
			in.State = SetSmaller
		}
		if existing != nil {
			// a set deleted before came again: recorded anew
			in.ID = existing.ID
			if _, err := tx.ExecContext(ctx, tx.Rebind("DELETE FROM storage_backup_objects WHERE tenant_id = ? AND set_id = ?"), string(tid), in.ID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, tx.Rebind("DELETE FROM storage_backup_sets WHERE tenant_id = ? AND id = ?"), string(tid), in.ID); err != nil {
				return err
			}
		} else if in.ID == "" {
			in.ID = uuid.NewString()
		}
		if _, err := tx.NamedExecContext(ctx, `INSERT INTO storage_backup_sets (tenant_id, `+BackupSetColumns+`) VALUES (:tenant_id,
			:id, :backup_id, :run_id, :name, :location_id, :bucket, :prefix, :made_at, :completed_at, :files, :bytes, :state,
			:kept_as, :accepted, :smaller, :deleted_at, :message, :retry_at, :claim_until, :attempts)`, in); err != nil {
			return err
		}
		for _, o := range objects {
			if _, err := tx.ExecContext(ctx, tx.Rebind("INSERT INTO storage_backup_objects (tenant_id, set_id, "+BackupObjectColumns+
				") VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING"), string(tid), in.ID, o.Name, o.Generation, o.Size); err != nil {
				return err
			}
		}
		if in.Smaller {
			if err := addAlert(ctx, tx, tid, b.ID, AlertSmaller, in.Name, in.CompletedAt); err != nil {
				return err
			}
		}
		if b.LateSince != nil {
			if err := addAlert(ctx, tx, tid, b.ID, AlertAgain, in.Name, in.CompletedAt); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, tx.Rebind("UPDATE storage_backups SET late_since = NULL WHERE tenant_id = ? AND id = ?"), string(tid), b.ID); err != nil {
				return err
			}
		}
		ok = true
		*set = in
		return finish("")
	})
	if err != nil {
		return false, false, err
	}
	return ok, dup, nil
}

func addAlert(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, backupID, kind, set string, at time.Time) error {
	_, err := tx.ExecContext(ctx, tx.Rebind("INSERT INTO storage_backup_alerts (tenant_id, "+BackupAlertColumns+") VALUES (?, ?, ?, ?, ?, ?, NULL, NULL)"),
		string(tid), uuid.NewString(), backupID, kind, set, Stamp(at))
	return err
}

// retention decides for backup b in location l (nil: gone) over its sets, as ApplyRetention: of the sets of its current
// place that are complete, smaller or (deleting) still undecided.
func retention(b *Backup, l *Location, sets []BackupSet, deleting bool, pin string) (Retention, map[string]bool) {
	place := map[string]bool{}
	var cands []RetainSet
	if l == nil {
		return Retention{Keep: map[string]string{}}, place
	}
	prefix := l.Prefix + b.Prefix
	for _, s := range sets {
		if s.Bucket != l.Bucket || s.Prefix != prefix || s.LocationID != l.ID {
			continue
		}
		switch {
		case s.State == SetComplete || s.State == SetSmaller, deleting && s.State == SetDeleting:
			place[s.ID] = true
			cands = append(cands, retainSet(s))
		}
	}
	return Retain(cands, b.KeepWeekly, b.KeepLatest, pin), place
}

// locationOf reads a location in tx; nil when there is none.
func locationOf(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (*Location, error) {
	var l Location
	err := tx.GetContext(ctx, &l, tx.Rebind("SELECT tenant_id, "+LocationColumns+" FROM storage_locations WHERE tenant_id = ? AND id = ?"), string(tid), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l = UTCLocation(l)
	return &l, nil
}

func (s *BackupSQL) ApplyRetention(ctx context.Context, backupID, pin string, now time.Time) (Retention, error) {
	var out Retention
	err := s.InTx(ctx, "apply backup retention", func(tx *sqlx.Tx, tid tenant.ID) error {
		out = Retention{Keep: map[string]string{}}
		b, err := s.lockedBackup(ctx, tx, tid, backupID)
		if err != nil || b == nil {
			return err
		}
		l, err := locationOf(ctx, tx, tid, b.LocationID)
		if err != nil {
			return err
		}
		sets, err := selectSets(ctx, tx, "tenant_id = ? AND backup_id = ?", string(tid), backupID)
		if err != nil {
			return err
		}
		r, _ := retention(b, l, sets, false, pin)
		del := map[string]bool{}
		for _, id := range r.Delete {
			del[id] = true
		}
		for _, set := range sets {
			if set.State == SetDeleting || set.State == SetDeleted {
				continue
			}
			if del[set.ID] {
				if _, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE storage_backup_sets SET state = ?, kept_as = '', retry_at = ?, message = ''
					WHERE tenant_id = ? AND id = ? AND state IN (?, ?)`), SetDeleting, Stamp(now), string(tid), set.ID, SetComplete, SetSmaller); err != nil {
					return err
				}
				continue
			}
			if r.Keep[set.ID] != set.KeptAs {
				if _, err := tx.ExecContext(ctx, tx.Rebind("UPDATE storage_backup_sets SET kept_as = ? WHERE tenant_id = ? AND id = ?"),
					r.Keep[set.ID], string(tid), set.ID); err != nil {
					return err
				}
			}
		}
		out = r
		return nil
	})
	return out, err
}

func (s *BackupSQL) Accept(ctx context.Context, backupID string) (bool, error) {
	found := false
	err := s.InTx(ctx, "accept backup sets", func(tx *sqlx.Tx, tid tenant.ID) error {
		found = false
		if ok, err := lockBackup(ctx, tx, tid, backupID); err != nil || !ok {
			return err
		}
		res, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE storage_backup_sets SET state = ?, accepted = ? WHERE tenant_id = ? AND backup_id = ?
			AND state = ?`), SetComplete, true, string(tid), backupID, SetSmaller)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		found = n > 0
		return err
	})
	return found && err == nil, err
}

func (s *BackupSQL) SetsToDelete(ctx context.Context, now time.Time) ([]BackupSet, error) {
	var list []BackupSet
	err := s.InTx(ctx, "backup sets to delete", func(tx *sqlx.Tx, tid tenant.ID) (err error) {
		list, err = selectSets(ctx, tx, "tenant_id = ? AND state = ? ORDER BY completed_at, id", string(tid), SetDeleting)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := list[:0]
	for _, set := range list {
		if (set.RetryAt == nil || !set.RetryAt.After(now)) && (set.ClaimUntil == nil || !set.ClaimUntil.After(now)) {
			out = append(out, set)
		}
	}
	return out, nil
}

func getSet(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (*BackupSet, error) {
	list, err := selectSets(ctx, tx, "tenant_id = ? AND id = ?", string(tid), id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// lockedSet locks the backup of set id and reads the set; nil when there is none.
func (s *BackupSQL) lockedSet(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (*BackupSet, error) {
	res, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE storage_backups SET id = id WHERE tenant_id = ? AND id =
		(SELECT backup_id FROM storage_backup_sets WHERE tenant_id = ? AND id = ?)`), string(tid), string(tid), id)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return nil, err
	}
	return getSet(ctx, tx, tid, id)
}

func (s *BackupSQL) ClaimSetDeletion(ctx context.Context, setID string, until, now time.Time) (*BackupSet, error) {
	var out *BackupSet
	err := s.InTx(ctx, "claim backup set deletion", func(tx *sqlx.Tx, tid tenant.ID) error {
		out = nil
		set, err := s.lockedSet(ctx, tx, tid, setID)
		if err != nil || set == nil || set.State != SetDeleting || set.ClaimUntil != nil && set.ClaimUntil.After(now) {
			return err
		}
		b, err := s.getBackup(ctx, tx, tid, set.BackupID)
		if err != nil || b == nil {
			return err
		}
		l, err := locationOf(ctx, tx, tid, b.LocationID)
		if err != nil {
			return err
		}
		sets, err := selectSets(ctx, tx, "tenant_id = ? AND backup_id = ?", string(tid), b.ID)
		if err != nil {
			return err
		}
		r, place := retention(b, l, sets, true, "")
		keep, kept := r.Keep[set.ID]
		var left int64
		if err := tx.GetContext(ctx, &left, tx.Rebind("SELECT count(*) FROM storage_backup_objects WHERE tenant_id = ? AND set_id = ? AND name NOT LIKE ?"),
			string(tid), set.ID, "%/"); err != nil {
			return err
		}
		// a set of which files are gone is never complete again: its deletion is finished (folder objects aren't
		// files)
		partial := left < set.Files
		if !partial && (!place[set.ID] || kept || r.Blocked) {
			// decided otherwise now (its settings, sets or place changed): it stays
			state, msg := SetComplete, ""
			if set.Smaller && !set.Accepted {
				state = SetSmaller
			}
			if !place[set.ID] {
				msg, keep = "not deleted: the backup's location or folder changed", ""
			}
			_, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE storage_backup_sets SET state = ?, kept_as = ?, message = ?, retry_at = NULL,
				claim_until = NULL WHERE tenant_id = ? AND id = ?`), state, keep, msg, string(tid), set.ID)
			return err
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind("UPDATE storage_backup_sets SET claim_until = ?, attempts = attempts + 1 WHERE tenant_id = ? AND id = ?"),
			Stamp(until), string(tid), set.ID); err != nil {
			return err
		}
		set.ClaimUntil = stampPtr(&until)
		set.Attempts++
		set.Partial = partial
		out = set
		return nil
	})
	return out, err
}

func (s *BackupSQL) SharedObjects(ctx context.Context, setID string) ([]BackupObject, error) {
	var out []BackupObject
	err := s.InTx(ctx, "shared backup objects", func(tx *sqlx.Tx, tid tenant.ID) error {
		return tx.SelectContext(ctx, &out, tx.Rebind(`SELECT DISTINCT o.name, o.generation, o.size FROM storage_backup_objects o
			JOIN storage_backup_sets me ON me.tenant_id = o.tenant_id AND me.id = o.set_id
			JOIN storage_backup_objects p ON p.tenant_id = o.tenant_id AND p.name = o.name AND p.generation = o.generation
				AND p.set_id <> o.set_id
			JOIN storage_backup_sets other ON other.tenant_id = p.tenant_id AND other.id = p.set_id AND other.bucket = me.bucket
				AND other.state IN (?, ?)
			WHERE o.tenant_id = ? AND o.set_id = ? ORDER BY o.name, o.generation`), SetComplete, SetSmaller, string(tid), setID)
	})
	return out, err
}

func (s *BackupSQL) ObjectDeleted(ctx context.Context, setID string, o BackupObject) error {
	return s.InTx(ctx, "forget backup object", func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, tx.Rebind("DELETE FROM storage_backup_objects WHERE tenant_id = ? AND set_id = ? AND name = ? AND generation = ?"),
			string(tid), setID, o.Name, o.Generation)
		return err
	})
}

func (s *BackupSQL) ObjectGone(ctx context.Context, setID string, o BackupObject) error {
	return s.InTx(ctx, "forget deleted backup object", func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, tx.Rebind(`DELETE FROM storage_backup_objects WHERE tenant_id = ? AND name = ? AND generation = ?
			AND set_id IN (SELECT other.id FROM storage_backup_sets other JOIN storage_backup_sets me ON me.tenant_id = other.tenant_id
				AND me.bucket = other.bucket WHERE me.tenant_id = ? AND me.id = ? AND (other.id = me.id OR other.state = ?))`),
			string(tid), o.Name, o.Generation, string(tid), setID, SetDeleting)
		return err
	})
}

func (s *BackupSQL) EndSetDeletion(ctx context.Context, setID string, claim time.Time, msg string, retry, now time.Time) (bool, error) {
	deleted := false
	err := s.InTx(ctx, "end backup set deletion", func(tx *sqlx.Tx, tid tenant.ID) error {
		deleted = false
		set, err := s.lockedSet(ctx, tx, tid, setID)
		if err != nil || set == nil || set.State != SetDeleting || set.ClaimUntil == nil || !set.ClaimUntil.Equal(Stamp(claim)) {
			return err
		}
		var left int
		if err := tx.GetContext(ctx, &left, tx.Rebind("SELECT count(*) FROM storage_backup_objects WHERE tenant_id = ? AND set_id = ?"), string(tid), setID); err != nil {
			return err
		}
		if left == 0 {
			deleted = true
			_, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE storage_backup_sets SET state = ?, kept_as = '', deleted_at = ?, message = '',
				retry_at = NULL, claim_until = NULL WHERE tenant_id = ? AND id = ?`), SetDeleted, Stamp(now), string(tid), setID)
			return err
		}
		if msg == "" {
			msg = fmt.Sprintf("%d objects are left to delete", left)
		}
		_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE storage_backup_sets SET message = ?, retry_at = ?, claim_until = NULL WHERE tenant_id = ? AND id = ?"),
			truncate(msg, maxMessage), Stamp(retry), string(tid), setID)
		return err
	})
	return deleted && err == nil, err
}

// ---- alerts

func (s *BackupSQL) MarkLate(ctx context.Context, backupID string, since, now time.Time) (bool, error) {
	done := false
	err := s.InTx(ctx, "mark backup late", func(tx *sqlx.Tx, tid tenant.ID) error {
		done = false
		b, err := s.lockedBackup(ctx, tx, tid, backupID)
		if err != nil || b == nil || b.Paused || b.LateSince != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, tx.Rebind("UPDATE storage_backups SET late_since = ? WHERE tenant_id = ? AND id = ?"),
			Stamp(since), string(tid), backupID); err != nil {
			return err
		}
		done = true
		return addAlert(ctx, tx, tid, backupID, AlertLate, "", now)
	})
	return done && err == nil, err
}

func (s *BackupSQL) PendingAlerts(ctx context.Context, now time.Time) ([]BackupAlert, error) {
	var out []BackupAlert
	err := s.InTx(ctx, "pending backup alerts", func(tx *sqlx.Tx, tid tenant.ID) error {
		return tx.SelectContext(ctx, &out, tx.Rebind("SELECT tenant_id, "+BackupAlertColumns+
			" FROM storage_backup_alerts WHERE tenant_id = ? AND sent_at IS NULL AND (claim_until IS NULL OR claim_until <= ?) ORDER BY created_at, id"),
			string(tid), Stamp(now))
	})
	for i := range out {
		out[i].CreatedAt, out[i].ClaimUntil = out[i].CreatedAt.UTC(), utcPtr(out[i].ClaimUntil)
	}
	return out, err
}

func (s *BackupSQL) ClaimAlert(ctx context.Context, id string, until, now time.Time) (bool, error) {
	done := false
	err := s.InTx(ctx, "claim backup alert", func(tx *sqlx.Tx, tid tenant.ID) error {
		res, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE storage_backup_alerts SET claim_until = ? WHERE tenant_id = ? AND id = ?
			AND sent_at IS NULL AND (claim_until IS NULL OR claim_until <= ?)`), Stamp(until), string(tid), id, Stamp(now))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		done = n == 1
		return err
	})
	return done && err == nil, err
}

func (s *BackupSQL) AlertSent(ctx context.Context, id string, at time.Time) error {
	return s.InTx(ctx, "backup alert sent", func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, tx.Rebind("UPDATE storage_backup_alerts SET sent_at = ?, claim_until = NULL WHERE tenant_id = ? AND id = ?"),
			Stamp(at), string(tid), id)
		return err
	})
}
