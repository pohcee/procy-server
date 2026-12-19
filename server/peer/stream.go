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
)

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	if r.ProtoMajor < 2 {
		http.Error(w, "a stream needs HTTP/2", http.StatusHTTPVersionNotSupported)
		return
	}
	var req streamRequest
	if err := json.Unmarshal([]byte(r.Header.Get(headerStream)), &req); err != nil {
		http.Error(w, "bad stream header: "+err.Error(), http.StatusBadRequest)
		return
	}
	ctx, err := req.ctx(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	stream, err := s.o.Local.OpenStream(ctx, req.ClientID, req.Stream)
	if err != nil {
		writeJSON(w, streamResponse{Error: toWire(err)})
		return
	}
	rc := http.NewResponseController(w)
	toDevice := make(chan struct{})
	defer func() {
		_ = stream.Close()
		_ = rc.SetReadDeadline(time.Now()) // ends a read of the request body
		<-toDevice
	}()
	go func() {
		defer close(toDevice)
		_, _ = io.Copy(stream, r.Body)
		_ = stream.Close() // the api process closed the stream, or is gone
	}()

	w.Header().Set("Content-Type", contentStream)
	w.WriteHeader(http.StatusOK)
	if err := rc.Flush(); err != nil {
		return
	}
	buf := make([]byte, 32<<10)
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

	closeOnce sync.Once
	closed    chan struct{}

	readMu   sync.Mutex // guards the fields below and reading body
	answered bool
	readErr  error
}

func (c *Client) openStream(ctx context.Context, loc *Location, req streamRequest) (io.ReadWriteCloser, error) {
	h, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set(headerStream, string(h))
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
	resp, err := c.do(callCtx, hc, loc, pathStream, fromUser, header)
	if !timer.Stop() && ctx.Err() == nil {
		if err == nil {
			resp.Body.Close()
		}
		cancel()
		return nil, fmt.Errorf("%w: node %s holding it didn't answer within %s", dispatch.ErrClientNotConnected, loc.NodeID, c.streamAnswer)
	}
	if err != nil {
		cancel()
		var se *statusError
		if !errors.As(err, &se) && c.auth.certs == nil && ctx.Err() == nil {
			// with the development secret a node without streams doesn't speak HTTP/2 either: ask it over HTTP/1.1
			askCtx, stop := context.WithTimeout(ctx, c.streamAnswer)
			defer stop()
			if old, askErr := c.post(askCtx, loc, pathStream, nil, nil); askErr == nil {
				old.Body.Close()
			} else {
				_ = errors.As(askErr, &se)
			}
		}
		if se != nil && se.code == http.StatusNotFound {
			return nil, fmt.Errorf("%w (node %s)", dispatch.ErrStreamUnsupported, loc.NodeID)
		}
		return nil, err
	}
	if resp.Header.Get("Content-Type") != contentStream {
		defer cancel()
		defer resp.Body.Close()
		var sr streamResponse
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxCallBody)).Decode(&sr); err != nil {
			return nil, fmt.Errorf("peer stream to node %s: bad answer: %w", loc.NodeID, err)
		}
		if sr.Error == nil {
			return nil, fmt.Errorf("peer stream to node %s: bad answer", loc.NodeID)
		}
		return nil, sr.Error.err()
	}
	return &clientStream{
		ctx: ctx, node: loc.NodeID, cancel: cancel, toNode: toNode, body: resp.Body, closed: make(chan struct{}),
	}, nil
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
	case !s.answered:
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

// Close ends the stream in both directions. What was written before is still sent, which Close doesn't wait for.
func (s *clientStream) Close() error {
	s.closeOnce.Do(func() {
		close(s.closed)
		_ = s.toNode.Close()
		// the node ends the answer once it has read to the end
		timer := time.AfterFunc(streamCloseGrace, s.cancel)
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

// OpenSession isn't built yet between nodes (connections step 1, task B4): it answers as an old node, so that a
// caller uses OpenStream, or refuses with EndToEnd.
func (d *Dispatcher) OpenSession(context.Context, string, dispatch.SessionRequest) (*dispatch.Session, error) {
	return nil, dispatch.ErrStreamUnsupported
}
