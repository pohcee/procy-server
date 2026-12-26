package procystorage

import (
	"context"
	"time"

	"github.com/pohcee/procy-server/share/tenant"
)

// Reasons an organization's folder is to be deleted (State.DeleteReason).
const (
	// ReasonOrganizationDeleted: the organization was deleted. Nothing cancels it.
	ReasonOrganizationDeleted = "organization_deleted"
	// ReasonTurnedOff: the organization's administrators turned shared storage off, or moved it away from Procy
	// storage. Canceled when they use Procy storage again.
	ReasonTurnedOff = "turned_off"
	// ReasonFeatureOff: the operator turned Procy storage off for the organization. Canceled when the operator turns
	// it on again.
	ReasonFeatureOff = "feature_off"
)

// Warning levels (State.Warned): the percentage of the limit last mailed about.
const (
	WarnedNone = 0
	Warned80   = 80
	Warned100  = 100
)

// State is what the server keeps of an organization's Procy storage.
type State struct {
	Org tenant.ID `db:"organization_id"`
	// MeasuredBytes is what the folder held at MeasuredAt (nil: never measured); ReportedBytes what Procy clients and
	// devices reported writing since.
	MeasuredBytes int64      `db:"measured_bytes"`
	MeasuredAt    *time.Time `db:"measured_at"`
	ReportedBytes int64      `db:"reported_bytes"`
	// Full: over the limit, no write access is handed out. Warned is the level last mailed (Warned*).
	Full   bool `db:"is_full"`
	Warned int  `db:"warned"`
	// DeleteAfter is when the folder is deleted (nil: it is not), for DeleteReason.
	DeleteAfter  *time.Time `db:"delete_after"`
	DeleteReason string     `db:"delete_reason"`
	// DeletedAt is when the folder was last deleted.
	DeletedAt *time.Time `db:"deleted_at"`
}

// Bytes is the estimate of what the folder holds: measured plus reported since.
func (s State) Bytes() int64 { return s.MeasuredBytes + s.ReportedBytes }

// Gone is what a Store has when it knows which organizations were deleted (Postgres: deleted_tenant_ids).
type Gone interface {
	// Gone reports whether org was deleted.
	Gone(ctx context.Context, org tenant.ID) (bool, error)
}

// Store keeps the State of each organization and the usage logs counted. Organizations are named by id and outlive
// their tenant; methods take no tenant from the context.
type Store interface {
	// Get returns org's state; the zero State (with Org) when there is none.
	Get(ctx context.Context, org tenant.ID) (State, error)
	// List returns every organization's state.
	List(ctx context.Context) ([]State, error)
	// Measured records that org's folder held bytes at at: the reported bytes start again from 0.
	Measured(ctx context.Context, org tenant.ID, bytes int64, at time.Time) (State, error)
	// AddReported adds n reported bytes to org and returns its state.
	AddReported(ctx context.Context, org tenant.ID, n int64) (State, error)
	// SetFull sets org's full flag and warning level if its level is still fromWarned, and reports whether it did
	// (so that, in a cluster, one node mails each crossing).
	SetFull(ctx context.Context, org tenant.ID, full bool, warned, fromWarned int) (bool, error)
	// ScheduleDeletion has org's folder deleted at after for reason, in one statement: an earlier date already set
	// stays, and so does ReasonOrganizationDeleted.
	ScheduleDeletion(ctx context.Context, org tenant.ID, after time.Time, reason string) (State, error)
	// CancelDeletion clears org's deletion if its reason is one of reasons, in one statement, and reports whether it
	// did.
	CancelDeletion(ctx context.Context, org tenant.ID, reasons []string) (bool, error)
	// Due returns the organizations whose folder is to be deleted at now.
	Due(ctx context.Context, now time.Time) ([]State, error)
	// Deleted records that org's folder was deleted at at (nothing measured, reported, full or scheduled any more), if
	// its deletion is still due at at, in one statement, and reports whether it was (a deletion canceled or put off
	// meanwhile is left as it is).
	Deleted(ctx context.Context, org tenant.ID, at time.Time) (bool, error)
	// LogDone reports whether the usage log name was counted; MarkLog records that it was; PruneLogs forgets those
	// counted before before.
	LogDone(ctx context.Context, name string) (bool, error)
	MarkLog(ctx context.Context, name string, at time.Time) error
	PruneLogs(ctx context.Context, before time.Time) error
}
