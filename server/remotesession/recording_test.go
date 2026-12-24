package remotesession

import (
	"bytes"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sentence is an error for the person, as a Recorder gives.
type sentence string

func (s sentence) Error() string { return string(s) }

// fakeRecorder keeps what it is given. It can be slow, and fail after some bytes or on request.
type fakeRecorder struct {
	mu       sync.Mutex
	output   []byte
	sizes    []size
	closed   []string
	failAt   int           // Output fails once this many bytes were given; 0: never
	delay    time.Duration // of every Output
	err      error
	failed   chan struct{}
	failOnce sync.Once
	resets   int
	pointer  []size // where the person moved the pointer, as x and y
}

func (r *fakeRecorder) Reset() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resets++
	return r.err
}

func (r *fakeRecorder) MovePointer(x, y int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pointer = append(r.pointer, size{x, y})
}

func newFakeRecorder() *fakeRecorder { return &fakeRecorder{failed: make(chan struct{})} }

func (r *fakeRecorder) start(cols, rows int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sizes = append(r.sizes, size{cols, rows})
}

func (r *fakeRecorder) fail(err error) {
	r.failOnce.Do(func() {
		r.mu.Lock()
		r.err = err
		r.mu.Unlock()
		close(r.failed)
	})
}

func (r *fakeRecorder) Output(p []byte) error {
	time.Sleep(r.delay)
	r.mu.Lock()
	if r.err == nil && len(r.closed) == 0 {
		r.output = append(r.output, p...)
		if r.failAt > 0 && len(r.output) >= r.failAt {
			r.mu.Unlock()
			r.fail(sentence("The recording has reached its size limit."))
			return r.Err()
		}
	}
	r.mu.Unlock()
	return r.Err()
}

func (r *fakeRecorder) Resize(cols, rows int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sizes = append(r.sizes, size{cols, rows})
	return r.err
}

func (r *fakeRecorder) Failed() <-chan struct{} { return r.failed }

func (r *fakeRecorder) Err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

func (r *fakeRecorder) Close(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = append(r.closed, reason)
}

func (r *fakeRecorder) got() (output []byte, sizes []size, closed []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return bytes.Clone(r.output), append([]size{}, r.sizes...), append([]string{}, r.closed...)
}

func recordWith(s *setup, mode string) *fakeRecorder {
	s.backend.plan.Record = mode
	s.backend.recorder = newFakeRecorder()
	return s.backend.recorder
}

func TestRecordingOffChangesNothing(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		p, ready := s.open()
		_, ok := ready["recording"]
		assert.False(t, ok, "the ready frame is as before")
		p.typed("exit 0\r")
		p.expectExit(ReasonExited)
		assert.Zero(t, s.backend.recordCalls, "nothing asks for a recording")
	})
}

func TestRecordsOutputAndSizes(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		rec := recordWith(s, RecordOn)
		p, ready := s.open()
		assert.Equal(t, RecordOn, ready["recording"])
		p.typed("héllo\r")
		p.expectOutput("<héllo>\r\n$ ")
		p.send(map[string]any{"type": "resize", "cols": 120, "rows": 40})
		time.Sleep(time.Second)
		p.typed("exit 3\r")
		p.expectExit(ReasonExited)
		time.Sleep(time.Second)

		output, sizes, closed := rec.got()
		assert.Equal(t, "$ <héllo>\r\n$ bye", string(output), "everything that was shown, in order")
		assert.Equal(t, []size{{100, 30}, {120, 40}}, sizes)
		assert.Equal(t, []string{ReasonExited}, closed)
	})
}

func TestRequiredRecordingThatCantStart(t *testing.T) {
	for name, err := range map[string]error{
		"refused": &Error{CodeRecordingUnavailable, "The vault is locked."},
		"broken":  errors.New("database down"),
	} {
		t.Run(name, func(t *testing.T) {
			run(t, Options{}, func(s *setup) {
				recordWith(s, RecordRequired)
				s.backend.recordErr = err
				p := s.page()
				p.send(openFrame())
				f := p.expectError(CodeRecordingUnavailable)
				if name == "refused" {
					assert.Equal(t, "The vault is locked.", f["message"])
				} else {
					assert.NotContains(t, f["message"], "database", "no internals")
				}
				assert.Empty(t, s.backend.started, "no session")
				assert.Empty(t, p.allOutput(), "nothing of the shell was shown")
			})
		})
	}
}

func TestOptionalRecordingThatCantStart(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		recordWith(s, RecordOn)
		s.backend.recordErr = &Error{CodeRecordingUnavailable, "The vault is locked."}
		p, ready := s.open()
		_, ok := ready["recording"]
		assert.False(t, ok, "not recorded")
		assert.Contains(t, ready["notice"], "not recorded")
		assert.Contains(t, ready["notice"], "The vault is locked.")
		p.typed("exit 0\r")
		p.expectExit(ReasonExited)
	})
}

func TestRequiredRecordingFailsHalfway(t *testing.T) {
	t.Run("on output", func(t *testing.T) {
		run(t, Options{}, func(s *setup) {
			rec := recordWith(s, RecordRequired)
			p, ready := s.open()
			assert.Equal(t, RecordRequired, ready["recording"])
			rec.mu.Lock()
			rec.failAt = len(rec.output) + 5
			rec.mu.Unlock()
			p.typed("a long line\r")
			p.expectExit(ReasonRecordingFailed)
			assert.NotContains(t, string(p.allOutput()), "<a long line>", "what couldn't be recorded isn't shown")
			ended := s.endings()
			require.Len(t, ended, 1)
			assert.Equal(t, ReasonRecordingFailed, ended[0].reason)
			_, _, closed := rec.got()
			assert.Equal(t, []string{ReasonRecordingFailed}, closed)
		})
	})
	t.Run("between outputs", func(t *testing.T) {
		run(t, Options{}, func(s *setup) {
			rec := recordWith(s, RecordRequired)
			p, _ := s.open()
			rec.fail(errors.New("the database stopped answering"))
			p.expectExit(ReasonRecordingFailed)
		})
	})
}

func TestOptionalRecordingFailsHalfway(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		rec := recordWith(s, RecordOn)
		p, ready := s.open()
		rec.fail(sentence("The recording has reached its size limit."))
		f := p.expect("recording")
		assert.Equal(t, "stopped", f["state"])
		assert.Contains(t, f["message"], "size limit")
		p.typed("still here\r")
		p.expectOutput("<still here>\r\n$ ")
		output, _, _ := rec.got()
		assert.NotContains(t, string(output), "still here", "nothing more is recorded")

		p.drop()
		p, again := s.resume(ready, 0)
		_, ok := again["recording"]
		assert.False(t, ok, "a resumed session says that it isn't recorded any more")
		p.typed("exit 0\r")
		p.expectExit(ReasonExited)
		time.Sleep(time.Second)
		_, _, closed := rec.got()
		assert.Equal(t, []string{ReasonExited}, closed, "closed at the end all the same")
	})
}

func TestSlowRecorderLosesNothing(t *testing.T) {
	var want bytes.Buffer
	for i := range 50000 {
		fmt.Fprintf(&want, "line %d €\r\n", i)
	}
	run(t, Options{}, func(s *setup) {
		rec := recordWith(s, RecordRequired)
		rec.delay = 10 * time.Millisecond
		s.device.shell = func(c *terminal) {
			_, _ = c.in.ReadByte()
			_, _ = c.Write(want.Bytes())
			_, _ = c.in.ReadByte()
			c.exit(0)
		}
		p := s.page()
		p.send(openFrame())
		p.expect("ready")
		p.typed("g")
		p.until("all output", func() bool { return len(p.output) >= want.Len() })
		p.typed("q")
		p.expectExit(ReasonExited)
		time.Sleep(time.Second)
		output, _, _ := rec.got()
		assert.True(t, bytes.Equal(want.Bytes(), output), "every byte recorded once, in order: %d of %d", len(output), want.Len())
		assert.True(t, bytes.Equal(want.Bytes(), p.allOutput()))
	})
}

func TestStoppingServerClosesRecordings(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		rec := recordWith(s, RecordRequired)
		p, _ := s.open()
		s.m.Close()
		p.expectExit(ReasonServerStopping)
		_, _, closed := rec.got()
		assert.Equal(t, []string{ReasonServerStopping}, closed)
	})
}

func TestResizeFloodMakesFewSizes(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		rec := recordWith(s, RecordOn)
		p, _ := s.open()
		for i := range 2000 {
			p.send(map[string]any{"type": "resize", "cols": 50 + i%100, "rows": 20})
		}
		p.send(map[string]any{"type": "resize", "cols": 132, "rows": 43})
		time.Sleep(time.Second)
		p.typed("exit 0\r")
		p.expectExit(ReasonExited)
		time.Sleep(time.Second)
		_, sizes, _ := rec.got()
		assert.Less(t, len(sizes), 6, "at most one size a second recorded")
		assert.Equal(t, size{132, 43}, sizes[len(sizes)-1], "the last one counts")
	})
}

func TestEndUnrecordedTerminals(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		p, _ := s.open() // not recorded
		terminals := s.m.Terminals(testOwner.Tenant)
		require.Len(t, terminals, 1)
		assert.False(t, terminals[0].Recorded)
		assert.Empty(t, s.m.Terminals("other"))
		assert.Len(t, s.m.Terminals(""), 1, "of all organizations")
		assert.Zero(t, s.m.EndUnrecorded(testOwner.Tenant, terminals[0].StartedAt), "only those that started before")
		assert.Zero(t, s.m.EndUnrecorded("other", time.Now().Add(time.Hour)), "only the organization's")
		assert.Equal(t, 1, s.m.EndUnrecorded(testOwner.Tenant, time.Now().Add(time.Second)))
		p.expectExit(ReasonRecordingRequired)
	})
}

func TestRecordedTerminalIsntEndedAsUnrecorded(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		recordWith(s, RecordRequired)
		p, _ := s.open()
		terminals := s.m.Terminals(testOwner.Tenant)
		require.Len(t, terminals, 1)
		assert.True(t, terminals[0].Recorded)
		assert.Zero(t, s.m.EndUnrecorded(testOwner.Tenant, time.Now().Add(time.Second)))
		p.typed("exit 0\r")
		p.expectExit(ReasonExited)
	})
}
