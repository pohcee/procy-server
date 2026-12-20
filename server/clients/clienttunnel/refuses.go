package clienttunnel

import "errors"

// ErrDeviceRefuses is a connection that the device refuses by its [connections] settings: it said so at connect
// (clientdata.Client.Refuses), or it rejected the channel with a message that starts with chshare.RefusedPrefix.
var ErrDeviceRefuses = errors.New("the device refuses this connection")
