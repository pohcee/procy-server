// Package doors keeps the tunnels between devices (doors) of each organization, tells their entry clients about them, and relays their
// connections between the entry and the exit client without reading them. The wire is share/doors; its
// PROTOCOL.md is the authority.
package doors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/tenant"
)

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

// MaxNameLength is the most characters of a door's name.
const MaxNameLength = 100

// Validate normalizes d and checks it: an errors.APIError (server/api/errors) with status 400 whose message starts
// with the field's JSON name; the same client as entry and exit is refused. The ID and the times aren't checked.
func (d *Door) Validate() error {
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" || utf8.RuneCountInString(d.Name) > MaxNameLength {
		return invalid("name", "1 to %d characters", MaxNameLength)
	}
	if d.EntryClientID == "" {
		return invalid("entry_client_id", "required")
	}
	if d.ExitClientID == "" {
		return invalid("exit_client_id", "required")
	}
	if d.ExitClientID == d.EntryClientID {
		return invalid("exit_client_id", "the exit device must be another device than the entry device")
	}
	var err error
	if d.Listen, err = NormalizeAddress(d.Listen); err != nil {
		return invalid("listen", "%v", err)
	}
	if a, _ := sharedoors.ParseAddress(d.Listen); a.Host != "" {
		if _, ok := a.IP(); !ok {
			return invalid("listen", "%q: the entry device listens on one of its own IP addresses, not a name", d.Listen)
		}
	}
	if d.Target, err = NormalizeAddress(d.Target); err != nil {
		return invalid("target", "%v", err)
	}
	if d.Sources, err = NormalizeSources(d.Sources); err != nil {
		return invalid("sources", "%v", err)
	}
	return nil
}

func invalid(field, format string, args ...any) error {
	return errors2.APIError{Message: field + ": " + fmt.Sprintf(format, args...), HTTPStatus: http.StatusBadRequest,
		ErrCode: "invalid_door"}
}

// NormalizeAddress returns s in the normal form of share/doors.Address (ParseAddress, which the entry and exit
// clients use): one host and one port, IPv6 in brackets, IPs in netip form (::ffff:a.b.c.d is a.b.c.d), names in
// lower case; no port 0, no CIDR, no empty host, no zone.
func NormalizeAddress(s string) (string, error) {
	a, err := sharedoors.ParseAddress(s)
	if err != nil {
		return "", err
	}
	return a.String(), nil
}

// NormalizeSources returns the allowed sources in the normal form of share/doors.ParseSources: at least one; each an
// address (a /32 or /128) or a CIDR, masked, IPv4-mapped addresses as IPv4; duplicates dropped. 0.0.0.0/0, ::/0 and
// names are refused.
func NormalizeSources(in []string) ([]string, error) {
	p, err := sharedoors.ParseSources(in)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(p))
	for _, t := range sharedoors.SourceStrings(p) {
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out, nil
}

// Errors of the stores and the openers.
var (
	ErrListenTaken = errors.New("the entry device already has a tunnel on this address")          // 409 listen_taken
	ErrTooMany     = errors.New("the entry device has the most tunnels to other devices allowed") // 422 too_many

	ErrExitOffline = errors.New("the exit device isn't connected")
	ErrExitOld     = errors.New("the exit device's client, or its node, can't take tunnels between devices yet") // a client or a node before doors
	// ErrExitNotReady: new enough, but it doesn't take doors now ([doors] off, or no readable device.key)
	ErrExitNotReady = errors.New("the exit device takes no tunnels between devices now: see [doors] in its rport.conf and its device.key")
	ErrRefused      = errors.New("the exit device rejected the tunnel's channel")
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

// Forgetter is a DeviceStore that keeps what it read for a while. Forget drops what it keeps of door doorID of tid, also
// in the lists of entry clients: what is read afterwards comes from the database. Service.Changed calls it first.
type Forgetter interface {
	Forget(tid tenant.ID, doorID string)
}

// ExitOpener reaches the exit client of a door: the local one in 3a, the peer one in 3b. Errors: ErrExitOffline,
// ErrExitOld, ErrExitNotReady, ErrRefused. It sends nothing to a client with DoorsVersion 0. ctx bounds the opening, not the stream.
// source is the LAN machine, which the exit's node checks again; the exit client isn't told.
type ExitOpener interface {
	OpenExit(ctx context.Context, d Door, source netip.Addr, req sharedoors.ExitOpen) (io.ReadWriteCloser, error)
}

// Limits are [doors] of rportd.conf.
type Limits struct {
	MaxConnections int           // per door; 100
	NewPerSecond   int           // 20
	Burst          int           // 100
	MaxPerClient   int           // doors per entry client; 50
	SetupTimeout   time.Duration // from accept to connected; 30 s
}

// StatusView is a door's status as the API shows it (task B2 computes it).
type StatusView struct {
	Status, Detail          string
	EntryConfig, ExitConfig string
	Open                    int
}
