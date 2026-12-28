package cloudstorage

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// Backup copies the newest set (an entry of SourcePath that matches Pattern) of a device to an add-only location when
// it is asked to (a schedule, or Run now), and keeps the sets that Retain says. Design:
// docs/superpowers/specs/2026-12-28-backup-copies.md of the umbrella repository.
type Backup struct {
	TenantID    tenant.ID `json:"-" db:"tenant_id"`
	ID          string    `json:"id" db:"id"`
	ClientID    string    `json:"client_id" db:"client_id"`
	LocationID  string    `json:"location_id" db:"location_id"`
	Name        string    `json:"name" db:"name"`
	Prefix      string    `json:"prefix" db:"prefix"` // inside the location's prefix; "" or ends with "/"
	SourcePath  string    `json:"source_path" db:"source_path"`
	Pattern     string    `json:"pattern" db:"pattern"`
	SettleS     int       `json:"settle_s" db:"settle_s"`
	RateKbps    int       `json:"rate_kbps" db:"rate_kbps"`
	Skip        []string  `json:"skip" db:"-"`
	KeepWeekly  int       `json:"keep_weekly" db:"keep_weekly"`
	KeepLatest  int       `json:"keep_latest" db:"keep_latest"`
	AlertAfterH int       `json:"alert_after_h" db:"alert_after_h"`
	Paused      bool      `json:"paused" db:"paused"`
	// RunRequestedAt is the RunRequested of the last run: the device starts a run once per new value.
	RunRequestedAt *time.Time `json:"run_requested_at" db:"run_requested_at"`
	// ResumedAt is when it was last resumed: the time without a complete set counts from it.
	ResumedAt *time.Time `json:"resumed_at" db:"resumed_at"`
	// LateSince is when the late alert of the open incident was due; nil when none is open.
	LateSince *time.Time `json:"late_since" db:"late_since"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
	CreatedBy string     `json:"created_by" db:"created_by"`
	UpdatedAt time.Time  `json:"updated_at" db:"updated_at"`
	UpdatedBy string     `json:"updated_by" db:"updated_by"`
	ProfileMark
}

// KindBackup is the Use and Placement kind of a backup. Its status rows are of KindCopy: devices report it as a copy.
const KindBackup = "backup"

// PlacementOfBackup is where b writes.
func PlacementOfBackup(b *Backup) Placement {
	return Placement{Use: Use{Kind: KindBackup, ID: b.ID, ClientID: b.ClientID}, Prefix: b.Prefix, Writes: true}
}

// Limits and defaults of backups.
const (
	DefaultPattern     = "*"
	MaxPatternParts    = 4
	MinSettleS         = 60
	MaxSettleS         = 86400
	DefaultSettleS     = 600
	MaxKeepWeekly      = 52
	DefaultKeepWeekly  = 4
	MaxKeepLatest      = 100
	DefaultKeepLatest  = 0
	MaxAlertAfterH     = 8760
	DefaultAlertAfterH = 192
	// maxSetName bounds the slash path of a set a device reports.
	maxSetName = 1024
)

// SetDefaults fills in a new backup's settings that are left out (pointers of the API are nil), but its prefix.
func (b *Backup) SetDefaults() {
	if b.Pattern == "" {
		b.Pattern = DefaultPattern
	}
	if b.SettleS == 0 {
		b.SettleS = DefaultSettleS
	}
	if b.Skip == nil {
		b.Skip = []string{}
	}
}

// Validate normalizes b and checks it (not its ID, client, location, or times).
func (b *Backup) Validate() error {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" || utf8.RuneCountInString(b.Name) > MaxNameLength || hasControl(b.Name) {
		return invalid("name", "1 to %d characters", MaxNameLength)
	}
	if b.ClientID == "" {
		return invalid("client_id", "required")
	}
	if b.LocationID == "" {
		return invalid("location_id", "required")
	}
	if b.LocationID == SharedID {
		return ErrBackupNeedsAddOnly
	}
	var err error
	if b.Prefix, err = NormalizePrefix(b.Prefix); err != nil {
		return invalid("prefix", "%v", err)
	}
	b.SourcePath = strings.TrimSpace(b.SourcePath)
	if err := checkAbsolute(b.SourcePath); err != nil {
		return invalid("source_path", "%v", err)
	}
	b.Pattern = strings.TrimSpace(b.Pattern)
	if err := CheckPattern(b.Pattern); err != nil {
		return invalid("pattern", "%v", err)
	}
	if b.SettleS < MinSettleS || b.SettleS > MaxSettleS {
		return invalid("settle_s", "%d to %d seconds", MinSettleS, MaxSettleS)
	}
	if b.RateKbps < 0 || b.RateKbps > MaxRateKbps {
		return invalid("rate_kbps", "0 (no limit) to %d", MaxRateKbps)
	}
	if b.Skip == nil {
		b.Skip = []string{}
	}
	if len(b.Skip) > MaxSkipPatterns {
		return invalid("skip", "at most %d patterns", MaxSkipPatterns)
	}
	for i, p := range b.Skip {
		p = strings.TrimSpace(p)
		b.Skip[i] = p
		if err := CheckGlob(p); err != nil {
			return invalid("skip", "%v", err)
		}
	}
	switch {
	case b.KeepWeekly < 0 || b.KeepWeekly > MaxKeepWeekly:
		return invalid("keep_weekly", "0 to %d weeks", MaxKeepWeekly)
	case b.KeepLatest < 0 || b.KeepLatest > MaxKeepLatest:
		return invalid("keep_latest", "0 to %d sets", MaxKeepLatest)
	case b.KeepWeekly == 0 && b.KeepLatest == 0:
		return invalid("keep_latest", "keep_weekly and keep_latest can't both be 0")
	case b.AlertAfterH < 0 || b.AlertAfterH > MaxAlertAfterH:
		return invalid("alert_after_h", "0 (off) to %d hours", MaxAlertAfterH)
	}
	return nil
}

// CheckPattern checks the pattern of a backup: a slash path of 1 to MaxPatternParts parts, each a valid path.Match
// pattern, no empty, "." or ".." parts.
func CheckPattern(p string) error {
	switch {
	case p == "":
		return fmt.Errorf("required")
	case len(p) > MaxSkipLength:
		return fmt.Errorf("%q: at most %d bytes", p, MaxSkipLength)
	case hasControl(p) || strings.Contains(p, `\`):
		return fmt.Errorf("%q: no control characters or backslashes (folders are separated by /)", p)
	}
	parts := strings.Split(p, "/")
	if len(parts) > MaxPatternParts {
		return fmt.Errorf("%q: at most %d parts", p, MaxPatternParts)
	}
	for _, part := range parts {
		switch part {
		case "", ".", "..":
			return fmt.Errorf("%q: no empty, \".\" or \"..\" parts", p)
		}
		if _, err := path.Match(part, ""); err != nil {
			return fmt.Errorf("%q: not a valid pattern: %v", p, err)
		}
	}
	return nil
}

// SetMatches reports whether set, the slash path of a set a device reported, is one of pattern: as many parts, each
// matching, none empty, "." or "..". The server deletes below a set's name only when it does.
func SetMatches(pattern, set string) bool {
	if set == "" || len(set) > maxSetName || hasControl(set) || !utf8.ValidString(set) {
		return false
	}
	pp, sp := strings.Split(pattern, "/"), strings.Split(set, "/")
	if len(pp) != len(sp) {
		return false
	}
	for i := range sp {
		switch sp[i] {
		case "", ".", "..":
			return false
		}
		if ok, err := path.Match(pp[i], sp[i]); err != nil || !ok {
			return false
		}
	}
	return true
}

// Wire is b as a device gets it: a copy with Backup.
func (b Backup) Wire() storage.Copy {
	w := storage.Copy{ID: b.ID, LocationID: b.LocationID, Prefix: b.Prefix, SourceKind: storage.SourceFolder,
		SourcePath: b.SourcePath, Direction: storage.Upload, Deletions: storage.DeletionsKeep, IntervalS: MaxIntervalS,
		RateKbps: b.RateKbps, Skip: b.Skip, MaxDeletePct: 100, Paused: b.Paused,
		Backup: &storage.Backup{Pattern: b.Pattern, SettleS: b.SettleS}}
	if w.Skip == nil {
		w.Skip = []string{}
	}
	if b.RunRequestedAt != nil {
		w.RunRequested = b.RunRequestedAt.UTC()
	}
	return w
}

// States of a BackupRun as the server keeps it.
const (
	RunRequested  = "requested"
	RunRunning    = "running"
	RunVerifying  = "verifying"
	RunSucceeded  = "succeeded"
	RunNothingNew = "nothing_new"
	RunFailed     = "failed"
)

// RunOpen reports whether a run in state is still going.
func RunOpen(state string) bool {
	return state == RunRequested || state == RunRunning || state == RunVerifying
}

// BackupRun is one run of a backup: Run now, or a schedule's.
type BackupRun struct {
	TenantID    tenant.ID `json:"-" db:"tenant_id"`
	ID          string    `json:"id" db:"id"`
	BackupID    string    `json:"-" db:"backup_id"`
	ClientID    string    `json:"-" db:"client_id"`
	RequestedAt time.Time `json:"requested_at" db:"requested_at"`
	RequestedBy string    `json:"requested_by" db:"requested_by"`
	ScheduleID  string    `json:"schedule_id" db:"schedule_id"`
	// JobID is the multi-job of a schedule's run, JobJID the device's job in it; "" for Run now.
	JobID      string     `json:"job_id" db:"job_id"`
	JobJID     string     `json:"-" db:"job_jid"`
	State      string     `json:"state" db:"state"`
	Set        string     `json:"set" db:"set_name"`
	MadeAt     *time.Time `json:"made_at" db:"made_at"`
	Files      int64      `json:"files" db:"files"`
	Bytes      int64      `json:"bytes" db:"bytes"`
	StartedAt  *time.Time `json:"started_at" db:"started_at"`
	FinishedAt *time.Time `json:"finished_at" db:"finished_at"`
	Message    string     `json:"message" db:"message"`
	// ClaimUntil: a process checks the set until then (state RunVerifying); after a check that failed for a passing
	// reason, the check is tried again from then.
	ClaimUntil *time.Time `json:"-" db:"claim_until"`
	// JobDone: the schedule's job was told how the run ended (BackupHooks.RunEnded).
	JobDone bool `json:"-" db:"job_done"`
	// VerifyingSince: when the server began to check the set (its own clock): checks put off give up a day later.
	VerifyingSince *time.Time `json:"-" db:"verifying_since"`
}

// States of a BackupSet.
const (
	SetComplete = "complete"
	SetSmaller  = "smaller"
	SetDeleting = "deleting"
	SetDeleted  = "deleted"
)

// Kept as.
const (
	KeptWeekly = "weekly"
	KeptLatest = "latest"
)

// BackupSet is a set the server found complete in the bucket and recorded (with its objects, BackupObject).
type BackupSet struct {
	TenantID   tenant.ID `json:"-" db:"tenant_id"`
	ID         string    `json:"id" db:"id"`
	BackupID   string    `json:"-" db:"backup_id"`
	RunID      string    `json:"-" db:"run_id"`
	Name       string    `json:"name" db:"name"`
	LocationID string    `json:"-" db:"location_id"`
	Bucket     string    `json:"bucket" db:"bucket"`
	Prefix     string    `json:"prefix" db:"prefix"` // the location's prefix and the backup's, when it was made
	// MadeAt is what the device said (never later than CompletedAt), for display only; CompletedAt is when the server
	// found the set complete: it orders sets for retention.
	MadeAt      time.Time `json:"made_at" db:"made_at"`
	CompletedAt time.Time `json:"completed_at" db:"completed_at"`
	Files       int64     `json:"files" db:"files"`
	Bytes       int64     `json:"bytes" db:"bytes"`
	State       string    `json:"state" db:"state"`
	KeptAs      string    `json:"kept_as" db:"kept_as"`
	Accepted    bool      `json:"accepted" db:"accepted"`
	// Smaller: it had less than half the bytes of the largest usual set kept since the last accepted one (state
	// SetSmaller, or later deleting).
	Smaller   bool       `json:"-" db:"smaller"`
	DeletedAt *time.Time `json:"deleted_at" db:"deleted_at"`
	Message   string     `json:"message" db:"message"`
	// RetryAt: a deleting set is (tried again) from then; ClaimUntil: a process deletes it until then; Attempts so far.
	RetryAt    *time.Time `json:"-" db:"retry_at"`
	ClaimUntil *time.Time `json:"-" db:"claim_until"`
	Attempts   int        `json:"-" db:"attempts"`
	// Partial: some of its files were deleted (ClaimSetDeletion), so it is deleted to the end.
	Partial bool `json:"-" db:"-"`
}

// Objects are the names of the set's objects: Name, or the objects below Name/ for a folder.
func (s BackupSet) Objects() string { return s.Prefix + s.Name }

// BackupObject is an object of a set, as the server listed it when it checked the set.
type BackupObject struct {
	Name       string `db:"name"`
	Generation int64  `db:"generation"`
	Size       int64  `db:"size"`
}

// Kinds of a BackupAlert.
const (
	AlertLate    = "late"
	AlertSmaller = "smaller"
	AlertAgain   = "again"
)

// BackupAlert is an email to the administrators that waits to be sent (or was).
type BackupAlert struct {
	TenantID  tenant.ID  `json:"-" db:"tenant_id"`
	ID        string     `db:"id"`
	BackupID  string     `db:"backup_id"`
	Kind      string     `db:"kind"`
	Set       string     `db:"set_name"`
	CreatedAt time.Time  `db:"created_at"`
	SentAt    *time.Time `db:"sent_at"`
	// ClaimUntil: a process mails it until then.
	ClaimUntil *time.Time `db:"claim_until"`
}

// Errors of backups.
// MsgSetDeleting ends a run whose set the server deletes (the backup doesn't keep it): it isn't recorded again.
const MsgSetDeleting = "the server is deleting this set (the backup doesn't keep it): it isn't recorded again"

// MsgNotHere ends a nothing_new run whose set isn't in the backup's location and folder (they changed, or the set
// was deleted): nothing is copied again; the next new set is.
const MsgNotHere = "nothing new: the newest set was copied before, but isn't in the backup's current location or folder; the next new set is copied there"

var (
	// ErrBackupNeedsAddOnly: a backup's location must be add-only (400 add_only).
	ErrBackupNeedsAddOnly = errors2.APIError{Message: "location_id: a backup needs an add-only storage location",
		HTTPStatus: http.StatusBadRequest, ErrCode: ErrCodeAddOnly}
	// ErrAddOnly: an item that deletes or replaces files may not use an add-only location (400 add_only).
	ErrAddOnly = errors2.APIError{Message: "location_id: the storage location is add-only: only upload copies that keep " +
		"deleted files, download copies, read-only cloud drives and backups may use it", HTTPStatus: http.StatusBadRequest,
		ErrCode: ErrCodeAddOnly}
	// ErrNoBackup: no such backup (404).
	ErrNoBackup = errors2.APIError{Message: "no such backup", HTTPStatus: http.StatusNotFound}
	// ErrBackupRunning: a run of the backup is going (409 backup_running).
	ErrBackupRunning = errors2.APIError{Message: "a run of the backup is going", HTTPStatus: http.StatusConflict,
		ErrCode: "backup_running"}
	// ErrBackupPaused: a paused backup isn't run (409 backup_paused).
	ErrBackupPaused = errors2.APIError{Message: "the backup is paused: resume it first", HTTPStatus: http.StatusConflict,
		ErrCode: "backup_paused"}
	// ErrNothingToAccept: no smaller set waits (409 nothing_to_accept).
	ErrNothingToAccept = errors2.APIError{Message: "no smaller set waits to be accepted", HTTPStatus: http.StatusConflict,
		ErrCode: "nothing_to_accept"}
	// ErrAddOnlyInUse: add_only can't change so while the location is used (409 location_in_use, with the uses).
	ErrAddOnlyInUse = errors.New("the storage location is used by items that an add-only location doesn't allow")
	// ErrBackupsNeedAddOnly: backups use the location: it must stay add-only (409 location_in_use).
	ErrBackupsNeedAddOnly = errors.New("backups use this storage location: it must stay add-only")
)

// ErrCodeAddOnly is the error code of ErrAddOnly and ErrBackupNeedsAddOnly.
const ErrCodeAddOnly = "add_only"

// AddOnlyInUseError is ErrAddOnlyInUse or ErrBackupsNeedAddOnly with what is in the way.
type AddOnlyInUseError struct {
	Err    error
	UsedBy []Use
}

func (e *AddOnlyInUseError) Error() string { return e.Err.Error() }
func (e *AddOnlyInUseError) Unwrap() error { return e.Err }

// AllowedInAddOnly reports whether a placement's item may use an add-only location: anything that doesn't write, an
// upload copy that keeps deleted files, a backup.
func AllowedInAddOnly(kind string, c *Copy, d *Drive) bool {
	switch kind {
	case KindBackup:
		return true
	case KindCopy:
		return c != nil && (c.Direction == storage.Download || c.Direction == storage.Upload && c.Deletions == storage.DeletionsKeep)
	case KindDrive:
		return d != nil && d.ReadOnly
	}
	return false
}

// Usage is an item of a location with what decides whether an add-only location allows it.
type Usage struct {
	Use
	Direction string `db:"direction"`
	Deletions string `db:"deletions"`
	ReadOnly  bool   `db:"read_only"`
}

func (u Usage) allowedInAddOnly() bool {
	return AllowedInAddOnly(u.Kind, &Copy{Direction: u.Direction, Deletions: u.Deletions}, &Drive{ReadOnly: u.ReadOnly})
}

// CheckAddOnlyChange returns an *AddOnlyInUseError when location old can't become l with the items that use it.
func CheckAddOnlyChange(old, l *Location, uses []Usage) error {
	var block []Use
	var why error
	switch {
	case l.AddOnly && !old.AddOnly:
		why = ErrAddOnlyInUse
		for _, u := range uses {
			if !u.allowedInAddOnly() {
				block = append(block, u.Use)
			}
		}
	case !l.AddOnly && old.AddOnly:
		why = ErrBackupsNeedAddOnly
		for _, u := range uses {
			if u.Kind == KindBackup {
				block = append(block, u.Use)
			}
		}
	}
	if len(block) > 0 {
		return &AddOnlyInUseError{Err: why, UsedBy: block}
	}
	return nil
}
