// Package features keeps the operator-enabled features of the organizations (pohcee/procy#91, #99): features that
// cost the platform operators per organization, such as Procy storage and desktop recordings, are turned on per
// organization by the operators. An organization's administrators see that the operators turn a feature on and may
// ask for it; the operators turn it on (which approves the request) or decline it with an answer.
//
// Only a server with platform operators (a server on Postgres with members in the _system tenant) controls features
// this way. A standalone or single-organization server has every feature on and never offers to ask for one.
package features

import (
	"context"
	"errors"
	"time"

	"github.com/pohcee/procy-server/share/tenant"
)

// Key names a feature.
type Key string

// The operator-enabled features.
const (
	// ProcyStorage is shared storage in the operator's bucket (Procy storage), with a size limit per organization.
	ProcyStorage Key = "procy_storage"
	// DesktopRecordings is the recording of remote desktops (stored in the operator's bucket).
	DesktopRecordings Key = "desktop_recordings"
)

// Keys are the features, in the order they are listed.
var Keys = []Key{ProcyStorage, DesktopRecordings}

// Valid reports whether k is one of Keys.
func (k Key) Valid() bool {
	for _, v := range Keys {
		if v == k {
			return true
		}
	}
	return false
}

// HasLimit reports whether the feature has a size limit an operator may set per organization.
func (k Key) HasLimit() bool { return k == ProcyStorage }

// Statuses of a request.
const (
	StatusOpen      = "open"
	StatusDeclined  = "declined"
	StatusApproved  = "approved"
	StatusWithdrawn = "withdrawn"
)

// MaxText is the longest message of a request, or answer of an operator, in bytes.
const MaxText = 2000

// Request is an organization's request for a feature.
type Request struct {
	ID           string    `json:"id" db:"id"`
	Organization tenant.ID `json:"organization" db:"tenant_id"`
	Key          Key       `json:"key" db:"key"`
	// Status is StatusOpen, StatusDeclined, StatusApproved or StatusWithdrawn.
	Status    string     `json:"status" db:"status"`
	Message   string     `json:"message" db:"message"`
	Answer    string     `json:"answer" db:"answer"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
	CreatedBy string     `json:"created_by" db:"created_by"`
	DecidedAt *time.Time `json:"decided_at" db:"decided_at"`
	DecidedBy string     `json:"decided_by" db:"decided_by"`
}

// Switch is what an operator set for a feature of an organization. No switch stored is off.
type Switch struct {
	Key     Key  `db:"key"`
	Enabled bool `db:"enabled"`
	// LimitBytes is the organization's size limit (features with HasLimit); nil is the server's default.
	LimitBytes *int64    `db:"limit_bytes"`
	ChangedAt  time.Time `db:"changed_at"`
	ChangedBy  string    `db:"changed_by"`
}

// State is a feature of an organization, as the organization and the operators see it.
type State struct {
	Key Key
	// Enabled: the organization may use the feature.
	Enabled bool
	// OperatorControlled: the operators turn it on (a server with operators); false on a standalone server, where
	// Enabled is always true.
	OperatorControlled bool
	// LimitBytes is the organization's size limit set by an operator; nil is the server's default.
	LimitBytes *int64
	// Request is the organization's latest request, while it is open or was declined; nil otherwise.
	Request *Request
	// ChangedAt and ChangedBy: the operator's last change (zero: never set).
	ChangedAt time.Time
	ChangedBy string
}

var (
	// ErrUnknown: no such feature.
	ErrUnknown = errors.New("no such feature")
	// ErrNotControlled: the server has no operators; every feature is on.
	ErrNotControlled = errors.New("features are not turned on by operators on this server: every feature is on")
	// ErrAlreadyOn: the feature is on already.
	ErrAlreadyOn = errors.New("the feature is on already")
	// ErrRequestOpen: the organization has an open request for the feature already.
	ErrRequestOpen = errors.New("there is an open request for the feature already")
	// ErrNoRequest: no such open request.
	ErrNoRequest = errors.New("no such open request")
	// ErrInvalid: the input is not valid; wrapped with the reason.
	ErrInvalid = errors.New("invalid input")
)

// Store keeps the switches and requests. Every method but AllRequests and HasOperators works in the organization of
// its context.
type Store interface {
	// Switches returns the switches stored for the organization.
	Switches(ctx context.Context) ([]Switch, error)
	// PutSwitch stores s for the organization.
	PutSwitch(ctx context.Context, s Switch) error
	// Requests returns the organization's requests, newest first.
	Requests(ctx context.Context) ([]Request, error)
	// AddRequest stores r (Status open); ErrRequestOpen when the organization has an open request for r.Key.
	AddRequest(ctx context.Context, r Request) error
	// CloseRequest gives the organization's open request for key (and with the id, unless id is "") the status,
	// answer, decider and time, and returns it; nil (and no error) when there is none.
	CloseRequest(ctx context.Context, key Key, id, status, answer, by string, at time.Time) (*Request, error)
	// AllRequests returns every organization's requests with status ("" for all), oldest first. ctx is in the
	// system tenant.
	AllRequests(ctx context.Context, status string) ([]Request, error)
	// HasOperators reports whether the server has platform operators (administrators of the system tenant).
	HasOperators(ctx context.Context) (bool, error)
}
