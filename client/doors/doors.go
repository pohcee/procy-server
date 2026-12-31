// Package doors is the client's side of doors, the tunnels between devices (share/doors/PROTOCOL.md): the entry listens on the addresses
// the server and its config agree on and sends each connection, encrypted with session.Dial, to the exit it pins;
// the exit accepts with session.Accept and dials only the targets of its own config, for the keys of its own config.
// With [doors] from_server, the server's doors need nothing in the config.
package doors

import (
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

// wayName is how c's bytes go, for the log.
func wayName(c session.Conn) string {
	if session.TrafficOf(c).Path == session.PathDirect {
		return "directly"
	}
	return "through the Procy server"
}

// Reported is ConnectionRequest.DoorsVersion: doors.VersionManaged when the client has doors, from its config or from
// the server, and a device key (connectVersion >= 1), else 0. The config was validated at start.
func Reported(cfg clientconfig.DoorsConfig, connectVersion int) int {
	if cfg.Any() && connectVersion >= 1 {
		return doors.VersionManaged
	}
	return 0
}
