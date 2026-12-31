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
	"github.com/pohcee/procy-server/share/session"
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
	// Path is how its connections go: session.PathRelay ("" too) through the server, session.PathDirectFirst directly
	// between the two devices when that works, session.PathDirect only directly.
	Path string `json:"path" db:"path"`
	// EntryClientIDs and ExitClientIDs are all its entry and exit devices, in order (failover, PROTOCOL.md section
	// 7); the first of each is EntryClientID and ExitClientID. Stored apart (door_members): read them with Entries
	// and Exits, which also answer for a door read without them.
	EntryClientIDs []string `json:"entry_client_ids" db:"-"`
	ExitClientIDs  []string `json:"exit_client_ids" db:"-"`

	// ProfileID is the device profile that made the door (server/deviceprofiles) and changes it, of its tunnel
	// ProfileTunnelID for the device ProfileClientID; "" for one that people keep. Set once, by Insert.
	ProfileID       string `json:"profile_id,omitempty" db:"profile_id"`
	ProfileTunnelID string `json:"profile_tunnel_id,omitempty" db:"profile_tunnel_id"`
	ProfileClientID string `json:"profile_client_id,omitempty" db:"profile_client_id"`
}

// MaxNameLength is the most characters of a door's name.
const MaxNameLength = 100

// MaxDevices is the most entry devices, and the most exit devices, of one door.
const MaxDevices = 8

// Entries are d's entry devices, the first first.
func (d Door) Entries() []string { return members(d.EntryClientID, d.EntryClientIDs) }

// Exits are d's exit devices in the order in which entries try them.
func (d Door) Exits() []string { return members(d.ExitClientID, d.ExitClientIDs) }

// members is the list of one role: all when its first is first; else only first, which was changed without the list
// (as Validate makes it).
func members(first string, all []string) []string {
	if len(all) == 0 || all[0] != first {
		return []string{first}
	}
	return all
}

// IsEntry reports whether client id is one of d's entries.
func (d Door) IsEntry(id string) bool { return id != "" && slices.Contains(d.Entries(), id) }

// IsExit reports whether client id is one of d's exits.
func (d Door) IsExit(id string) bool { return id != "" && slices.Contains(d.Exits(), id) }

// HasDevice reports whether client id is one of d's devices.
func (d Door) HasDevice(id string) bool { return d.IsEntry(id) || d.IsExit(id) }

// Grouped reports whether d has more than one entry or more than one exit.
func (d Door) Grouped() bool { return len(d.Entries()) > 1 || len(d.Exits()) > 1 }

// Via is d as one connection uses it: from entry to exit ("": d's first), with no other devices.
func (d Door) Via(entry, exit string) Door {
	if exit == "" {
		exit = d.ExitClientID
	}
	d.EntryClientID, d.ExitClientID = entry, exit
	d.EntryClientIDs, d.ExitClientIDs = nil, nil
	return d
}

// Member is a door's device after the first of its role (table door_members).
type Member struct {
	DoorID   string `db:"door_id"`
	ClientID string `db:"client_id"`
	Role     string `db:"role"`     // RoleEntry or RoleExit
	Position int    `db:"position"` // 1, 2, …: the place in Entries or Exits
}

// Roles of a Member.
const (
	RoleEntry = "entry"
	RoleExit  = "exit"
)

// Extras are d's devices after the first of each role, as stored.
func (d Door) Extras() []Member {
	var out []Member
	for i, id := range d.Entries()[1:] {
		out = append(out, Member{DoorID: d.ID, ClientID: id, Role: RoleEntry, Position: i + 1})
	}
	for i, id := range d.Exits()[1:] {
		out = append(out, Member{DoorID: d.ID, ClientID: id, Role: RoleExit, Position: i + 1})
	}
	return out
}

// WithMembers sets the lists of each door of list from its members as stored (any order), the first of each role
// first.
func WithMembers(list []Door, ms []Member) {
	slices.SortFunc(ms, func(a, b Member) int { return a.Position - b.Position })
	for i := range list {
		d := &list[i]
		d.EntryClientIDs, d.ExitClientIDs = []string{d.EntryClientID}, []string{d.ExitClientID}
		for _, m := range ms {
			if m.DoorID != d.ID {
				continue
			}
			switch {
			case m.Role == RoleEntry && !slices.Contains(d.EntryClientIDs, m.ClientID):
				d.EntryClientIDs = append(d.EntryClientIDs, m.ClientID)
			case m.Role == RoleExit && !slices.Contains(d.ExitClientIDs, m.ClientID):
				d.ExitClientIDs = append(d.ExitClientIDs, m.ClientID)
			}
		}
	}
}

// Validate normalizes d and checks it: an errors.APIError (server/api/errors) with status 400 whose message starts
// with the field's JSON name; the same client as entry and exit is refused. The ID and the times aren't checked.
func (d *Door) Validate() error {
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" || utf8.RuneCountInString(d.Name) > MaxNameLength {
		return invalid("name", "1 to %d characters", MaxNameLength)
	}
	var err error
	if d.EntryClientID, d.EntryClientIDs, err = memberList(d.EntryClientID, d.EntryClientIDs); err != nil {
		return invalid("entry_client_ids", "%v", err)
	}
	if d.EntryClientID == "" {
		return invalid("entry_client_id", "required")
	}
	if d.ExitClientID, d.ExitClientIDs, err = memberList(d.ExitClientID, d.ExitClientIDs); err != nil {
		return invalid("exit_client_ids", "%v", err)
	}
	if d.ExitClientID == "" {
		return invalid("exit_client_id", "required")
	}
	if d.ExitClientID == d.EntryClientID {
		return invalid("exit_client_id", "the exit device must be another device than the entry device")
	}
	for _, id := range d.ExitClientIDs {
		if slices.Contains(d.EntryClientIDs, id) {
			return invalid("exit_client_ids", "the device %s can't be an entry and an exit of the same tunnel", id)
		}
	}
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
	switch d.Path {
	case "":
		d.Path = session.PathRelay
	case session.PathRelay, session.PathDirectFirst, session.PathDirect:
	default:
		return invalid("path", "%q isn't %s, %s or %s", d.Path, session.PathRelay, session.PathDirectFirst, session.PathDirect)
	}
	return nil
}

// memberList is the list of one role: all when first is unset or all's first; else only first (the list is of a
// door whose first device was changed without it). Each once, none empty, at most MaxDevices.
func memberList(first string, all []string) (string, []string, error) {
	if first != "" && (len(all) == 0 || all[0] != first) {
		all = []string{first}
	}
	if len(all) == 0 {
		return "", nil, nil
	}
	out := make([]string, 0, len(all))
	for _, id := range all {
		if id == "" {
			return "", nil, errors.New("a device ID is empty")
		}
		if slices.Contains(out, id) {
			return "", nil, fmt.Errorf("the device %s is listed twice", id)
		}
		out = append(out, id)
	}
	if len(out) > MaxDevices {
		return "", nil, fmt.Errorf("at most %d devices", MaxDevices)
	}
	return out[0], out, nil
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
	ErrListenTaken = errors.New("the entry device already has a tunnel on this address") // 409 listen_taken
	// ErrProfileHas: the profile made its tunnel for this device already
	ErrProfileHas = errors.New("the device profile has this tunnel already")
	ErrTooMany    = errors.New("the entry device has the most tunnels to other devices allowed") // 422 too_many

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
	// UpdateFrom is Update of the door as it was at was (its UpdatedAt): not found when it changed since.
	UpdateFrom(ctx context.Context, d *Door, was time.Time) (found bool, err error)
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
	EntryConfig, ExitConfig string // of the first entry and the first exit
	Open                    int
	OpenDirect              int            // those of Open that go directly between the two devices
	Devices                 []DeviceStatus // each device of the door: its entries, then its exits
}
