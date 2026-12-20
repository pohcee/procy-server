// Package doors is what only doors (tunnels between devices) need on the wire: the channel types and their payloads, the requests
// between server and entry client, and the version. The TLS session, the keys and ALPN procy-door/1 are
// share/session's. PROTOCOL.md in this directory is the authority.
package doors

import "time"

const (
	// Version is ConnectionRequest.DoorsVersion and Capabilities.DoorsVersion of a side that has doors.
	Version = 1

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
	V          int    `json:"v"` // Version
	DoorID     string `json:"door_id"`
	SourceIP   string `json:"source_ip"`
	SourcePort int    `json:"source_port"`
}

// ExitOpen is the data of a ChannelExit channel, for the exit's log only; it never names an address.
type ExitOpen struct {
	V            int    `json:"v"` // Version
	DoorID       string `json:"door_id"`
	EntryName    string `json:"entry_name"`
	ConnectionID string `json:"connection_id"`
}

// Definition is a door as the server sends it to its entry client. The entry uses it only when it matches its own
// config exactly, after normalization.
type Definition struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Listen   string   `json:"listen"` // normalized
	Target   string   `json:"target"` // normalized; compared with the config, never dialed
	Sources  []string `json:"sources"`
	ExitName string   `json:"exit_name"` // for the log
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
}

// MaxDenials is the most items of one Denials message; the rest are dropped and counted in a last item with
// SourceIP "".
const MaxDenials = 500

// Denials is the payload of DenialsType: grouped per door, source and minute.
type Denials struct {
	Items []Denial `json:"items"`
}
