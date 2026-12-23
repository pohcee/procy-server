// Package doors is the client's side of doors, the tunnels between devices (share/doors/PROTOCOL.md): the entry listens on the addresses
// its config and the server agree on and sends each connection, encrypted with session.Dial, to the exit it pins;
// the exit accepts with session.Accept and dials only the targets of its own config, for the keys of its own config.
package doors

import (
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/doors"
)

// Reported is ConnectionRequest.DoorsVersion: doors.VersionFailover when [doors] is enabled and the client has a
// device key (connectVersion >= 1), else 0. The config was validated at start.
func Reported(cfg clientconfig.DoorsConfig, connectVersion int) int {
	if cfg.Enabled && connectVersion >= 1 {
		return doors.VersionFailover
	}
	return 0
}
