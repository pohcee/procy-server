// Package publicports is an organization's choice of public ports (off, with an IP list, or open to everyone) and
// its enforcement where a port opens, in the process that holds the device (ClientServiceProvider.startTunnel).
//
// The effective mode of an organization is the lower of its stored mode and the server's [public_ports] max. An
// organization without a stored row reads as Open. The wire side of what a device refuses is in share/protocol.go;
// share/session/PROTOCOL.md, section 9, describes both.
package publicports
