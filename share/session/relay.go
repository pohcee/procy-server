// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"io"
	"sync"
)

// Relay copies both ways and passes the end of one direction on with CloseWrite, so that the other direction can
// still finish. An error in either direction closes both. It returns when both directions have ended, with a and b
// closed.
func Relay(a, b Conn) (aToB, bToA int64) {
	var closeOnce sync.Once
	closeBoth := func() {
		closeOnce.Do(func() {
			_ = a.Close()
			_ = b.Close()
		})
	}
	var wg sync.WaitGroup
	half := func(dst, src Conn, n *int64) {
		defer wg.Done()
		var err error
		*n, err = io.Copy(dst, src)
		if err != nil || dst.CloseWrite() != nil {
			closeBoth()
		}
	}
	wg.Add(2)
	go half(b, a, &aToB)
	go half(a, b, &bToA)
	wg.Wait()
	closeBoth()
	return aToB, bToA
}
