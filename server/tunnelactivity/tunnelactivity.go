// Package tunnelactivity records who connected to which tunnel, through which node, and with what outcome
// (spec: docs/superpowers/specs/2026-11-28-tunnel-activity-design.md in pohcee/procy). Only addresses, ports,
// counts and timing are kept, never anything from inside a connection.
package tunnelactivity

import (
	"context"
	"time"

	"github.com/pohcee/procy-server/share/tenant"
)

// Status is the outcome of a connection attempt.
type Status string

const (
	// StatusAllowed: the ACL let the connection in (it may still be open).
	StatusAllowed Status = "allowed"
	// StatusDenied: the tunnel's ACL turned the source away. Denials are grouped per tunnel, source IP and minute.
	StatusDenied Status = "denied"
	// StatusFailed: allowed, but the node couldn't reach the tunnel's target through the device.
	StatusFailed Status = "failed"
)

// Protocol is how the connection reached the tunnel.
type Protocol string

const (
	ProtocolTCP Protocol = "tcp"
	ProtocolUDP Protocol = "udp" // a flow: datagrams from one source address, ended after FlowIdle without any
	// ProtocolProxy is a TCP connection to the tunnel's HTTPS proxy (RDP, VNC, HTTP through the browser).
	ProtocolProxy Protocol = "proxy"
	// ProtocolConnect is a person's connection through a sign-in (procy forward, procy connect): no public port
	// (LocalPort 0, TunnelID ""), Scheme from the request, Remote host:port.
	ProtocolConnect Protocol = "connect"
	// ProtocolDoor is a connection through a tunnel between devices (share/doors): from a LAN machine to the entry client,
	// encrypted client to client, recorded once by the entry's node with Encryption EncryptionDevice.
	ProtocolDoor Protocol = "door"
)

// Values of Connection.Encryption.
const (
	// EncryptionDevice: encrypted from the person's computer to the device; the server relays it unread.
	EncryptionDevice = "device"
	// EncryptionServer: readable on the server (a browser terminal, a drive, a device before procy-connect).
	EncryptionServer = "server"
	// "": a public port.
)

// PathDirect is the Path of a connection that doesn't go through the server.
const PathDirect = "direct"

// FlowIdle ends a UDP flow.
const FlowIdle = 2 * time.Minute

// DenyWindow is how long denied attempts of one source to one tunnel are grouped into one row.
const DenyWindow = time.Minute

// Retention is how long connections are kept.
const Retention = 30 * 24 * time.Hour

// Connection is one connection, flow or proxied connection to a tunnel, or a group of denied attempts. A node
// writes it when it opens (EndedAt nil) and again, with the same Key, when it ends.
type Connection struct {
	Key           string     `json:"key"` // unique per tenant, made by the node; writes with the same key update one row
	TenantID      tenant.ID  `json:"tenant_id"`
	NodeID        string     `json:"node_id"`
	ClientID      string     `json:"client_id"`
	TunnelID      string     `json:"tunnel_id"`
	Protocol      Protocol   `json:"protocol"`
	Scheme        string     `json:"scheme"`
	LocalPort     int        `json:"local_port"` // the tunnel's public port on the node
	Remote        string     `json:"remote"`     // the target on the device's side, host:port
	SourceIP      string     `json:"source_ip"`
	SourcePort    int        `json:"source_port"` // 0 for grouped denials
	Status        Status     `json:"status"`
	Reason        string     `json:"reason"` // why denied or failed, short
	Attempts      int        `json:"attempts"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at"`
	BytesToDevice int64      `json:"bytes_to_device"`
	BytesToUser   int64      `json:"bytes_to_user"`
	Username      string     `json:"username"`   // who opened it through a sign-in; "" for a public port
	Encryption    string     `json:"encryption"` // EncryptionDevice, EncryptionServer, or "" for a public port
	// Path is PathDirect for a connection whose bytes go directly between its two ends (share/direct), which count them; ""
	// through the server.
	Path string `json:"path"`
}

// Writer stores connections (an upsert by tenant and key: a write that has EndedAt is never undone by one that
// doesn't). Implementations: the device outbox, ingest_tunnel_connections directly, SQLite.
type Writer interface {
	Write(ctx context.Context, cs []Connection) error
}

// State is what a reader derives from a stored connection.
type State string

const (
	StateActive State = "active" // not ended, and the node that holds it has been running since it started
	StateClosed State = "closed"
	StateLost   State = "lost" // not ended, but its node restarted or went away
)

// Filter selects connections for List; the tenant comes from the context. Zero values don't filter.
type Filter struct {
	ClientID string
	TunnelID string
	NodeID   string
	SourceIP string
	Username string // who opened it through a sign-in
	Status   []Status
	State    State
	Since    time.Time
	Until    time.Time
	Limit    int // 1 to 500, default 50
	Offset   int
}

// Entry is a connection as the API lists it.
type Entry struct {
	Connection
	State      State  `json:"state"`
	ClientName string `json:"client_name"`
	// SourceFamiliar: the source had an API session with the organization or signed in to it in the last 30 days;
	// nil: unknown.
	SourceFamiliar *bool `json:"source_familiar"`
}

// NodeCount is the activity through one node.
type NodeCount struct {
	NodeID         string `json:"node_id"`
	Allowed        int64  `json:"allowed"`
	Denied         int64  `json:"denied"`
	DeniedAttempts int64  `json:"denied_attempts"`
	Failed         int64  `json:"failed"`
}

// Summary is the activity of the context's tenant since a time.
type Summary struct {
	Since           time.Time `json:"since"`
	Allowed         int64     `json:"allowed"`
	Denied          int64     `json:"denied"`
	DeniedAttempts  int64     `json:"denied_attempts"`
	Failed          int64     `json:"failed"`
	Active          int64     `json:"active"`
	DistinctSources int64     `json:"distinct_sources"`
	// UnfamiliarSources: distinct sources of allowed connections that weren't familiar; nil: unknown (standalone).
	UnfamiliarSources *int64      `json:"unfamiliar_sources"`
	ByNode            []NodeCount `json:"by_node"`
}

// MaxValues is the most values of one kind that Values has: the latest.
const MaxValues = 1000

// Values are what the context's tenant's connections can be filtered by, latest first.
type Values struct {
	Usernames []string `json:"usernames"`
	SourceIPs []string `json:"source_ips"`
	NodeIDs   []string `json:"node_ids"`
	// Truncated: there are more than MaxValues of a kind; the oldest are missing.
	Truncated bool `json:"truncated"`
}

// Cut keeps MaxValues of each kind and sets Truncated if there were more. Kinds without a value are empty, not nil.
func (v Values) Cut() Values {
	for _, l := range []*[]string{&v.Usernames, &v.SourceIPs, &v.NodeIDs} {
		if *l == nil {
			*l = []string{}
		}
		if len(*l) > MaxValues {
			*l, v.Truncated = (*l)[:MaxValues], true
		}
	}
	return v
}

// Reader reads the context's tenant's connections for the API.
type Reader interface {
	// List returns a page of connections, newest first, and how many match.
	List(ctx context.Context, f Filter) ([]Entry, int64, error)
	Summary(ctx context.Context, since time.Time) (Summary, error)
	Values(ctx context.Context) (Values, error)
}

// Discard is a Writer that stores nothing: for nodes that hold no tunnels (storage role "api"), so that no SQLite
// file is opened for them.
type Discard struct{}

func (Discard) Write(context.Context, []Connection) error { return nil }
