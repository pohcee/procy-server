// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package switches

// Device is what a device client's rport.conf says about the computer. It never holds a credential.
type Device struct {
	Paired          bool     // [client] server and (auth or auth_file) set
	ID, Name        string   // [client] id, name ("" when use_system_id/use_hostname decide them on start)
	Server          string   // [client] server, without credentials
	FallbackServers []string // [client] fallback_servers, without credentials
	TunnelAllowed   []string // [client] tunnel_allowed; nil = everything
	DataDir         string   // [client] data_dir, default as the client's
	LogFile         string   // [logging] log_file; "" = stdout (journal)
	Commands        bool     // [remote-commands] enabled, default true
	Scripts         bool     // [remote-scripts] enabled, default false
	FileReception   bool     // [file-reception] enabled, default true
	// Storage is [storage] enabled, default true (clients before it have no cloud storage: false). It doesn't change
	// Managed: it is shown next to the other things the server may do.
	Storage bool
	// Step 2 keys, nil when absent (and on clients before step 2)
	AcceptFromServer *bool // [connections] accept_from_server
	AcceptPeople     *bool // [connections] accept_people
}

// Managed is the switch "be managed": a paired device with commands, scripts or file reception on.
func Managed(d Device) bool { return d.Paired && (d.Commands || d.Scripts || d.FileReception) }

// Accepts is the switch "accept connections": a paired device.
func Accepts(d Device) bool { return d.Paired }
