// Package doors keeps the local doors of each organization, tells their entry clients about them, and relays their
// connections between the entry and the exit client without reading them. The wire is share/doors; its
// PROTOCOL.md is the authority.
package doors

import (
	"context"
	"errors"
	"io"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// errNotBuilt is what the contract's stubs return until their tasks build them.
var errNotBuilt = errors.New("not built yet")

// Door is a door of an organization: connections to Listen on the entry client reach Target behind the exit client.
type Door struct {
	TenantID      tenant.ID `json:"-" db:"tenant_id"`
	ID            string    `json:"id" db:"id"`
	Name          string    `json:"name" db:"name"` // 1–100 characters
	EntryClientID string    `json:"entry_client_id" db:"entry_client_id"`
	Listen        string    `json:"listen" db:"listen"` // normalized
	Sources       []string  `json:"sources" db:"-"`     // normalized; stored as JSON text
	ExitClientID  string    `json:"exit_client_id" db:"exit_client_id"`
	Target        string    `json:"target" db:"target"` // normalized
	Enabled       bool      `json:"enabled" db:"enabled"`
	CreatedAt     time.Time `json:"created_at" db:"created_at"`
	UpdatedAt     time.Time `json:"updated_at" db:"updated_at"`
	CreatedBy     string    `json:"created_by" db:"created_by"`
	UpdatedBy     string    `json:"updated_by" db:"updated_by"`
}

// Validate normalizes d and checks it: an *errors.APIError (server/api/errors) with status 400 naming the field;
// the same client as entry and exit is refused.
//
// Contract stub: task B1.
func (d *Door) Validate() error {
	return errNotBuilt
}

// Errors of the stores and the openers.
var (
	ErrListenTaken = errors.New("the entry client already has a door on this address") // 409 listen_taken
	ErrTooMany     = errors.New("the entry client has the most doors allowed")         // 422 too_many

	ErrExitOffline = errors.New("the exit client isn't connected")
	ErrExitOld     = errors.New("the exit client, or its node, can't take doors yet") // DoorsVersion 0, or an old node
	ErrRefused     = errors.New("the exit client rejected the door's channel")
)

// Store keeps the doors. The tenant comes from ctx; without one, an error.
type Store interface {
	List(ctx context.Context) ([]Door, error)
	ListByClient(ctx context.Context, clientID string) ([]Door, error) // as entry or exit
	Get(ctx context.Context, id string) (*Door, error)                 // nil, nil when unknown
	Insert(ctx context.Context, d *Door) error                         // ErrListenTaken, ErrTooMany
	Update(ctx context.Context, d *Door) (found bool, err error)
	Delete(ctx context.Context, id string) (found bool, err error)
}

// DeviceStore is what a device process may read (Postgres: SECURITY DEFINER functions, phase 3b).
type DeviceStore interface {
	EntryDoors(ctx context.Context, entryClientID string) ([]Door, error)
	Door(ctx context.Context, id string) (*Door, error)
}

// ExitOpener reaches the exit client of a door: the local one in 3a, the peer one in 3b. Errors: ErrExitOffline,
// ErrExitOld, ErrRefused. It sends nothing to a client with DoorsVersion 0.
type ExitOpener interface {
	OpenExit(ctx context.Context, d Door, req sharedoors.ExitOpen) (io.ReadWriteCloser, error)
}

// Limits are [doors] of rportd.conf.
type Limits struct {
	MaxConnections int           // per door; 100
	NewPerSecond   int           // 20
	Burst          int           // 100
	MaxPerClient   int           // doors per entry client; 50
	SetupTimeout   time.Duration // from accept to connected; 30 s
}

// ServiceOptions are what a Service needs.
type ServiceOptions struct {
	Store    Store
	Devices  DeviceStore
	Opener   ExitOpener
	Meter    *metering.Meter          // nil: not metered
	Activity *tunnelactivity.Recorder // nil: not recorded
	Limits   Limits
	Log      *logger.Logger
}

// StatusView is a door's status as the API shows it (task B2 computes it).
type StatusView struct {
	Status, Detail          string
	EntryConfig, ExitConfig string
	Open                    int
}

// Service relays doors' connections and keeps entry clients in sync with their doors.
type Service struct {
	// task C2: the options' store, opener, meter, activity, limits and log
}

// NewService returns the service of the options.
//
// Contract stub: task C2.
func NewService(_ ServiceOptions) (*Service, error) {
	return nil, errNotBuilt
}

// HandleEntryChannel handles a ChannelEntry channel of the authenticated client entry; runs in its own goroutine.
//
// Contract stub: rejects every channel until task C2.
func (s *Service) HandleEntryChannel(_ *clientdata.Client, ch ssh.NewChannel) {
	_ = ch.Reject(ssh.UnknownChannelType, "doors are not built yet")
}

// HandleDenials records the connections that entry refused (DenialsType).
//
// Contract stub: task C2.
func (s *Service) HandleDenials(_ *clientdata.Client, _ sharedoors.Denials) {}

// Sync sends put_doors to the live entry client clientID and keeps its reply.
//
// Contract stub: task C2.
func (s *Service) Sync(_ context.Context, _ string) {}

// Changed syncs the entry client of doorID and ends the connections the door no longer allows.
//
// Contract stub: task C2.
func (s *Service) Changed(_ context.Context, _ string) {}

// Status is d's status as the API shows it.
//
// Contract stub: task B2.
func (s *Service) Status(_ context.Context, _ Door) StatusView {
	return StatusView{}
}
