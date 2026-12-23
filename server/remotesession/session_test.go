package remotesession

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (b *browser) allOutput() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Clone(b.output)
}

func TestResumeContinuesWhereTheBrowserWas(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		p, ready := s.open()
		p.send(map[string]any{"type": "token_received"})
		p.typed("one\r")
		p.expectOutput("<one>\r\n$ ")
		received := p.count()
		p.typed("two\r") // answered while nobody is there
		p.drop()
		time.Sleep(4 * time.Minute)

		p, again := s.resume(ready, received)
		assert.EqualValues(t, received, again["offset"])
		assert.Equal(t, false, again["truncated"])
		assert.Equal(t, "ubuntu", again["username"])
		assert.NotEqual(t, ready["resume_token"], again["resume_token"])
		p.typed("three\r")
		p.until("rest", func() bool { return bytes.HasSuffix(p.output, []byte("<three>\r\n$ ")) })
		assert.Equal(t, "<two>\r\n$ <three>\r\n$ ", string(p.allOutput()))

		p.drop() // a reload starts with nothing
		p, again = s.resume(again, 0)
		assert.EqualValues(t, 0, again["offset"])
		assert.EqualValues(t, len("$ <one>\r\n$ <two>\r\n$ <three>\r\n$ "), again["end"]) // up to there it is a replay
		assert.Equal(t, false, again["truncated"])
		p.expectOutput("$ <one>\r\n$ <two>\r\n$ <three>\r\n$ ")
		assert.Len(t, s.backend.started, 1)
		assert.Empty(t, s.endings())
	})
}

func TestNothingIsLostOrDoubledWhileOutputRuns(t *testing.T) {
	var want bytes.Buffer
	for i := range 300000 {
		fmt.Fprintf(&want, "line %d €\r\n", i)
	}
	program := func(c *terminal) {
		_, _ = c.in.ReadByte()
		_, _ = c.Write(want.Bytes())
		_, _ = c.in.ReadByte()
		c.exit(0)
	}
	// continues takes the rest of the output with one socket after the other. Each stops reading at
	// some point, and loses what is under way to it.
	continues := func(t *testing.T, o Options, leave func(*browser), lossy bool) {
		run(t, o, func(s *setup) {
			s.device.shell = program
			p := s.page()
			p.send(openFrame())
			ready := p.expect("ready")
			p.typed("g")
			p.drop()
			got := make([]byte, 0, want.Len())
			rounds, cut := 0, 0
			for len(got) < want.Len() {
				rounds++
				p = s.connect(s.backend)
				p.stopAt = 137123
				go p.readLoop()
				p.send(resumeFrame(ready, int64(len(got))))
				ready = p.expect("ready")
				offset := int(ready["offset"].(float64))
				if ready["truncated"] == true {
					cut++
					require.Greater(t, offset, len(got))
					got = append(got, want.Bytes()[len(got):offset]...)
				}
				require.Equal(t, len(got), offset)
				end := min(want.Len()-offset, 137123)
				p.until("output", func() bool { return len(p.output) >= end })
				got = append(got, p.allOutput()...)
				leave(p)
			}
			assert.True(t, bytes.Equal(want.Bytes(), got))
			assert.Greater(t, rounds, 5)
			if !lossy {
				// The very first one left without another taking over.
				assert.LessOrEqual(t, cut, 1)
			}
		})
	}
	t.Run("taken over", func(t *testing.T) {
		continues(t, Options{BufferBytes: 64 << 10}, func(*browser) {}, false)
	})
	t.Run("dropped", func(t *testing.T) {
		continues(t, Options{}, func(p *browser) { _ = p.conn.NetConn().Close() }, true)
	})
}

func TestTruncatedReplay(t *testing.T) {
	run(t, Options{BufferBytes: 4096}, func(s *setup) {
		s.device.shell = func(c *terminal) {
			_, _ = io.WriteString(c, "$ ")
			_, _ = c.line()
			_, _ = io.WriteString(c, strings.Repeat("€", 3001))
			_, _ = c.line()
			c.exit(0)
		}
		p, ready := s.open()
		p.typed("\r")
		p.drop()
		time.Sleep(time.Second)
		p, again := s.resume(ready, 2)
		assert.Equal(t, true, again["truncated"])
		const end = 2 + 3*3001
		offset := int64(again["offset"].(float64))
		assert.GreaterOrEqual(t, offset, int64(end-4096))
		assert.Less(t, offset, int64(end-4096+3))
		p.until("replay", func() bool { return offset+int64(len(p.output)) == end })
		assert.Equal(t, strings.Repeat("€", int(end-offset)/3), string(p.allOutput()))
	})
}

func TestResumeFailuresLookTheSame(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		p, ready := s.open()
		messages := map[any]bool{}
		try := func(b Backend, f map[string]any) {
			t.Helper()
			x := s.connect(b)
			go x.readLoop()
			x.send(f)
			messages[x.expectError(CodeResumeFailed)["message"]] = true
		}
		good := resumeFrame(ready, 0)
		try(s.with(Owner{"acme", "joe"}), good)
		try(s.with(Owner{"other", "jane"}), good)
		wrong := resumeFrame(ready, 0)
		wrong["token"] = strings.Repeat("A", 43)
		try(s.backend, wrong)
		wrong["token"] = ""
		try(s.backend, wrong)
		unknown := resumeFrame(ready, 0)
		unknown["session_id"] = "nope"
		try(s.backend, unknown)
		refused := s.with(testOwner)
		refused.authorize = errors.New("no access")
		try(refused, good)

		p.typed("still here\r") // none of that disturbed the session
		p.expectOutput("<still here>")
		p.typed("exit 0\r")
		p.expectExit(ReasonExited)
		try(s.backend, good)
		assert.Len(t, messages, 1)
	})
}

func TestPreviousTokenWorksUntilTheNewOneIsConfirmed(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		p, first := s.open()
		p.send(map[string]any{"type": "token_received"})
		p.drop()

		// The network goes away right after each resume: the page never sees the new token.
		for range 3 {
			p, _ = s.resume(first, 0)
			p.drop()
		}
		p, second := s.resume(first, 0)
		p.send(map[string]any{"type": "token_received"})
		p.send(map[string]any{"type": "ping"})
		p.expect("pong")
		p.drop()

		x := s.page()
		x.send(resumeFrame(first, 0))
		x.expectError(CodeResumeFailed)

		// The page has the new token, but its confirmation got lost: both work.
		p, third := s.resume(second, 0)
		p.drop()
		p, _ = s.resume(third, 0)
		p.drop()
		x = s.page()
		x.send(resumeFrame(second, 0)) // it used the third, so it can't need the second
		x.expectError(CodeResumeFailed)
	})
}

func TestSecondSocketTakesOver(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		first, ready := s.open()
		second, _ := s.resume(ready, first.count())
		first.expectExit(ReasonTakenOver)
		second.typed("hello\r")
		second.expectOutput("<hello>")
		assert.Empty(t, s.endings())
		assert.NotContains(t, string(first.allOutput()), "hello")
	})
}

func TestSizeFollowsTheBrowser(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		sizes := make(chan size, 10)
		s.device.shell = func(c *terminal) {
			go func() {
				for z := range c.sizes {
					sizes <- z
				}
			}()
			echoShell(c)
			close(c.sizes)
		}
		p, ready := s.open()
		assert.Equal(t, size{100, 30}, <-sizes)
		p.send(map[string]any{"type": "resize", "cols": 120, "rows": 40})
		assert.Equal(t, size{120, 40}, <-sizes)
		p.send(map[string]any{"type": "resize", "cols": 0, "rows": 0}) // a hidden tab
		p.send(map[string]any{"type": "resize", "cols": 1 << 30, "rows": 5})
		assert.Equal(t, size{maxCells, 5}, <-sizes)
		p.drop()
		p, _ = s.resume(ready, 0)
		assert.Equal(t, size{100, 30}, <-sizes)
		p.typed("exit 0\r")
		p.expectExit(ReasonExited)
	})
}

// flood is a program that prints until Ctrl+C arrives, like "yes".
func flood(total int64, printed *atomic.Int64) func(*terminal) {
	return func(c *terminal) {
		_, _ = io.WriteString(c, "$ ")
		_, _ = c.line()
		stop := make(chan struct{})
		go func() {
			for {
				if b, err := c.in.ReadByte(); err != nil || b == 3 {
					close(stop)
					return
				}
			}
		}()
		chunk := bytes.Repeat([]byte("y\r\n"), 10000)
		for total <= 0 || printed.Load() < total {
			select {
			case <-stop:
				_, _ = io.WriteString(c, "^C")
				c.exit(130)
				return
			default:
			}
			n, err := c.Write(chunk)
			printed.Add(int64(n))
			if err != nil {
				return
			}
		}
		_, _ = io.WriteString(c, "done")
		<-stop
		c.exit(0)
	}
}

func heap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func TestFloodStaysWithinTheBuffer(t *testing.T) {
	const total = 200 << 20
	// The session's buffer, and the window of the SSH channel at both ends.
	const limit = 12 << 20
	run(t, Options{}, func(s *setup) {
		var printed atomic.Int64
		s.device.shell = flood(total, &printed)
		p := s.connect(s.backend)
		p.stopAt = 2 // reads the prompt, and nothing after it
		go p.readLoop()
		p.send(openFrame())
		ready := p.expect("ready")
		<-p.over
		before := heap()
		p.typed("\r")

		// The browser is there but doesn't read: the program has to wait.
		time.Sleep(20 * time.Second)
		assert.Less(t, printed.Load(), int64(8<<20))
		assert.Less(t, heap(), before+limit)

		// Within about a minute the server gives up on it. Nobody is there now, so nothing waits.
		time.Sleep(time.Minute)
		<-p.served
		for printed.Load() < total {
			assert.Less(t, heap(), before+limit)
			time.Sleep(time.Second)
		}
		assert.Empty(t, s.endings())

		p, again := s.resume(ready, 2)
		assert.Equal(t, true, again["truncated"])
		assert.EqualValues(t, 2+printed.Load()+int64(len("done"))-DefaultBufferBytes, again["offset"])
		p.expectOutput("done")
		p.typed("\x03")
		assert.EqualValues(t, 0, p.expectExit(ReasonExited)["code"])
		assert.Less(t, heap(), before+limit)
	})
}

func TestInterruptDuringAFlood(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		var printed atomic.Int64
		s.device.shell = flood(0, &printed)
		p, _ := s.open()
		p.typed("\r")
		p.until("flood", func() bool { p.output = nil; return p.received > 5<<20 })
		p.typed("\x03")
		exit := p.expectExit(ReasonExited)
		assert.EqualValues(t, 130, exit["code"])
		assert.True(t, bytes.HasSuffix(p.allOutput(), []byte("^C")), "everything printed before the end is shown")
	})
	run(t, Options{}, func(s *setup) { // into a browser that doesn't read
		var printed atomic.Int64
		s.device.shell = flood(0, &printed)
		p := s.connect(s.backend)
		p.send(openFrame())
		for {
			_, data, err := p.conn.ReadMessage()
			require.NoError(t, err)
			if bytes.HasPrefix(data, []byte("$")) {
				break
			}
		}
		p.typed("\r")
		time.Sleep(5 * time.Second)
		stuck := printed.Load()
		time.Sleep(5 * time.Second)
		require.Equal(t, stuck, printed.Load())
		p.typed("\x03")
		time.Sleep(5 * time.Second)
		go p.readLoop() // it comes back to life
		assert.EqualValues(t, 130, p.expectExit(ReasonExited)["code"])
	})
}

func TestLargePasteIsDeliveredIntact(t *testing.T) {
	paste := bytes.Repeat([]byte("größer als 64 KiB …\n"), 500000) // 11 MB
	run(t, Options{BufferBytes: 64 << 10}, func(s *setup) {
		s.device.shell = func(c *terminal) {
			_, _ = io.WriteString(c, "$ ")
			time.Sleep(3 * time.Minute)                                // busy: the paste has to wait, longer than a ping
			_, _ = io.Copy(c, io.LimitReader(c.in, int64(len(paste)))) // prints what it reads, like cat
			c.exit(0)
		}
		p, _ := s.open()
		go func() {
			for rest := paste; len(rest) > 0; {
				n := min(32<<10, len(rest))
				if p.conn.WriteMessage(websocket.BinaryMessage, rest[:n]) != nil {
					return
				}
				rest = rest[n:]
			}
		}()
		p.expectExit(ReasonExited)
		assert.True(t, bytes.Equal(paste, p.allOutput()))
	})
}

// While the device takes no input, the server can't read the page's pings. The page must not take that for a dead
// connection: what it has sent would be lost.
func TestWaitingForTheDeviceIsNotSilence(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.shell = func(c *terminal) {
			_, _ = io.WriteString(c, "$ ")
			time.Sleep(time.Minute)
			_, _ = io.Copy(io.Discard, c.in)
		}
		p, _ := s.open()
		go func() {
			for range 200 {
				if p.conn.WriteMessage(websocket.BinaryMessage, make([]byte, 32<<10)) != nil {
					return
				}
			}
		}()
		time.Sleep(10 * time.Second)
		for range 6 {
			p.expect("pong")
			asked := time.Now()
			p.expect("pong")
			assert.LessOrEqual(t, time.Since(asked), 3*time.Second)
		}
	})
}

func TestTimeLimits(t *testing.T) {
	ends := func(s *setup, after time.Duration, reason string, start time.Time) {
		t.Helper()
		for len(s.endings()) == 0 {
			time.Sleep(time.Second)
		}
		assert.Equal(t, reason, s.endings()[0].reason)
		assert.InDelta(t, after.Seconds(), time.Since(start).Seconds(), 3)
	}
	run(t, Options{}, func(s *setup) { // nobody comes back
		p, ready := s.open()
		p.drop()
		ends(s, 5*time.Minute, ReasonDisconnected, time.Now())
		p = s.page()
		p.send(resumeFrame(ready, 0))
		p.expectError(CodeResumeFailed)
	})
	run(t, Options{}, func(s *setup) { // nothing happens
		p, _ := s.open()
		time.Sleep(20 * time.Minute)
		p.typed("x\r")
		p.expectOutput("<x>")
		start := time.Now()
		p.expectExit(ReasonIdle)
		ends(s, 30*time.Minute, ReasonIdle, start)
	})
	run(t, Options{}, func(s *setup) { // a forgotten "top"
		s.device.shell = func(c *terminal) {
			_, _ = io.WriteString(c, "$ ")
			for {
				if _, err := io.WriteString(c, "top "); err != nil {
					return
				}
				time.Sleep(time.Minute)
			}
		}
		waitLimit = 24 * time.Hour
		defer func() { waitLimit = time.Hour }()
		p, _ := s.open()
		start := time.Now()
		p.expectExit(ReasonIdle)
		ends(s, 12*time.Hour, ReasonIdle, start)
	})
	run(t, Options{ResumeFor: time.Minute, IdleAfter: 2 * time.Minute}, func(s *setup) { // configured
		p, ready := s.open()
		p.drop()
		time.Sleep(50 * time.Second)
		p, _ = s.resume(ready, 0)
		p.typed("x\r")
		start := time.Now()
		p.expectExit(ReasonIdle)
		ends(s, 2*time.Minute, ReasonIdle, start)
	})
}

// An approved access request ends the session at its end time, not at the next check.
func TestApprovalEndsTheSessionOnTime(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		ends := time.Now().Add(95 * time.Second)
		s.backend.setEnds(ends)
		p := s.connect(timedBackend{s.backend})
		go p.readLoop()
		p.send(openFrame())
		p.expect("ready")
		p.typed("x\r")
		p.expectExit(ReasonAccessEnded)
		assert.WithinDuration(t, ends, time.Now(), time.Second, "at the end time, not at a 30 s tick")
		s.backend.emu.Lock()
		defer s.backend.emu.Unlock()
		require.NotEmpty(t, s.backend.targets)
		assert.Equal(t, s.endings()[0].info.Target, s.backend.targets[0], "asked for the session's target")
	})
	run(t, Options{}, func(s *setup) { // an approval extended meanwhile: a timer that fires early asks again
		s.backend.setEnds(time.Now().Add(10 * time.Second))
		p := s.connect(timedBackend{s.backend})
		go p.readLoop()
		p.send(openFrame())
		p.expect("ready")
		s.backend.setEnds(time.Now().Add(100 * time.Second))
		time.Sleep(20 * time.Second)
		p.typed("y\r")
		p.expectOutput("y")
		p.expectExit(ReasonAccessEnded)
	})
}

// Past the end time of the approval it relies on, a check that fails ends the session: no retries.
func TestApprovalEndedAndCheckFails(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		ends := time.Now().Add(20 * time.Second)
		s.backend.setEnds(ends)
		p := s.connect(timedBackend{s.backend})
		go p.readLoop()
		p.send(openFrame())
		p.expect("ready")
		time.Sleep(5 * time.Second) // the first check has passed
		s.backend.setAuthorize(ErrCheckFailed)
		p.expectExit(ReasonAccessEnded)
		assert.WithinDuration(t, ends, time.Now(), time.Second, "at the end time, not after the retries")
	})
}

func TestLostAccessEndsTheSession(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		p, _ := s.open()
		time.Sleep(10 * time.Minute)
		start := time.Now()
		s.backend.setAuthorize(errors.New("signed out"))
		p.expectExit(ReasonAccessLost)
		assert.LessOrEqual(t, time.Since(start), time.Minute)
		assert.Equal(t, ReasonAccessLost, s.endings()[0].reason)
	})
	run(t, Options{}, func(s *setup) { // also while nobody is there
		p, _ := s.open()
		p.drop()
		s.backend.setAuthorize(errors.New("signed out"))
		time.Sleep(time.Minute)
		require.Len(t, s.endings(), 1)
	})
	run(t, Options{}, func(s *setup) { // a database that is away for a moment is no loss of access
		p, _ := s.open()
		s.backend.setAuthorize(fmt.Errorf("%w: database", ErrCheckFailed))
		time.Sleep(50 * time.Second)
		s.backend.setAuthorize(nil)
		time.Sleep(10 * time.Minute)
		p.typed("x\r")
		p.expectOutput("<x>")
		s.backend.setAuthorize(fmt.Errorf("%w: database", context.DeadlineExceeded))
		p.expectExit(ReasonAccessLost)
	})
	run(t, Options{}, func(s *setup) { // after a resume, the new sign-in counts
		p, ready := s.open()
		p.drop()
		again := s.with(testOwner)
		x := s.connect(again)
		go x.readLoop()
		x.send(resumeFrame(ready, 0))
		x.expect("ready")
		s.backend.setAuthorize(errors.New("signed out"))
		time.Sleep(10 * time.Minute)
		x.typed("x\r")
		x.expectOutput("<x>")
	})
	run(t, Options{}, func(s *setup) { // also if the old one is being asked just then
		asked, answer := make(chan struct{}), make(chan struct{})
		slow := &slowBackend{fakeBackend: s.backend, asked: asked, answer: answer, authorizeErr: errors.New("signed out")}
		p := s.connect(slow)
		go p.readLoop()
		p.send(openFrame())
		ready := p.expect("ready")
		<-asked
		x := s.connect(s.with(testOwner))
		go x.readLoop()
		x.send(resumeFrame(ready, 0))
		x.expect("ready")
		close(answer)
		time.Sleep(10 * time.Minute)
		x.typed("x\r")
		x.expectOutput("<x>")
	})
}

type slowBackend struct {
	*fakeBackend
	asked, answer chan struct{}
	authorizeErr  error
}

func (b *slowBackend) Authorize(context.Context, string) error {
	close(b.asked)
	<-b.answer
	return b.authorizeErr
}

func TestSessionsPerUser(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		var pages []*browser
		for range 10 {
			p, _ := s.open()
			pages = append(pages, p)
		}
		pages[0].drop() // one that may be resumed still counts
		p := s.page()
		p.send(openFrame())
		p.expectError(CodeTooManySessions)

		other := s.connect(s.with(Owner{"acme", "joe"}))
		go other.readLoop()
		other.send(openFrame())
		other.expect("ready")

		pages[1].send(map[string]any{"type": "disconnect"})
		pages[1].expectExit(ReasonDisconnected)
		s.open()
	})
}

// The terminals of closed tabs don't keep their user from opening others until nobody can come back to them.
func TestAbandonedSessionMakesRoom(t *testing.T) {
	run(t, Options{MaxPerUser: 2}, func(s *setup) {
		stays, _ := s.open()
		p, ready := s.open()
		p.drop()
		time.Sleep(sessionWaits - 5*time.Second)
		p = s.page()
		p.send(openFrame())
		p.expectError(CodeTooManySessions) // a program may be running in it

		time.Sleep(5 * time.Second)
		s.open()
		p = s.page()
		p.send(resumeFrame(ready, 0))
		p.expectError(CodeResumeFailed)
		stays.typed("\r")
		p = s.page()
		p.send(openFrame())
		p.expectError(CodeTooManySessions) // nobody else's is ended, and none that is in use
	})
}

// The browser goes on saving a file after the tab of its terminal is closed.
func TestAbandonedSessionWithATransferStays(t *testing.T) {
	run(t, Options{MaxPerUser: 1}, func(s *setup) {
		p, ready := s.open()
		p.drop()
		for range 6 {
			time.Sleep(10 * time.Second)
			s.m.sessions[ready["session_id"].(string)].movedFiles()
		}
		p = s.page()
		p.send(openFrame())
		p.expectError(CodeTooManySessions)
		time.Sleep(sessionWaits)
		s.open()
	})
}

func TestDeviceGoesAway(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		p, _ := s.open()
		s.device.cut()
		assert.Nil(t, p.expectExit(ReasonDeviceOffline)["code"])
	})
	run(t, Options{}, func(s *setup) { // without a word
		silent := make(chan struct{})
		s.backend.dial = func(ctx context.Context) (io.ReadWriteCloser, error) {
			s.backend.dial = nil
			c, err := s.backend.Dial(ctx, "", KindSSH, Target{})
			return &mutedConn{c, silent}, err
		}
		p, _ := s.open()
		time.Sleep(20 * time.Minute) // a quiet session stays
		start := time.Now()
		close(silent)
		p.expectExit(ReasonDeviceOffline)
		assert.LessOrEqual(t, time.Since(start), 90*time.Second)
	})
}

// mutedConn swallows everything once silent is closed, like a host that lost its power.
type mutedConn struct {
	io.ReadWriteCloser
	silent chan struct{}
}

func (c *mutedConn) Write(p []byte) (int, error) {
	select {
	case <-c.silent:
		return len(p), nil
	default:
		return c.ReadWriteCloser.Write(p)
	}
}

func TestHalfOpenWebsocketIsNoticed(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		p := s.connect(s.backend)
		p.conn.SetPingHandler(func(string) error { return nil }) // data arrives, but no answer gets back
		go p.readLoop()
		p.send(openFrame())
		p.expect("ready")
		start := time.Now()
		<-p.served
		assert.LessOrEqual(t, time.Since(start), 75*time.Second)
		assert.Empty(t, s.endings())
	})
	run(t, Options{}, func(s *setup) { // one that never says anything
		start := time.Now()
		p := s.page()
		<-p.served
		assert.LessOrEqual(t, time.Since(start), time.Minute)
	})
}

func TestGarbage(t *testing.T) {
	first := map[string][]byte{
		"no json":      []byte("hello"),
		"no object":    []byte(`[1]`),
		"no type":      []byte(`{}`),
		"wrong type":   []byte(`{"type":"open","client_id":5}`),
		"unknown":      []byte(`{"type":"dance"}`),
		"no client":    []byte(`{"type":"open","kind":"ssh"}`),
		"unknown kind": []byte(`{"type":"open","kind":"vnc","client_id":"c"}`),
		"long client":  []byte(`{"type":"open","kind":"ssh","client_id":"` + strings.Repeat("c", 300) + `"}`),
		"wrong port":   []byte(`{"type":"open","kind":"ssh","client_id":"c","port":70000}`),
		"negative":     []byte(`{"type":"resume","session_id":"a","token":"b","received":-1}`),
		"ping first":   []byte(`{"type":"ping"}`),
		"too large":    bytes.Repeat([]byte(" "), maxFirstFrame+1),
	}
	run(t, Options{}, func(s *setup) {
		for name, data := range first {
			p := s.page()
			require.NoError(t, p.conn.WriteMessage(websocket.TextMessage, data), name)
			p.expectError(CodeBadRequest)
		}
		p := s.page()
		p.typed("binary")
		p.expectError(CodeBadRequest)

		p, ready := s.open()
		for name, data := range map[string][]byte{
			"json": []byte("{"), "type": []byte(`{"type":"dance"}`), "second": []byte(`{"type":"open","client_id":"c","kind":"ssh"}`),
			"large": bytes.Repeat([]byte(" "), maxFrame+1),
		} {
			require.NoError(t, p.conn.WriteMessage(websocket.TextMessage, data), name)
			p.expectError(CodeBadRequest)
			p, ready = s.resume(ready, 0) // the shell isn't lost
		}
		require.NoError(t, p.conn.WriteMessage(websocket.BinaryMessage, make([]byte, maxFrame)))
		p.send(map[string]any{"type": "answers", "answers": []string{"nobody asked"}})
		p.send(map[string]any{"type": "ping"})
		p.expect("pong")
	})
	run(t, Options{}, func(s *setup) { // an answer that doesn't fit the prompts
		s.device.config = s.device.interactive(map[string]string{"Code: ": "1"})
		p := s.page()
		p.send(openFrame())
		p.expect("prompt")
		p.send(map[string]any{"type": "answers", "answers": []string{}})
		p.expectError(CodeBadRequest)
	})
}

func TestClose(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		attached, _ := s.open()
		detached, _ := s.open()
		detached.drop()
		var printed atomic.Int64
		s.device.shell = flood(0, &printed)
		stuck := s.connect(s.backend)
		stuck.send(openFrame())
		stuck.typed("\r")
		signing := s.connect(s.with(Owner{"acme", "joe"}))
		go signing.readLoop()
		f := openFrame()
		f["username"] = "joe"
		signing.send(f)
		signing.expect("auth_required")
		unopened := s.page()
		time.Sleep(10 * time.Second)

		start := time.Now()
		s.m.Close()
		assert.LessOrEqual(t, time.Since(start), closeLimit)
		attached.expectExit(ReasonServerStopping)
		signing.expectExit(ReasonServerStopping)
		unopened.expectExit(ReasonServerStopping)
		<-stuck.served
		require.Len(t, s.endings(), len(s.backend.started))
		for _, e := range s.endings() {
			assert.Equal(t, ReasonServerStopping, e.reason)
		}
		late := s.page()
		late.expectExit(ReasonServerStopping)
		<-late.served
		s.m.Close()
	})
}

func TestLostBeforeReadyEndsTheSession(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		shown := make(chan struct{})
		s.device.shell = func(c *terminal) { <-shown; echoShell(c) }
		var p *browser
		// The browser goes while the shell starts.
		b := &leavingBackend{fakeBackend: s.backend, leave: func() { p.drop(); time.Sleep(time.Second) }}
		p = s.connect(b)
		go p.readLoop()
		p.send(openFrame())
		time.Sleep(10 * time.Second)
		close(shown)
		require.Len(t, s.endings(), 1)
		assert.Equal(t, ReasonDisconnected, s.endings()[0].reason)
	})
}

type leavingBackend struct {
	*fakeBackend
	leave func()
}

func (b *leavingBackend) Started(i Info) {
	b.fakeBackend.Started(i)
	b.leave()
}

func TestSocketLostJustAsTheSessionEnds(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		server, client := websocketPair(t)
		defer client.Close()
		k := newSocket(context.Background(), server)
		sess := newSession(s.m, s.backend, Info{}, size{80, 24})
		require.True(t, sess.start(k, ""))
		_, _, _, _ = k.take() // the ready frame is out
		k.kill()
		sess.end(ReasonExited, nil)
		go func() { k.writeLoop(); k.written() }()
		select {
		case <-k.over:
		case <-time.After(time.Minute):
			t.Error("the write loop goes on")
		}
	})
}
