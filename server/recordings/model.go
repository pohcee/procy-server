// Package recordings records the output of terminal sessions in the browser, and replays it.
//
// The API process runs the SSH client of those sessions, so it sees their output in clear: it is recorded there, and the
// person being recorded can't switch it off. Only output and terminal sizes are recorded, never what is typed.
//
// Recordings are stored in the server's own database, in chunks of at most ChunkBytes of events. Each chunk is
// compressed, then encrypted with a key of its own recording (AES-256-GCM, bound to the organization, the recording and
// the chunk's place). That key is stored encrypted with the organization's vault key, so deleting the recording's row
// makes whatever is left of its chunks unreadable.
package recordings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/share/tenant"
)

// Mode says whether an organization's terminal sessions are recorded.
type Mode string

const (
	// Off records nothing. Organizations without a setting are off.
	Off Mode = "off"
	// On records when possible: a session whose recording can't start or fails goes on unrecorded, and the person is
	// told.
	On Mode = "on"
	// Required records every session: one that can't be recorded doesn't start, and one whose recording fails ends.
	Required Mode = "required"
)

// ParseMode returns the mode named s.
func ParseMode(s string) (Mode, error) {
	switch m := Mode(s); m {
	case Off, On, Required:
		return m, nil
	}
	return "", fmt.Errorf("unknown recording mode %q: off, on or required", s)
}

// States of a recording.
const (
	// StateRecording is being recorded now.
	StateRecording = "recording"
	// StateComplete ended with its session.
	StateComplete = "complete"
	// StateTruncated reached a size limit; what came after is missing.
	StateTruncated = "truncated"
	// StateFailed could not be stored; what came after is missing.
	StateFailed = "failed"
	// StateInterrupted lost its server without being closed: at most the last FlushAfter of output is missing.
	StateInterrupted = "interrupted"
)

// Setting is an organization's choice.
type Setting struct {
	Mode          Mode      `json:"mode" db:"mode"`
	RetentionDays int       `json:"retention_days" db:"retention_days"`
	UpdatedAt     time.Time `json:"updated_at" db:"updated_at"`
	UpdatedBy     string    `json:"updated_by" db:"updated_by"`
	// After a shortening of the retention, recordings are kept PreviousRetentionDays until RetentionChangedAt plus
	// ShorteningGrace. Zero values: no shortening.
	PreviousRetentionDays int       `json:"-" db:"previous_retention_days"`
	RetentionChangedAt    time.Time `json:"-" db:"retention_changed_at"`
	// EndUnrecordedBefore: terminals that aren't recorded and started before then are ended. Zero: none.
	EndUnrecordedBefore time.Time `json:"-" db:"end_unrecorded_before"`
	// EndUnrecordedDesktopsBefore is EndUnrecordedBefore for desktops. A standalone server doesn't keep it: it ends
	// them at once, and has no other server to tell.
	EndUnrecordedDesktopsBefore time.Time `json:"-" db:"end_unrecorded_desktops_before"`
	// DesktopMode is the recording of remote desktops, apart from terminals; "" is Off.
	DesktopMode Mode `json:"-" db:"desktop_mode"`
}

// Desktop returns the mode of desktops, Off if none was chosen.
func (s Setting) Desktop() Mode {
	if s.DesktopMode == "" {
		return Off
	}
	return s.DesktopMode
}

// ShorteningGrace is how long a shortened retention deletes nothing that the retention before kept.
const ShorteningGrace = 7 * 24 * time.Hour

// EffectiveRetentionDays is how many days recordings are kept at now, and until when that holds if it is more than
// RetentionDays (zero otherwise).
func (s Setting) EffectiveRetentionDays(now time.Time) (int, time.Time) {
	until := s.RetentionChangedAt.Add(ShorteningGrace)
	if s.PreviousRetentionDays > s.RetentionDays && !s.RetentionChangedAt.IsZero() && now.Before(until) {
		return s.PreviousRetentionDays, until
	}
	return s.RetentionDays, time.Time{}
}

// Recording is one recorded terminal session. DataKey is its own key, encrypted with the vault key.
type Recording struct {
	ID          string     `json:"id" db:"id"`
	SessionID   string     `json:"session_id" db:"session_id"`
	ClientID    string     `json:"client_id" db:"client_id"`
	ClientName  string     `json:"client_name" db:"client_name"`
	Username    string     `json:"username" db:"username"` // who used the session
	Login       string     `json:"login" db:"login"`       // the account on the device
	Kind        string     `json:"kind" db:"kind"`
	Host        string     `json:"host" db:"host"`
	Port        int        `json:"port" db:"port"`
	Cols        int        `json:"cols" db:"cols"` // at the start
	Rows        int        `json:"rows" db:"rows"`
	StartedAt   time.Time  `json:"started_at" db:"started_at"`
	EndedAt     *time.Time `json:"ended_at" db:"ended_at"`
	SeenAt      time.Time  `json:"-" db:"seen_at"` // the last sign of life of its recorder
	State       string     `json:"state" db:"state"`
	EndReason   string     `json:"end_reason" db:"end_reason"`
	Required    bool       `json:"required" db:"required"`
	OutputBytes int64      `json:"output_bytes" db:"output_bytes"`
	StoredBytes int64      `json:"stored_bytes" db:"stored_bytes"`
	Chunks      int        `json:"chunks" db:"chunks"`
	DurationMs  int64      `json:"duration_ms" db:"duration_ms"`
	DataKey     string     `json:"-" db:"data_key"`
	// AccessRequestID is the approval of a recorded terminal the session ran under; "" for none.
	AccessRequestID string `json:"access_request_id" db:"access_request_id"`
	// Seal is set when the recording ended: what it was, sealed with its key (see seal.go).
	Seal []byte `json:"-" db:"seal"`
	// Integrity is set by Service.Get: IntegrityVerified, IntegrityChanged or IntegrityUnsealed.
	Integrity string `json:"integrity,omitempty" db:"-"`

	// Of a desktop recording (Kind KindDesktop), whose Cols and Rows are the screen's width and height at the start, and
	// whose Chunks, StoredBytes and Seal stay zero (see desktop.go).
	Blobs          int        `json:"-" db:"blobs"`
	DesktopBytes   int64      `json:"-" db:"desktop_bytes"`
	PictureEveryMs int        `json:"-" db:"picture_every_ms"`
	DeletingAt     *time.Time `json:"-" db:"deleting_at"`
	MissingBlobs   int        `json:"-" db:"missing_blobs"`
	DesktopSeal    []byte     `json:"-" db:"desktop_seal"`
}

// KindDesktop is the Kind of a desktop recording.
const KindDesktop = "desktop"

// IsDesktop is true for a desktop recording.
func (r Recording) IsDesktop() bool { return r.Kind == KindDesktop }

// MarshalJSON writes a desktop recording with its own fields (see the API's Recording).
func (r Recording) MarshalJSON() ([]byte, error) {
	type plain Recording
	if !r.IsDesktop() {
		return json.Marshal(plain(r))
	}
	p := plain(r)
	width, height := p.Cols, p.Rows
	p.Cols, p.Rows, p.Chunks, p.StoredBytes = 0, 0, 0, r.DesktopBytes
	rate := 0.0
	if r.PictureEveryMs > 0 {
		rate = 1000 / float64(r.PictureEveryMs)
	}
	return json.Marshal(struct {
		plain
		Width        int     `json:"width"`
		Height       int     `json:"height"`
		Rate         float64 `json:"pictures_per_second"`
		Parts        int     `json:"parts"`
		MissingParts int     `json:"missing_parts"`
	}{p, width, height, rate, r.Blobs, r.MissingBlobs})
}

// Integrity of a recording (Recording.Integrity).
const (
	// IntegrityVerified: the seal matches the recording and its chunks.
	IntegrityVerified = "verified"
	// IntegrityChanged: the recording is incomplete, or was changed since it was sealed.
	IntegrityChanged = "changed"
	// IntegrityUnsealed: the recording has no seal: it is still being recorded, or its server stopped first.
	IntegrityUnsealed = "unsealed"
)

// Chunk is a stored part of a recording: Data is sealed (see seal).
type Chunk struct {
	Seq         int    `db:"seq"`
	AtMs        int64  `db:"at_ms"` // of its first event, since the start
	OutputBytes int    `db:"output_bytes"`
	Data        []byte `db:"data"`
}

// ChunkOverhead is what each chunk counts toward the limits in addition to its data: the cost of a row.
const ChunkOverhead = 512

// Limits are on stored bytes (each chunk's data plus ChunkOverhead), and on the output of one session. Zero means no
// limit.
type Limits struct {
	Session       int64
	Organization  int64
	SessionOutput int64
}

// ChunkTag is the authentication tag of a stored chunk (the last bytes of its data).
type ChunkTag struct {
	Seq int    `db:"seq"`
	Tag []byte `db:"tag"`
}

// ChunkTime is where a chunk starts.
type ChunkTime struct {
	Seq  int   `json:"seq" db:"seq"`
	AtMs int64 `json:"t" db:"at_ms"`
}

// Filter selects recordings. Zero fields don't filter. Limit is at most MaxListLimit.
type Filter struct {
	// ClientIDs, if not nil, are the only devices whose recordings are selected (none if empty).
	ClientIDs []string
	ClientID  string
	Username  string
	// AccessRequestID selects the recordings made under one approval.
	AccessRequestID string
	// Kinds selects recordings of these kinds; nil: all.
	Kinds  []string
	Since  time.Time
	Until  time.Time
	Limit  int
	Offset int
}

// MaxValues is the most values of one kind that Values has: the latest.
const MaxValues = 1000

// Device is a client with recordings, by the name it had in one of them.
type Device struct {
	ID   string `json:"id" db:"client_id"`
	Name string `json:"name" db:"client_name"`
}

// Values are what recordings can be filtered by, latest first.
type Values struct {
	Usernames []string `json:"usernames"`
	Devices   []Device `json:"devices"`
	// Truncated: there are more than MaxValues of a kind; the oldest are missing.
	Truncated bool `json:"truncated"`
}

// Cut keeps MaxValues of each kind and sets Truncated if there were more. Kinds without a value are empty, not nil.
func (v Values) Cut() Values {
	if v.Usernames == nil {
		v.Usernames = []string{}
	}
	if v.Devices == nil {
		v.Devices = []Device{}
	}
	if len(v.Usernames) > MaxValues {
		v.Usernames, v.Truncated = v.Usernames[:MaxValues], true
	}
	if len(v.Devices) > MaxValues {
		v.Devices, v.Truncated = v.Devices[:MaxValues], true
	}
	return v
}

// MaxListLimit is the most recordings that one List returns.
const MaxListLimit = 500

// Errors of a Store.
var (
	ErrNotFound = errors2.APIError{Message: "recording not found", HTTPStatus: http.StatusNotFound}
	// ErrInProgress is returned for deleting a recording that is still being recorded.
	ErrInProgress = errors2.APIError{Message: "the session is still being recorded: delete the recording after it has ended",
		HTTPStatus: http.StatusConflict}
	// ErrSessionFull: the chunk would take the recording over its limit.
	ErrSessionFull = errors.New("the recording has reached its size limit")
	// ErrOrganizationFull: the chunk would take the organization's recordings over their limit.
	ErrOrganizationFull = errors.New("the organization's recordings have reached their storage limit")
	// ErrEnded: the recording isn't being recorded any more.
	ErrEnded = errors.New("the recording has ended")
)

// Store keeps the settings and the recordings. Every method but Tenants is scoped to the tenant carried by its context
// and fails with tenant.ErrMissing when there is none.
type Store interface {
	// Setting returns the organization's setting, and false if it has none.
	Setting(ctx context.Context) (Setting, bool, error)
	PutSetting(ctx context.Context, s Setting) error
	// Create stores a new recording.
	Create(ctx context.Context, r Recording) error
	// Append stores the next chunk of a recording that is being recorded (or interrupted, which it is again then), adds
	// it to its totals and to the organization's usage, and sets its seen_at by the database's clock. It returns
	// ErrSessionFull or ErrOrganizationFull, and stores nothing, if the chunk (its data plus ChunkOverhead) would exceed
	// the limits on stored bytes; ErrEnded if the recording is over or gone.
	Append(ctx context.Context, id string, c Chunk, limits Limits) error
	// Touch sets seen_at of a recording that is being recorded, by the database's clock.
	Touch(ctx context.Context, id string) error
	// Finish ends a recording that is being recorded or interrupted, with its seal.
	Finish(ctx context.Context, id, state, reason string, endedAt time.Time, durationMs int64, seal []byte) error
	// Get returns ErrNotFound for a recording that doesn't exist in the tenant, or is being deleted.
	Get(ctx context.Context, id string) (Recording, error)
	// List returns recordings newest first, and how many fit the filter; none that are being deleted.
	List(ctx context.Context, f Filter) ([]Recording, int, error)
	// Values returns what the recordings of clientIDs (nil: of every device) can be filtered by; those being deleted
	// don't count.
	Values(ctx context.Context, clientIDs []string) (Values, error)
	// Chunks returns the chunks from seq from on, in order, at most limit of them.
	Chunks(ctx context.Context, id string, from, limit int) ([]Chunk, error)
	// Tags returns the last TagBytes of every chunk's data, in order.
	Tags(ctx context.Context, id string) ([]ChunkTag, error)
	// Times returns where every chunk starts, in order.
	Times(ctx context.Context, id string) ([]ChunkTime, error)
	// Delete deletes a recording that has ended, with its chunks. It returns ErrNotFound or ErrInProgress.
	Delete(ctx context.Context, id string) error
	// Used is the stored bytes of all terminal recordings of the organization (with ChunkOverhead per chunk).
	Used(ctx context.Context) (int64, error)
	// Expire deletes the terminal recordings that ended before then, marks such desktop recordings as being deleted
	// (their blobs go first, see DesktopBlobs), and returns how many of both.
	Expire(ctx context.Context, before time.Time) (int, error)
	// Interrupt marks the recordings being recorded whose seen_at is more than staleAfter ago by the database's clock
	// as interrupted, ended at their seen_at.
	Interrupt(ctx context.Context, staleAfter time.Duration) (int, error)
	// Reconcile sets the organization's usage to the sum of its recordings' stored bytes, and returns both for
	// terminals: they differ only if something went wrong. It does the same for desktops.
	Reconcile(ctx context.Context) (before, after int64, err error)
	// Tenants returns the organizations that may have recordings or settings.
	Tenants(ctx context.Context) ([]tenant.ID, error)

	DesktopStore
}
