package direct

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

const (
	dialTimeout = 10 * time.Second
	// localBuffer is what the system may keep of a stream between the program and here. Its default grows to megabytes,
	// which the program would take for sent.
	localBuffer = 128 << 10
	// endedGrace is how long a stream that is over waits for the browser to close its channel.
	endedGrace = 30 * time.Second
)

// stream is one data channel and its connection to the program.
type stream struct {
	link   *link
	dc     *webrtc.DataChannel
	ctx    context.Context // until the stream is over
	cancel context.CancelFunc
	gone   chan struct{} // closed when the browser closed the channel
	once   sync.Once

	mu       sync.Mutex
	credit   int64    // what the browser can take
	in       [][]byte // what the program hasn't got yet
	unread   int64    // bytes of in, with those that the browser may still send: at most Window
	inEnd    bool     // the browser sent everything
	credited chan struct{}
	arrived  chan struct{}
}

func newStream(l *link, dc *webrtc.DataChannel) {
	s := &stream{link: l, dc: dc, credited: make(chan struct{}, 1), arrived: make(chan struct{}, 1), gone: make(chan struct{})}
	s.ctx, s.cancel = context.WithCancel(l.ctx)
	dc.OnMessage(s.onMessage)
	dc.OnClose(sync.OnceFunc(func() {
		close(s.gone)
		s.cancel()
	}))
	dc.OnOpen(func() { go s.run() })
}

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (s *stream) onMessage(m webrtc.DataChannelMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !m.IsString {
		s.unread += int64(len(m.Data))
		if s.inEnd || s.unread > Window {
			go s.fail(CodeBadRequest) // more than it was allowed
			return
		}
		s.in = append(s.in, m.Data)
		signal(s.arrived)
		return
	}
	msg, err := decodeMessage(m.Data)
	switch {
	case err != nil:
		go s.fail(CodeBadRequest)
	case msg.Error != "":
		s.cancel()
	case msg.End:
		s.inEnd = true
		signal(s.arrived)
	case msg.More > 0:
		s.credit = min(s.credit+msg.More, MaxWindow)
		signal(s.credited)
	}
}

// fail breaks the stream off and tells the browser why.
func (s *stream) fail(code string) {
	s.once.Do(func() {
		_ = s.dc.SendText(message{Error: code}.encode())
		s.cancel()
	})
}

func (s *stream) run() {
	defer func() {
		s.cancel()
		// The browser closes the channel, when it has read everything or the error. Closed here first, it could lose the
		// last messages.
		t := time.NewTimer(endedGrace)
		defer t.Stop()
		select {
		case <-s.gone:
		case <-s.link.ctx.Done():
		case <-t.C:
		}
		_ = s.dc.Close()
	}()
	if s.link.sess.test {
		s.fail(CodeRefused)
		return
	}
	if !s.link.sess.streamOpen() {
		s.fail(CodeBusy)
		return
	}
	defer s.link.sess.streamEnded()

	conn, err := s.dial()
	if err != nil {
		if s.ctx.Err() == nil {
			s.link.sess.svc.log.Warn("the program on the device can't be reached", "session", s.link.sess.id, "err", err)
		}
		s.fail(CodeUnavailable)
		return
	}
	// Both copies end when conn is closed. Without a clean end the program sees a reset, not the end of the stream.
	unwatch := context.AfterFunc(s.ctx, func() {
		_ = conn.SetLinger(0)
		_ = conn.Close()
	})
	defer unwatch()
	defer conn.Close()
	if s.dc.SendText(message{More: Window}.encode()) != nil {
		s.cancel()
		return
	}
	var wg sync.WaitGroup
	for _, half := range []func(*net.TCPConn) error{s.toBrowser, s.toProgram} {
		wg.Go(func() {
			if half(conn) != nil {
				s.fail(CodeUnavailable)
			}
		})
	}
	wg.Wait()
}

func (s *stream) dial() (*net.TCPConn, error) {
	sess := s.link.sess
	ctx, cancel := context.WithTimeout(s.ctx, dialTimeout)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", sess.svc.cfg.Target)
	if err != nil {
		return nil, err
	}
	conn := c.(*net.TCPConn)
	_ = conn.SetReadBuffer(localBuffer)
	_ = conn.SetWriteBuffer(localBuffer)
	line, err := json.Marshal(Preamble{V: Version, Secret: sess.svc.cfg.Secret, Connection: sess.id, Fingerprint: sess.fingerprint})
	if err == nil {
		_, err = conn.Write(append(line, '\n'))
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// toBrowser sends what the program writes, as much as the browser can take.
func (s *stream) toBrowser(conn *net.TCPConn) error {
	buf := make([]byte, maxMessage)
	for {
		n, err := s.take(maxMessage)
		if err != nil {
			return err
		}
		got, rerr := conn.Read(buf[:n])
		if got > 0 {
			if err := s.dc.Send(buf[:got]); err != nil { // copies it
				return err
			}
			s.link.sess.sent.Add(int64(got))
		}
		s.giveBack(n - got)
		if errors.Is(rerr, io.EOF) {
			return s.dc.SendText(message{End: true}.encode())
		}
		if rerr != nil {
			return rerr
		}
	}
}

// take waits until the browser can take something, and says how much: n at most.
func (s *stream) take(n int64) (int, error) {
	for {
		s.mu.Lock()
		k := min(n, s.credit)
		s.credit -= k
		s.mu.Unlock()
		if k > 0 {
			return int(k), nil
		}
		select {
		case <-s.credited:
		case <-s.ctx.Done():
			return 0, s.ctx.Err()
		}
	}
}

func (s *stream) giveBack(n int) {
	s.mu.Lock()
	s.credit += int64(n)
	s.mu.Unlock()
}

// toProgram writes what the browser sends, and lets it send more once the program took it.
func (s *stream) toProgram(conn *net.TCPConn) error {
	taken := int64(0)
	for {
		s.mu.Lock()
		in, end := s.in, s.inEnd
		s.in = nil
		s.mu.Unlock()
		for _, b := range in {
			if _, err := conn.Write(b); err != nil {
				return err
			}
			s.link.sess.received.Add(int64(len(b)))
			s.mu.Lock()
			s.unread -= int64(len(b))
			s.mu.Unlock()
			if taken += int64(len(b)); taken >= Window/4 {
				if err := s.dc.SendText(message{More: taken}.encode()); err != nil {
					return err
				}
				taken = 0
			}
		}
		if len(in) > 0 {
			continue
		}
		if end {
			return conn.CloseWrite()
		}
		select {
		case <-s.arrived:
		case <-s.ctx.Done():
			return s.ctx.Err()
		}
	}
}
