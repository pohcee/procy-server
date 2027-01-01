package direct

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"sync"
	"time"
)

// speedTime is the longest that a stream of a speed test runs.
const speedTime = 10 * time.Second

// noise is what a speed test sends: it doesn't get smaller when somebody compresses it.
var noise = sync.OnceValue(func() []byte {
	b := make([]byte, 1<<20)
	_, _ = rand.Read(b)
	return b
})

// speedProgram is the program behind the streams of a test. The browser's first line says "down": it sends until the
// browser ends the stream; or "up": it counts what comes until the browser's end, and answers {"bytes": n}.
type speedProgram struct {
	mu     sync.Mutex
	cond   *sync.Cond
	line   []byte
	mode   string
	count  int64
	end    bool
	closed bool
	timer  *time.Timer
	off    int
	reply  io.Reader
}

func newSpeedProgram() *speedProgram {
	p := &speedProgram{}
	p.cond = sync.NewCond(&p.mu)
	p.timer = time.AfterFunc(speedTime, func() { _ = p.CloseWrite() })
	return p
}

func (p *speedProgram) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := len(b)
	if p.closed {
		return 0, io.ErrClosedPipe
	}
	if p.mode == "" {
		p.line = append(p.line, b...)
		i := bytes.IndexByte(p.line, '\n')
		if i < 0 && len(p.line) < 16 {
			return n, nil
		}
		b = nil
		if i >= 0 {
			p.mode, b = string(p.line[:i]), p.line[i+1:]
		}
		if p.mode != "down" && p.mode != "up" {
			return 0, errMessage
		}
	}
	p.count += int64(len(b))
	p.cond.Broadcast()
	return n, nil
}

func (p *speedProgram) CloseWrite() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.end = true
	p.cond.Broadcast()
	return nil
}

func (p *speedProgram) Read(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for !p.closed && !p.end && p.mode != "down" {
		p.cond.Wait()
	}
	switch {
	case p.closed:
		return 0, io.ErrClosedPipe
	case p.mode == "down" && !p.end:
		n := copy(b, noise()[p.off:])
		p.off = (p.off + n) % len(noise())
		return n, nil
	case p.mode == "up":
		if p.reply == nil {
			j, _ := json.Marshal(map[string]int64{"bytes": p.count})
			p.reply = bytes.NewReader(j)
		}
		return p.reply.Read(b)
	}
	return 0, io.EOF
}

func (p *speedProgram) Close() error {
	p.timer.Stop()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.cond.Broadcast()
	return nil
}

func (p *speedProgram) abort() { _ = p.Close() }
