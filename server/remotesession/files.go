package remotesession

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"time"

	"github.com/pohcee/procy-server/server/sessionfiles"
	"github.com/pohcee/procy-server/share/tenant"
)

// CodeSessionGone is the code of ErrNoSession.
const CodeSessionGone = "ERR_CODE_SESSION_GONE"

// ErrNoSession is the answer for a session that isn't here, also for one that the caller may not use: nothing can be
// learned from it.
var ErrNoSession = &sessionfiles.Error{Status: http.StatusNotFound, Code: CodeSessionGone,
	Message: "This terminal session has ended, or it runs on another server. Reconnect the terminal and try again."}

var errAccessLost = &sessionfiles.Error{Status: http.StatusForbidden, Message: "You don't have access to this device anymore."}

// errFilesRecordedOnly: a terminal of an approval of a recorded terminal has no files panel (it isn't recorded).
var errFilesRecordedOnly = &sessionfiles.Error{Status: http.StatusForbidden, Code: CodeAccessRequestRequired,
	Message: "Your approval is for a recorded terminal only: its files can't be opened."}

// FilesAccess are the files of a session for one request. Done must be called at its end.
type FilesAccess struct {
	*sessionfiles.Files
	Info  Info
	Owner Owner
	Done  func()
}

// Files returns the files of a session. token is the one that the page with the session has got, so another sign-in of
// the same user can't use them.
func (m *Manager) Files(ctx context.Context, owner Owner, sessionID, token string) (*FilesAccess, error) {
	hash := sha256.Sum256([]byte(token))
	return m.files(ctx, sessionID, func(s *session) bool {
		return s.owner == owner && subtle.ConstantTimeCompare(hash[:], s.filesToken[:]) == 1
	})
}

// FilesOfOwner is Files for a request with the id of an upload, which only somebody with the token can have got.
func (m *Manager) FilesOfOwner(ctx context.Context, owner Owner, sessionID string) (*FilesAccess, error) {
	return m.files(ctx, sessionID, func(s *session) bool { return s.owner == owner })
}

// FilesForTicket is Files for a request with the ticket of a download and no sign-in, whose organization is therefore
// unknown: that is the Owner's. Only the ticket gives access, so nothing else may be done with the result.
func (m *Manager) FilesForTicket(ctx context.Context, sessionID string) (*FilesAccess, error) {
	return m.files(ctx, sessionID, func(*session) bool { return true })
}

func (m *Manager) files(ctx context.Context, sessionID string, may func(*session) bool) (*FilesAccess, error) {
	m.mu.Lock()
	s := m.sessions[sessionID]
	if s != nil && !m.closed && s.info.RecordedOnly {
		m.mu.Unlock()
		if _, ok := s.backendIf(may); ok { // its owner learns why; anybody else that there is no such session
			return nil, errFilesRecordedOnly
		}
		return nil, ErrNoSession
	}
	if s == nil || m.closed || s.files == nil { // the last one is a desktop
		m.mu.Unlock()
		return nil, ErrNoSession
	}
	m.work.Add(1) // Close waits for the end of the request
	m.mu.Unlock()
	given := false
	defer func() {
		if !given {
			m.work.Done()
		}
	}()

	b, ok := s.backendIf(may)
	if !ok {
		return nil, ErrNoSession
	}
	// As when a session is resumed. While the request runs, the session's own checks end it.
	if _, err := authorizeTarget(tenant.WithID(ctx, s.owner.Tenant), b, s.info); err != nil && !isCheckFailure(err) {
		return nil, errAccessLost
	}
	s.usedFiles()
	given = true
	return &FilesAccess{Files: s.files, Info: s.info, Owner: s.owner, Done: m.work.Done}, nil
}

// backendIf returns the backend of the attached socket, or the last one, if the session goes on and may allows it.
func (s *session) backendIf(may func(*session) bool) (Backend, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.backend, !s.ended && may(s)
}

// usedFiles notes that a person did something with files, which is as good as typing.
func (s *session) usedFiles() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastInput = time.Now()
	s.lastTraffic = s.lastInput
}

// movedFiles notes that a transfer goes on.
func (s *session) movedFiles() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.movedAt = time.Now()
	s.lastTraffic = s.movedAt
}
