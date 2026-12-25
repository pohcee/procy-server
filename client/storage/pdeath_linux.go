package storage

import "syscall"

// parentDeath: procy gets SIGTERM when rport ends without stopping it (a crash, a kill), so that the next start
// doesn't find a second procy on the drive's cache. procy also stops when its input ends.
func parentDeath(a *syscall.SysProcAttr) { a.Pdeathsig = syscall.SIGTERM }
