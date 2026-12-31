package peer

import (
	"encoding/json"
	"errors"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/share/comm"
	errors3 "github.com/pohcee/procy-server/share/errors"
	"github.com/pohcee/procy-server/share/tenant"
)

// The peer API: POST requests with JSON bodies to these paths on a device process. Answers are JSON; the run-job
// answer is a stream of newline-delimited JSON frames. Every request names the tenant and the client; the device
// process trusts an api process to name the tenant it serves.
const (
	pathCall   = "/peer/v1/call"
	pathRunJob = "/peer/v1/run-job"
	pathUpload = "/peer/v1/upload"
	pathStream = "/peer/v1/stream"
	// pathSession is a person's connection (dispatch.OpenSession), built as pathStream: its request is a
	// sessionRequest in headerStream, and the answer that opened one has the dispatch.Session in headerSession.
	pathSession = "/peer/v1/session"

	// headerUpload carries the upload request (JSON) of a pathUpload call, whose body is the file.
	headerUpload = "X-Rport-Peer-Upload"
	// headerStream carries the streamRequest (JSON) of a pathStream call, whose bodies are the stream.
	headerStream = "X-Rport-Peer-Stream"
	// headerSession carries the dispatch.Session (JSON, without the stream) of a pathSession answer.
	headerSession = "Procy-Session"
)

// Operations of a pathCall request.
const (
	opIsTunnelAllowed      = "is_tunnel_allowed"
	opCheckPort            = "check_port"
	opStartTunnels         = "start_tunnels"
	opCloseTunnel          = "close_tunnel"
	opSetTunnelACL         = "set_tunnel_acl"
	opRefreshUpdatesStatus = "refresh_updates_status"
	opUpdateAttributes     = "update_attributes"
	// opPutStorage carries a dispatch.StoragePut; its result is the device's storage.PutReply. A device process before
	// it answers "unknown peer call".
	opPutStorage = "put_storage"
	// opPutSettings carries a devicesettings.Put; its result is the device's devicesettings.Reply. A device process
	// before it answers "unknown peer call".
	opPutSettings = "put_settings"
	// opDirectOffer carries an introduce.OfferRequest; its result is the device's introduce.Answer. A device process
	// before it answers "unknown peer call".
	opDirectOffer = "direct_offer"
	// opPutDirect carries an introduce.Settings, opDirectCheck nothing; the result of both is the device's
	// introduce.State. A device process before them answers "unknown peer call".
	opPutDirect   = "put_direct"
	opDirectCheck = "direct_check"
)

// target names the client a peer call is for.
type target struct {
	Tenant   tenant.ID `json:"tenant"`
	ClientID string    `json:"client_id"`
}

type callRequest struct {
	target
	Op   string          `json:"op"`
	Args json.RawMessage `json:"args,omitempty"`
}

type callResponse struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  *wireError      `json:"error,omitempty"`
}

type remoteArgs struct {
	Remote string `json:"remote"`
}

type tunnelArgs struct {
	TunnelID string  `json:"tunnel_id"`
	Force    bool    `json:"force,omitempty"`
	ACL      *string `json:"acl,omitempty"`
}

// Frames of a run-job answer, in order: one "started" (or "error"), then any number of "output" and at most one
// "result", which ends the stream.
const (
	frameStarted = "started"
	frameOutput  = "output"
	frameResult  = "result"
	frameError   = "error"
)

type frame struct {
	Type string `json:"type"`
	// Data is the started response (comm.RunCmdResponse), or the message the client listener wrote to the UI job
	// stream (output: a non-final message; result: the job).
	Data  json.RawMessage `json:"data,omitempty"`
	Error *wireError      `json:"error,omitempty"`
}

type runJobRequest struct {
	target
	Job json.RawMessage `json:"job"`
}

type uploadRequest struct {
	target
	File json.RawMessage `json:"file"`
}

type uploadResponse struct {
	Response json.RawMessage `json:"response,omitempty"`
	Error    *wireError      `json:"error,omitempty"`
}

type streamRequest struct {
	target
	Stream dispatch.StreamRequest `json:"stream"`
}

type sessionRequest struct {
	target
	Session dispatch.SessionRequest `json:"session"`
}

// streamResponse answers a pathStream call that opened no stream.
type streamResponse struct {
	Error *wireError `json:"error"`
}

// wireError carries an error of the local dispatcher across a peer call so that the api process answers the
// request exactly as when the client is connected to it.
type wireError struct {
	Kind       string `json:"kind"`
	Message    string `json:"message"`
	HTTPStatus int    `json:"http_status,omitempty"`
	ErrCode    string `json:"err_code,omitempty"`
}

const (
	kindNotConnected    = "not_connected"
	kindTunnelNotFound  = "tunnel_not_found"
	kindUploadsDisabled = "uploads_disabled"
	kindClientError     = "client_error"
	kindAPIError        = "api_error"
	kindNotAllowed      = "target_not_allowed"
	kindUnreachable     = "target_unreachable"
	kindDeviceOld       = "device_old"
	// kindStorageUnsupported and kindSecretsKeyChanged are dispatch.ErrStorageUnsupported and ErrSecretsKeyChanged.
	kindStorageUnsupported = "storage_unsupported"
	kindSecretsKeyChanged  = "secrets_key_changed"
	// kindSettingsUnsupported is dispatch.ErrSettingsUnsupported.
	kindSettingsUnsupported = "settings_unsupported"
	// kindDirectUnsupported is dispatch.ErrDirectUnsupported.
	kindDirectUnsupported = "direct_unsupported"
	// kindDeviceRefuses is dispatch.ErrDeviceRefuses; its message says what the device refuses
	// (clienttunnel.RefusedWhat). A node before it reads it as kindOther.
	kindDeviceRefuses = "device_refuses"
	// of pathDoor, for doors.ErrExitOffline, ErrExitOld, ErrExitNotReady and ErrRefused
	kindExitOffline  = "exit_offline"
	kindExitOld      = "exit_old"
	kindExitNotReady = "exit_not_ready"
	kindExitRefused  = "exit_refused"
	kindOther        = "other"
)

func toWire(err error) *wireError {
	if err == nil {
		return nil
	}
	var ce *comm.ClientError
	var ae errors2.APIError
	switch {
	case errors.Is(err, doors.ErrExitOffline):
		return &wireError{Kind: kindExitOffline, Message: err.Error()}
	case errors.Is(err, doors.ErrExitOld):
		return &wireError{Kind: kindExitOld, Message: err.Error()}
	case errors.Is(err, doors.ErrExitNotReady):
		return &wireError{Kind: kindExitNotReady, Message: err.Error()}
	case errors.Is(err, doors.ErrRefused):
		return &wireError{Kind: kindExitRefused, Message: err.Error()}
	case errors.Is(err, dispatch.ErrResumeUnknown):
		return &wireError{Kind: kindResumeUnknown, Message: err.Error()}
	case errors.Is(err, dispatch.ErrClientNotConnected):
		return &wireError{Kind: kindNotConnected, Message: err.Error()}
	case errors.Is(err, dispatch.ErrStorageUnsupported):
		return &wireError{Kind: kindStorageUnsupported, Message: err.Error()}
	case errors.Is(err, dispatch.ErrSecretsKeyChanged):
		return &wireError{Kind: kindSecretsKeyChanged, Message: err.Error()}
	case errors.Is(err, dispatch.ErrSettingsUnsupported):
		return &wireError{Kind: kindSettingsUnsupported, Message: err.Error()}
	case errors.Is(err, dispatch.ErrDirectUnsupported):
		return &wireError{Kind: kindDirectUnsupported, Message: err.Error()}
	case errors.Is(err, dispatch.ErrTunnelNotFound):
		return &wireError{Kind: kindTunnelNotFound, Message: err.Error()}
	case errors.Is(err, errors3.ErrUploadsDisabled):
		return &wireError{Kind: kindUploadsDisabled, Message: err.Error()}
	case errors.Is(err, dispatch.ErrDeviceRefuses):
		return &wireError{Kind: kindDeviceRefuses, Message: err.Error()}
	case errors.Is(err, dispatch.ErrTargetNotAllowed):
		return &wireError{Kind: kindNotAllowed, Message: err.Error()}
	case errors.Is(err, dispatch.ErrTargetUnreachable):
		return &wireError{Kind: kindUnreachable, Message: err.Error()}
	case errors.Is(err, dispatch.ErrDeviceOld):
		return &wireError{Kind: kindDeviceOld, Message: err.Error()}
	case errors.As(err, &ce):
		return &wireError{Kind: kindClientError, Message: err.Error()}
	case errors.As(err, &ae):
		return &wireError{Kind: kindAPIError, Message: ae.Message, HTTPStatus: ae.HTTPStatus, ErrCode: ae.ErrCode}
	default:
		return &wireError{Kind: kindOther, Message: err.Error()}
	}
}

func (w *wireError) err() error {
	if w == nil {
		return nil
	}
	switch w.Kind {
	case kindExitOffline:
		return doors.ErrExitOffline
	case kindExitOld:
		return doors.ErrExitOld
	case kindExitNotReady:
		return doors.ErrExitNotReady
	case kindExitRefused:
		return doors.ErrRefused
	case kindResumeUnknown:
		return dispatch.ErrResumeUnknown
	case kindNotConnected:
		return dispatch.ErrClientNotConnected
	case kindStorageUnsupported:
		return dispatch.ErrStorageUnsupported
	case kindSecretsKeyChanged:
		return dispatch.ErrSecretsKeyChanged
	case kindSettingsUnsupported:
		return dispatch.ErrSettingsUnsupported
	case kindDirectUnsupported:
		return dispatch.ErrDirectUnsupported
	case kindTunnelNotFound:
		return dispatch.ErrTunnelNotFound
	case kindUploadsDisabled:
		return errors3.ErrUploadsDisabled
	case kindDeviceRefuses:
		return clienttunnel.DeviceRefuses(clienttunnel.RefusedWhat(errors.New(w.Message)))
	case kindNotAllowed:
		if what := clienttunnel.RefusedWhat(errors.New(w.Message)); what != "" {
			// a device node before device_refuses: the device's own rejection, as its message says
			return clienttunnel.DeviceRefuses(what)
		}
		return dispatch.ErrTargetNotAllowed
	case kindUnreachable:
		return dispatch.ErrTargetUnreachable
	case kindDeviceOld:
		return dispatch.ErrDeviceOld
	case kindClientError:
		return comm.NewClientError(errors.New(w.Message))
	case kindAPIError:
		return errors2.APIError{Message: w.Message, HTTPStatus: w.HTTPStatus, ErrCode: w.ErrCode}
	default:
		return errors.New(w.Message)
	}
}
