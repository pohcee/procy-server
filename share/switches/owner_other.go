// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package switches

import "os"

// openNoFollow opens path to read it; the caller has checked that it isn't a link.
func openNoFollow(path string) (*os.File, error) { return os.Open(path) }

// ownedAs isn't checked here: on Windows the permissions of the folder say who can write the file.
func ownedAs(_, _ os.FileInfo) bool { return true }
