package clients

import (
	"github.com/pohcee/procy-server/server/clients/clientdata"
)

// What refuseFor is asked about.
const (
	refuseStream  = "stream"  // OpenStream: a browser terminal, desktop, files or a drive (made by the server)
	refuseTunnel  = "tunnel"  // startTunnel: a public port (made by the server)
	refuseSession = "session" // OpenSession: a person's connection (/ws/connect)
)

// refuseFor is clienttunnel.ErrDeviceRefuses when client said at connect that it refuses a connection of kind;
// nil otherwise, and always for a client that said nothing (before this release).
//
// Contract stub: refuses nothing until task C2.
func refuseFor(_ *clientdata.Client, _ string) error {
	return nil
}
