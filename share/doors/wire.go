// Package doors is what only doors (tunnels between devices) need on the wire: the channel types and their payloads, the requests
// between server and entry client, and the version. The TLS session, the keys and ALPN procy-door/1 are
// share/session's. PROTOCOL.md in this directory is the authority.
package doors

import "time"

const (
	// Version is ConnectionRequest.DoorsVersion and Capabilities.DoorsVersion of a side that has doors, and the
	// version of ExitOpen and of a one-exit EntryOpen. Never changes: released clients check it.
	Version = 1
	// VersionFailover (2) is ConnectionRequest.DoorsVersion and Capabilities.DoorsVersion of a side that also does
	// failover (several entry and exit devices per door, PROTOCOL.md section 7), and the version of an EntryOpen that
	// names its exit (ExitID). Each side uses it only when the other said it.
	VersionFailover = 2
	// VersionManaged (3) is ConnectionRequest.DoorsVersion and Capabilities.DoorsVersion of a side that also has doors
	// set from the server (PROTOCOL.md section 8): the client's file needs no lines for them. Whether the device allows
	// it is its [doors] from_server. No message says 3 as its own version: EntryOpen stays 1 or 2, ExitOpen 1.
	VersionManaged = 3

	ChannelEntry   = "procy-door"        // SSH channel, entry client → server; data EntryOpen
	ChannelExit    = "procy-door-exit"   // SSH channel, server → exit client; data ExitOpen
	ResultRequest  = "procy-door-result" // channel request on ChannelEntry, entry → server, once, want_reply false, payload session.Result
	PutRequestType = "put_doors"         // global request, server → entry client, want_reply true; payload Put, reply PutReply
	DenialsType    = "door_denials"      // global request, entry → server, want_reply false; payload Denials

	// CodeNotConfigured is the exit's answer (session.Answer.Code) when no exit entry has this target and key.
	CodeNotConfigured = "not_configured"
)

// Address is one host and one port: IPs in netip form (::ffff:a.b.c.d is a.b.c.d), names in lower case. ParseAddress
// and String are task A1's.
type Address struct {
	Host string
	Port int
}

// EntryOpen is the data of a ChannelEntry channel. It names the door, never an address.
type EntryOpen struct {
	V          int    `json:"v"` // Version, or VersionFailover with ExitID
	DoorID     string `json:"door_id"`
	SourceIP   string `json:"source_ip"`
	SourcePort int    `json:"source_port"`
	// ExitID (VersionFailover) is the exit device this attempt asks for, one of the Definition's Exits. The entry pins
	// that exit's key from its own config: another device can't complete the session.
	ExitID string `json:"exit_id,omitempty"`
	// ConnID (VersionFailover) names the LAN connection: the same for every attempt of one, at most 64 characters. The
	// server counts its attempts once against the door's rate and records them as one connection.
	ConnID string `json:"conn_id,omitempty"`
}

// MaxConnID is the longest EntryOpen.ConnID.
const MaxConnID = 64

// ExitOpen is the data of a ChannelExit channel. Without Target it is for the exit's log only.
type ExitOpen struct {
	V            int    `json:"v"` // Version
	DoorID       string `json:"door_id"`
	EntryName    string `json:"entry_name"`
	ConnectionID string `json:"connection_id"`
	// Target and EntryKey (only to a client with VersionManaged) are the door's target, normalized, and the key of
	// the entry as the server knows it. An exit whose [doors] from_server is on takes the connection when the entry
	// proves that key and asks for that target; any other exit ignores them.
	Target   string `json:"target,omitempty"`
	EntryKey string `json:"entry_key,omitempty"`
}

// Definition is a door as the server sends it to its entry client. An entry whose [doors] from_server is on uses it as
// it is; any other only when it matches its own config exactly, after normalization.
type Definition struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Listen   string   `json:"listen"` // normalized
	Target   string   `json:"target"` // normalized; compared with the config, never dialed
	Sources  []string `json:"sources"`
	ExitName string   `json:"exit_name"` // for the log
	// Exits (from a server with VersionFailover) are the door's exit devices in the order in which the entry tries
	// them, with the key each one reported. An entry without from_server uses only those whose key is in its own
	// config: there, the list can narrow and order what the config allows, never add to it.
	Exits []Exit `json:"exits,omitempty"`
	// MaxConnections (from a server with VersionFailover) is the door's most open connections. The entry lets at most
	// as many wait for an exit (in setup, or held while it reconnects); 0: DefaultMaxConnections.
	MaxConnections int `json:"max_connections,omitempty"`
	// Shared (from a server with VersionManaged): the door has several entries, so Listen may be an address that moves
	// between them. An entry with from_server then waits for it while another one holds it, as with shared_address.
	Shared bool `json:"shared,omitempty"`
	// Path (to an entry with ConnectionRequest.DirectVersion >= 1) is how the connections go: session.PathDirectFirst or
	// session.PathDirect; "": through the server. The server never sends a tunnel with PathDirect to another entry.
	Path string `json:"path,omitempty"`
}

// DefaultMaxConnections is Definition.MaxConnections when the server doesn't say.
const DefaultMaxConnections = 100

// Exit is one exit device of a door, as the server sends it to an entry.
type Exit struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Key  string `json:"key"` // SHA256:… as the device reported it
}

// Put is the payload of PutRequestType: the full list of the entry's doors, every time.
type Put struct {
	Doors []Definition `json:"doors"`
}

// PutReply is the entry's answer to a Put: the state of each door.
type PutReply struct {
	Doors []Status `json:"doors"`
}

// Status is the state of one door on its entry client.
type Status struct {
	ID     string `json:"id"`
	State  string `json:"state"`            // a State* constant
	Detail string `json:"detail,omitempty"` // e.g. "listen 192.0.2.20:11112 isn't in this client's config"
}

// Values of Status.State.
const (
	StateListening     = "listening"
	StateNotConfigured = "not_configured"
	StateAddressInUse  = "address_in_use"
	StateNoKey         = "no_key"
	StateError         = "error"
)

// Denial counts the connections refused on a door from one source in one minute.
type Denial struct {
	DoorID   string    `json:"door_id"`
	SourceIP string    `json:"source_ip"`
	Minute   time.Time `json:"minute"`
	Attempts int       `json:"attempts"`
	// Reason (to a server with VersionFailover only) is why: "" a source that isn't allowed, DenialBusy.
	Reason string `json:"reason,omitempty"`
}

// DenialBusy: too many connections of the door were waiting for an exit already (Definition.MaxConnections).
const DenialBusy = "busy"

// MaxDenials is the most items of one Denials message; the rest are dropped and counted in a last item with
// SourceIP "".
const MaxDenials = 500

// Denials is the payload of DenialsType: grouped per door, source and minute.
type Denials struct {
	Items []Denial `json:"items"`
}
