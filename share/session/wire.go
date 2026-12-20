// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"io"
	"net"
)

const (
	// ALPNPerson is a person, vouched for by the server, for this one connection.
	ALPNPerson = "procy-person/1"
	// ALPNDoor is a door's client (step 3); it is never accepted on a procy-connect channel.
	ALPNDoor = "procy-door/1"
	// MaxMessage is the most bytes of the hello and the answer: each is a big-endian uint16 length and JSON.
	MaxMessage = 4096
	// ChannelType is the SSH channel type of a person's connection, server → device. The server opens it only on a
	// client that said ConnectionRequest.ConnectVersion >= Version; older clients read any channel's data as an
	// address.
	ChannelType = "procy-connect"
	// ResultRequest is the SSH channel request the device sends once on a procy-connect channel, with a Result as
	// its payload and want_reply false.
	ResultRequest = "procy-connect-result"
	// Version is the ConnectionRequest.ConnectVersion of a client that handles all of this.
	Version = 1
)

// Hello is the person's first message inside TLS.
type Hello struct {
	Target string `json:"target"` // host:port, as the person gave it
}

// Answer is the device's first message inside TLS.
type Answer struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// Refused is an Answer with OK false, as an error.
type Refused struct {
	Code, Message string
}

func (e *Refused) Error() string {
	if e.Message == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}

// Codes of a Refused, and of Result.
const (
	CodeNotAllowed  = "not_allowed" // tunnel_allowed refuses the target
	CodeUnreachable = "unreachable" // the target refused or timed out (10 s)
	CodeWrongKey    = "wrong_key"   // the peer isn't the key that was named
	CodeBadHello    = "bad_hello"   // the target inside TLS differs from the channel's, or can't be read
)

// Conn is one end of a connection that can end one direction alone.
type Conn interface {
	io.ReadWriteCloser
	CloseWrite() error
}

// DialOptions are the person's side of a session.
type DialOptions struct {
	Key     Key    // the person's key
	PeerKey string // the device key's fingerprint, as the server named it
	ALPN    string // ALPNPerson
	Hello   Hello
}

// AcceptOptions are the device's side of a session.
type AcceptOptions struct {
	Key  Key    // the device's key
	ALPN string // ALPNPerson
	// Check gets the proven fingerprint of the peer and its hello; Dial is called only if it returns nil.
	Check func(peerFingerprint string, h Hello) *Refused
	Dial  func(ctx context.Context, target string) (net.Conn, error)
}

// ChannelRequest is the data of a procy-connect channel (JSON in the SSH channel's extra data).
type ChannelRequest struct {
	V            int    `json:"v"`             // Version
	ALPN         string `json:"alpn"`          // ALPNPerson
	Person       string `json:"person"`        // user or service account, for the device's log only
	PersonKey    string `json:"person_key"`    // SHA256:…, vouched for by the server
	Target       string `json:"target"`        // host:port
	ConnectionID string `json:"connection_id"` // the activity record's key
}

// Result is the payload of a ResultRequest.
type Result struct {
	OK   bool   `json:"ok"`
	Code string `json:"code,omitempty"`
}
