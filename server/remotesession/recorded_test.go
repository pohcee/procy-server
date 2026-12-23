package remotesession

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/drives/drivestest"
)

// recordedBackend is a RecordedAuthorizer (and no TargetAuthorizer): an approval of a recorded terminal that ends at
// ends.
type recordedBackend struct{ *fakeBackend }

func (r recordedBackend) AuthorizeRecorded(ctx context.Context, id string, target Target) (time.Time, error) {
	return r.authorizeTarget(ctx, id, target)
}

func recordedOnly(s *setup) *fakeRecorder {
	rec := recordWith(s, "") // the organization doesn't record
	s.backend.plan.RecordedOnly, s.backend.plan.AccessRequestID = true, "req-1"
	return rec
}

func (s *setup) openRecorded() (*browser, map[string]any) {
	s.t.Helper()
	p := s.connect(recordedBackend{s.backend})
	go p.readLoop()
	p.send(openFrame())
	ready := p.expect("ready")
	p.expectOutput("$ ")
	return p, ready
}

// A terminal of an approval of a recorded terminal is recorded as required whatever the organization's mode, with
// the approval in what is recorded; it has no files and adds no key.
func TestRecordedOnlyTerminal(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		rec := recordedOnly(s)
		p, ready := s.openRecorded()
		assert.Equal(t, RecordRequired, ready["recording"])
		assert.Equal(t, true, ready["recorded_only"])
		_, ok := ready["files_token"]
		assert.False(t, ok, "no files panel")
		id := ready["session_id"].(string)
		_, err := s.m.Files(context.Background(), testOwner, id, "")
		assert.ErrorIs(t, err, errFilesRecordedOnly)
		_, err = s.m.FilesForTicket(context.Background(), id)
		assert.ErrorIs(t, err, errFilesRecordedOnly)
		_, err = s.m.Files(context.Background(), Owner{Tenant: testOwner.Tenant, Username: "alex"}, id, "")
		assert.ErrorIs(t, err, ErrNoSession, "nobody else learns of it")

		p.send(map[string]any{"type": "add_key", "key_id": 3})
		added := p.expect("key_added")
		assert.Equal(t, "failed", added["result"])
		assert.Contains(t, added["message"], "recorded terminal")

		p.typed("hi\r")
		p.expectOutput("<hi>\r\n$ ")
		p.typed("exit 0\r")
		p.expectExit(ReasonExited)
		time.Sleep(time.Second)
		output, _, _ := rec.got()
		assert.Contains(t, string(output), "<hi>")
		started := s.backend.started
		require.Len(t, started, 1)
		assert.True(t, started[0].RecordedOnly)
		assert.Equal(t, "req-1", started[0].AccessRequestID)
		s.backend.emu.Lock()
		defer s.backend.emu.Unlock()
		assert.NotEmpty(t, s.backend.targets, "checked with AuthorizeRecorded")
	})
}

// If its recording can't start, the terminal doesn't; if the recording stops, the terminal ends.
func TestRecordedOnlyNeedsItsRecording(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		recordedOnly(s)
		s.backend.recordErr = &Error{CodeRecordingUnavailable, "The vault is locked."}
		p := s.connect(recordedBackend{s.backend})
		go p.readLoop()
		p.send(openFrame())
		p.expectError(CodeRecordingUnavailable)
		assert.Empty(t, s.backend.started)
	})
	run(t, Options{}, func(s *setup) {
		rec := recordedOnly(s)
		p, _ := s.openRecorded()
		rec.fail(errors.New("the database stopped answering"))
		p.expectExit(ReasonRecordingFailed)
	})
}

// It ends with its approval; a backend that can't check such a terminal ends it at once.
func TestRecordedOnlyEndsWithItsApproval(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		recordedOnly(s)
		ends := time.Now().Add(95 * time.Second)
		s.backend.setEnds(ends)
		p, _ := s.openRecorded()
		p.expectExit(ReasonAccessEnded)
		assert.WithinDuration(t, ends, time.Now(), time.Second)
	})
	run(t, Options{}, func(s *setup) {
		recordedOnly(s)
		p := s.page() // fakeBackend: no RecordedAuthorizer
		p.send(openFrame())
		p.expect("ready")
		p.expectExit(ReasonAccessEnded)
	})
}

// Only a terminal: a plan of a recorded terminal for another kind of session is refused.
func TestRecordedOnlyIsForTerminals(t *testing.T) {
	runDrives(t, func(s *setup, _ *drivestest.Memory) {
		recordedOnly(s)
		p := s.connect(recordedBackend{s.backend})
		go p.readLoop()
		p.send(driveFrameOf("sftp", nil))
		p.expectError(CodeAccessRequestRequired)
		assert.Empty(t, s.backend.started)
	})
}
