//go:build windows

package doors

import (
	"errors"
	"syscall"
)

// wsaeaddrinuse is WSAEADDRINUSE, which Windows returns for an address in use; wsaeaddrnotavail is
// WSAEADDRNOTAVAIL, for an address that isn't on this machine.
const (
	wsaeaddrinuse    = syscall.Errno(10048)
	wsaeaddrnotavail = syscall.Errno(10049)
)

func addrInUse(err error) bool {
	return errors.Is(err, wsaeaddrinuse) || errors.Is(err, syscall.EADDRINUSE)
}

func addrNotAvailable(err error) bool {
	return errors.Is(err, wsaeaddrnotavail) || errors.Is(err, syscall.EADDRNOTAVAIL)
}
