// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package session

import (
	"errors"
	"io/fs"
	"os"
)

// keyModeOK refuses a key file that group or others can read (or write).
func keyModeOK(mode fs.FileMode) bool {
	return mode.Perm()&0o077 == 0
}

// writeNewKeyFile writes b to path with mode 0600, through a temporary file in the same folder, and never replaces
// a file that exists (errKeyExists).
func writeNewKeyFile(path string, b []byte) error {
	tmp := tempKeyPath(path)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(tmp) //nolint:errcheck // gone after the link; a leftover is removed here
	if _, err := f.Write(b); err != nil {
		f.Close() //nolint:errcheck
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close() //nolint:errcheck
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	err = os.Link(tmp, path)
	if errors.Is(err, fs.ErrExist) {
		return errKeyExists
	}
	if err == nil {
		return nil
	}
	// A file system without hard links: create the file itself, still never replacing one.
	f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return errKeyExists
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()       //nolint:errcheck
		os.Remove(path) //nolint:errcheck // our own half-written file
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()       //nolint:errcheck
		os.Remove(path) //nolint:errcheck
		return err
	}
	return f.Close()
}
