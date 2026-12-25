//go:build !windows

package storage

// noMountPoints: on Unix, resolve follows every link.
func noMountPoints(string) error { return nil }
