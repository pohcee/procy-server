package remotesession

import (
	"io"

	"github.com/pohcee/procy-server/server/contain"
)

// A panic ends the session that it happens in, and nothing else. So whatever runs for a session in a goroutine of its
// own, or is called by one of the ssh package, goes through one of the contained methods here.

func errInternal() *Error {
	return &Error{CodeInternal, "Something went wrong on the server. Try again."}
}

// contained runs a part of the session's work. If that panics, it ends the session and returns false.
func (s *session) contained(do func()) bool {
	p := contain.Do(do)
	if p != nil {
		s.crash(p)
	}
	return p == nil
}

// crash ends the session because of a panic. The first one is logged: others may follow from it. The browser shows the
// same as after a lost connection, and can connect again.
func (s *session) crash(p *contain.Panic) {
	if s.crashed.CompareAndSwap(false, true) {
		s.m.log.Errorf("session %s: %s", s.info.SessionID, p)
	}
	reason := ReasonDisconnected
	if s.info.Kind == KindRDP {
		reason = ReasonConnectionLost
	}
	if again := contain.Do(func() { s.end(reason, nil) }); again != nil {
		s.m.log.Errorf("session %s: ending it: %s", s.info.SessionID, again)
	}
}

// guardedWriter is what the ssh package writes output to.
type guardedWriter struct {
	s *session
	io.Writer
}

func (w guardedWriter) Write(p []byte) (n int, err error) {
	if !w.s.contained(func() { n, err = w.Writer.Write(p) }) {
		return 0, errEnded
	}
	return n, err
}

// contained runs a part of the websocket's work. If that panics, it ends the session of the websocket, if there is one,
// and the websocket after it, and returns false.
func (m *Manager) contained(k *socket, do func()) bool {
	p := contain.Do(do)
	if p != nil {
		m.crash(k, k.attached(), "a websocket", p)
	}
	return p == nil
}

// crash ends a session, which may be nil, and tells the browser at k. what says where p is from if there is no session.
func (m *Manager) crash(k *socket, s *session, what string, p *contain.Panic) {
	if s != nil {
		s.crash(p)
	} else {
		m.log.Errorf("%s: %s", what, p)
	}
	if s == nil || !s.has(k) { // or else it gets the reason
		k.fail(errInternal())
	}
}

// has is true if k is attached.
func (s *session) has(k *socket) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.att == k
}

// guardedStream is a connection to a device. The ssh and tls packages use it in goroutines of their own.
type guardedStream struct {
	io.ReadWriteCloser
	crashed func(*contain.Panic)
}

func (g guardedStream) Read(p []byte) (n int, err error) {
	if broken := contain.Do(func() { n, err = g.ReadWriteCloser.Read(p) }); broken != nil {
		g.crashed(broken)
		return 0, errInternal()
	}
	return n, err
}

func (g guardedStream) Write(p []byte) (n int, err error) {
	if broken := contain.Do(func() { n, err = g.ReadWriteCloser.Write(p) }); broken != nil {
		g.crashed(broken)
		return 0, errInternal()
	}
	return n, err
}

func (g guardedStream) Close() (err error) {
	if broken := contain.Do(func() { err = g.ReadWriteCloser.Close() }); broken != nil {
		g.crashed(broken)
		return errInternal()
	}
	return err
}
