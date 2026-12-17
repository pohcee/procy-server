package remotesession

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/pohcee/procy-server/server/drives"
)

const (
	firstFrameTimeout = 30 * time.Second
	writeTimeout      = 30 * time.Second // for one frame of at most chunkSize
	pingEvery         = 20 * time.Second
	pongTimeout       = 45 * time.Second // checked at every ping, so noticed within a minute
	stalledPongEvery  = 3 * time.Second  // pages give up after 4 s without an answer at the earliest
	linger            = 2 * time.Second  // for the browser to read the last frame
	chunkSize         = 16 << 10
)

// socket is one websocket. Its write loop is the only writer, and it never holds another lock than frames while it
// writes, so nothing else ever waits for a slow browser. Only drives write their answers themselves, beside it.
//
// Pings carry the output position reached when they were sent. Browsers answer pings themselves, in
// order with the data before them, so a pong says what has arrived without help from the page.
type socket struct {
	conn   *websocket.Conn
	ctx    context.Context // ends with the socket; a sign-in runs on it
	cancel context.CancelFunc
	frames sync.Mutex    // held while a frame is written
	over   chan struct{} // closed when the write loop is over
	wake   chan struct{}

	lastPong atomic.Int64 // unix nanoseconds
	stalled  atomic.Bool  // the reader waits for the device, so it can't see pongs

	mu      sync.Mutex
	texts   [][]byte // control frames to send, before any output
	pong    bool
	last    []byte // the final frame; nothing may follow
	closed  bool   // no more frames, or a final one is set
	session *session
	ready   bool // the ready frame is out
	size    size
	awaited string // type of the frame that a person is asked for
	answer  chan clientFrame
}

func newSocket(ctx context.Context, conn *websocket.Conn) *socket {
	k := &socket{
		conn: conn,
		over: make(chan struct{}),
		wake: make(chan struct{}, 1),
		size: size{cols: 80, rows: 24},
	}
	k.ctx, k.cancel = context.WithCancel(ctx)
	k.lastPong.Store(time.Now().UnixNano())
	conn.SetPongHandler(func(data string) error {
		k.lastPong.Store(time.Now().UnixNano())
		if off, err := strconv.ParseInt(data, 10, 64); err == nil {
			if s := k.attached(); s != nil {
				s.acknowledge(k, off)
			}
		}
		return nil
	})
	return k
}

// signal wakes whoever waits on a channel with room for one.
func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func encode(frame any) []byte {
	data, err := json.Marshal(frame)
	if err != nil { // only strings, numbers and booleans: can't happen
		return []byte(`{"type":"error","code":"internal","message":""}`)
	}
	return data
}

// send queues a control frame.
func (k *socket) send(frame any) {
	data := encode(frame)
	k.mu.Lock()
	if !k.closed {
		k.texts = append(k.texts, data)
	}
	k.mu.Unlock()
	signal(k.wake)
}

// sendPong answers the page's ping. A pong that is still to be sent does for this one too.
func (k *socket) sendPong() {
	k.mu.Lock()
	k.pong = true
	k.mu.Unlock()
	signal(k.wake)
}

// finish sends a last frame and closes the socket. Only the first call counts.
func (k *socket) finish(frame any) {
	data := encode(frame)
	k.mu.Lock()
	if !k.closed {
		k.closed = true
		k.last = data
	}
	k.mu.Unlock()
	k.cancel()
	signal(k.wake)
}

func (k *socket) fail(e *Error) {
	k.finish(errorFrame{Type: "error", Code: e.Code, Message: e.Message})
}

// kill closes the socket at once.
func (k *socket) kill() {
	k.mu.Lock()
	k.closed = true
	k.mu.Unlock()
	k.cancel()
	_ = k.conn.Close()
	signal(k.wake)
}

// begin connects the socket to a session: the ready frame goes out, then the session's output. It is
// false, and nothing happens, if the socket is closed or closing.
func (k *socket) begin(s *session, ready readyFrame) bool {
	data := encode(ready)
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.closed {
		return false
	}
	k.texts = append(k.texts, data)
	k.session = s
	signal(k.wake)
	return true
}

func (k *socket) attached() *session {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.session
}

func (k *socket) isClosed() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.closed
}

// gotReady is true if the browser may have seen the resume token.
func (k *socket) gotReady() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.ready
}

func (k *socket) setSize(to size) {
	k.mu.Lock()
	k.size = to.clamped()
	k.mu.Unlock()
}

func (k *socket) getSize() size {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.size
}

// ask sends a question and waits for the person's answer, a frame of type want. giveUp, which may be
// nil, makes the answer pointless.
func (k *socket) ask(question any, want string, giveUp <-chan struct{}) (clientFrame, error) {
	answer := make(chan clientFrame, 1)
	k.mu.Lock()
	k.awaited, k.answer = want, answer
	k.mu.Unlock()
	defer func() {
		k.mu.Lock()
		k.awaited, k.answer = "", nil
		k.mu.Unlock()
	}()
	k.send(question)

	timer := time.NewTimer(personTimeout)
	defer timer.Stop()
	select {
	case f := <-answer:
		return f, nil
	case <-timer.C:
		return clientFrame{}, errNobodyAnswered
	case <-giveUp:
		return clientFrame{}, errDeviceGaveUp
	case <-k.ctx.Done():
		return clientFrame{}, k.ctx.Err()
	}
}

// deliver hands an answer to ask. An answer that nobody waits for, such as that of a double click,
// is dropped, so that it can't answer the next question.
func (k *socket) deliver(f clientFrame) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.awaited == f.Type && k.answer != nil {
		k.answer <- f // has room: awaited is reset below
		k.awaited, k.answer = "", nil
	}
}

// take returns what there is to send, oldest first. last is the final frame.
func (k *socket) take() (texts [][]byte, pong bool, last []byte, s *session) {
	k.mu.Lock()
	defer k.mu.Unlock()
	texts, pong, last, s = k.texts, k.pong, k.last, k.session
	k.texts, k.pong = nil, false
	return texts, pong, last, s
}

// written is called after writeLoop.
func (k *socket) written() {
	// closed is set by now, so a session that isn't attached yet can't be any more.
	k.mu.Lock()
	k.closed = true
	s := k.session
	k.mu.Unlock()
	close(k.over)
	if s != nil {
		s.detach(k)
	}
}

func (k *socket) writeLoop() {
	ticker := time.NewTicker(pingEvery)
	defer ticker.Stop()
	buf := make([]byte, chunkSize)
	for {
		if k.dead() {
			return
		}
		texts, pong, last, s := k.take()
		if pong {
			texts = append(texts, encode(pongFrame{Type: "pong"}))
		}
		if last != nil {
			texts = append(texts, last)
		}
		for _, text := range texts {
			if !k.write(websocket.TextMessage, text) {
				return
			}
		}
		if last != nil {
			// Closing at once could discard what the browser hasn't read yet. The reader goes on
			// until the browser closes too.
			_ = k.conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(writeTimeout))
			time.AfterFunc(linger, k.kill)
			return
		}
		if s != nil {
			if len(texts) > 0 {
				k.mu.Lock()
				k.ready = true
				k.mu.Unlock()
			}
			n, ping, exit := s.next(k, buf)
			if exit != nil {
				k.finish(*exit)
				continue
			}
			if n > 0 {
				if !k.write(websocket.BinaryMessage, buf[:n]) || ping >= 0 && !k.ping(ping) {
					return
				}
				continue
			}
		}

		select {
		case <-k.wake:
		case <-ticker.C:
			silent := time.Since(time.Unix(0, k.lastPong.Load()))
			if !k.stalled.Load() && silent > pongTimeout {
				k.kill()
				return
			}
			var off int64
			if s != nil {
				off = s.position(k)
			}
			if !k.ping(off) {
				return
			}
		}
	}
}

// dead is true if the socket was killed, not finished.
func (k *socket) dead() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.closed && k.last == nil
}

func (k *socket) write(kind int, data []byte) bool {
	k.frames.Lock()
	defer k.frames.Unlock()
	_ = k.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	if k.conn.WriteMessage(kind, data) != nil {
		k.kill()
		return false
	}
	return true
}

func (k *socket) ping(off int64) bool {
	err := k.conn.WriteControl(websocket.PingMessage, strconv.AppendInt(nil, off, 10), time.Now().Add(writeTimeout))
	if err != nil {
		k.kill()
		return false
	}
	return true
}

var errFrameTooLarge = errors.New("frame too large")

// read returns the next frame. After errFrameTooLarge the next frame can still be read.
func (k *socket) read(limit int) (kind int, data []byte, err error) {
	kind, r, err := k.conn.NextReader()
	if err != nil {
		return 0, nil, err
	}
	data, err = io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err == nil && len(data) > limit {
		err = errFrameTooLarge
	}
	return kind, data, err
}

// readLoop runs until the socket is closed. first handles the first frame.
func (k *socket) readLoop(first func(clientFrame)) {
	_ = k.conn.SetReadDeadline(time.Now().Add(firstFrameTimeout))
	limit, opened := maxFirstFrame, false
	for {
		if s := k.attached(); s != nil && s.drive != nil {
			limit = drives.MaxFrame
		}
		kind, data, err := k.read(limit)
		tooLarge := errors.Is(err, errFrameTooLarge)
		if err != nil && !tooLarge {
			return
		}
		switch {
		case k.isClosed(): // only the browser's close frame is of interest
		case tooLarge:
			k.fail(&Error{CodeBadRequest, "The message is too large."})
		case !opened:
			_ = k.conn.SetReadDeadline(time.Time{}) // pings take over
			limit, opened = maxFrame, true
			f, err := parseFrame(data)
			if err != nil || kind != websocket.TextMessage {
				k.fail(errNotUnderstood())
				continue
			}
			first(f)
		case kind == websocket.BinaryMessage:
			if s := k.attached(); s != nil && s.drive != nil {
				k.lastPong.Store(time.Now().UnixNano()) // the pong may be behind much of this
				s.driveInput(data)
			} else if s != nil {
				s.input(k, data)
			}
		default:
			k.handle(data)
		}
	}
}

// waitUntilClosed drops what the browser sends, so that it is told why the socket ends.
func (k *socket) waitUntilClosed() {
	for {
		if _, _, err := k.conn.NextReader(); err != nil {
			return
		}
	}
}

func errNotUnderstood() *Error {
	return &Error{CodeBadRequest, "The server did not understand the message."}
}

// handle a text frame after the first one.
func (k *socket) handle(data []byte) {
	f, err := parseFrame(data)
	if err != nil {
		k.fail(errNotUnderstood())
		return
	}
	s := k.attached()
	switch f.Type {
	case "ping":
		k.sendPong()
	case "resize":
		to := size{f.Cols, f.Rows}
		if !to.valid() {
			return
		}
		k.setSize(to)
		if s != nil {
			s.resize(k, to)
		}
	case "disconnect":
		if s != nil {
			s.disconnect(k)
		} else {
			k.finish(newExit(ReasonDisconnected, nil))
		}
	case "token_received":
		if s != nil {
			s.confirmToken(k)
		}
	case "add_key":
		if s != nil {
			s.addKey(k, f.KeyID)
		}
	case "state":
		if s != nil {
			s.setUnsaved(f.UnsavedFiles, f.UnsavedBytes)
		}
	case "auth", "answers", "accept_host_key":
		k.deliver(f)
	default:
		k.fail(errNotUnderstood())
	}
}
