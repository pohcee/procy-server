package clients

import (
	"fmt"
	"net/http"

	apiErrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/session"
)

// What refuseFor is asked about.
const (
	refuseStream  = "stream"  // OpenStream: a browser terminal, desktop, files or a drive (made by the server)
	refuseTunnel  = "tunnel"  // startTunnel: a public port (made by the server)
	refuseSession = "session" // OpenSession: a person's connection (/ws/connect)
)

// refuseFor is clienttunnel.ErrDeviceRefuses when client said at connect that it refuses a connection of kind;
// nil otherwise, and always for a client that said nothing (before this release). A tunnel's refusal is the API's
// 409 ERR_CODE_DEVICE_REFUSES_SERVER, so that it crosses nodes with its code.
func refuseFor(client *clientdata.Client, kind string) error {
	switch {
	case kind == refuseSession && client.RefusesPeople():
		return clienttunnel.DeviceRefuses(chshare.RefusePeople)
	case kind == refuseStream && client.RefusesServer():
		return clienttunnel.DeviceRefuses(chshare.RefuseServer)
	case kind == refuseTunnel && client.RefusesServer():
		return RefusesServerAPIError(client.GetName())
	}
	return nil
}

// refuseSessionFor is refuseFor a person's connection req: a device that refuses people gets none, and one that
// refuses the server gets one only encrypted to itself, never a plain stream (whatever req.EndToEnd says).
func refuseSessionFor(client *clientdata.Client, req clienttunnel.SessionRequest) error {
	if err := refuseFor(client, refuseSession); err != nil {
		return err
	}
	if !client.RefusesServer() {
		return nil
	}
	version, key := client.GetConnectCapability()
	if version < session.Version || key == "" || req.PersonKey == "" {
		return clienttunnel.DeviceRefuses(chshare.RefuseServer)
	}
	return nil
}

// RefusesServerAPIError is the API's answer for a port tunnel or a drive of device name, which refuses connections
// made by the server: 409 ERR_CODE_DEVICE_REFUSES_SERVER.
func RefusesServerAPIError(name string) error {
	return apiErrors.APIError{
		HTTPStatus: http.StatusConflict,
		ErrCode:    publicports.ErrCodeDeviceRefusesServer,
		Message:    fmt.Sprintf(publicports.MsgDeviceRefusesServer, name),
	}
}
