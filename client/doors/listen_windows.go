//go:build windows

package doors

import (
	"errors"
	"syscall"
)

// wsaeaddrinuse is WSAEADDRINUSE, which Windows returns for an address in use.
const wsaeaddrinuse = syscall.Errno(10048)

func addrInUse(err error) bool {
	return errors.Is(err, wsaeaddrinuse) || errors.Is(err, syscall.EADDRINUSE)
}
