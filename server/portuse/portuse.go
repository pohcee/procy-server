// Package portuse records which public ports each organization uses: one row per organization, port and protocol,
// with how often a tunnel was opened on it and how many connections it let in, kept without a time limit. For the
// operators deciding about public ports; organizations don't see it. Recording never blocks or stops a tunnel.
package portuse

import (
	"context"
	"time"

	"github.com/pohcee/procy-server/share/tenant"
)

// Who opened a tunnel (Open.OpenedBy).
const (
	// OpenedByAPI: through the API (a person, the UI, a script).
	OpenedByAPI = "api"
	// OpenedByDevice: the client's own remotes, at connect.
	OpenedByDevice = "device"
	// OpenedByStored: a tunnel kept from the client's previous session, opened again at reconnect.
	OpenedByStored = "stored"
	// OpenedByUnknown: anything else.
	OpenedByUnknown = "unknown"
)

// Protocols of a port.
const (
	ProtocolTCP = "tcp"
	ProtocolUDP = "udp"
)

// Open is a tunnel opened on a public port.
type Open struct {
	Tenant   tenant.ID
	Port     int
	Protocol string // ProtocolTCP or ProtocolUDP
	ClientID string
	Scheme   string
	OpenedBy string // OpenedByAPI, OpenedByDevice, OpenedByStored or OpenedByUnknown ("" is unknown)
	At       time.Time
	// Username is the tunnel's owner ("" for a device's own remotes and kept tunnels): who opened it (openers).
	Username string
	// ACLClass is publicports.Why(Open, acl) at the open: "" (a list no wider than allowed), "no_list" or "too_wide".
	ACLClass string
	// Refused is "" for a port that opened, else the code it was refused with (a device's remote skipped at its
	// connect): recorded as an opener only.
	Refused string
}

// Recorder records the use of public ports.
type Recorder interface {
	// Opened records a tunnel opened on a public port; it never blocks a tunnel, and errors are logged.
	Opened(ctx context.Context, o Open)
	// Used records a connection the port let in; counted in memory, written every DefaultInterval.
	Used(tenant tenant.ID, port int, protocol string, at time.Time)
}

// Item is what a node adds to the row of an organization's port: counts to add and times to merge.
type Item struct {
	// Key is unique per item: a store that has taken it ignores it when it comes again.
	Key              string     `json:"key"`
	Tenant           tenant.ID  `json:"tenant_id"`
	Port             int        `json:"port"`
	Protocol         string     `json:"protocol"`
	TunnelsOpened    int64      `json:"tunnels_opened"`
	Connections      int64      `json:"connections"`
	FirstOpenedAt    *time.Time `json:"first_opened_at"`
	LastOpenedAt     *time.Time `json:"last_opened_at"`
	LastConnectionAt *time.Time `json:"last_connection_at"`
	// ClientID, Scheme and OpenedBy are those of the open at LastOpenedAt ("" without an open).
	ClientID string `json:"client_id"`
	Scheme   string `json:"scheme"`
	OpenedBy string `json:"opened_by"`
}

// Writer stores items, adding their counts to the rows.
type Writer interface {
	Write(ctx context.Context, items []Item) error
}

// Row is an organization's port as the operators read it.
type Row struct {
	Org              string     `json:"org"`
	OrgName          string     `json:"org_name"`
	Port             int        `json:"port"`
	Protocol         string     `json:"protocol"`
	TunnelsOpened    int64      `json:"tunnels_opened"`
	Connections      int64      `json:"connections"`
	FirstOpenedAt    *time.Time `json:"first_opened_at"`
	LastOpenedAt     *time.Time `json:"last_opened_at"`
	LastConnectionAt *time.Time `json:"last_connection_at"`
	LastClientID     string     `json:"last_client_id"`
	LastScheme       string     `json:"last_scheme"`
	OpenedBy         string     `json:"opened_by"`
}

// Limits of Query.Limit.
const (
	DefaultLimit = 50
	MaxLimit     = 500
)

// Query selects rows; zero values don't filter.
type Query struct {
	Org string
	// Since: rows with an open or a connection since then.
	Since  time.Time
	Limit  int // 1 to MaxLimit, DefaultLimit when 0
	Offset int
}

// Reader reads every organization's rows for the operators: newest last connection first (rows without one last,
// by their last open), and how many match.
type Reader interface {
	List(ctx context.Context, q Query) ([]Row, int64, error)
}

func validOpenedBy(s string) string {
	switch s {
	case OpenedByAPI, OpenedByDevice, OpenedByStored:
		return s
	}
	return OpenedByUnknown
}
