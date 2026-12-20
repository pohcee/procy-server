package peer

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/net/http2"

	"github.com/pohcee/procy-server/server/dispatch"
)

// Client makes peer calls to device processes. It keeps one HTTP/2 connection pool per node; each device stream has a
// connection of its own.
type Client struct {
	auth *Auth
	// limits of device streams; tests shorten them
	streamAnswer, streamPingAfter, streamPingTimeout time.Duration

	mu      sync.Mutex
	clients map[string]*http.Client // by node id + address
}

// NewClient returns a peer client authenticating with auth.
func NewClient(auth *Auth) *Client {
	return &Client{
		auth: auth, clients: map[string]*http.Client{},
		streamAnswer: streamAnswerTimeout, streamPingAfter: streamPingAfter, streamPingTimeout: streamPingTimeout,
	}
}

// callTimeout bounds a unary peer call (the client's own answer is bounded by the local dispatcher's timeouts).
const callTimeout = 5 * time.Minute

// dialTimeout bounds connecting to a node, the TLS handshake included: a machine that is gone doesn't refuse a
// connection, and its clients are soon on another node.
const dialTimeout = 5 * time.Second

func dialPeer(ctx context.Context, network, addr string) (net.Conn, error) {
	return (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, network, addr)
}

func dialPeerTLS(ctx context.Context, network, addr string, cfg *tls.Config) (net.Conn, error) {
	return (&tls.Dialer{NetDialer: &net.Dialer{Timeout: dialTimeout}, Config: cfg}).DialContext(ctx, network, addr)
}

func (c *Client) httpClient(loc *Location) *http.Client {
	key := loc.NodeID + "\x00" + loc.PeerAddress
	c.mu.Lock()
	defer c.mu.Unlock()
	if hc := c.clients[key]; hc != nil {
		return hc
	}
	var rt http.RoundTripper
	if c.auth.certs == nil {
		rt = &http.Transport{IdleConnTimeout: 90 * time.Second, DialContext: dialPeer}
	} else {
		rt = &http2.Transport{TLSClientConfig: c.auth.clientTLS(loc.NodeID), ReadIdleTimeout: 30 * time.Second, DialTLSContext: dialPeerTLS}
	}
	hc := &http.Client{Transport: rt}
	c.clients[key] = hc
	return hc
}

// statusError is an answer other than 200 and 204: the call wasn't handled.
type statusError struct {
	node, status, body string
	code               int
}

func (e *statusError) Error() string {
	return fmt.Sprintf("peer call to node %s: %s: %s", e.node, e.status, e.body)
}

// notSentError is a call that never left: the node couldn't be connected to. For the caller the client is offline. It
// is safe to make the call again.
type notSentError struct {
	node string
	err  error
}

func (e *notSentError) Error() string {
	return fmt.Sprintf("%v: node %s holding it is unreachable: %v", dispatch.ErrClientNotConnected, e.node, e.err)
}

func (e *notSentError) Unwrap() []error { return []error{dispatch.ErrClientNotConnected, e.err} }

// unknownError is a call that may have reached the node and got no answer (dispatch.ErrOutcomeUnknown).
type unknownError struct {
	node string
	err  error
}

func (e *unknownError) Error() string {
	return fmt.Sprintf("%v (node %s: %v)", dispatch.ErrOutcomeUnknown, e.node, e.err)
}

func (e *unknownError) Unwrap() []error {
	return []error{dispatch.ErrOutcomeUnknown, dispatch.ErrClientNotConnected, e.err}
}

// isDown reports whether err, of connecting to a node, is that of a node that is stopped, restarting or gone, and not
// one that stays, like a wrong certificate.
func isDown(err error) bool {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	for _, e := range []error{syscall.ECONNRESET, syscall.EPIPE, io.EOF, io.ErrUnexpectedEOF} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

func (c *Client) post(ctx context.Context, loc *Location, path string, body io.Reader, header http.Header) (*http.Response, error) {
	return c.do(ctx, c.httpClient(loc), loc, path, body, header)
}

// do makes a call. Its error is a *statusError if the node answered that it didn't handle the call, a *notSentError if
// the node is down and got nothing, and a *unknownError if the node may have got the call.
func (c *Client) do(ctx context.Context, hc *http.Client, loc *Location, path string, body io.Reader, header http.Header) (*http.Response, error) {
	if loc.PeerAddress == "" {
		return nil, fmt.Errorf("node %q holds the client but takes no peer calls (no [cluster] peer_address)", loc.NodeID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.auth.scheme()+"://"+loc.PeerAddress+path, body)
	if err != nil {
		return nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	c.auth.addSecret(req)
	// Once the request has a connection, parts of it may have reached the node. The HTTP client takes another
	// connection by itself only for a request that the node can't have handled (a kept connection that turned out to
	// be closed, a stream that the node refused): what counts is its last try.
	var hadConn atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GetConn: func(string) { hadConn.Store(false) },
		GotConn: func(httptrace.GotConnInfo) { hadConn.Store(true) },
	}))
	resp, err := hc.Do(req)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return nil, fmt.Errorf("peer call to node %s: %w", loc.NodeID, err)
	case hadConn.Load():
		return nil, &unknownError{node: loc.NodeID, err: err}
	case isDown(err):
		// the node holding the session is gone (its lease hasn't run out yet)
		return nil, &notSentError{node: loc.NodeID, err: err}
	default:
		return nil, fmt.Errorf("%w: node %s holding it is unreachable: %v", dispatch.ErrClientNotConnected, loc.NodeID, err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		resp.Body.Close()
		return nil, &statusError{node: loc.NodeID, status: resp.Status, code: resp.StatusCode, body: string(bytes.TrimSpace(b))}
	}
	return resp, nil
}

// call makes a unary call and decodes its result into out (when not nil).
func (c *Client) call(ctx context.Context, loc *Location, t target, op string, args, out any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req := callRequest{target: t, Op: op}
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			return err
		}
		req.Args = b
	}
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	resp, err := c.post(ctx, loc, pathCall, bytes.NewReader(b), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var cr callResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxCallBody)).Decode(&cr); err != nil {
		return &unknownError{node: loc.NodeID, err: fmt.Errorf("bad answer: %w", err)}
	}
	if cr.Error != nil {
		return cr.Error.err()
	}
	if out != nil && cr.Result != nil {
		return json.Unmarshal(cr.Result, out)
	}
	return nil
}

// jobStream is an open run-job answer.
type jobStream struct {
	body io.ReadCloser
	sc   *bufio.Scanner
}

func (s *jobStream) next() (*frame, error) {
	if !s.sc.Scan() {
		if err := s.sc.Err(); err != nil {
			return nil, err
		}
		return nil, io.EOF
	}
	var f frame
	if err := json.Unmarshal(s.sc.Bytes(), &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func (s *jobStream) close() { s.body.Close() }

// maxFrame bounds one run-job frame (a job's whole result is one frame).
const maxFrame = 64 << 20

func (c *Client) runJob(ctx context.Context, loc *Location, req runJobRequest) (*jobStream, error) {
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	resp, err := c.post(ctx, loc, pathRunJob, bytes.NewReader(b), nil)
	if err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), maxFrame)
	return &jobStream{body: resp.Body, sc: sc}, nil
}

func (c *Client) upload(ctx context.Context, loc *Location, req uploadRequest, file io.Reader) (*uploadResponse, error) {
	h, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set(headerUpload, string(h))
	header.Set("Content-Type", "application/octet-stream")
	resp, err := c.post(ctx, loc, pathUpload, file, header)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var ur uploadResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxCallBody)).Decode(&ur); err != nil {
		return nil, &unknownError{node: loc.NodeID, err: fmt.Errorf("bad answer: %w", err)}
	}
	return &ur, nil
}
