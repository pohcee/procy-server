package peer

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/http2"

	"github.com/pohcee/procy-server/server/dispatch"
)

// A pathStream call is two-way: its request is in headerStream, the request body carries the bytes toward the target
// and the answer's body those from it. The answer comes once the stream is open, with contentStream; an error
// instead of a stream is a streamResponse (JSON). The answer ends cleanly when the target's end is over, and is cut
// on anything else. The end of the request body closes the stream.
//
// It needs HTTP/2, also with the development secret (there without TLS): over HTTP/1.1 a device process that is
// waiting for a slow device wouldn't notice that the caller is gone.

const contentStream = "application/octet-stream"

const (
	// streamAnswerTimeout bounds the wait for the answer, the connection to the node included. It is longer than the
	// device process waits for its client.
	streamAnswerTimeout = 30 * time.Second
	// streamPingAfter and streamPingTimeout: a node that went away is noticed after both.
	streamPingAfter   = 15 * time.Second
	streamPingTimeout = 10 * time.Second
	// streamCloseGrace is how long a closed stream waits for the node to take what was written.
	streamCloseGrace = time.Second
	// peerStreamBuffer is the most bytes a node moves from the device to the api process at once.
	peerStreamBuffer = 32 << 10
)

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	var req streamRequest
	s.serveStream(w, r, headerStream, &req, func() (context.Context, error) { return req.ctx(r.Context()) },
		func(ctx context.Context) (io.ReadWriteCloser, bool, error) {
			st, err := s.o.Local.OpenStream(ctx, req.ClientID, req.Stream)
			return st, false, err
		})
}

// serveStream serves a pathStream, pathSession or pathDoor call: req is read from header, then open opens the stream. When
// open says halfClose, the end of the request body is the stream's CloseWrite, and the answer goes on until the
// stream's end; else it closes the stream.
func (s *Server) serveStream(w http.ResponseWriter, r *http.Request, header string, req any, reqCtx func() (context.Context, error),
	open func(ctx context.Context) (stream io.ReadWriteCloser, halfClose bool, err error)) {
	if r.ProtoMajor < 2 {
		http.Error(w, "a stream needs HTTP/2", http.StatusHTTPVersionNotSupported)
		return
	}
	if err := json.Unmarshal([]byte(r.Header.Get(header)), req); err != nil {
		http.Error(w, "bad stream header: "+err.Error(), http.StatusBadRequest)
		return
	}
	ctx, err := reqCtx()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	stream, halfClose, err := open(ctx)
	if err != nil {
		writeJSON(w, streamResponse{Error: toWire(err)})
		return
	}
	hc, _ := stream.(interface{ CloseWrite() error })
	rc := http.NewResponseController(w)
	toDevice := make(chan struct{})
	defer func() {
		_ = stream.Close()
		_ = rc.SetReadDeadline(time.Now()) // ends a read of the request body
		<-toDevice
	}()
	go func() {
		defer close(toDevice)
		_, err := io.Copy(stream, r.Body)
		if err == nil && halfClose && hc != nil {
			// the end of the person's direction; the api process cancels the call when it closes the stream
			_ = hc.CloseWrite()
			return
		}
		_ = stream.Close() // the api process closed the stream, or is gone
	}()

	w.Header().Set("Content-Type", contentStream)
	w.WriteHeader(http.StatusOK)
	if err := rc.Flush(); err != nil {
		return
	}
	buf := make([]byte, peerStreamBuffer)
	for {
		n, rerr := stream.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
		switch {
		case rerr == nil:
		case errors.Is(rerr, io.EOF), errors.Is(rerr, dispatch.ErrTargetUnreachable):
			// the caller sees an answer without a byte as ErrTargetUnreachable, too
			return
		default:
			panic(http.ErrAbortHandler) // cuts the answer
		}
	}
}

// streamClient returns an HTTP client for one stream, and what closes its connection. Each stream has a connection
// of its own: streams (and calls) sharing one would share its flow control window, so a few that a device doesn't
// take data from would stop all others.
func (c *Client) streamClient(loc *Location) (*http.Client, func()) {
	var (
		mu     sync.Mutex
		conn   net.Conn
		closed bool
	)
	dial := dialPeerTLS
	t := &http2.Transport{
		ReadIdleTimeout: c.streamPingAfter,
		PingTimeout:     c.streamPingTimeout,
		DialTLSContext: func(ctx context.Context, network, addr string, cfg *tls.Config) (net.Conn, error) {
			nc, err := dial(ctx, network, addr, cfg)
			if err != nil {
				return nil, err
			}
			mu.Lock()
			defer mu.Unlock()
			if closed {
				nc.Close()
				return nil, net.ErrClosed
			}
			conn = nc
			return nc, nil
		},
	}
	if c.auth.certs == nil {
		t.AllowHTTP = true
		dial = func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			return dialPeer(ctx, network, addr)
		}
	} else {
		t.TLSClientConfig = c.auth.clientTLS(loc.NodeID)
	}
	return &http.Client{Transport: t}, func() {
		mu.Lock()
		defer mu.Unlock()
		closed = true
		if conn != nil {
			conn.Close()
		}
	}
}

// clientStream is the api process's end of a stream.
type clientStream struct {
	ctx    context.Context // the caller's
	node   string
	cancel context.CancelFunc // ends the call and frees everything
	toNode *io.PipeWriter
	body   io.ReadCloser

	closeGrace time.Duration // how long a closed stream waits for the node to take what was written
	closeOnce  sync.Once
	closed     chan struct{}

	wroteEOF atomic.Bool // CloseWrite: an end without an answer is an end, not an unreachable target

	readMu   sync.Mutex // guards the fields below and reading body
	answered bool
	readErr  error
}

func (c *Client) openStream(ctx context.Context, loc *Location, req streamRequest) (io.ReadWriteCloser, error) {
	s, _, err := c.openStreamAt(ctx, loc, pathStream, headerStream, req, false)
	return s, err
}

// errStreamPathMissing is the 404 of a node that doesn't have the path.
var errStreamPathMissing = dispatch.ErrStreamUnsupported

// openStreamAt opens a stream with a pathStream, pathSession or pathDoor call, whose request goes in reqHeader; it returns the answer's headers too.
// answered: the stream is never ErrTargetUnreachable for ending without a byte (a device session).
func (c *Client) openStreamAt(ctx context.Context, loc *Location, path, reqHeader string, req any, answered bool) (*clientStream, http.Header, error) {
	h, err := json.Marshal(req)
	if err != nil {
		return nil, nil, err
	}
	header := http.Header{}
	header.Set(reqHeader, string(h))
	header.Set("Content-Type", contentStream)

	callCtx, cancel := context.WithCancel(ctx)
	hc, closeConn := c.streamClient(loc)
	fromUser, toNode := io.Pipe()
	// the HTTP client may keep waiting for the body of a call that has ended
	context.AfterFunc(callCtx, func() {
		_ = fromUser.Close()
		closeConn()
	})

	timer := time.AfterFunc(c.streamAnswer, cancel)
	resp, err := c.do(callCtx, hc, loc, path, fromUser, header)
	if !timer.Stop() && ctx.Err() == nil {
		if err == nil {
			resp.Body.Close()
		}
		cancel()
		return nil, nil, fmt.Errorf("%w: node %s holding it didn't answer within %s", dispatch.ErrClientNotConnected, loc.NodeID, c.streamAnswer)
	}
	if err != nil {
		cancel()
		var se *statusError
		if !errors.As(err, &se) && c.auth.certs == nil && ctx.Err() == nil {
			// with the development secret a node without streams doesn't speak HTTP/2 either: ask it over HTTP/1.1
			askCtx, stop := context.WithTimeout(ctx, c.streamAnswer)
			defer stop()
			if old, askErr := c.post(askCtx, loc, path, nil, nil); askErr == nil {
				old.Body.Close()
			} else {
				_ = errors.As(askErr, &se)
			}
		}
		if se != nil && se.code == http.StatusNotFound {
			return nil, nil, fmt.Errorf("%w (node %s)", errStreamPathMissing, loc.NodeID)
		}
		return nil, nil, err
	}
	if resp.Header.Get("Content-Type") != contentStream {
		defer cancel()
		defer resp.Body.Close()
		var sr streamResponse
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxCallBody)).Decode(&sr); err != nil {
			return nil, nil, fmt.Errorf("peer stream to node %s: bad answer: %w", loc.NodeID, err)
		}
		if sr.Error == nil {
			return nil, nil, fmt.Errorf("peer stream to node %s: bad answer", loc.NodeID)
		}
		return nil, nil, sr.Error.err()
	}
	return &clientStream{
		ctx: ctx, node: loc.NodeID, cancel: cancel, toNode: toNode, body: resp.Body, closed: make(chan struct{}),
		answered: answered, closeGrace: streamCloseGrace,
	}, resp.Header, nil
}

func (s *clientStream) isClosed() bool {
	select {
	case <-s.closed:
		return true
	default:
		return false
	}
}

func (s *clientStream) Read(p []byte) (int, error) {
	s.readMu.Lock()
	defer s.readMu.Unlock()
	if len(p) == 0 {
		return 0, nil
	}
	if s.isClosed() {
		return 0, io.ErrClosedPipe
	}
	if s.readErr != nil {
		return 0, s.readErr
	}
	n, err := s.body.Read(p)
	s.answered = s.answered || n > 0
	if err == nil {
		return n, nil
	}
	switch {
	case s.ctx.Err() != nil:
		s.readErr = s.ctx.Err()
	case s.isClosed():
		s.readErr = io.ErrClosedPipe
	case !errors.Is(err, io.EOF):
		s.readErr = fmt.Errorf("%w: the stream through node %s broke: %w", dispatch.ErrClientNotConnected, s.node, err)
	case !s.answered && !s.wroteEOF.Load():
		s.readErr = dispatch.ErrTargetUnreachable
	default:
		s.readErr = io.EOF
	}
	s.cancel()
	if n > 0 {
		return n, nil
	}
	return 0, s.readErr
}

func (s *clientStream) Write(p []byte) (int, error) {
	n, err := s.toNode.Write(p)
	if err != nil && s.ctx.Err() != nil {
		err = s.ctx.Err()
	}
	return n, err
}

// halfCloseStream is the stream of a door, or of a session, whose node passes on the end of the request body (Session.HalfClose).
type halfCloseStream struct{ *clientStream }

// CloseWrite ends the request body: the node passes the end on to the device, and the answer goes on until the
// device's side ends.
func (s halfCloseStream) CloseWrite() error {
	s.wroteEOF.Store(true)
	return s.toNode.Close()
}

// Close ends the stream in both directions. What was written before is still sent, which Close doesn't wait for.
func (s *clientStream) Close() error {
	s.closeOnce.Do(func() {
		close(s.closed)
		_ = s.toNode.Close()
		// the node ends the answer once it has read to the end
		timer := time.AfterFunc(s.closeGrace, s.cancel)
		go func() {
			s.readMu.Lock() // a Read in progress ends with the answer, or the timer
			defer s.readMu.Unlock()
			_, _ = io.Copy(io.Discard, s.body)
			timer.Stop()
			s.cancel()
			_ = s.body.Close()
		}()
	})
	return nil
}

// OpenStream opens the stream on the node holding the client, over a call that stays open as long as the stream.
func (d *Dispatcher) OpenStream(ctx context.Context, clientID string, req dispatch.StreamRequest) (io.ReadWriteCloser, error) {
	var stream io.ReadWriteCloser
	err := d.onClient(ctx, clientID, careful, func(loc *Location, local dispatch.Dispatcher) (err error) {
		if local != nil {
			stream, err = local.OpenStream(ctx, clientID, req)
			return err
		}
		stream, err = d.client.openStream(ctx, loc, streamRequest{target: targetOf(ctx, clientID), Stream: req})
		return err
	})
	if err != nil {
		return nil, err
	}
	return stream, nil
}

// OpenSession opens the session on the node holding the client, as OpenStream. A node without sessions answers
// ErrStreamUnsupported; an attachment (req.ResumeOf) goes on pathResume, which a node before resuming doesn't have
// (ErrStreamUnsupported too).
func (d *Dispatcher) OpenSession(ctx context.Context, clientID string, req dispatch.SessionRequest) (*dispatch.Session, error) {
	var sess *dispatch.Session
	err := d.onClient(ctx, clientID, careful, func(loc *Location, local dispatch.Dispatcher) (err error) {
		if local != nil {
			sess, err = local.OpenSession(ctx, clientID, req)
			return err
		}
		sr := sessionRequest{target: targetOf(ctx, clientID), Session: req}
		if req.ResumeOf != "" {
			sess, err = d.client.openSessionAt(ctx, loc, pathResume, sr)
		} else {
			sess, err = d.client.openSession(ctx, loc, sr)
		}
		if err == nil && sess.Resume {
			// the device's result comes inside the stream's time: asked for with a call of its own
			sess.SetResumeResult(d.client.resumeResult(context.WithoutCancel(ctx), loc,
				resultRequest{target: sr.target, ConnectionID: req.ConnectionID}))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return sess, nil
}

// SessionsSupported tells whether the node holding the client can open sessions, without opening anything: a node
// before them answers 404 on pathSession, as for OpenSession. A client held here, or nowhere, says nothing (true). An
// error is a node that couldn't be asked.
func (d *Dispatcher) SessionsSupported(ctx context.Context, clientID string) (bool, error) {
	loc, local, err := d.route(ctx, clientID)
	switch {
	case errors.Is(err, dispatch.ErrClientNotConnected):
		return true, nil
	case err != nil:
		return true, err
	case local != nil:
		return true, nil
	}
	return d.client.sessionsSupported(ctx, loc)
}

// sessionsSupported asks with a pathSession call without a request, which a node with sessions refuses (400, or 505
// over HTTP/1.1) before it opens anything.
func (c *Client) sessionsSupported(ctx context.Context, loc *Location) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, streamAnswerTimeout)
	defer cancel()
	resp, err := c.post(ctx, loc, pathSession, nil, nil)
	var se *statusError
	switch {
	case err == nil:
		resp.Body.Close()
		return true, nil
	case errors.As(err, &se):
		return se.code != http.StatusNotFound, nil
	}
	return true, err
}

func (c *Client) openSession(ctx context.Context, loc *Location, req sessionRequest) (*dispatch.Session, error) {
	return c.openSessionAt(ctx, loc, pathSession, req)
}

func (c *Client) openSessionAt(ctx context.Context, loc *Location, path string, req sessionRequest) (*dispatch.Session, error) {
	// a device session says itself whether its target was reached; a plain one is a stream
	s, h, err := c.openStreamAt(ctx, loc, path, headerStream, req, req.Session.PersonKey != "")
	if err != nil {
		return nil, err
	}
	var sess dispatch.Session
	if err := json.Unmarshal([]byte(h.Get(headerSession)), &sess); err != nil {
		s.Close()
		return nil, fmt.Errorf("peer session to node %s: bad %s header: %w", loc.NodeID, headerSession, err)
	}
	if !sess.Encrypted {
		s.answered = false
	}
	sess.ReadWriteCloser = s
	if sess.HalfClose {
		sess.ReadWriteCloser = halfCloseStream{s}
	}
	return &sess, nil
}

// handleSession serves a pathSession call as handleStream, with the session in the answer's headerSession.
func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	s.serveSession(w, r, false)
}

// serveSession serves a pathSession call, or a pathResume call (attach), whose request must then be an attachment.
// A resumable session's device result can be asked for (pathConnectResult) while the call lasts.
func (s *Server) serveSession(w http.ResponseWriter, r *http.Request, attach bool) {
	var req sessionRequest
	s.serveStream(w, r, headerStream, &req, func() (context.Context, error) {
		if attach != (req.Session.ResumeOf != "") {
			// an attachment only on pathResume, never read as a new connection
			return nil, errors.New("resume_of belongs on the resume path, and only there")
		}
		return req.ctx(r.Context())
	}, func(ctx context.Context) (io.ReadWriteCloser, bool, error) {
		sess, err := s.o.Local.OpenSession(ctx, req.ClientID, req.Session)
		if err != nil {
			return nil, false, err
		}
		if _, ok := sess.ReadWriteCloser.(interface{ CloseWrite() error }); !ok || sess.Encrypted {
			sess.HalfClose = false // only a plain session's end is passed on (PROTOCOL.md, section 6)
		}
		h, err := json.Marshal(sess)
		if err != nil {
			sess.Close()
			return nil, false, err
		}
		if sess.Resume {
			remove := s.results.add(resultKey{req.Tenant, req.ClientID, req.Session.ConnectionID}, sess)
			context.AfterFunc(ctx, remove)
		}
		w.Header().Set(headerSession, string(h))
		return sess.ReadWriteCloser, sess.HalfClose, nil
	})
}
