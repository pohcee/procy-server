//go:build !windows

package direct

import (
	"os/exec"
	"syscall"
)

// hideWindow gives the process a group of its own, so that Ctrl-C reaches rport alone, which then stops it.
func hideWindow(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
