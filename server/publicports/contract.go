package publicports

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Mode is an organization's choice of public ports. Modes are ordered Off < List < Open.
type Mode string

const (
	Off  Mode = "off"  // no public ports
	List Mode = "list" // every tunnel needs an IP list, none wider than MaxPrefixV4 / MaxPrefixV6
	Open Mode = "open" // as before: a tunnel may be open to any address
)

// Modes are the modes from lowest to highest.
var Modes = []Mode{Off, List, Open}

// ParseMode returns the mode named s.
func ParseMode(s string) (Mode, error) {
	switch m := Mode(s); m {
	case Off, List, Open:
		return m, nil
	}
	return "", fmt.Errorf("unknown public ports mode %q: use off, list or open", s)
}

// Rank orders modes: off 0, list 1, open 2; an unknown mode ranks as off.
func (m Mode) Rank() int {
	switch m {
	case List:
		return 1
	case Open:
		return 2
	}
	return 0
}

// Min is the lower of a and b.
func Min(a, b Mode) Mode {
	if b.Rank() < a.Rank() {
		return b
	}
	return a
}

const (
	MaxPrefixV4 = 8  // an IPv4 entry may be no wider than /8
	MaxPrefixV6 = 32 // an IPv6 entry may be no wider than /32
)

// Error codes of a refused tunnel (I-1) and of the setting's API (I-3).
const (
	ErrCodeOff          = "ERR_CODE_PUBLIC_PORTS_OFF"           // 403
	ErrCodeListRequired = "ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED" // 400
	ErrCodeListTooWide  = "ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE" // 400
	ErrCodeUnknown      = "ERR_CODE_PUBLIC_PORTS_UNKNOWN"       // 503

	ErrCodeConfirm       = "ERR_CODE_PUBLIC_PORTS_CONFIRM"        // 409, with the impact in meta
	ErrCodeAboveMax      = "ERR_CODE_PUBLIC_PORTS_ABOVE_MAX"      // 400
	ErrCodeNodesUpdating = "ERR_CODE_PUBLIC_PORTS_NODES_UPDATING" // 409

	// ErrCodeDeviceRefusesServer is a device that refuses connections made by the server (409).
	ErrCodeDeviceRefusesServer = "ERR_CODE_DEVICE_REFUSES_SERVER"
)

// Messages of the codes, exact. MsgListTooWide takes the entry; MsgDeviceRefusesServer the device's name.
const (
	MsgOff          = "Public ports are off in this organization. Connect with procy forward instead: procy forward DEVICE PORT."
	MsgListRequired = "This organization allows public ports only with an IP list. Add the addresses that may connect."
	MsgListTooWide  = "%s is wider than this organization allows (at most /8 for IPv4, /32 for IPv6)."
	MsgUnknown      = "The server couldn't check this organization's public ports setting. Try again in a minute."

	MsgNodesUpdating       = "Try again when the update is finished."
	MsgDeviceRefusesServer = "%s doesn't accept connections made by the Procy server (its [connections] accept_from_server setting)."
)

// Refusal is why a mode refuses a tunnel. Code is the API error code; returned from the client service it is an
// errors.APIError, so that it crosses nodes as kind api_error with its code (server/peer/protocol.go).
type Refusal struct {
	Code       string
	Message    string
	HTTPStatus int
}

func (r *Refusal) Error() string {
	return r.Message
}

// Refusals of each code, with their status.
var (
	RefusedOff          = &Refusal{Code: ErrCodeOff, Message: MsgOff, HTTPStatus: http.StatusForbidden}
	RefusedListRequired = &Refusal{Code: ErrCodeListRequired, Message: MsgListRequired, HTTPStatus: http.StatusBadRequest}
	RefusedUnknown      = &Refusal{Code: ErrCodeUnknown, Message: MsgUnknown, HTTPStatus: http.StatusServiceUnavailable}
)

// RefusedListTooWide is the refusal of an IP list with entry, wider than allowed.
func RefusedListTooWide(entry string) *Refusal {
	return &Refusal{Code: ErrCodeListTooWide, Message: fmt.Sprintf(MsgListTooWide, entry), HTTPStatus: http.StatusBadRequest}
}

// Why classifies an ACL, for impact lists and openers.
const (
	WhyAllowed = ""
	WhyOff     = "off"
	WhyNoList  = "no_list"
	WhyTooWide = "too_wide"
)

// Setting is an organization's stored choice.
type Setting struct {
	Mode      Mode      `json:"mode"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by"` // username; "" for a migration or a new organization
}

// Store keeps the settings (Postgres and SQLite, stream B).
type Store interface {
	// Get is the setting of the tenant in ctx; false: no row.
	Get(ctx context.Context) (Setting, bool, error)
	// Set stores mode for the tenant in ctx, changed by the user named by.
	Set(ctx context.Context, mode Mode, by string) (Setting, error)
	// Init gives a new organization its first mode; an existing row is kept.
	Init(ctx context.Context, tid tenant.ID, mode Mode) error
}

// Policy is a process's view of the organizations' modes: Effective = Min(stored, Max), no row reads as Open (an
// organization made by a node before this release). Cached per tenant until Expire or Forget, or not at all
// (DontCache).
//
// Each tenant's last mode read is also kept as the fallback of a read that fails (known). Expire (a recheck: nothing
// is known to have changed) keeps it; Forget (the setting changed, or changes may have been missed) drops it, so that
// a mode the setting was just lowered from never answers for it.
type Policy struct {
	max   Mode
	store Store
	log   *logger.Logger

	uncached bool // set before the first use (DontCache)

	mu      sync.Mutex
	cache   map[tenant.ID]Mode
	known   map[tenant.ID]Mode // the last mode read, kept over Expire, dropped by Forget
	gen     uint64             // counts the Expire and Forget calls, so that a read older than one isn't cached
	changes uint64             // counts the Forget calls, so that a read older than one isn't kept as known
}

// NewPolicy reads the settings from store, capped by maxMode ([public_ports] max).
func NewPolicy(store Store, maxMode Mode, log *logger.Logger) *Policy {
	return &Policy{max: maxMode, store: store, log: log, cache: map[tenant.ID]Mode{}, known: map[tenant.ID]Mode{}}
}

// DontCache makes every Effective read the store: for a process that isn't told when the setting changes (a device
// process sees no change feed), where a cached mode would open ports after they were turned off, and refuse them
// after they were turned on. The last mode read stays the fallback of a read that fails. Call it before the first use.
func (p *Policy) DontCache() { p.uncached = true }

// Forget drops tid's cached mode and its fallback: the setting changed (the change feed, a change made by this
// process), or changes may have been missed (a reset of the change feed). "" forgets all.
func (p *Policy) Forget(tid tenant.ID) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gen++
	p.changes++
	if tid == "" {
		p.cache = map[tenant.ID]Mode{}
		p.known = map[tenant.ID]Mode{}
		return
	}
	delete(p.cache, tid)
	delete(p.known, tid)
}

// Expire drops tid's cached mode, so that it is read again, but keeps it as the fallback of a read that fails: a
// recheck with no change known (a device process that sees no change feed). "" expires all.
func (p *Policy) Expire(tid tenant.ID) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gen++
	if tid == "" {
		p.cache = map[tenant.ID]Mode{}
		return
	}
	delete(p.cache, tid)
}

// Max is the most an organization may choose on this server.
func (p *Policy) Max() Mode {
	if p == nil {
		return Open
	}
	return p.max
}

// Closed is a tunnel closed because the mode no longer allows it.
type Closed struct {
	ClientID    string `json:"client_id"`
	ClientName  string `json:"client_name"`
	TunnelID    string `json:"tunnel_id"`
	Port        int    `json:"port"`
	Protocol    string `json:"protocol"`
	ACL         string `json:"acl"`
	Why         string `json:"why"`              // as Why
	Connections int    `json:"open_connections"` // open connections it had
}

// Enforcer closes what a tenant's effective mode no longer allows on this process (stream A).
type Enforcer interface {
	Enforce(ctx context.Context, tid tenant.ID) ([]Closed, error)
}
