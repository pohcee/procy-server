//go:build !windows

package doors

import (
	"errors"
	"syscall"
)

func addrInUse(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }

// addrNotAvailable: the address isn't on this machine (now).
func addrNotAvailable(err error) bool { return errors.Is(err, syscall.EADDRNOTAVAIL) }
