//go:build linux

package doors

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// freeBind lets a listener of a shared address bind it before this machine holds it (IP_FREEBIND), so that a
// standby entry device takes connections as soon as keepalived moves the address to it.
func freeBind(network, _ string, c syscall.RawConn) error {
	var serr error
	err := c.Control(func(fd uintptr) {
		if network == "tcp6" {
			serr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IPV6, unix.IPV6_FREEBIND, 1)
			return
		}
		serr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_FREEBIND, 1)
	})
	if err != nil {
		return err
	}
	return serr
}
