//go:build !windows

package chclient

import (
	"os"
	"syscall"
)

// keepKeyOwner gives a key that root made to the owner of the data folder, so that `rport --print-device-key` run
// with sudo doesn't leave the service's user a key it can't read.
func keepKeyOwner(path string, dirInfo os.FileInfo) {
	if os.Geteuid() != 0 {
		return
	}
	dir, ok := dirInfo.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	fi, err := os.Stat(path)
	if err != nil {
		return
	}
	if key, ok := fi.Sys().(*syscall.Stat_t); ok && (key.Uid != dir.Uid || key.Gid != dir.Gid) {
		_ = os.Chown(path, int(dir.Uid), int(dir.Gid))
	}
}
