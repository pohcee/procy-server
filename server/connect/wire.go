// Package connect serves a person's connection to a service on a device over the API's websocket
// /api/v1/ws/connect (share/session/PROTOCOL.md, section 5): one connection per websocket, text frames for control
// messages and binary frames for the bytes, encrypted to the device when the device can be.
package connect

import (
	"errors"
	"fmt"
	"net/http"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/billing"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/publicports"
	chshare "github.com/pohcee/procy-server/share"
)

// Version is the "v" of the answer.
const Version = 1

// Codes of a refused or ended connection (PROTOCOL.md, "Codes").
const (
	CodeUnauthorized      = "unauthorized"
	CodeForbidden         = "forbidden"
	CodeTransferLimit     = "transfer_limit"
	CodeNoAccess          = "no_access"
	CodeRestrictedTunnels = "restricted_tunnels"
	CodeDeviceOffline     = "device_offline"
	CodeDevicePaused      = "device_paused"
	CodeDeviceOld         = "device_old"
	CodeNodeUpdating      = "node_updating"
	CodeNotAllowed        = "not_allowed"
	CodeUnreachable       = "unreachable"
	CodeLimit             = "limit"
	CodeBadRequest        = "bad_request"
	// CodeDeviceRefuses: the device refuses this connection by its [connections] settings (PROTOCOL.md section 9).
	CodeDeviceRefuses = "device_refuses"
	// CodeServerError: the server couldn't check or open the connection (not in the plan's table: added).
	CodeServerError = "server_error"
	// CodeResumeUnknown (/ws/resume): the device holds no such stream, or not for this person, key and target.
	CodeResumeUnknown = "resume_unknown"

	// end only
	CodeSignedOut      = "signed_out"
	CodeAccessLost     = "access_lost"
	CodeDeviceGone     = "device_gone"
	CodeServerStopping = "server_stopping"

	// pause only (a resumable connection: procy attaches again)
	CodeDeviceReconnecting = "device_reconnecting"
)

// ResumeVersion is the answer's "resume" of a process that serves /ws/resume (share/session ResumeVersion).
const ResumeVersion = 1

// Modes of an answer.
const (
	ModeDevice = "device" // TLS to the device in the binary frames
	ModeServer = "server" // plain bytes
)

// Refusal is a check's refusal with its code; any other error of a check is a failure to check.
type Refusal struct {
	Code    string
	Message string
}

func (r *Refusal) Error() string { return r.Code + ": " + r.Message }

// Direct is what procy needs to connect directly to the device (PROTOCOL.md section 11).
type Direct struct {
	// Path is the organization's default for a command that says none: session.PathRelay, PathDirectFirst or PathDirect.
	Path string `json:"path"`
	// STUN tell procy its outside address, "host:port".
	STUN []string `json:"stun"`
	// Unlikely says that the device wasn't reached directly lately: with PathDirectFirst procy waits less for it.
	Unlikely bool `json:"unlikely,omitempty"`
}

// answer is the first frame, server → procy.
type answer struct {
	Type         string `json:"type"` // "answer"
	V            int    `json:"v"`
	OK           bool   `json:"ok"`
	Mode         string `json:"mode,omitempty"`
	ClientID     string `json:"client_id,omitempty"`
	ClientName   string `json:"client_name,omitempty"`
	User         string `json:"user,omitempty"`
	DeviceKey    string `json:"device_key,omitempty"`
	Reason       string `json:"reason,omitempty"`
	ConnectionID string `json:"connection_id,omitempty"`
	// HalfClose (mode server): procy may send eof; the server passes it on to the device and keeps relaying the
	// device's bytes until its side ends. Without it procy closes both ways at its end (PROTOCOL.md).
	HalfClose bool `json:"half_close,omitempty"`
	// Resume (mode device): this process serves /ws/resume and the device's node can make the connection
	// resumable; procy offers resuming only then. ResumeOf: an attachment's stream (/ws/resume).
	Resume   int    `json:"resume,omitempty"`
	ResumeOf string `json:"resume_of,omitempty"`
	// Direct: this server introduces the two ends to each other (mode device); an older one leaves it out. In mode server
	// a direct connection isn't possible, and procy ends one that must be (Path) before it sends a byte.
	Direct  *Direct `json:"direct,omitempty"`
	Code    string  `json:"code,omitempty"`
	Message string  `json:"message,omitempty"`
}

// control is any later text frame: {"type":"eof"} either way, {"type":"end",…} and {"type":"pause",…} (resumable
// connections only) server → procy.
type control struct {
	Type    string `json:"type"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

var messages = map[string]string{
	CodeUnauthorized:      "Your sign-in isn't valid anymore. Sign in again.",
	CodeForbidden:         "You may not open connections to devices in this organization.",
	CodeTransferLimit:     "The organization has reached its transfer limit.",
	CodeNoAccess:          "There is no such device, or you don't have access to it.",
	CodeRestrictedTunnels: "Your tunnel permission is restricted, so you can't connect this way. Use procy tunnel instead.",
	CodeDeviceOffline:     "The device is not connected.",
	CodeDevicePaused:      "The device is paused.",
	CodeDeviceOld:         "The device can't be reached encrypted to itself: its Procy client is too old, or has no device key.",
	CodeNodeUpdating:      "The server is being updated. Try again in a few minutes.",
	CodeNotAllowed:        "The device doesn't allow connections to this address (tunnel_allowed in its configuration).",
	CodeUnreachable:       "The device can't reach this address, or it closed the connection.",
	CodeLimit:             "Too many open connections. Close some and try again.",
	CodeBadRequest:        "The request is invalid.",
	CodeDeviceRefuses:     "The device doesn't accept this connection (its [connections] settings).",
	CodeServerError:       "The server couldn't check or open the connection. Try again later.",
	CodeResumeUnknown:     "The device doesn't hold this connection anymore.",
	CodeSignedOut:         "Your sign-in ended.",
	CodeAccessLost:        "You don't have access to this device anymore.",
	CodeDeviceGone:        "The device is gone.",
	CodeServerStopping:    "The server is stopping.",

	CodeDeviceReconnecting: "The connection through the device broke; the device is reconnecting.",
}

// msgDeviceBroke is the end of a connection that can't be resumed when its way through the device broke. Its code is
// device_offline, which no procy takes as final: the device may be back in a moment.
const msgDeviceBroke = "The connection through the device broke. The device may be reconnecting."

// refusalOf returns the code and message of an error of a check or of opening the connection.
func refusalOf(err error) (code, message string) {
	var r *Refusal
	var ae errors2.APIError
	switch {
	case errors.As(err, &r):
		code, message = r.Code, r.Message
	case errors.Is(err, dispatch.ErrResumeUnknown):
		code = CodeResumeUnknown
	case errors.Is(err, dispatch.ErrDeviceRefuses):
		code = CodeDeviceRefuses
	case errors.Is(err, dispatch.ErrDeviceOld):
		code = CodeDeviceOld
	case errors.Is(err, dispatch.ErrStreamUnsupported):
		code = CodeNodeUpdating
	case errors.Is(err, dispatch.ErrClientNotConnected):
		code = CodeDeviceOffline
	case errors.Is(err, dispatch.ErrTargetNotAllowed):
		code = CodeNotAllowed
	case errors.Is(err, dispatch.ErrTargetUnreachable):
		code = CodeUnreachable
	case errors.As(err, &ae) && ae.ErrCode == billing.ErrCodeTransferLimit:
		code, message = CodeTransferLimit, ae.Message
	case errors.As(err, &ae) && ae.HTTPStatus == http.StatusBadRequest:
		code, message = CodeBadRequest, ae.Message
	case errors.As(err, &ae) && ae.HTTPStatus == http.StatusUnauthorized:
		code = CodeUnauthorized
	case errors.As(err, &ae) && ae.HTTPStatus == http.StatusForbidden:
		code, message = CodeForbidden, ae.Message
	case errors.As(err, &ae) && ae.HTTPStatus == http.StatusNotFound:
		code = CodeNoAccess
	default:
		code = CodeServerError
	}
	if message == "" {
		message = messages[code]
	}
	return code, message
}

// endCode is the code of an end for a check's refusal during the connection.
func endCode(code string) string {
	switch code {
	case CodeUnauthorized:
		return CodeSignedOut
	case CodeTransferLimit, CodeDevicePaused, CodeSignedOut, CodeAccessLost, CodeDeviceGone, CodeServerStopping,
		CodeDeviceOffline: // not final for any procy (device_gone is, for those before automatic retry)
		return code
	}
	return CodeAccessLost
}

// DeviceRefusal is the answer to a connection to device name, which refuses what (chshare.RefuseServer or
// RefusePeople; "": not known).
func DeviceRefusal(name, what string) *Refusal {
	switch what {
	case chshare.RefusePeople:
		return &Refusal{Code: CodeDeviceRefuses, Message: clienttunnel.PeopleRefusedMessage(name)}
	case chshare.RefuseServer:
		return &Refusal{Code: CodeDeviceRefuses, Message: fmt.Sprintf(publicports.MsgDeviceRefusesServer, name)}
	}
	return &Refusal{Code: CodeDeviceRefuses, Message: messages[CodeDeviceRefuses]}
}

// EndCode is the code a check's refusal ends an open connection (or a held stream) with.
func EndCode(code string) string { return endCode(code) }
