package remotedesktop

import (
	"net"
	"syscall"
)

// acknowledge has the system say now that it got what came, also when there is nothing to send back. It is for what
// has come so far, not for good.
func acknowledge(c net.Conn) {
	s, ok := c.(syscall.Conn)
	if !ok {
		return
	}
	if raw, err := s.SyscallConn(); err == nil {
		_ = raw.Control(func(fd uintptr) {
			_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, syscall.TCP_QUICKACK, 1)
		})
	}
}
