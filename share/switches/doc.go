// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

// Package switches reads a device client's rport.conf and says which of the three switches of a computer the
// config decides: accept connections (the computer is a paired device) and be managed (commands, scripts or file
// reception are on). The third switch, connect out, depends on a person's sign-in, which only the procy program
// knows.
//
// Read never keeps or returns a credential: not the value of auth, not the contents of auth_file, not the user
// and password of a proxy. The defaults for missing keys are those of the client (cmd/rport/cli/params_init.go).
//
// Not every user can read rport.conf, so the client also says its switches itself, in a file that every user can:
// Report, which ReadReport reads.
//
// The package is its own Go module, under the Apache License 2.0 (LICENSE in this directory), so that procy-cli
// can use it without the rest of procy-server.
package switches

//go:generate cp ../../rport.example.conf testdata/rport.example.conf
