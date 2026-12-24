// Package accessrequests is time-limited access that an organization's approvers grant (pohcee/procy#46).
//
// An administrator turns it on for a client group (a Policy). For a device in such a group, a person who isn't an
// administrator may use the device only while an approval of their Request runs: for the whole device, or for one
// service on it (host:port as the device dials it). The Manager decides requests, and is asked by every
// access check of the server (clients.AccessGate).
package accessrequests

import (
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/share/i18n"
)

// States of a request. An approved request is running while it hasn't ended and its end time hasn't come.
const (
	StatePending   = "pending"
	StateApproved  = "approved"
	StateDenied    = "denied"
	StateCancelled = "cancelled" //nolint:misspell // the stored and API value
	StateExpired   = "expired"
)

// Why an approval ended.
const (
	EndExpired = "expired" // its time was up
	EndRevoked = "revoked" // an approver ended it
	EndEnded   = "ended"   // the requester ended it
	EndRemoved = "removed" // the requester left the organization, or the device was deleted or moved to another
)

// Limits.
const (
	MinMinutes        = 5
	MaxMinutes        = 7 * 24 * 60
	DefaultMaxMinutes = 4 * 60
	MaxReason         = 500
	MaxComment        = 500
	// MaxPending is how many requests of one person may wait for a decision at once, MaxPerDay how many they may
	// make in 24 hours.
	MaxPending = 10
	MaxPerDay  = 30
	// PendingFor is how long a request waits for a decision.
	PendingFor = 24 * time.Hour
)

// SystemName is who the audit log names for what the server does by itself: an approval that ran out, a request
// nobody decided, the requests ended for a member or device that went away. No user can have it.
const SystemName = "(procy-server)"

// ErrCodeRequired is the API error code of a use that needs an approved request.
const ErrCodeRequired = clients.ErrCodeAccessRequestRequired

// ErrCodeNodesUpdating is the API error code (409) of turning the setting on while it couldn't be enforced
// everywhere: a server of an earlier release runs, or the device processes may not read the setting yet.
const ErrCodeNodesUpdating = "ERR_CODE_NODES_UPDATING"

var (
	// ErrNotFound: no such request, or not one of this organization.
	ErrNotFound = errors.New("there is no such access request")
	// ErrConflict: the request isn't in a state that allows the change (decided, ended, expired meanwhile).
	ErrConflict = errors.New("the access request was changed meanwhile")
	// ErrWider: an approval can't be for more than was asked.
	ErrWider = errors.New("an approval can't be for more than was asked")
)

// Policy is the setting of one client group: its devices need an approved request.
type Policy struct {
	GroupID string `json:"group_id" db:"group_id"`
	// ApproverGroup is a user group whose members may approve besides the administrators; "" for none.
	ApproverGroup string `json:"approver_group" db:"approver_group"`
	MaxMinutes    int    `json:"max_minutes" db:"max_minutes"`
	// RecordedTerminalOnly: approvals for the group's devices are of recorded sessions only, of RecordedKind. The name
	// is release 2's, which reads it as recorded terminals only and doesn't know RecordedKind.
	RecordedTerminalOnly bool `json:"recorded_terminal_only" db:"recorded_terminal_only"`
	// RecordedKind is the kind of recorded sessions the group allows (Recorded): KindRecordedTerminal,
	// KindRecordedDesktop or KindRecordedSession; "" with RecordedTerminalOnly is KindRecordedTerminal (as release 2
	// set it). The stores return it as Recorded says.
	RecordedKind string    `json:"recorded_kind" db:"recorded_kind"`
	UpdatedAt    time.Time `json:"updated_at" db:"updated_at"`
	// KeepRecorded (Store.SetPolicy): neither RecordedTerminalOnly nor RecordedKind was given (a client of release 1),
	// so a stored policy keeps both, and a new one is off. KeepKind: only RecordedTerminalOnly was given (a client of
	// release 2), so a stored policy that was on keeps its kind, and one turned on is of recorded terminals. The store
	// decides them in its upsert and returns the values in effect.
	KeepRecorded bool   `json:"-" db:"-"`
	KeepKind     bool   `json:"-" db:"-"`
	UpdatedBy    string `json:"updated_by" db:"updated_by"`
}

// Recorded is the kind of the approvals the group allows: "" when it doesn't require recorded sessions.
func (p Policy) Recorded() string {
	switch {
	case !p.RecordedTerminalOnly:
		return ""
	case p.RecordedKind == "":
		return KindRecordedTerminal
	}
	return p.RecordedKind
}

// Validate checks p and fills in the default maximum.
func (p *Policy) Validate() error {
	if strings.TrimSpace(p.GroupID) == "" {
		return errors.New("the client group is missing")
	}
	if p.MaxMinutes == 0 {
		p.MaxMinutes = DefaultMaxMinutes
	}
	if p.MaxMinutes < MinMinutes || p.MaxMinutes > MaxMinutes {
		return fmt.Errorf("the longest approval must be between %d minutes and %d days", MinMinutes, MaxMinutes/(24*60))
	}
	if p.RecordedKind != "" && !IsRecordedKind(p.RecordedKind) {
		return fmt.Errorf("the recorded kind is %q, %q or %q", KindRecordedTerminal, KindRecordedDesktop, KindRecordedSession)
	}
	if p.RecordedKind != "" && !p.RecordedTerminalOnly {
		return errors.New("a recorded kind needs recorded sessions only")
	}
	p.ApproverGroup = strings.TrimSpace(p.ApproverGroup)
	if len([]rune(p.ApproverGroup)) > 150 || strings.IndexFunc(p.ApproverGroup, unicode.IsControl) >= 0 {
		return errors.New("the approver group isn't a valid user group name")
	}
	return nil
}

// Service is one service on a device: host:port as the device dials it.
type Service struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

func (s Service) String() string { return net.JoinHostPort(s.Host, fmt.Sprint(s.Port)) }

// Matches reports whether a connection to host:port is this service. The loopback names count as one host.
func (s Service) Matches(host string, port int) bool {
	return port == s.Port && sameHost(s.Host, host)
}

func sameHost(a, b string) bool {
	return normalHost(a) == normalHost(b)
}

func normalHost(h string) string {
	h = strings.ToLower(strings.Trim(strings.TrimSpace(h), "[]"))
	switch h {
	case "", "localhost", "127.0.0.1", "::1":
		return "localhost"
	}
	return h
}

// Request is one person's request for access to a device, or a service on it.
type Request struct {
	ID          string `json:"id"`
	ClientID    string `json:"client_id"`
	RequestedBy string `json:"requested_by"`
	// Kind is KindDevice or a recorded kind (KindRecordedTerminal, KindRecordedDesktop, KindRecordedSession); another
	// (of a newer server) allows nothing (Allows).
	Kind    string   `json:"kind"`
	Service *Service `json:"service"` // nil: the whole device (or, for a recorded kind, any SSH or RDP server it reaches)
	Reason  string   `json:"reason"`
	// Minutes is how long the request asked for, and, once approved, how long the approver gave.
	Minutes int `json:"minutes"`
	// AskedMinutes is how long the request asked for, also after an approver gave less (Minutes).
	AskedMinutes int        `json:"asked_minutes"`
	State        string     `json:"state"`
	CreatedAt    time.Time  `json:"created_at"`
	DecidedBy    string     `json:"decided_by"`
	DecidedAt    *time.Time `json:"decided_at"`
	Comment      string     `json:"comment"`
	StartsAt     *time.Time `json:"starts_at"`
	EndsAt       *time.Time `json:"ends_at"`
	EndedAt      *time.Time `json:"ended_at"`
	EndedBy      string     `json:"ended_by"`
	EndReason    string     `json:"end_reason"`
	FirstUsedAt  *time.Time `json:"first_used_at"`
}

// Running reports whether the approval runs at now (by the clock of now).
func (r *Request) Running(now time.Time) bool {
	return r.State == StateApproved && r.EndedAt == nil && r.EndsAt != nil && now.Before(*r.EndsAt)
}

// Covers reports whether the approval is for use, by its scope.
func (r *Request) Covers(service *Service) bool {
	if r.Service == nil {
		return true // the whole device
	}
	return service != nil && r.Service.Matches(service.Host, service.Port)
}

// Grant is a running approval, with what is left of it by the store's clock.
type Grant struct {
	Request
	Remaining time.Duration
}

// Ask is what a person asks for.
type Ask struct {
	ClientID string `json:"client_id"`
	// Kind is KindDevice or a recorded kind; "" is KindDevice, or the recorded kind a policy requires (RequiredKind).
	Kind    string   `json:"kind"`
	Service *Service `json:"service"`
	Reason  string   `json:"reason"`
	Minutes int      `json:"minutes"`
}

// Validate checks a, against the longest approval max.
func (a *Ask) Validate(maxMinutes int) error {
	a.Reason = strings.TrimSpace(a.Reason)
	switch {
	case a.ClientID == "":
		return errors.New("the device is missing")
	case a.Reason == "":
		return errors.New("say why you need access")
	case len([]rune(a.Reason)) > MaxReason:
		return fmt.Errorf("the reason is longer than %d characters", MaxReason)
	case a.Minutes < MinMinutes:
		return fmt.Errorf("ask for at least %d minutes", MinMinutes)
	case a.Minutes > maxMinutes:
		return fmt.Errorf("an approval for this device lasts at most %s", FormatMinutes(maxMinutes))
	case a.Kind != "" && !KnownKind(a.Kind):
		return fmt.Errorf("ask for %q, %q, %q or %q", KindDevice, KindRecordedTerminal, KindRecordedDesktop, KindRecordedSession)
	}
	if a.Service != nil {
		a.Service.Host = strings.TrimSpace(a.Service.Host)
		if a.Service.Host == "" {
			a.Service.Host = "127.0.0.1"
		}
		if a.Service.Port < 1 || a.Service.Port > 65535 {
			return errors.New("the port of the service must be between 1 and 65535")
		}
		if !validHost(a.Service.Host) {
			return errors.New("the host of the service must be a hostname or an IP address")
		}
	}
	return nil
}

// validHost reports whether h is an IP address (IPv6 with or without brackets) or a hostname: labels of letters,
// digits, hyphens and underscores, at most 253 characters.
func validHost(h string) bool {
	if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil {
		return true
	}
	if len(h) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(h, "."), ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

// FormatMinutes writes a duration of minutes for people: "4 hours", "1 day 2 hours", "90 minutes".
func FormatMinutes(m int) string { return duration(i18n.English, m) }

// duration is FormatMinutes in l.
func duration(l i18n.Lang, m int) string {
	switch {
	case m%(24*60) == 0:
		return i18n.N(l, "%d day", "%d days", m/(24*60))
	case m%60 == 0:
		return i18n.N(l, "%d hour", "%d hours", m/60)
	}
	return i18n.N(l, "%d minute", "%d minutes", m)
}

// Gating is what decides whether devices need approval: the organization's policies, and the groups with a policy
// each device is a member of (client ID → group IDs, sorted). A device is a member of a group once it has matched it;
// it stays one, also after what it reports no longer matches, until an administrator releases it or the policy is
// turned off.
type Gating struct {
	Policies []Policy
	Held     map[string][]string
}

// Member is a device's membership of a group that needs approval.
type Member struct {
	GroupID  string     `json:"group_id" db:"group_id"`
	ClientID string     `json:"client_id" db:"client_id"`
	Since    time.Time  `json:"since" db:"since"`
	LeftAt   *time.Time `json:"left_at" db:"left_at"` // when the server saw it no longer match; nil while it does
	// ClientAuthID is the device's credential when it became a member; AuthShared, whether another device that isn't
	// held in the group already used it then. While it wasn't shared, a new client ID that signs in with it is held
	// too (ViaAuth): it can be the same machine under a new ID.
	ClientAuthID string `json:"client_auth_id" db:"client_auth_id"`
	AuthShared   bool   `json:"auth_shared" db:"auth_shared"`
	ViaAuth      bool   `json:"via_auth" db:"via_auth"`
	// Released: an administrator let the device go. The row stays, so that its credential doesn't hold it again;
	// matching the group again makes it a member again.
	Released bool `json:"-" db:"released"`
	// What the sweep told about it: the day (YYYY-MM-DD, UTC) of the last mail, and the audit entries of a day.
	MailedOn   string `json:"-" db:"mailed_on"`
	AuditDay   string `json:"-" db:"audit_day"`
	AuditCount int    `json:"-" db:"audit_count"`
}

// MemberColumns are the columns of a Member, for both stores.
const MemberColumns = `group_id, client_id, since, left_at, client_auth_id, auth_shared, via_auth, released, mailed_on,
	audit_day, audit_count`

// heldIn reports whether g holds clientID in groupID.
func (g Gating) heldIn(clientID, groupID string) bool {
	for _, id := range g.Held[clientID] {
		if id == groupID {
			return true
		}
	}
	return false
}

// HeldFrom builds Gating.Held from memberships.
func HeldFrom(members []Member) map[string][]string {
	out := map[string][]string{}
	for _, m := range members {
		out[m.ClientID] = append(out[m.ClientID], m.GroupID)
	}
	for _, ids := range out {
		sort.Strings(ids)
	}
	return out
}
