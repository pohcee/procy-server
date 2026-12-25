package remotesession

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/drives/drivestest"
)

// recordedBackend is a RecordedAuthorizer (and no TargetAuthorizer): an approval of a recorded terminal that ends at
// ends.
type recordedBackend struct{ *fakeBackend }

func (r recordedBackend) AuthorizeRecorded(ctx context.Context, id, kind string, target Target) (time.Time, error) {
	r.emu.Lock()
	r.recordedKinds = append(r.recordedKinds, kind)
	r.emu.Unlock()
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

// a desktop whose plan is of an approval of a recorded desktop; the organization doesn't record desktops
func recordedDesktop(t *testing.T) (*desktopSetup, *fakeRecorder) {
	s := newDesktops(t, Options{})
	rec := newFakeRecorder()
	s.backend.recorder = rec
	s.backend.plan.RecordedOnly, s.backend.plan.AccessRequestID = true, "req-2"
	s.backend.plan.CanSave, s.backend.plan.CanAcceptHostKey = false, false
	return s, rec
}

func (s *desktopSetup) openRecorded() (*browser, map[string]any) {
	s.t.Helper()
	p := s.page(recordedBackend{s.backend})
	p.send(desktopFrame())
	ready := p.expect("ready")
	p.expectOutput("4.size,1.0,4.1920,4.1080;")
	return p, ready
}

// A desktop of an approval of a recorded desktop is recorded as required whatever the organization's mode, with the
// approval in what is recorded, and checked as a recorded desktop.
func TestRecordedOnlyDesktop(t *testing.T) {
	s, rec := recordedDesktop(t)
	p, ready := s.openRecorded()
	assert.Equal(t, RecordRequired, ready["recording"])
	assert.Equal(t, true, ready["recorded_only"])
	assert.Equal(t, DesktopRecordedNotice, ready["notice"])
	s.guacd.Send("rect", "0", "1", "2", "3", "4")
	p.expectOutput("4.rect,1.0,1.1,1.2,1.3,1.4;")
	output, _, _ := rec.got()
	assert.Contains(t, string(output), "4.rect,1.0,1.1,1.2,1.3,1.4;", "recorded before it was shown")
	require.Eventually(t, func() bool {
		s.backend.mu.Lock()
		defer s.backend.mu.Unlock()
		return len(s.backend.started) == 1
	}, 5*time.Second, time.Millisecond)
	s.backend.mu.Lock()
	started := s.backend.started[0]
	s.backend.mu.Unlock()
	assert.True(t, started.RecordedOnly)
	assert.Equal(t, "req-2", started.AccessRequestID)
	// the session's watch checks it in the background, so it may not have run yet
	assert.Eventually(t, func() bool {
		s.backend.emu.Lock()
		defer s.backend.emu.Unlock()
		return slices.Contains(s.backend.recordedKinds, KindRDP)
	}, 5*time.Second, time.Millisecond, "checked as a recorded desktop")

	// the websocket comes back: still recorded, still of the approval
	p.drop()
	p = s.page(recordedBackend{s.backend})
	f := resumeFrame(ready, 0)
	f["desktop"] = map[string]any{"width": 1000, "height": 700}
	p.send(f)
	again := p.expect("ready")
	assert.Equal(t, RecordRequired, again["recording"])
	assert.Equal(t, true, again["recorded_only"])
	assert.Equal(t, 1, s.backend.recordCalls, "one recording")

	// the recording fails halfway: the desktop ends, and what couldn't be recorded isn't shown
	rec.mu.Lock()
	rec.failAt = len(rec.output) + 5
	rec.mu.Unlock()
	s.guacd.Send("rect", "0", "9", "9", "9", "9")
	p.expectExit(ReasonRecordingFailed)
	assert.NotContains(t, string(p.allOutput()), "4.rect,1.0,1.9,1.9,1.9,1.9;")
}

// A recorded desktop whose recording can't start doesn't open, before anything of it is shown.
func TestRecordedOnlyDesktopNeedsItsRecording(t *testing.T) {
	s, _ := recordedDesktop(t)
	s.backend.recordErr = &Error{CodeRecordingUnavailable, "The vault is locked."}
	p := s.page(recordedBackend{s.backend})
	p.send(desktopFrame())
	p.expectError(CodeRecordingUnavailable)
	assert.Empty(t, p.allOutput())
	assert.Empty(t, s.backend.started)
}

// It ends with its approval (it expired, or was revoked); a backend that can't check it ends it at once.
func TestRecordedOnlyDesktopEndsWithItsApproval(t *testing.T) {
	s, _ := recordedDesktop(t)
	ends := time.Now().Add(95 * time.Second)
	s.backend.setEnds(ends)
	p, _ := s.openRecorded()
	p.expectExit(ReasonAccessEnded)
	assert.WithinDuration(t, ends, time.Now(), time.Second)

	s2, _ := recordedDesktop(t)
	p = s2.page(s2.backend) // fakeBackend: no RecordedAuthorizer
	p.send(desktopFrame())
	p.expect("ready")
	p.expectExit(ReasonAccessEnded)
}
