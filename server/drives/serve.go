package drives

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/pohcee/procy-server/server/contain"
)

// Conn is the connection to the computer.
type Conn interface {
	// Read returns the next binary frame, which the caller may keep. It must return when the context of Serve ends.
	Read() ([]byte, error)
	// Write sends a binary frame, and doesn't keep it. It is called by one goroutine at a time.
	Write(frame []byte) error
}

// Change is something that was done on the device, for the audit log.
type Change struct {
	Op   string // "put", "mkdir", "rmdir", "remove" or "rename"
	Path string
	To   string // of "rename"
	Size int64  // of "put"
	// Damaged: the put broke off, or nobody knows how it ended. The old contents are gone, or may be.
	Damaged bool
}

// Stats count the contents of files that passed.
type Stats struct{ Read, Written atomic.Int64 }

// Options of Serve.
type Options struct {
	ReadOnly bool
	Stats    *Stats                   // may be nil
	Changed  func(Change)             // may be nil; called after each change that was made
	Moved    func() int64             // may be nil; counts all bytes to and from the storage
	Failed   func(op string, e error) // may be nil; an error that the person is only told little about
}

// Errors of Serve.
var (
	// ErrStalled: the storage didn't answer, and nothing came from it or went there either.
	ErrStalled = errors.New("the storage doesn't answer")
	// ErrProtocol: the computer sent something that isn't allowed.
	ErrProtocol = errProtocol

	errGone = errors.New("the computer has gone")
)

// CrashError is what Serve returns after a panic.
type CrashError struct{ Panic *contain.Panic }

func (e *CrashError) Error() string { return e.Panic.String() }

const (
	// For one part of a file, and for anything else, as some storages write everything only at the end. Each starts again
	// while bytes move: on a slow line, a request waits for all that was sent before it.
	blockTimeout  = time.Minute
	answerTimeout = 3 * time.Minute
	// movesEnough is how many bytes must move in that time. Asking whether the storage is alive takes fewer.
	movesEnough = 16 << 10
	// finishGrace is how long a file that has arrived completely may take to get its name when the computer is gone.
	finishGrace = 30 * time.Second
	firstBlock  = maxData
	largeBlock  = 1 << 20
)

type server struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	conn   Conn
	st     Storage
	close  func() error // of st, once
	o      Options

	readMem  *semaphore.Weighted
	writeMem *semaphore.Weighted

	writing sync.Mutex   // of frames
	sent    atomic.Int64 // bytes

	mu       sync.Mutex
	requests map[uint32]*active
	work     sync.WaitGroup
}

// active is a request that isn't answered yet.
type active struct {
	id     uint32
	ctx    context.Context
	cancel context.CancelFunc

	credit *credit     // of a read
	data   chan []byte // of a put; has room for all that the credit allows
	ended  bool        // all data of a put has come; used by the reader only
	given  atomic.Int64
}

// Serve answers the requests of one computer until conn ends or ctx does, and closes st. The caller closes conn after it. It returns nil if the computer
// has gone, and the cause if ctx has ended.
func Serve(ctx context.Context, conn Conn, st Storage, o Options) error {
	if o.Stats == nil {
		o.Stats = &Stats{}
	}
	if o.Changed == nil {
		o.Changed = func(Change) {}
	}
	if o.Failed == nil {
		o.Failed = func(string, error) {}
	}
	s := &server{
		conn: conn, st: st, o: o, requests: map[uint32]*active{},
		readMem: semaphore.NewWeighted(readMemory), writeMem: semaphore.NewWeighted(writeMemory),
	}
	s.close = sync.OnceValue(func() (err error) {
		if p := contain.Do(func() { err = st.Close() }); p != nil {
			err = &CrashError{p}
		}
		return err
	})
	s.ctx, s.cancel = context.WithCancelCause(ctx)
	defer s.cancel(nil)

	gone := make(chan error, 1)
	go func() {
		var err error
		if p := contain.Do(func() { err = s.read() }); p != nil {
			err = &CrashError{p}
		}
		gone <- err
	}()
	var err error
	select {
	case err = <-gone:
		s.cancel(err)
	case <-s.ctx.Done():
		if err = context.Cause(s.ctx); errors.Is(err, errGone) {
			err = nil
		}
	}

	s.mu.Lock()
	s.requests = nil // no new ones
	s.mu.Unlock()
	over := make(chan struct{})
	go func() {
		s.work.Wait()
		close(over)
	}()
	select {
	case <-over:
	case <-time.After(finishGrace):
	}
	if err := s.close(); err != nil { // and what still waits in it fails
		o.Failed("close", err)
	}
	<-over
	return err
}

// fail ends the drive.
func (s *server) fail(err error) { s.cancel(err) }

func (s *server) send(b []byte) error {
	s.writing.Lock()
	defer s.writing.Unlock()
	if err := context.Cause(s.ctx); err != nil {
		return err
	}
	if err := s.conn.Write(b); err != nil {
		s.fail(errGone)
		return err
	}
	s.sent.Add(int64(len(b)))
	return nil
}

func (s *server) moved() int64 {
	n := s.sent.Load() + s.o.Stats.Written.Load()
	if s.o.Moved != nil {
		n += s.o.Moved()
	}
	return n
}

// read handles the frames of the computer. It never waits for a request.
func (s *server) read() error {
	for {
		f, err := s.conn.Read()
		if err != nil {
			return nil // gone
		}
		if len(f) < headerBytes || len(f) > MaxFrame {
			return ErrProtocol
		}
		kind, id, payload := f[0], binary.BigEndian.Uint32(f[1:]), f[headerBytes:]
		if kind == frameMessage {
			if err := s.start(id, payload); err != nil {
				return err
			}
			continue
		}
		s.mu.Lock()
		a := s.requests[id]
		s.mu.Unlock()
		if a == nil {
			continue // it was answered meanwhile
		}
		if err := a.take(kind, payload); err != nil {
			return err
		}
	}
}

// take handles a frame for a request that runs.
func (a *active) take(kind byte, payload []byte) error {
	switch kind {
	case frameData:
		if a.data == nil || a.ended || len(payload) == 0 || len(payload) > maxData {
			return ErrProtocol
		}
		if a.given.Add(-int64(len(payload))) < 0 {
			return ErrProtocol
		}
		select {
		case a.data <- payload:
		default: // many tiny frames
			return ErrProtocol
		}
	case frameEnd:
		if a.data == nil || a.ended {
			return ErrProtocol
		}
		a.ended = true
		close(a.data)
	case frameCredit:
		if a.credit == nil || len(payload) != 4 {
			return ErrProtocol
		}
		a.credit.add(int64(binary.BigEndian.Uint32(payload)))
	case frameCancel:
		a.cancel()
	default:
		return ErrProtocol
	}
	return nil
}

const (
	// maxPieces is how many frames a put may have waiting. A computer that sends them full needs far fewer.
	maxPieces = 256
	// maxWriting is how many of a put are written at once.
	maxWriting = 32
)

func (s *server) start(id uint32, payload []byte) error {
	var r request
	if len(payload) > maxRequest || json.Unmarshal(payload, &r) != nil {
		return ErrProtocol
	}
	a := &active{id: id}
	a.ctx, a.cancel = context.WithCancel(s.ctx)
	switch r.Op {
	case "put":
		a.data = make(chan []byte, maxPieces)
		a.given.Store(writeStart)
	case "read":
		a.credit = newCredit(readWindow)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.requests == nil { // ending
		a.cancel()
		return nil
	}
	if s.requests[id] != nil || len(s.requests) >= maxRequests {
		a.cancel()
		return ErrProtocol
	}
	s.requests[id] = a
	s.work.Go(func() {
		defer a.cancel()
		if p := contain.Do(func() { s.answer(a, &r) }); p != nil {
			s.fail(&CrashError{p})
		}
	})
	return nil
}

func (s *server) answer(a *active, r *request) {
	res := answer{}
	err := r.check(s.o.ReadOnly)
	if err == nil {
		err = s.do(a, r, &res)
	}
	if err != nil {
		res = answer{Error: s.explain(a, r.Op, err)}
	}
	// Before the answer, as the computer may use the id again after it.
	s.mu.Lock()
	delete(s.requests, a.id)
	s.mu.Unlock()
	_ = s.send(frame(frameMessage, a.id, encode(res)))
}

func (s *server) explain(a *active, op string, err error) *Error {
	var known *Error
	switch {
	case errors.As(err, &known):
		return known
	case a.ctx.Err() != nil:
		return errCanceled
	}
	s.o.Failed(op, err)
	return &Error{CodeFailed, "The device couldn't do this."}
}

// within runs do, and ends the drive if that takes longer than d while nothing moves: what waits in a storage can't be
// interrupted otherwise.
func (s *server) within(d time.Duration, do func() error) error {
	over := make(chan struct{})
	defer close(over)
	before := s.moved()
	go func() {
		ticker := time.NewTicker(d)
		defer ticker.Stop()
		for {
			select {
			case <-over:
				return
			case <-ticker.C:
			}
			now := s.moved()
			if now-before < movesEnough {
				break
			}
			before = now
		}
		s.fail(ErrStalled)
		_ = s.close()
	}()
	return do()
}

func (s *server) do(a *active, r *request, res *answer) error {
	switch r.Op {
	case "read":
		return s.readFile(a, r, res)
	case "put":
		return s.put(a, r, res)
	}
	return s.within(answerTimeout, func() error { return s.small(a, r, res) })
}

func (s *server) small(a *active, r *request, res *answer) error {
	stat := func(path string) error {
		e, err := s.st.Stat(a.ctx, path)
		res.Entry = &e
		return err
	}
	asExpected := func(path string) error {
		if r.Expect == nil {
			return nil
		}
		now, err := s.st.Stat(a.ctx, path)
		var known *Error
		switch {
		case r.Op == "rename" && errors.As(err, &known) && known.Code == CodeNotFound: // a target needn't be there
			if !r.Expect.Met(nil) {
				return errChanged
			}
			return nil
		case err == nil && !r.Expect.Met(&now):
			return errChanged
		}
		return err
	}
	var err error
	switch r.Op {
	case "list":
		return s.st.List(a.ctx, r.Path, func(entries []Entry) error {
			if err := a.ctx.Err(); err != nil {
				return err
			}
			return listFrames(entries, func(b []byte) error { return s.send(frame(frameData, a.id, b)) })
		})
	case "stat":
		return stat(r.Path)
	case "space":
		total, free, err := s.st.Space(a.ctx)
		res.Total, res.Free = &total, &free
		return err
	case "set_time":
		if err := asExpected(r.Path); err != nil {
			return err
		}
		if err := s.st.SetTime(a.ctx, r.Path, r.MTime); err != nil {
			return err
		}
		return stat(r.Path)
	case "mkdir":
		err = s.st.Mkdir(a.ctx, r.Path)
	case "rmdir":
		err = s.st.Remove(a.ctx, r.Path, true)
	case "remove":
		if err = asExpected(r.Path); err == nil {
			err = s.st.Remove(a.ctx, r.Path, false)
		}
	case "rename":
		if err = asExpected(r.To); err == nil {
			err = s.st.Rename(a.ctx, r.Path, r.To, r.Replace)
		}
	}
	if err != nil {
		return err
	}
	s.o.Changed(Change{Op: r.Op, Path: r.Path, To: r.To})
	if r.Op == "rename" {
		return stat(r.To)
	}
	return nil
}

// credit is how much more may be sent.
type credit struct {
	mu   sync.Mutex
	left int64
	more chan struct{}
}

// maxCredit is more than anybody needs, and far from an overflow.
const maxCredit = 1 << 40

func newCredit(n int64) *credit { return &credit{left: n, more: make(chan struct{}, 1)} }

func (c *credit) add(n int64) {
	c.mu.Lock()
	c.left = min(c.left+n, maxCredit)
	c.mu.Unlock()
	select {
	case c.more <- struct{}{}:
	default:
	}
}

// take returns at most n, and 0 if there is none.
func (c *credit) take(n int64) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	n = min(n, c.left)
	c.left -= n
	return n
}

func (c *credit) giveBack(n int64) { c.add(n) }

// block is a part of a file on its way to the computer.
type block struct {
	buf  []byte
	n    int
	err  error
	done chan struct{}
}

// readFile sends a part of a file, reading ahead. Nothing is read that may not be sent at once, so a computer that takes
// nothing from one file doesn't keep memory that others need.
func (s *server) readFile(a *active, r *request, res *answer) error {
	var file File
	var entry Entry
	err := s.within(answerTimeout, func() (err error) {
		file, entry, err = s.st.Open(a.ctx, r.Path)
		return err
	})
	if err != nil {
		return err
	}
	var reading sync.WaitGroup
	defer func() {
		a.cancel()
		reading.Wait()
		_ = file.Close()
	}()
	if !r.Expect.Met(&entry) {
		return errChanged
	}
	res.Entry = &entry
	end := max(entry.Size, r.Offset)
	if r.Length > 0 && r.Length < end-r.Offset {
		end = r.Offset + r.Length
	}

	var queue []*block // in the order of the file
	defer func() {
		reading.Wait()
		for _, b := range queue {
			s.readMem.Release(int64(cap(b.buf)))
		}
	}()
	off, ahead := r.Offset, 1
	for off < end || len(queue) > 0 {
		for off < end && len(queue) < ahead {
			// Small at first: most of what is opened is small, or only looked at.
			want := min(int64(largeBlock), end-off)
			if off == r.Offset {
				want = min(want, firstBlock)
			}
			n := a.credit.take(want)
			if n == 0 {
				break
			}
			if !s.readMem.TryAcquire(n) {
				if len(queue) > 0 {
					a.credit.giveBack(n)
					break
				}
				if err := s.readMem.Acquire(a.ctx, n); err != nil {
					return err
				}
			}
			b := &block{buf: make([]byte, n), done: make(chan struct{})}
			at := off
			off += n
			queue = append(queue, b)
			reading.Go(func() {
				defer close(b.done)
				if p := contain.Do(func() {
					b.err = s.within(blockTimeout, func() (err error) { b.n, err = file.ReadAt(b.buf, at); return err })
				}); p != nil {
					b.err = context.Canceled
					s.fail(&CrashError{p})
				}
			})
		}
		if len(queue) == 0 { // no credit
			select {
			case <-a.credit.more:
				continue
			case <-a.ctx.Done():
				return a.ctx.Err()
			}
		}
		b := queue[0]
		select {
		case <-b.done:
		case <-a.ctx.Done():
			return a.ctx.Err()
		}
		if b.err != nil && !(errors.Is(b.err, io.EOF) && b.n == len(b.buf)) {
			if errors.Is(b.err, io.EOF) {
				return errChanged // it is shorter now
			}
			return b.err
		}
		for p := b.buf; len(p) > 0; {
			n := min(len(p), maxData)
			if err := s.send(frame(frameData, a.id, p[:n])); err != nil {
				return err
			}
			p = p[n:]
		}
		s.o.Stats.Read.Add(int64(len(b.buf)))
		queue = queue[1:]
		s.readMem.Release(int64(cap(b.buf)))
		ahead = min(2*ahead, readWindow/largeBlock)
	}
	return nil
}

// put writes a file. Its data is written in pieces as it comes, some at once.
func (s *server) put(a *active, r *request, res *answer) error {
	var w Writer
	err := s.within(answerTimeout, func() (err error) {
		w, err = s.st.Create(a.ctx, r.Path, r.Size, r.MTime, r.Expect)
		return err
	})
	if err != nil {
		return err
	}
	if err := s.receive(a, r, w); err != nil {
		abort := s.within(answerTimeout, w.Abort)
		var damaged *Error
		if errors.As(abort, &damaged) && damaged.Code == CodeIncomplete {
			s.o.Changed(Change{Op: r.Op, Path: r.Path, Size: r.Size, Damaged: true})
			return abort
		}
		return err
	}
	// Everything is there, so it is brought to an end, also if the computer has gone.
	ctx := context.WithoutCancel(a.ctx)
	err = s.within(answerTimeout, func() error {
		e, err := w.Commit(ctx)
		res.Entry = &e
		return err
	})
	if err != nil {
		var known *Error
		if !errors.As(err, &known) || known.Code == CodeIncomplete || known.Code == CodeFailed {
			s.o.Changed(Change{Op: r.Op, Path: r.Path, Size: r.Size, Damaged: true})
		}
		return err
	}
	s.o.Changed(Change{Op: r.Op, Path: r.Path, Size: r.Size})
	return nil
}

func (s *server) receive(a *active, r *request, w Writer) error {
	ctx, fail := context.WithCancelCause(a.ctx)
	defer fail(nil)
	var writing sync.WaitGroup
	var failed atomic.Bool // a piece is missing, whatever else happened
	free := make(chan struct{}, maxWriting)

	var extra atomic.Int64 // credit beyond the first, which counts for writeMem
	defer func() {
		writing.Wait()
		s.writeMem.Release(extra.Load())
	}()
	var off, left int64 = 0, r.Size // left: of the file, not yet covered by credit
	var leftMu sync.Mutex
	left -= min(left, writeStart)
	// more gives credit for n bytes that were written, and more of it while there is memory.
	more := func(n int64) {
		if w := extra.Load(); w+writeStart < writeWindow && s.writeMem.TryAcquire(n) {
			extra.Add(n)
			n *= 2
		}
		leftMu.Lock()
		n = min(n, left)
		left -= n
		leftMu.Unlock()
		if n > 0 {
			a.given.Add(n)
			_ = s.send(creditFrame(a.id, int(n)))
		}
	}
	for {
		var piece []byte
		var ok bool
		select {
		case piece, ok = <-a.data:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
		if !ok {
			break
		}
		at := off
		off += int64(len(piece))
		if off > r.Size {
			return &Error{CodeBadRequest, "More data came than was announced."}
		}
		select {
		case free <- struct{}{}:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
		writing.Go(func() {
			defer func() { <-free }()
			if p := contain.Do(func() {
				err := s.within(blockTimeout, func() error { _, err := w.WriteAt(piece, at); return err })
				if err != nil {
					failed.Store(true)
					fail(err)
					return
				}
				s.o.Stats.Written.Add(int64(len(piece)))
				more(int64(len(piece)))
			}); p != nil {
				failed.Store(true)
				s.fail(&CrashError{p})
			}
		})
	}
	writing.Wait()
	if failed.Load() {
		return context.Cause(ctx)
	}
	if off != r.Size {
		return &Error{CodeBadRequest, fmt.Sprintf("%d bytes came instead of %d.", off, r.Size)}
	}
	return nil
}
