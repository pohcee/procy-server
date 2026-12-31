// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"io"
	"net"
	"time"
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

	// ResumeVersion is Capabilities.ResumeVersion of a server that routes attachments, ConnectionRequest.ResumeVersion
	// of a client that holds streams, and the "resume" of the /ws/connect answer (PROTOCOL.md, section 10).
	ResumeVersion = 1
	// DropRequest is the global request server → device, no reply, with Drops: end these held streams now.
	DropRequest = "procy-connect-drop"
	// HeldRequest is the global request device → server, want reply, with Held; the reply is Drops.
	HeldRequest = "procy-connect-held"
	// MaxDrops is the most entries of Drops and of Held in one request.
	MaxDrops = 500
)

// Hello is the person's first message inside TLS.
type Hello struct {
	Target string       `json:"target"`           // host:port, as the person gave it
	Resume *ResumeHello `json:"resume,omitempty"` // nil: a connection as in v0.1.0
	Direct *DirectHello `json:"direct,omitempty"` // nil: through the server
}

// ResumeHello is the resume part of a hello: an offer on a new connection, or an attachment of a held stream.
type ResumeHello struct {
	Offer    bool   `json:"offer,omitempty"`    // a new connection: make it resumable
	ID       string `json:"id,omitempty"`       // an attachment: the stream's secret
	Epoch    uint64 `json:"epoch,omitempty"`    // an attachment: above every earlier one
	Received uint64 `json:"received,omitempty"` // an attachment: what the person received (FIN counted)
	Window   int    `json:"window,omitempty"`   // a new connection: the first limit the person gives the device
}

// Answer is the device's first message inside TLS.
type Answer struct {
	OK      bool          `json:"ok"`
	Code    string        `json:"code,omitempty"`
	Message string        `json:"message,omitempty"`
	Resume  *ResumeAnswer `json:"resume,omitempty"` // nil: a connection as in v0.1.0
	Direct  *DirectAnswer `json:"direct,omitempty"` // only to a hello with Direct
}

// ResumeAnswer is the resume part of an answer.
type ResumeAnswer struct {
	ID       string `json:"id,omitempty"`       // a new connection: the secret
	Hold     int    `json:"hold,omitempty"`     // a new connection: seconds the device holds the stream after a drop
	Window   int    `json:"window,omitempty"`   // a new connection: the first limit the device gives the person
	Received uint64 `json:"received,omitempty"` // an attachment: what the device received (FIN counted)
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

// WrongKeyError is Reattach's error when the TLS peer didn't show the device key that Dial pinned. It proves nothing
// about the device: whoever relays the attachment channel can show any key. So the stream stays as it was (held for
// another try) and nothing was sent. It is not a *Refused, which on a Reattach only ever comes from the device, inside
// a TLS session with the pinned key; errors.As finds it as a *WrongKeyError, and Code is CodeWrongKey.
type WrongKeyError struct{}

func (e *WrongKeyError) Error() string {
	return "session: the peer of this attachment doesn't have the device's key (" + CodeWrongKey + ")"
}

// Code is CodeWrongKey.
func (e *WrongKeyError) Code() string { return CodeWrongKey }

// Codes of a Refused, and of Result.
const (
	CodeNotAllowed  = "not_allowed" // tunnel_allowed refuses the target
	CodeUnreachable = "unreachable" // the target refused or timed out (10 s)
	CodeWrongKey    = "wrong_key"   // the peer isn't the key that was named
	CodeBadHello    = "bad_hello"   // the target inside TLS differs from the channel's, or can't be read

	CodeResumeUnknown = "resume_unknown" // the device holds no such stream (for this key and target)
	CodeResumeClosed  = "resume_closed"  // the stream ended cleanly; the last ACK was lost
	CodeResumeStale   = "resume_stale"   // the epoch isn't above the last accepted one
	CodeResumeBad     = "resume_bad"     // the offset is outside what is kept; the stream ended
)

// Conn is one end of a connection that can end one direction alone.
type Conn = interface {
	io.ReadWriteCloser
	CloseWrite() error
}

// DialOptions are the person's side of a session.
type DialOptions struct {
	Key     Key    // the person's key
	PeerKey string // the device key's fingerprint, as the server named it
	ALPN    string // ALPNPerson
	Hello   Hello  // Hello.Resume is set by Dial from Resume
	// Resume offers resuming; only when the server's answer said resume >= 1. Dial then returns a *Stream if the
	// device agreed.
	Resume bool
	// Window is the most credit given to the device ahead of what was read; 0: DefaultWindow.
	Window int
	// Budget bounds the memory of this process's streams; nil: one shared budget of DefaultDialMemory.
	Budget *Budget
	// Path is one of the Path constants; "" is PathRelay. The others need Links. With PathDirect, Dial and Reattach fail
	// with a *NoDirectError when there is no direct connection, and no byte of the connection goes through the server.
	Path  string
	Links Links
	// DirectWait is the most that a new link may take; 0: DefaultDirectWait or DefaultDirectOnlyWait.
	DirectWait time.Duration
	// Report, if set, is told how the bytes go when Path isn't PathRelay: now, every PathEvery while the connection is
	// direct, and at its end, before the session through the server closes.
	Report func(PathReport)
}

// AcceptOptions are the device's side of a session.
type AcceptOptions struct {
	Key  Key    // the device's key
	ALPN string // ALPNPerson
	// Check gets the proven fingerprint of the peer and its hello; Dial is called only if it returns nil.
	Check func(peerFingerprint string, h Hello) *Refused
	Dial  func(ctx context.Context, target string) (net.Conn, error)

	// Holder, when not nil, makes a connection resumable if the person offers it and the Holder's limits allow.
	Holder *Holder
	// ConnectionID is the stream's handle for Holder.Find, Held and Drop (ChannelRequest.ConnectionID).
	ConnectionID string
	// Person is ChannelRequest.Person, for Held.
	Person string
	// Links takes direct connections if the other side wants one; nil: refused.
	Links Links
	// Report is as in DialOptions, for connections that the other side wants direct.
	Report func(PathReport)
}

// ChannelRequest is the data of a procy-connect channel (JSON in the SSH channel's extra data).
type ChannelRequest struct {
	V            int    `json:"v"`             // Version
	ALPN         string `json:"alpn"`          // ALPNPerson
	Person       string `json:"person"`        // user or service account, for the device's log only
	PersonKey    string `json:"person_key"`    // SHA256:…, vouched for by the server
	Target       string `json:"target"`        // host:port
	ConnectionID string `json:"connection_id"` // the activity record's key
	// Resume: this connection may be made resumable (the server routes attachments for it).
	Resume bool `json:"resume,omitempty"`
	// ResumeOf: this channel is an attachment of the stream that started with this connection_id.
	ResumeOf string `json:"resume_of,omitempty"`
}

// Result is the payload of a ResultRequest.
type Result struct {
	OK   bool   `json:"ok"`
	Code string `json:"code,omitempty"`
	// Resume: the device made this connection resumable, or continued the stream (an attachment).
	Resume bool `json:"resume,omitempty"`
}

// Drop names a held stream to end now, and why (a connect code such as "access_lost").
type Drop struct {
	ConnectionID string `json:"connection_id"` // the stream's first connection
	Code         string `json:"code"`
}

// Drops is the payload of DropRequest and the reply to HeldRequest.
type Drops struct {
	Drops []Drop `json:"drops"`
}

// HeldStream is a stream a device holds detached.
type HeldStream struct {
	ConnectionID string    `json:"connection_id"` // the stream's first connection
	Person       string    `json:"person"`
	PersonKey    string    `json:"person_key"`
	Target       string    `json:"target"`
	Since        time.Time `json:"since"` // when its attachment ended
}

// Held is the payload of HeldRequest.
type Held struct {
	Held []HeldStream `json:"held"`
}
