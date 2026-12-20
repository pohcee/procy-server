// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package switches

import (
	"os"
	"syscall"
)

// openNoFollow opens path to read it, but not through a symlink, and without waiting if it is a pipe by now.
func openNoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

// ownedAs tells whether file belongs to root or to the owner of its folder, and only they can write it.
func ownedAs(file, dir os.FileInfo) bool {
	f, ok := file.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	d, ok := dir.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return (f.Uid == 0 || f.Uid == d.Uid) && file.Mode().Perm()&0o022 == 0
}
