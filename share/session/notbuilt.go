// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

// The signatures of keys and sessions, until they are built (parameters as in PROTOCOL.md and the comments). Whoever
// builds one removes it from this file.

import (
	"context"
	"errors"
	"io"
	"net"
)

var errNotBuilt = errors.New("not built yet")

// Dial is the person's side: a TLS client over raw. It returns when the device has connected to the target. raw
// has no deadlines; Dial closes it when ctx ends during the setup, and not afterwards.
func Dial(_ context.Context, _ io.ReadWriteCloser, _ DialOptions) (Conn, error) {
	return nil, errNotBuilt
}

// Accept is the device's side: a TLS server that requires a client certificate. o.Check gets the proven
// fingerprint and the hello; o.Dial is called only if it returns nil. raw has no deadlines; Accept closes it when
// ctx ends during the setup, and not afterwards.
func Accept(_ context.Context, _ io.ReadWriteCloser, _ AcceptOptions) (inner Conn, upstream net.Conn, err error) {
	return nil, nil, errNotBuilt
}

// Relay copies both ways and passes the end of one direction on with CloseWrite.
func Relay(_, _ Conn) (aToB, bToA int64) { return 0, 0 }
