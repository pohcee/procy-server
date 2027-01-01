package direct

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	sharedirect "github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/daemon"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/session"
)

// quick bounds the questions that the process answers from memory.
const quick = 2 * time.Second

// request writes a request to the process, whose answer comes on the returned connection.
func request(ctx context.Context, c daemon.Control, path string, body []byte) (*net.TCPConn, *bufio.Reader, *http.Response, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", c.Address)
	if err != nil {
		return nil, nil, nil, err
	}
	tc := conn.(*net.TCPConn)
	fail := func(err error) (*net.TCPConn, *bufio.Reader, *http.Response, error) {
		_ = tc.Close()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = tc.SetDeadline(time.Unix(1, 0)) })
	req, err := http.NewRequest(http.MethodPost, "http://"+c.Address+path, bytes.NewReader(body))
	if err != nil {
		stop()
		return fail(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Secret)
	r := bufio.NewReader(tc)
	var res *http.Response
	if err = req.Write(tc); err == nil {
		res, err = http.ReadResponse(r, req)
	}
	if !stop() || err != nil {
		return fail(errors.Join(err, ctx.Err()))
	}
	return tc, r, res, nil
}

type closing struct {
	io.Reader
	io.Closer
}

// post makes a request with an answer that ends.
func post(ctx context.Context, c daemon.Control, path string, body []byte) (*http.Response, error) {
	conn, _, res, err := request(ctx, c, path, body)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(requestTimeout)) // the answer is on its way
	res.Body = closing{res.Body, conn}
	return res, nil
}

// failure is the error in an answer.
func failure(res *http.Response) error {
	var e sharedirect.Error
	if json.NewDecoder(io.LimitReader(res.Body, introduce.MaxRequest)).Decode(&e) != nil || e.Code == "" {
		return errors.New("direct connections don't answer on this device")
	}
	if e.Code == sharedirect.CodeBusy {
		return &session.NoDirectError{Code: session.CodeDirectBusy}
	}
	return &e
}

func (m *Manager) ask(ctx context.Context, path string, req, res any) error {
	c, err := m.running(ctx)
	if err != nil {
		return err
	}
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	r, err := post(ctx, c, path, b)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return failure(r)
	}
	return json.NewDecoder(io.LimitReader(r.Body, introduce.MaxRequest)).Decode(res)
}

func (m *Manager) peers(ctx context.Context, what string, req daemon.PeerRequest) (daemon.PeerResponse, error) {
	var res daemon.PeerResponse
	err := m.ask(ctx, "/peers/"+what, req, &res)
	return res, err
}

// Links are the direct links to other Procy programs.
func (m *Manager) Links() session.Links { return links{m} }

type links struct{ *Manager }

func (m links) Link(peer string) string {
	ctx, cancel := context.WithTimeout(m.ctx, quick)
	defer cancel()
	res, _ := m.peers(ctx, "link", daemon.PeerRequest{Peer: peer})
	return res.Link
}

func (m links) Busy(peer string) bool {
	ctx, cancel := context.WithTimeout(m.ctx, quick)
	defer cancel()
	res, err := m.peers(ctx, "busy", daemon.PeerRequest{Peer: peer})
	return err != nil || res.Yes
}

func (m links) Failed(peer string) bool {
	ctx, cancel := context.WithTimeout(m.ctx, quick)
	defer cancel()
	res, _ := m.peers(ctx, "failed", daemon.PeerRequest{Peer: peer})
	return res.Yes
}

func (m links) Offer(ctx context.Context, peer string) (string, []string, error) {
	res, err := m.peers(ctx, "offer", daemon.PeerRequest{Peer: peer})
	return res.Link, res.SDP, err
}

func (m links) Connect(ctx context.Context, link string, answers []string) error {
	_, err := m.peers(ctx, "connect", daemon.PeerRequest{Link: link, SDP: answers})
	return err
}

func (m links) Has(peer, link string) bool {
	ctx, cancel := context.WithTimeout(m.ctx, quick)
	defer cancel()
	res, _ := m.peers(ctx, "has", daemon.PeerRequest{Peer: peer, Link: link})
	return res.Yes
}

func (m links) Answer(ctx context.Context, peer, link string, offers []string) ([]string, error) {
	res, err := m.peers(ctx, "answer", daemon.PeerRequest{Peer: peer, Link: link, SDP: offers})
	return res.SDP, err
}

// Relay joins a browser that comes through the server to the process, until one of them ends.
func (m *Manager) Relay(c io.ReadWriteCloser) {
	defer c.Close()
	ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
	defer cancel()
	p, err := links{m}.stream(ctx, "/relay", struct{}{})
	if err != nil {
		m.log.Errorf("a browser through the server: %v", err)
		b, _ := json.Marshal(sharedirect.Error{Code: sharedirect.CodeUnavailable, Message: "direct connections aren't ready on the device"})
		_ = introduce.WriteFrame(c, b)
		return
	}
	defer p.Close()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(p.TCPConn, c); done <- struct{}{} }()
	go func() { _, _ = p.WriteTo(c); done <- struct{}{} }()
	<-done
}

// stream makes a request that becomes a stream.
func (m links) stream(ctx context.Context, path string, req any) (*conn, error) {
	c, err := m.running(ctx)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	tc, r, res, err := request(ctx, c, path, b)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		defer tc.Close()
		_ = tc.SetDeadline(time.Now().Add(quick))
		return nil, failure(res)
	}
	return &conn{TCPConn: tc, r: r}, nil
}

func (m links) Open(ctx context.Context, link, ticket string) (session.Conn, error) {
	c, err := m.stream(ctx, "/peers/open", daemon.PeerRequest{Link: link, Ticket: ticket})
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (m links) Expect(ticket string) (take func(ctx context.Context) (session.Conn, error), forget func()) {
	ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
	defer cancel()
	c, err := m.stream(ctx, "/peers/expect", daemon.PeerRequest{Ticket: ticket})
	if err != nil {
		return func(context.Context) (session.Conn, error) { return nil, err }, func() {}
	}
	taken := false
	take = func(ctx context.Context) (session.Conn, error) {
		stop := context.AfterFunc(ctx, func() { _ = c.SetReadDeadline(time.Unix(1, 0)) })
		_, err := io.ReadFull(c, make([]byte, 1))
		if !stop() || err != nil {
			return nil, errors.Join(ctx.Err(), err)
		}
		taken = true
		return c, nil
	}
	return take, func() {
		if !taken {
			_ = c.Close()
		}
	}
}

// conn is a stream of a link, from the process.
type conn struct {
	*net.TCPConn
	r *bufio.Reader // may have the first bytes
}

func (c *conn) Read(p []byte) (int, error) {
	if c.r != nil {
		if c.r.Buffered() > 0 {
			return c.r.Read(p)
		}
		c.r = nil
	}
	return c.TCPConn.Read(p)
}

// ReadFrom and WriteTo of the TCPConn would pass by Read.
func (c *conn) WriteTo(w io.Writer) (int64, error) {
	return io.Copy(w, struct{ io.Reader }{c})
}
