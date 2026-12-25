//go:build !linux && !windows

package storage

import "syscall"

// parentDeath: only Linux has it; procy stops when its input ends.
func parentDeath(*syscall.SysProcAttr) {}
