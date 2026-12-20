// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"
)

func tcpPair(t *testing.T) (*net.TCPConn, *net.TCPConn) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ch := make(chan net.Conn, 1)
	go func() {
		c, _ := l.Accept()
		ch <- c
	}()
	a, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b := <-ch
	t.Cleanup(func() { a.Close(); b.Close() })
	return a.(*net.TCPConn), b.(*net.TCPConn)
}

func TestRelayHalfClose(t *testing.T) {
	a, aRelay := tcpPair(t)
	bRelay, b := tcpPair(t)
	type counts struct{ aToB, bToA int64 }
	done := make(chan counts, 1)
	go func() {
		x, y := Relay(aRelay, bRelay)
		done <- counts{x, y}
	}()
	if _, err := a.Write([]byte("hi")); err != nil {
		t.Fatal(err)
	}
	if err := a.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(b)
	if err != nil || string(got) != "hi" {
		t.Fatalf("B read %q, %v", got, err)
	}
	big := bytes.Repeat([]byte("0123456789abcdef"), 1<<16)
	go func() {
		_, _ = b.Write(big)
		_ = b.CloseWrite()
	}()
	got, err = io.ReadAll(a)
	if err != nil || !bytes.Equal(got, big) {
		t.Fatalf("A read %d bytes, %v; want %d", len(got), err, len(big))
	}
	select {
	case c := <-done:
		if c.aToB != 2 || c.bToA != int64(len(big)) {
			t.Errorf("counts %+v", c)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Relay didn't return")
	}
}
