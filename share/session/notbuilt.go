// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

// The signatures of keys and sessions, until they are built (parameters as in PROTOCOL.md and the comments). Whoever
// builds one removes it from this file.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
)

var errNotBuilt = errors.New("not built yet")

// Key is a device's or a person's Ed25519 key.
type Key struct{ _ struct{} }

// LoadOrCreateKey reads the key at path, and creates it only if the file doesn't exist. A damaged file is an error
// and stays as it is.
func LoadOrCreateKey(_ string) (Key, error) { return Key{}, errNotBuilt }

// Fingerprint is "SHA256:" and the unpadded base64 of the SHA-256 of the key's SPKI DER.
func (k Key) Fingerprint() string { return "" }

// Certificate is self-signed and valid from 1970 to 9999; its dates are never checked.
func (k Key) Certificate() tls.Certificate { return tls.Certificate{} }

// ParseFingerprint checks the form of a fingerprint and returns it unchanged.
func ParseFingerprint(_ string) (string, error) { return "", errNotBuilt }

// FingerprintOf is the fingerprint of the key of cert.
func FingerprintOf(_ *x509.Certificate) string { return "" }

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
