package drives_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/drives"
	"github.com/pohcee/procy-server/server/drives/drivestest"
)

const (
	message byte = iota + 1
	data
	end
	credit
	cancel
)

// computer is the other end of a drive.
type computer struct {
	t     *testing.T
	in    chan []byte // to the server
	out   chan []byte
	gone  chan struct{}
	leave func()
	done  chan error
	stats drives.Stats
	moved atomic.Int64 // over the connection to the device
	store *drivestest.Memory

	mu      sync.Mutex
	changes []drives.Change
	failed  []string
}

func (c *computer) Read() ([]byte, error) {
	select {
	case f := <-c.in:
		return f, nil
	case <-c.gone:
		return nil, io.EOF
	}
}

func (c *computer) Write(f []byte) error {
	select {
	case c.out <- bytes.Clone(f):
		return nil
	case <-c.gone:
		return io.ErrClosedPipe
	}
}

func start(t *testing.T, readOnly bool) *computer {
	t.Helper()
	c := &computer{t: t, in: make(chan []byte), out: make(chan []byte), gone: make(chan struct{}), done: make(chan error, 1), store: drivestest.New()}
	c.leave = sync.OnceFunc(func() { close(c.gone) })
	t.Cleanup(c.leave)
	go func() {
		c.done <- drives.Serve(context.Background(), c, c.store, drives.Options{
			ReadOnly: readOnly, Stats: &c.stats, Moved: c.moved.Load,
			Changed: func(ch drives.Change) { c.mu.Lock(); c.changes = append(c.changes, ch); c.mu.Unlock() },
			Failed:  func(op string, _ error) { c.mu.Lock(); c.failed = append(c.failed, op); c.mu.Unlock() },
		})
	}()
	return c
}

func (c *computer) send(kind byte, id uint32, payload []byte) {
	f := append(binary.BigEndian.AppendUint32([]byte{kind}, id), payload...)
	select {
	case c.in <- f:
	case <-c.gone:
	}
}

func (c *computer) ask(id uint32, format string, args ...any) {
	c.send(message, id, fmt.Appendf(nil, format, args...))
}

type got struct {
	kind    byte
	id      uint32
	payload []byte
}

func (c *computer) next() got {
	f := <-c.out
	return got{f[0], binary.BigEndian.Uint32(f[1:]), f[5:]}
}

type reply struct {
	Entry *drives.Entry `json:"entry"`
	Error *drives.Error `json:"error"`
	Total int64         `json:"total"`
	data  []byte
	sizes []int
}

// wait collects the data and the answer of one request, and gives credit for what comes.
func (c *computer) wait(id uint32) reply {
	c.t.Helper()
	var r reply
	for {
		g := c.next()
		require.Equal(c.t, id, g.id)
		if g.kind == message {
			require.NoError(c.t, json.Unmarshal(g.payload, &r))
			return r
		}
		require.Equal(c.t, data, g.kind)
		r.data = append(r.data, g.payload...)
		r.sizes = append(r.sizes, len(g.payload))
	}
}

func code(r reply) string {
	if r.Error == nil {
		return ""
	}
	return r.Error.Code
}

func contents(n int) []byte {
	b := make([]byte, n)
	r := rand.NewChaCha8([32]byte{1})
	_, _ = r.Read(b)
	return b
}

func TestSmallRequests(t *testing.T) {
	c := start(t, false)
	for i, tc := range []struct{ ask, code string }{
		{`{"op":"mkdir","path":"a"}`, ""},
		{`{"op":"mkdir","path":"a"}`, "exists"},
		{`{"op":"mkdir","path":"a/b"}`, ""},
		{`{"op":"rmdir","path":"a"}`, "not_empty"},
		{`{"op":"remove","path":"a"}`, "is_dir"},
		{`{"op":"rename","path":"a/b","to":"c"}`, ""},
		{`{"op":"set_time","path":"c","mtime":5}`, ""},
		{`{"op":"stat","path":"c"}`, ""},
		{`{"op":"stat","path":"a/b"}`, "not_found"},
		{`{"op":"rmdir","path":"c"}`, ""},
		{`{"op":"space"}`, ""},
		{`{"op":"chmod","path":"a"}`, "unsupported"},
		{`{"op":"stat","path":"../a"}`, "bad_request"},
		{`{"op":"stat","path":"/a"}`, "bad_request"},
		{`{"op":"stat","path":"a//b"}`, "bad_request"},
		{`{"op":"stat","path":"a\u0000"}`, "bad_request"},
		{`{"op":"rename","path":"a","to":"b/../../c"}`, "bad_request"},
		{`{"op":"rename","path":"a","to":""}`, "denied"},
		{`{"op":"rmdir","path":""}`, "denied"},
		{`{"op":"put","path":"x","size":-1}`, "bad_request"},
		{`{"op":"read","path":"x","offset":-1}`, "bad_request"},
	} {
		id := uint32(i + 1) //nolint:gosec // G115: small
		c.ask(id, "%s", tc.ask)
		assert.Equal(t, tc.code, code(c.wait(id)), tc.ask)
	}
	c.leave()
	require.NoError(t, <-c.done)
	assert.Equal(t, []drives.Change{
		{Op: "mkdir", Path: "a"}, {Op: "mkdir", Path: "a/b"}, {Op: "rename", Path: "a/b", To: "c"}, {Op: "rmdir", Path: "c"},
	}, c.changes)
	assert.Empty(t, c.failed)
}

func TestReadOnly(t *testing.T) {
	c := start(t, true)
	c.store.Put("f", []byte("hello"), 1)
	for i, op := range []string{"put", "mkdir", "rmdir", "remove", "rename", "set_time"} {
		id := uint32(i + 1) //nolint:gosec // G115: small
		c.ask(id, `{"op":%q,"path":"f","to":"g"}`, op)
		assert.Equal(t, "read_only", code(c.wait(id)), op)
	}
	c.ask(9, `{"op":"read","path":"f"}`)
	assert.Equal(t, "hello", string(c.wait(9).data))
}

func TestListInSeveralFrames(t *testing.T) {
	c := start(t, false)
	name := string(bytes.Repeat([]byte("x"), 200))
	for i := range 3000 {
		c.store.Put(fmt.Sprintf("%s%04d", name, i), nil, 1)
	}
	c.store.Put("\xff", nil, 1) // can't be named in JSON
	c.ask(1, `{"op":"list","path":""}`)
	var all []drives.Entry
	for {
		g := c.next()
		if g.kind == message {
			break
		}
		assert.LessOrEqual(t, len(g.payload), 256<<10)
		var part []drives.Entry
		require.NoError(t, json.Unmarshal(g.payload, &part))
		all = append(all, part...)
	}
	assert.Len(t, all, 3000)
}

func TestRead(t *testing.T) {
	c := start(t, false)
	big := contents(9<<20 + 12345)
	c.store.Put("big", big, 7)
	c.store.Put("empty", nil, 7)
	for i, tc := range []struct{ off, length, from, to int }{
		{0, 0, 0, len(big)},
		{100, 0, 100, len(big)},
		{100, 1000, 100, 1100},
		{len(big) - 10, 1000, len(big) - 10, len(big)},
		{len(big) + 10, 1000, 0, 0},
	} {
		id := uint32(i + 1) //nolint:gosec // G115: small
		c.ask(id, `{"op":"read","path":"big","offset":%d,"length":%d}`, tc.off, tc.length)
		c.send(credit, id, []byte{1, 0, 0, 0})
		r := c.wait(id)
		require.Nil(t, r.Error)
		assert.Equal(t, int64(len(big)), r.Entry.Size)
		assert.True(t, bytes.Equal(big[tc.from:tc.to], r.data), "%+v", tc)
	}
	c.ask(10, `{"op":"read","path":"empty"}`)
	r := c.wait(10)
	assert.Nil(t, r.Error)
	assert.Empty(t, r.data)
	c.ask(11, `{"op":"read","path":"big","expect":{"size":%d,"mtime":8}}`, len(big))
	assert.Equal(t, "changed", code(c.wait(11)))
	c.leave()
	require.NoError(t, <-c.done)
	_, open := c.store.Closed()
	assert.Zero(t, open)
}

// Nothing is sent, nor read ahead, beyond the credit, and another request isn't held up.
func TestReadWaitsForCredit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := start(t, false)
		big := contents(10 << 20)
		c.store.Put("big", big, 7)
		var mu sync.Mutex
		var asked int
		c.store.OnRead = func(_ string, _ int64, n int) error { mu.Lock(); asked += n; mu.Unlock(); return nil }
		c.ask(1, `{"op":"read","path":"big"}`)
		var b []byte
		for len(b) < 4<<20 {
			b = append(b, c.next().payload...)
		}
		synctest.Wait()
		assert.Equal(t, 4<<20, asked)
		c.ask(2, `{"op":"stat","path":"big"}`)
		assert.Nil(t, c.wait(2).Error)
		c.send(credit, 1, []byte{0, 0, 0, 3})
		assert.Len(t, c.next().payload, 3)
		c.send(cancel, 1, nil)
		assert.Equal(t, "canceled", code(c.wait(1)))
		c.leave()
		require.NoError(t, <-c.done)
	})
}

// Many reads that nobody takes from don't use more than the server's memory for it.
func TestReadMemory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := start(t, false)
		c.store.Put("big", make([]byte, 20<<20), 7)
		var mu sync.Mutex
		var now int
		hold := make(chan struct{})
		c.store.OnRead = func(_ string, off int64, n int) error {
			if off == 0 {
				return nil
			}
			mu.Lock()
			now += n
			mu.Unlock()
			<-hold
			return nil
		}
		for id := range uint32(20) {
			c.ask(id, `{"op":"read","path":"big"}`)
		}
		go func() { // some wait for memory before their first part
			for {
				select {
				case <-c.out:
				case <-c.gone:
					return
				}
			}
		}()
		synctest.Wait()
		mu.Lock()
		assert.LessOrEqual(t, now, 12<<20)
		assert.GreaterOrEqual(t, now, 11<<20)
		mu.Unlock()
		close(hold)
		c.leave()
		require.NoError(t, <-c.done)
	})
}

func TestReadOfAFileThatShrinks(t *testing.T) {
	c := start(t, false)
	c.store.Put("f", make([]byte, 1<<20), 7)
	c.store.OnRead = func(_ string, off int64, _ int) error {
		if off > 0 {
			return io.EOF
		}
		return nil
	}
	c.ask(1, `{"op":"read","path":"f"}`)
	assert.Equal(t, "changed", code(c.wait(1)))
}

// put sends a file as a computer does, and returns the answer.
func (c *computer) put(id uint32, path string, b []byte) reply {
	c.ask(id, `{"op":"put","path":%q,"size":%d,"mtime":77}`, path, len(b))
	left, open := b, 256<<10
	var ended bool
	for {
		for open > 0 && len(left) > 0 {
			n := min(open, len(left), 100_000)
			c.send(data, id, left[:n])
			left, open = left[n:], open-n
		}
		if len(left) == 0 && !ended {
			ended = true
			c.send(end, id, nil)
		}
		g := c.next()
		require.Equal(c.t, id, g.id)
		if g.kind == message {
			var r reply
			require.NoError(c.t, json.Unmarshal(g.payload, &r))
			return r
		}
		require.Equal(c.t, credit, g.kind)
		open += int(binary.BigEndian.Uint32(g.payload))
		require.LessOrEqual(c.t, open, 4<<20+256<<10)
	}
}

func TestPut(t *testing.T) {
	c := start(t, false)
	c.out = make(chan []byte, 1000) // the test's put doesn't read while it sends
	for i, n := range []int{0, 1, 256 << 10, 256<<10 + 1, 20<<20 + 17} {
		b := contents(n)
		id := uint32(i + 1) //nolint:gosec // G115: small
		r := c.put(id, "f", b)
		require.Nil(t, r.Error)
		assert.Equal(t, drives.Entry{Name: "f", Size: int64(n), MTime: 77}, *r.Entry)
		is, _ := c.store.Get("f")
		assert.True(t, bytes.Equal(b, is))
	}
	c.leave()
	require.NoError(t, <-c.done)
	assert.Len(t, c.changes, 5)
}

func TestPutThatDoesNotEndWell(t *testing.T) {
	c := start(t, false)
	c.store.Put("old", []byte("old"), 5)

	c.ask(1, `{"op":"put","path":"old","size":3,"expect":{"size":3,"mtime":6}}`)
	assert.Equal(t, "changed", code(c.wait(1)))
	c.ask(2, `{"op":"put","path":"old","size":3,"expect":{"absent":true}}`)
	assert.Equal(t, "changed", code(c.wait(2)))

	c.ask(3, `{"op":"put","path":"old","size":3}`)
	c.send(data, 3, []byte("ab"))
	c.send(end, 3, nil)
	assert.Equal(t, "bad_request", code(c.wait(3)), "too little")

	c.ask(4, `{"op":"put","path":"old","size":3}`)
	c.send(data, 4, []byte("abcd"))
	assert.Equal(t, "bad_request", code(c.wait(4)), "too much")

	c.ask(5, `{"op":"put","path":"old","size":3}`)
	c.send(cancel, 5, nil)
	assert.Equal(t, "canceled", code(c.wait(5)))

	c.store.OnWrite = func(string, int64, int) error { return &drives.Error{Code: drives.CodeNoSpace} }
	c.ask(6, `{"op":"put","path":"old","size":3}`)
	c.send(data, 6, []byte("abc"))
	assert.Equal(t, "no_space", code(c.wait(6)))

	c.store.OnWrite = func(string, int64, int) error { return errors.New("secret detail") }
	c.ask(7, `{"op":"put","path":"old","size":3}`)
	c.send(data, 7, []byte("abc"))
	r := c.wait(7)
	assert.Equal(t, "failed", code(r))
	assert.NotContains(t, r.Error.Message, "secret")

	c.leave()
	require.NoError(t, <-c.done)
	is, _ := c.store.Get("old")
	assert.Equal(t, "old", string(is))
	assert.Empty(t, c.changes)
	closed, open := c.store.Closed()
	assert.True(t, closed)
	assert.Zero(t, open)
}

// A file of which everything arrived is saved also if the computer goes; one that is cut off isn't.
func TestComputerGoesWhilePutting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := start(t, false)
		committing := make(chan struct{})
		c.store.OnCommit = func(string) error { close(committing); time.Sleep(10 * time.Second); return nil }
		c.ask(1, `{"op":"put","path":"whole","size":3}`)
		c.ask(2, `{"op":"put","path":"half","size":3}`)
		c.send(data, 2, []byte("ab"))
		c.send(data, 1, []byte("abc"))
		c.send(end, 1, nil)
		<-committing
		c.leave()
		require.NoError(t, <-c.done)
		is, _ := c.store.Get("whole")
		assert.Equal(t, "abc", string(is))
		_, there := c.store.Get("half")
		assert.False(t, there)
		_, open := c.store.Closed()
		assert.Zero(t, open)
	})
}

// A piece that couldn't be written is never forgotten because the computer went at the same time.
func TestFailedPieceIsNotCommitted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := start(t, false)
		c.store.OnWrite = func(string, int64, int) error { time.Sleep(time.Second); return errors.New("broken") }
		c.ask(1, `{"op":"put","path":"f","size":3}`)
		c.send(data, 1, []byte("abc"))
		c.send(end, 1, nil)
		synctest.Wait()
		c.leave()
		require.NoError(t, <-c.done)
		_, there := c.store.Get("f")
		assert.False(t, there)
	})
}

func TestProtocolErrorsEndTheDrive(t *testing.T) {
	for name, do := range map[string]func(*computer){
		"short frame":   func(c *computer) { c.in <- []byte{1, 2} },
		"large frame":   func(c *computer) { c.send(data, 1, make([]byte, 256<<10+1)) },
		"not JSON":      func(c *computer) { c.ask(1, `{`) },
		"long request":  func(c *computer) { c.ask(1, `{"op":"%s"}`, make([]byte, 40<<10)) },
		"unknown frame": func(c *computer) { c.ask(1, `{"op":"put","path":"a","size":9}`); c.send(9, 1, nil) },
		"same id":       func(c *computer) { c.ask(1, `{"op":"put","path":"a","size":9}`); c.ask(1, `{"op":"space"}`) },
		"empty data":    func(c *computer) { c.ask(1, `{"op":"put","path":"a","size":9}`); c.send(data, 1, nil) },
		"bad credit":    func(c *computer) { c.ask(1, `{"op":"put","path":"a","size":9}`); c.send(credit, 1, []byte{0, 0, 0, 1}) },
		"data for a read": func(c *computer) {
			c.store.Put("big", make([]byte, 5<<20), 1)
			c.ask(1, `{"op":"read","path":"big"}`)
			c.send(data, 1, []byte("a"))
		},
		"more than the credit": func(c *computer) {
			c.store.OnWrite = func(string, int64, int) error { time.Sleep(time.Second); return nil }
			c.ask(1, `{"op":"put","path":"a","size":999999}`)
			c.send(data, 1, make([]byte, 256<<10))
			c.send(data, 1, []byte{1})
		},
		"too many requests": func(c *computer) {
			for id := range uint32(33) {
				c.ask(id, `{"op":"put","path":"a","size":9}`)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := start(t, false)
				go func() {
					for {
						select {
						case <-c.out:
						case <-c.gone:
							return
						}
					}
				}()
				do(c)
				require.ErrorIs(t, <-c.done, drives.ErrProtocol)
				c.leave()
				closed, open := c.store.Closed()
				assert.True(t, closed)
				assert.Zero(t, open)
			})
		})
	}
}

func TestPanicEndsOnlyTheDrive(t *testing.T) {
	for _, where := range []string{"read", "write", "commit"} {
		t.Run(where, func(t *testing.T) {
			c := start(t, false)
			c.store.Put("f", make([]byte, 9), 1)
			c.store.OnRead = func(string, int64, int) error { panic("boom") }
			c.ask(1, `{"op":"read","path":"f"}`)
			if where != "read" {
				c = start(t, false)
				c.store.OnWrite = func(string, int64, int) error {
					if where == "write" {
						panic("boom")
					}
					return nil
				}
				c.store.OnCommit = func(string) error { panic("boom") }
				c.ask(1, `{"op":"put","path":"f","size":1}`)
				c.send(data, 1, []byte("a"))
				if where == "commit" {
					c.send(end, 1, nil)
				}
			}
			var crash *drives.CrashError
			require.ErrorAs(t, <-c.done, &crash)
		})
	}
}

func TestStalledStorageEndsTheDrive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := start(t, false)
		c.store.Put("f", make([]byte, 9), 1)
		c.store.OnRead = func(string, int64, int) error {
			for {
				if closed, _ := c.store.Closed(); closed {
					return io.ErrClosedPipe
				}
				time.Sleep(time.Second)
			}
		}
		begin := time.Now()
		c.ask(1, `{"op":"read","path":"f"}`)
		require.ErrorIs(t, <-c.done, drives.ErrStalled)
		assert.Less(t, time.Since(begin), 70*time.Second)
	})
}

func TestSetTimeOnlyOfTheExpectedFile(t *testing.T) {
	c := start(t, false)
	c.store.Put("f", []byte("abc"), 5)
	c.ask(1, `{"op":"set_time","path":"f","mtime":9,"expect":{"size":3,"mtime":4}}`)
	assert.Equal(t, "changed", code(c.wait(1)))
	c.ask(2, `{"op":"set_time","path":"f","mtime":9,"expect":{"size":3,"mtime":5}}`)
	assert.Equal(t, drives.Entry{Name: "f", Size: 3, MTime: 9}, *c.wait(2).Entry)
	c.ask(3, `{"op":"set_time","path":"f","mtime":10}`)
	assert.EqualValues(t, 10, c.wait(3).Entry.MTime)
}

func TestRemoveOnlyTheExpectedFile(t *testing.T) {
	c := start(t, false)
	c.store.Put("f", []byte("abc"), 5)
	c.ask(1, `{"op":"remove","path":"f","expect":{"size":3,"mtime":4}}`)
	assert.Equal(t, "changed", code(c.wait(1)))
	c.ask(2, `{"op":"remove","path":"f","expect":{"size":3,"mtime":5}}`)
	assert.Empty(t, code(c.wait(2)))
	c.ask(3, `{"op":"stat","path":"f"}`)
	assert.Equal(t, "not_found", code(c.wait(3)))
}

func TestRenameOnlyOverTheExpectedFile(t *testing.T) {
	c := start(t, false)
	c.store.Put("new", []byte("new"), 7)
	c.store.Put("f", []byte("abc"), 5)
	c.ask(1, `{"op":"rename","path":"new","to":"f","replace":true,"expect":{"size":3,"mtime":4}}`)
	assert.Equal(t, "changed", code(c.wait(1)))
	c.ask(2, `{"op":"rename","path":"new","to":"f","replace":true,"expect":{"absent":true}}`)
	assert.Equal(t, "changed", code(c.wait(2)))
	c.ask(3, `{"op":"rename","path":"new","to":"f","replace":true,"expect":{"size":3,"mtime":5}}`)
	assert.EqualValues(t, 7, c.wait(3).Entry.MTime)
	c.ask(4, `{"op":"rename","path":"f","to":"g","replace":true,"expect":{"size":3,"mtime":7}}`)
	assert.Equal(t, "changed", code(c.wait(4)))
	c.ask(5, `{"op":"rename","path":"f","to":"g","expect":{"absent":true}}`)
	assert.Equal(t, "g", c.wait(5).Entry.Name)
}

// line is as fast as all that uses it together may be.
type line struct {
	mu   sync.Mutex
	free time.Time
}

func (l *line) pass(n, perSecond int) {
	l.mu.Lock()
	if now := time.Now(); l.free.Before(now) {
		l.free = now
	}
	l.free = l.free.Add(time.Duration(n) * time.Second / time.Duration(perSecond))
	at := l.free
	l.mu.Unlock()
	time.Sleep(time.Until(at))
}

// On a slow line, a part of a file waits for minutes behind all others. That isn't a storage that has stalled.
func TestSlowLine(t *testing.T) {
	const size, files, speed = 16 << 20, 3, 50_000
	t.Run("read", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := start(t, false)
			var l line
			c.store.OnRead = func(_ string, _ int64, n int) error { l.pass(n, speed); c.moved.Add(int64(n)); return nil }
			c.store.Put("f", make([]byte, size), 1)
			for id := range uint32(files) {
				c.ask(id, `{"op":"read","path":"f"}`)
			}
			for answers := 0; answers < files; {
				select {
				case f := <-c.out:
					if f[0] == message {
						assert.NotContains(t, string(f), "error")
						answers++
						continue
					}
					go c.send(credit, binary.BigEndian.Uint32(f[1:]), binary.BigEndian.AppendUint32(nil, uint32(len(f)-5))) //nolint:gosec // G115: small
				case err := <-c.done:
					require.Fail(t, "ended", "%v", err)
				}
			}
			c.leave()
			require.NoError(t, <-c.done)
		})
	})
	t.Run("put", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := start(t, false)
			var l line
			c.store.OnWrite = func(_ string, _ int64, n int) error { l.pass(n, speed); return nil }
			c.out = make(chan []byte, 1000)
			credits := make([]chan int, files)
			for id := range uint32(files) {
				credits[id] = make(chan int, 1000)
				c.ask(id, `{"op":"put","path":"f%d","size":%d,"mtime":1}`, id, size)
				go func() {
					have := 256 << 10
					for left := size; left > 0; {
						for have == 0 {
							select {
							case n := <-credits[id]:
								have += n
							case <-c.gone:
								return
							}
						}
						n := min(have, left, 256<<10)
						c.send(data, id, make([]byte, n))
						have, left = have-n, left-n
					}
					c.send(end, id, nil)
				}()
			}
			for answers := 0; answers < files; {
				select {
				case f := <-c.out:
					if f[0] == message {
						assert.NotContains(t, string(f), "error")
						answers++
						continue
					}
					credits[binary.BigEndian.Uint32(f[1:])] <- int(binary.BigEndian.Uint32(f[5:]))
				case err := <-c.done:
					require.Fail(t, "ended", "%v", err)
				}
			}
			c.leave()
			require.NoError(t, <-c.done)
		})
	})
}

// Tiny frames cost more than the credit says, so few of them are taken while the storage is slow.
func TestTinyFrames(t *testing.T) {
	c := start(t, false)
	hold := make(chan struct{})
	var writing atomic.Int64
	c.store.OnWrite = func(string, int64, int) error { writing.Add(1); <-hold; return nil }
	c.ask(1, `{"op":"put","path":"f","size":1000000}`)
	sent := 0
	for ended := false; !ended; {
		select {
		case c.in <- []byte{data, 0, 0, 0, 1, 'x'}:
			sent++
			if sent%16 == 0 {
				time.Sleep(time.Millisecond) // so that this isn't about who is faster
			}
			require.Less(t, sent, 1000)
		case <-time.After(100 * time.Millisecond): // the server has stopped reading
			ended = true
		}
	}
	close(hold)
	require.ErrorIs(t, <-c.done, drives.ErrProtocol)
	assert.LessOrEqual(t, writing.Load(), int64(64))
}

func TestDamagedFilesAreReported(t *testing.T) {
	c := start(t, false)
	c.store.OnAbort = func(string) error { return &drives.Error{Code: drives.CodeIncomplete} }
	c.ask(1, `{"op":"put","path":"a","size":3}`)
	c.send(data, 1, []byte("ab"))
	c.send(cancel, 1, nil)
	assert.Equal(t, "incomplete", code(c.wait(1)))
	c.store.OnCommit = func(string) error { return errors.New("who knows") }
	c.ask(2, `{"op":"put","path":"b","size":0}`)
	c.send(end, 2, nil)
	assert.Equal(t, "failed", code(c.wait(2)))
	c.store.OnCommit = func(string) error { return &drives.Error{Code: drives.CodeChanged} }
	c.ask(3, `{"op":"put","path":"c","size":0}`)
	c.send(end, 3, nil)
	assert.Equal(t, "changed", code(c.wait(3)))
	c.leave()
	require.NoError(t, <-c.done)
	assert.Equal(t, []drives.Change{{Op: "put", Path: "a", Size: 3, Damaged: true}, {Op: "put", Path: "b", Damaged: true}}, c.changes)
}

func TestManyAtOnce(t *testing.T) {
	c := start(t, false)
	want := contents(3 << 20)
	var ids []uint32
	replies := map[uint32]*bytes.Buffer{}
	for id := range uint32(16) {
		c.store.Put(fmt.Sprint(id), want[id:], 1)
		ids = append(ids, id)
		replies[id] = &bytes.Buffer{}
		go c.ask(id, `{"op":"read","path":"%d"}`, id)
	}
	for len(ids) > 0 {
		g := c.next()
		if g.kind == message {
			assert.True(t, bytes.Equal(want[g.id:], replies[g.id].Bytes()))
			ids = slices.DeleteFunc(ids, func(id uint32) bool { return id == g.id })
			continue
		}
		replies[g.id].Write(g.payload)
	}
	assert.EqualValues(t, 16*(3<<20)-120, c.stats.Read.Load())
}

func FuzzFrames(f *testing.F) {
	f.Add([]byte{message, 0, 0, 0, 1, '{', '}'}, []byte{data, 0, 0, 0, 1, 1})
	f.Add([]byte("\x01\x00\x00\x00\x01{\"op\":\"put\",\"path\":\"a\",\"size\":1}"), []byte{end, 0, 0, 0, 1})
	f.Fuzz(func(t *testing.T, a, b []byte) {
		c := start(t, false)
		go func() {
			for {
				select {
				case <-c.out:
				case <-c.gone:
					return
				}
			}
		}()
		go func() {
			for _, x := range [][]byte{a, b} {
				select {
				case c.in <- x:
				case <-c.gone:
					return
				}
			}
			c.leave()
		}()
		err := <-c.done
		c.leave()
		var crash *drives.CrashError
		if errors.As(err, &crash) {
			t.Fatal(err)
		}
	})
}
