package dispatch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
)

// StreamRequest asks for a connection to Host:Port as the device sees it.
type StreamRequest = clienttunnel.StreamRequest

// SessionRequest asks for a person's connection through the device, encrypted to the device when it can be.
type SessionRequest = clienttunnel.SessionRequest

// Session is a person's connection through the device, and whether it is encrypted to the device.
type Session = clienttunnel.Session

// Errors of OpenStream, and of reading the stream when the outcome comes late.
var (
	// ErrStreamUnsupported: the node holding the client runs a version without device streams.
	ErrStreamUnsupported = errors.New("the server holding the device's connection doesn't support device streams yet")
	// ErrTargetNotAllowed: the client's tunnel_allowed setting doesn't allow the target.
	ErrTargetNotAllowed = clienttunnel.ErrTargetNotAllowed
	// ErrTargetUnreachable: the device couldn't connect to the target, or the target closed the connection without
	// sending anything.
	ErrTargetUnreachable = clienttunnel.ErrTargetUnreachable
	// ErrDeviceOld: a session with EndToEnd, and the device can't be reached encrypted to itself.
	ErrDeviceOld = clienttunnel.ErrDeviceOld
)

// refusesTunnel is the API's 409 ERR_CODE_DEVICE_REFUSES_SERVER for a port tunnel to a client that refuses
// connections made by the server, answered before the device is asked anything (it would refuse); nil otherwise.
func refusesTunnel(client *clientdata.Client) error {
	if !client.RefusesServer() {
		return nil
	}
	return errors2.APIError{
		HTTPStatus: http.StatusConflict,
		ErrCode:    publicports.ErrCodeDeviceRefusesServer,
		Message:    fmt.Sprintf(publicports.MsgDeviceRefusesServer, client.GetName()),
	}
}

func badStream(msg string) error {
	return errors2.APIError{HTTPStatus: http.StatusBadRequest, Message: msg}
}

// CheckStreamRequest refuses a request no device could be asked for (a 400 APIError).
func CheckStreamRequest(req StreamRequest) error { return checkStreamRequest(req) }

func checkStreamRequest(req StreamRequest) error {
	switch {
	case req.Host == "":
		return badStream("host is required")
	// the client is sent host:port, and a protocol after a "/"
	case len(req.Host) > 255 || strings.ContainsFunc(req.Host, func(r rune) bool {
		return strings.ContainsRune("/[]", r) || unicode.IsSpace(r) || unicode.IsControl(r)
	}):
		return badStream("invalid host")
	case req.Port < 1 || req.Port > 65535:
		return badStream("port must be between 1 and 65535")
	case len(req.Scheme) > 50:
		return badStream("scheme is too long")
	}
	return nil
}

func (d *Local) OpenStream(ctx context.Context, clientID string, req StreamRequest) (io.ReadWriteCloser, error) {
	client, _, err := d.client(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if err := checkStreamRequest(req); err != nil {
		return nil, err
	}
	if err := d.allowTransfer(ctx); err != nil {
		return nil, err
	}
	s, err := d.clients.OpenStream(ctx, client, req)
	if errors.Is(err, clienttunnel.ErrDeviceGone) {
		return nil, fmt.Errorf("%w: %w", ErrClientNotConnected, err)
	}
	return s, err
}

func (d *Local) OpenSession(ctx context.Context, clientID string, req SessionRequest) (*Session, error) {
	client, _, err := d.client(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if err := checkStreamRequest(req.StreamRequest); err != nil {
		return nil, err
	}
	if err := d.allowTransfer(ctx); err != nil {
		return nil, err
	}
	req.Resumable = d.resume
	s, err := d.clients.OpenSession(ctx, client, req)
	switch {
	case errors.Is(err, clienttunnel.ErrDeviceGone):
		return nil, fmt.Errorf("%w: %w", ErrClientNotConnected, err)
	case errors.Is(err, clienttunnel.ErrBadPersonKey):
		return nil, badStream(err.Error())
	case err != nil:
		return nil, err
	}
	d.remember(ctx, clientID, req, s)
	return s, nil
}
