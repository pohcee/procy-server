// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

// Package session is the connection between a person's procy program and a device's rport client, inside a
// procy-connect SSH channel that the server relays: TLS 1.3 with a key on each end, the server vouching for the
// person's key and naming the device's, and one message each way before the bytes of the connection.
//
// The package is its own Go module with the standard library only, under the Apache License 2.0 (LICENSE in this
// directory), so that procy-cli can use it without the rest of procy-server. PROTOCOL.md describes the protocol and
// the server's API around it; it is the authority on both.
package session
