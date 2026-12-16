package smb2

import (
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// silent answers everything but reads.
func silent() *smbtest.Server {
	server := &smbtest.Server{Handle: strict()}
	server.Change = func(r smbtest.Request, b []byte) []byte {
		if r.Command == smbtest.Read {
			return nil
		}
		return b
	}
	return server
}

func reading(server *smbtest.Server) bool {
	for _, r := range server.Requests() {
		if r.Command == smbtest.Read {
			return true
		}
	}
	return false
}

// However a connection ends, whatever waits for an answer gets an error, and so does whatever comes later.
func TestEndOfConnection(t *testing.T) {
	for name, end := range map[string]func(*smbtest.Server, *Session){
		"server": func(s *smbtest.Server, _ *Session) { _ = s.Conn().Close() },
		"client": func(_ *smbtest.Server, s *Session) { _ = s.Logoff() },
	} {
		t.Run(name, func(t *testing.T) {
			server := silent()
			session, err := signIn(t, server, true)
			require.NoError(t, err)
			share, err := session.Mount("data")
			require.NoError(t, err)
			f, err := share.Open("a")
			require.NoError(t, err)
			go func() {
				assert.Eventually(t, func() bool { return reading(server) }, time.Second, time.Millisecond)
				end(server, session)
			}()
			intime(t, func() {
				_, err := f.ReadAt(make([]byte, 10), 0)
				assert.Error(t, err)
			})
			intime(t, func() { <-session.Done() })
			intime(t, func() {
				_, err := share.Open("b")
				assert.Error(t, err)
				if name == "client" {
					assert.ErrorIs(t, err, net.ErrClosed)
				}
			})
		})
	}
}

// A server that doesn't read what we send, and then sends something wrong, doesn't leave anybody waiting.
func TestEndWhileSending(t *testing.T) {
	server := &smbtest.Server{Handle: strict()}
	done := make(chan struct{})
	defer close(done)
	server.Change = func(r smbtest.Request, b []byte) []byte {
		if r.Command == smbtest.Write {
			time.Sleep(100 * time.Millisecond) // until the others have filled the connection
			_, _ = server.Conn().Write([]byte{0xFF, 0, 0, 0})
			<-done
		}
		return b
	}
	_, f := mount(t, server)
	intime(t, func() {
		var wg sync.WaitGroup
		for range 64 {
			wg.Go(func() {
				_, err := f.WriteAt(make([]byte, 1<<20), 0)
				assert.Error(t, err)
			})
		}
		wg.Wait()
	})
}

// The process has one goroutine for all finalizers, and so nothing in one may wait for a server.
func TestNoRequestsFromFinalizers(t *testing.T) {
	server := &smbtest.Server{Handle: strict()}
	func() { mount(t, server) }()
	for range 3 {
		runtime.GC()
		time.Sleep(20 * time.Millisecond)
	}
	for _, r := range server.Requests() {
		require.NotEqual(t, uint16(smbtest.Close), r.Command)
	}
}
