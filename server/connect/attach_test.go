package connect

import (
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/tenant"
)

// An attachment (the stream exists, procy and the device hold it) whose device result hasn't arrived yet is paused
// on a server stop: procy takes any end as final and would abort the stream the device still holds.
func TestAttachmentStopBeforeResult(t *testing.T) {
	b := &fakeBackend{}
	b.session = resumableSession(b, nil) // the device's result is still on its way
	stopping := make(chan struct{})
	ws := serve(t, b, resumeRequest(streamID), Options{Resume: true, Stopping: stopping})
	a := readJSON(t, ws)
	assert.Equal(t, true, a["ok"])
	close(stopping)
	m := readJSON(t, ws)
	assert.Equal(t, "pause", m["type"], "an attachment must never get a final end on a server stop")
}

// The same when the way through the device breaks before the result arrived.
func TestAttachmentDeviceBreakBeforeResult(t *testing.T) {
	b := &fakeBackend{}
	r, w := io.Pipe()
	b.session = func(dispatch.SessionRequest) (*dispatch.Session, error) {
		s := &dispatch.Session{ReadWriteCloser: brokenStream{r, w}, Encrypted: true, Resume: true}
		s.SetResumeResult(make(chan bool))
		return s, nil
	}
	ws := serve(t, b, resumeRequest(streamID), Options{Resume: true})
	readJSON(t, ws)
	time.Sleep(20 * time.Millisecond)
	_ = w.CloseWithError(dispatch.ErrClientNotConnected)
	m := readJSON(t, ws)
	assert.Equal(t, "pause", m["type"], "got %v", m)
}

// Another person of the organization who knows a stream's id (and has no access to the device) doesn't use up its
// owner's attempts.
func TestAttemptsOfAnotherPerson(t *testing.T) {
	o := Options{Resume: true, Attempts: NewAttempts(2, 0)}
	mallory := &fakeBackend{recheckErr: &Refusal{Code: CodeNoAccess}}
	req := resumeRequest(streamID)
	req.Username, req.Session.Username = "mallory", "mallory"
	for i := 0; i < 2; i++ {
		assert.Equal(t, "no_access", readJSON(t, serve(t, mallory, req, o))["code"])
	}
	owner := &fakeBackend{}
	owner.session = resumableSession(owner, ptr(true))
	a := readJSON(t, serve(t, owner, resumeRequest(streamID), o))
	assert.Equal(t, true, a["ok"], "the owner's attempt is refused: %v", a)
}

// A full table lets attempts through: nobody can fill it for the others.
func TestAttemptsTableFull(t *testing.T) {
	att := NewAttempts(30, 0)
	for i := 0; len(att.counts) < attemptsMax; i++ {
		att.allow(tenantN(i/attemptsPerUser), "u", streamN(i))
	}
	assert.True(t, att.allow("victim-org", "victim", "s1"), "another organization's first attempt is let through")
}

func tenantN(i int) tenant.ID { return tenant.ID(time.Duration(i).String()) }
func streamN(i int) string    { return "s" + time.Duration(i).String() }

// Every connection a person may have open can come back after a restart: the streams a person may try a minute
// cover [connect] max_per_user, also when it is set higher than the default.
func TestAttemptsCoverMaxPerUser(t *testing.T) {
	for _, maxPerUser := range []int{100, 500} {
		att := NewAttempts(30, maxPerUser)
		for i := range maxPerUser {
			require.True(t, att.allow("org-a", "jason", streamN(i)), "stream %d of %d", i, maxPerUser)
		}
		n := maxPerUser
		for att.allow("org-a", "jason", streamN(n)) {
			n++
		}
		assert.Equal(t, 2*maxPerUser, n, "twice the open connections, for those that ended in the same minute")
	}
}
