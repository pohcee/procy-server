// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"io"
	"net"
	"time"
)

// netConn makes raw a net.Conn for crypto/tls. A raw that is a net.Conn is used as it is; any other has no
// deadlines (setting one does nothing), as an SSH channel or a websocket.
func netConn(raw io.ReadWriteCloser) net.Conn {
	if c, ok := raw.(net.Conn); ok {
		return c
	}
	return rwcConn{raw}
}

type rwcConn struct{ io.ReadWriteCloser }

type procyAddr struct{}

func (procyAddr) Network() string { return "procy" }
func (procyAddr) String() string  { return "procy" }

func (rwcConn) LocalAddr() net.Addr                { return procyAddr{} }
func (rwcConn) RemoteAddr() net.Addr               { return procyAddr{} }
func (rwcConn) SetDeadline(_ time.Time) error      { return nil }
func (rwcConn) SetReadDeadline(_ time.Time) error  { return nil }
func (rwcConn) SetWriteDeadline(_ time.Time) error { return nil }
