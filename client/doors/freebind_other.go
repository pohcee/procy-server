//go:build !linux

package doors

import "syscall"

// freeBind does nothing here: a shared address that isn't on this machine is tried again every rebindEvery.
func freeBind(string, string, syscall.RawConn) error { return nil }
