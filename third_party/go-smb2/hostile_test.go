package smb2

import (
	"encoding/binary"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// intime fails if f doesn't return soon, or panics.
func intime(t *testing.T, f func()) {
	t.Helper()
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		f()
	}()
	select {
	case p := <-done:
		if p != nil {
			t.Fatal("panic:", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("still running")
	}
}

// changed changes the answers to one command, from the first byte after their header.
func changed(command uint16, change func([]byte) []byte) func(smbtest.Request, []byte) []byte {
	return func(r smbtest.Request, b []byte) []byte {
		if r.Command != command {
			return b
		}
		return append(b[:64:64], change(b[64:])...)
	}
}

func put16(at int, values ...uint16) func([]byte) []byte {
	return func(b []byte) []byte {
		for i, v := range values {
			binary.LittleEndian.PutUint16(b[at+2*i:], v)
		}
		return b
	}
}

func TestRefusesSenselessNegotiation(t *testing.T) {
	for name, change := range map[string]func([]byte) []byte{
		"try again":    put16(4, 0x02FF),
		"unknown":      put16(4, 0x0999),
		"no transacts": put16(28, 0, 0),
		"no reads":     put16(32, 0, 0),
		"no writes":    put16(36, 1, 0),
		"buffer past the end": func(b []byte) []byte {
			return put16(56, 0xF000, 0x1200)(append(b, make([]byte, 0x10400)...))
		},
	} {
		t.Run(name, func(t *testing.T) {
			intime(t, func() {
				_, err := signIn(t, &smbtest.Server{Change: changed(smbtest.Negotiate, change), Dialect: 0x0302}, true)
				require.Error(t, err)
			})
		})
	}
	t.Run("sign-in", func(t *testing.T) {
		intime(t, func() {
			_, err := signIn(t, &smbtest.Server{Change: changed(smbtest.SessionSetup, func(b []byte) []byte {
				return put16(4, 0xF000, 0x1200)(append(b, make([]byte, 0x10400)...))
			})}, true)
			require.Error(t, err)
		})
	})
}

// mount opens a file on a server.
func mount(t *testing.T, server *smbtest.Server) (*Share, *File) {
	t.Helper()
	session, err := signIn(t, server, true)
	require.NoError(t, err)
	share, err := session.Mount("data")
	require.NoError(t, err)
	f, err := share.Open("a")
	require.NoError(t, err)
	return share, f
}

// The length of an answer comes first, and memory was made for it at once: 16 MiB for each connection, before any sign-in.
func TestLengthOfAnswer(t *testing.T) {
	for _, signedIn := range []bool{false, true} {
		var long atomic.Bool
		server := &smbtest.Server{Handle: strict()}
		server.Change = func(r smbtest.Request, b []byte) []byte {
			if signedIn && r.Command != smbtest.Read {
				return b
			}
			long.Store(true)
			_, _ = server.Conn().Write([]byte{0, 0xFF, 0xFF, 0xFF})
			return nil
		}
		intime(t, func() {
			if !signedIn {
				_, err := signIn(t, server, true)
				assert.Error(t, err)
				return
			}
			_, f := mount(t, server)
			_, err := f.ReadAt(make([]byte, 10), 0)
			assert.Error(t, err)
		})
		assert.True(t, long.Load())
	}
}
