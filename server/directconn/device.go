package directconn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/session"
)

const maxName = 100

// Web is a device's direct tunnel: the program on it that web pages of the organization's applications reach.
type Web struct {
	Name string `json:"name"`
	// Target is a loopback address with a port.
	Target  string `json:"target"`
	Enabled bool   `json:"enabled"`
	// ProgramGroup is the group on the device that may read the program's secret; "": the folder's.
	ProgramGroup string `json:"program_group"`
	// Path is how browsers may be connected: session.PathDirect, which "" is too, PathDirectFirst or PathRelay. A token
	// that allows less wins.
	Path string `json:"path"`
	// Application is the ID of the Application that made it; "": an administrator did.
	Application string `json:"application,omitempty"`
}

// Goes says whether the tunnel's browsers may be connected directly, and through the server.
func (w *Web) Goes() (directly, relayed bool) {
	return w.Path != session.PathRelay, w.Path == session.PathRelay || w.Path == session.PathDirectFirst
}

// Device is what is set of one device.
type Device struct {
	ClientID string `json:"-"`
	Web      *Web   `json:"tunnel"` // nil: none
	// Forwarded is a UDP port that the site forwards to the device, for all its direct connections; zero: none.
	Forwarded introduce.Forwarded `json:"forwarded"`
	UpdatedAt time.Time           `json:"-"`
	UpdatedBy string              `json:"-"`
}

// Empty says that nothing is set.
func (d Device) Empty() bool { return d.Web == nil && d.Forwarded.UDPPort == 0 }

// Target is the program that web pages reach now; "": none.
func (d Device) Target() string {
	if d.Web == nil || !d.Web.Enabled {
		return ""
	}
	return d.Web.Target
}

// Validate checks d, writes it as it is kept, and names the first wrong field.
func (d *Device) Validate() error {
	if d.Web != nil {
		w := *d.Web
		w.Name, w.Target, w.ProgramGroup = strings.TrimSpace(w.Name), strings.TrimSpace(w.Target), strings.TrimSpace(w.ProgramGroup)
		if w.Name == "" || utf8.RuneCountInString(w.Name) > maxName {
			return fmt.Errorf("name: 1 to %d characters", maxName)
		}
		if err := introduce.ValidateTarget(w.Target); err != nil {
			return err
		}
		if err := introduce.ValidateGroup(w.ProgramGroup); err != nil {
			return err
		}
		if w.Path == "" {
			w.Path = session.PathDirect
		}
		if _, err := NormalPath(w.Path); err != nil {
			return err
		}
		d.Web = &w
	}
	return d.Forwarded.Validate()
}

// Results of a Check.
const (
	ResultReady       = "ready"       // most browsers can connect
	ResultDepends     = "depends"     // it depends on the browser's network
	ResultUnavailable = "unavailable" // no browser can
	ResultUnknown     = "unknown"     // the check itself failed
)

// Reasons of a Check that isn't ready.
const (
	ReasonOffline      = "offline"           // the device isn't connected to Procy
	ReasonNotSetUp     = "not_set_up"        // it has no direct tunnel, or the tunnel is off
	ReasonUpdateNeeded = "update_needed"     // its Procy client can't yet
	ReasonRefused      = "refused_by_device" // its own configuration doesn't allow it
	ReasonNoKeys       = "no_keys"           // the organization has no key that tokens are signed with
	ReasonProgram      = "program"           // the program doesn't take connections
	ReasonDevice       = "device"            // direct connections don't work on it; Detail
	ReasonNotChecked   = "not_checked"       // no check since the last change
	ReasonNoAnswer     = "no_answer"         // the device didn't answer the check
	ReasonDeviceUDP    = "device_udp"        // the STUN servers don't answer it: UDP is probably blocked there
	ReasonPort         = "port_not_reached"  // the forwarded port can't be reached from outside
	ReasonNetwork      = "network"           // its router uses another port for each destination, or that isn't known
)

// Check is whether browsers can reach a device's tunnel, as far as can be told without one.
type Check struct {
	Result string `json:"result"`
	Reason string `json:"reason,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Program: it takes connections. STUN: the STUN servers answer the device. SamePort: its outside port is the same for
	// every destination. PortReached: the forwarded port was reached from this server. nil: not known.
	Program     *bool `json:"program"`
	STUN        *bool `json:"stun"`
	SamePort    *bool `json:"same_port"`
	PortReached *bool `json:"port_reached"`
	// LastDirect is when a direct connection with the device was made last, whoever had the other end, and LastFailed when
	// one couldn't be.
	LastDirect *time.Time `json:"last_direct_at,omitempty"`
	LastFailed *time.Time `json:"last_failed_at,omitempty"`
	At         time.Time  `json:"checked_at"`
}

// Report is what a device said last.
type Report struct {
	ClientID  string
	State     *introduce.State // nil: never
	StateAt   time.Time
	Checked   *Check // nil: never
	CheckedAt time.Time
}

// DeviceStore keeps the settings of devices, each in the organization of ctx.
type DeviceStore interface {
	// Device returns the device's; an Empty one when nothing is set.
	Device(ctx context.Context, clientID string) (Device, error)
	Devices(ctx context.Context) ([]Device, error)
	// SetDevice replaces it, as Validate made it; an Empty one is deleted. ErrNoDevice without the device.
	SetDevice(ctx context.Context, d Device, by string) (Device, error)
	// Reports returns those of the devices with one; of only the given ones, if any.
	Reports(ctx context.Context, clientIDs ...string) (map[string]Report, error)
	SaveState(ctx context.Context, clientID string, s introduce.State) error
	SaveCheck(ctx context.Context, clientID string, c Check) error
}

// ErrNoDevice: there is no such device in the organization.
var ErrNoDevice = errors.New("no such device")

// DeviceRow is a Device as both databases have it.
type DeviceRow struct {
	ClientID  string    `db:"client_id"`
	Setting   []byte    `db:"setting"`
	UpdatedAt time.Time `db:"updated_at"`
	UpdatedBy string    `db:"updated_by"`
}

// Decode returns the row's device.
func (r DeviceRow) Decode() (Device, error) {
	d := Device{}
	if err := json.Unmarshal(r.Setting, &d); err != nil {
		return Device{}, fmt.Errorf("direct connections: the stored setting of %s: %w", r.ClientID, err)
	}
	if d.Web != nil && d.Web.Path == "" { // from before there was a choice
		d.Web.Path = session.PathDirect
	}
	d.ClientID, d.UpdatedAt, d.UpdatedBy = r.ClientID, r.UpdatedAt.UTC(), r.UpdatedBy
	return d, nil
}

// ReportRow is a Report as both databases have it.
type ReportRow struct {
	ClientID  string     `db:"client_id"`
	State     string     `db:"state"`
	StateAt   *time.Time `db:"state_at"`
	Checked   string     `db:"checked"`
	CheckedAt *time.Time `db:"checked_at"`
}

// Decode returns the row's report; what can't be read is left out.
func (r ReportRow) Decode() Report {
	out := Report{ClientID: r.ClientID}
	var s introduce.State
	if r.StateAt != nil && json.Unmarshal([]byte(r.State), &s) == nil {
		out.State, out.StateAt = &s, r.StateAt.UTC()
	}
	var c Check
	if r.CheckedAt != nil && json.Unmarshal([]byte(r.Checked), &c) == nil {
		out.Checked, out.CheckedAt = &c, r.CheckedAt.UTC()
	}
	return out
}

// NormalPath is a path of people's connections as it is kept; "" is session.PathRelay.
func NormalPath(p string) (string, error) {
	switch p {
	case "":
		return session.PathRelay, nil
	case session.PathRelay, session.PathDirectFirst, session.PathDirect:
		return p, nil
	}
	return "", fmt.Errorf("path: %q isn't %s, %s or %s", p, session.PathRelay, session.PathDirectFirst, session.PathDirect)
}
