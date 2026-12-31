package direct

import (
	"encoding/json"
	"errors"
)

const (
	// Version is the protocol's version.
	Version = 1
	// ControlLabel is the label of the data channel that the browser makes first on every connection: it says hello and
	// why a session ends.
	ControlLabel = "procy-control"
	// StreamLabel is the label of every other data channel. Each is one stream.
	StreamLabel = "procy-stream"
	// Window is how much of a stream the device takes from the browser before it could pass it on.
	Window = 1 << 20
	// MaxWindow is the most that the device sends of a stream before the browser has read it, whatever it was allowed.
	MaxWindow = 16 << 20
	// MaxStreams is how many streams a session may have open.
	MaxStreams = 64

	// maxMessage is the largest message sent on a stream.
	maxMessage = 32 << 10
)

// Codes are the reasons that a stream or a session fails with. The browser's client adds its own
// (no_direct_connection, wrong_device, signaling, rate_limited, lost, cancelled).
const (
	CodeRefused     = "refused"           // the token isn't good
	CodeBusy        = "busy"              // too many browsers, or too many streams
	CodeBadRequest  = "bad_request"       // an offer or a message that can't be used
	CodeUnavailable = "unavailable"       // the program on the device can't be reached, or broke the stream off
	CodeNotSetUp    = "not_set_up"        // the device has no web tunnel
	CodeOwner       = "refused_by_device" // the device's own settings refuse direct connections
	CodeIdle        = "idle"              // no stream was open for a long time
	CodeClosed      = "closed"            // the device ended the session
	CodeNotFound    = "not_found"         // API: no such session
	CodeDenied      = "denied"            // API: without the secret
)

// Error is a failure with its code.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// message is a text message. On a stream, every binary message is data, and a text message one of:
//
//	{"more": n}      the sender of it can take n bytes more. Nothing is sent before the first.
//	{"end": true}    that was all in this direction
//	{"error": code}  the stream is broken off, both ways
//
// On the control channel, from the device: {"hello": 1} and {"error": code}, which ends the session. Others are ignored,
// for later versions.
type message struct {
	Hello int    `json:"hello,omitempty"`
	More  int64  `json:"more,omitempty"`
	End   bool   `json:"end,omitempty"`
	Error string `json:"error,omitempty"`
}

func (m message) encode() string {
	b, err := json.Marshal(m)
	if err != nil {
		panic(err) // strings and numbers only
	}
	return string(b)
}

var errMessage = errors.New("a message that isn't one of the protocol")

func decodeMessage(b []byte) (message, error) {
	var m message
	if len(b) > 4096 || json.Unmarshal(b, &m) != nil || m.More < 0 {
		return m, errMessage
	}
	return m, nil
}

// Preamble is the first line that the program on the device reads of every stream, as JSON and with a newline at its
// end. The stream's bytes follow.
type Preamble struct {
	V int `json:"v"`
	// Secret is Config.Secret: the program must check it, to know that the stream comes from here.
	Secret string `json:"secret"`
	// Connection is the session's ID, as in Status.
	Connection string `json:"connection"`
	// Fingerprint is the browser's key ("AB:CD:…", SHA-256). It is that of the handshake: with any other key there is no
	// connection.
	Fingerprint string `json:"fingerprint"`
}
