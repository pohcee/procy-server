// Package doors keeps the local doors of each organization, tells their entry clients about them, and relays their
// connections between the entry and the exit client without reading them. The wire is share/doors; its
// PROTOCOL.md is the authority.
package doors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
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
		return invalid("exit_client_id", "the exit must be another device than the entry")
	}
	var err error
	if d.Listen, err = NormalizeAddress(d.Listen); err != nil {
		return invalid("listen", "%v", err)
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

// hostName is a DNS name in lower case.
var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

// NormalizeAddress returns s in the normal form of share/doors.Address: one host and one port, IPv6 in brackets,
// IPs in netip form (::ffff:a.b.c.d is a.b.c.d), names in lower case; no port 0, no CIDR, no empty host, no zone.
//
// It follows share/doors.ParseAddress (task A1), which the entry and exit clients use; when that is merged, this
// becomes ParseAddress(s).String().
func NormalizeAddress(s string) (string, error) {
	host, portText, err := net.SplitHostPort(s)
	if err != nil {
		return "", fmt.Errorf("%q isn't host:port (IPv6 in brackets)", s)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 || portText != strconv.Itoa(port) {
		return "", fmt.Errorf("%q: the port must be 1 to 65535", s)
	}
	if host == "" {
		return "", fmt.Errorf("%q has no host", s)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" {
			return "", fmt.Errorf("%q: zones aren't allowed", s)
		}
		return netip.AddrPortFrom(ip.Unmap(), uint16(port)).String(), nil
	}
	name := strings.ToLower(host)
	if len(name) > 253 || !hostName.MatchString(name) {
		return "", fmt.Errorf("%q: the host must be an IP address or a name", s)
	}
	return net.JoinHostPort(name, portText), nil
}

// NormalizeSources returns the allowed sources in normal form: at least one; each an address (a /32 or /128) or a
// CIDR, masked, IPv4-mapped addresses as IPv4; duplicates dropped. 0.0.0.0/0, ::/0 (any prefix of length 0) and
// names are refused. It follows share/doors.ParseSources (task A1).
func NormalizeSources(in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, errors.New("at least one address or CIDR")
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		var p netip.Prefix
		if ip, err := netip.ParseAddr(s); err == nil && ip.Zone() == "" {
			ip = ip.Unmap()
			p = netip.PrefixFrom(ip, ip.BitLen())
		} else if p, err = netip.ParsePrefix(s); err == nil {
			ip := p.Addr()
			if ip.Is4In6() && p.Bits() >= 96 {
				p = netip.PrefixFrom(ip.Unmap(), p.Bits()-96)
			}
			p = p.Masked()
		} else {
			return nil, fmt.Errorf("%q isn't an IP address or CIDR", s)
		}
		if p.Bits() == 0 {
			return nil, fmt.Errorf("%q would allow everyone; name the network", s)
		}
		if t := p.String(); !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out, nil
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
