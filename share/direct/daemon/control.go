package daemon

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/introduce"
)

// Start is what the Procy client writes to the process for direct connections first, as a line. Then come lines with
// Settings, each of which is answered with a line with a State.
type Start struct {
	Device  string `json:"device"`
	DataDir string `json:"data_dir"`
}

// Control is the process's first answer: where the client asks for everything else, and the secret for it. It isn't the
// one that programs on the device have.
type Control struct {
	Address string `json:"address"`
	Secret  string `json:"secret"`
}

// Child is the process for direct connections of a device with a Procy client. It ends when in does.
func Child(in io.Reader, out io.Writer, log *slog.Logger) error {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(400) // many small packets and little that lives: a fast connection gains a quarter
	}
	r := bufio.NewReader(in)
	enc, dec := json.NewEncoder(out), json.NewDecoder(r)
	var start Start
	if err := dec.Decode(&start); err != nil {
		return err
	}
	if start.Device == "" {
		return errors.New("this device has no ID")
	}
	h := NewHost(start.Device, start.DataDir, log)
	defer h.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails
	c := Control{Address: l.Addr().String(), Secret: hex.EncodeToString(b)}
	srv := &http.Server{Handler: h.control(c.Secret), ReadHeaderTimeout: 10 * time.Second}
	defer srv.Close()
	go func() { _ = srv.Serve(l) }()
	if err = enc.Encode(c); err != nil { // #nosec G117 -- a pipe to the client, which needs the secret
		return err
	}
	for {
		var s introduce.Settings
		if err = dec.Decode(&s); errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil
		} else if err != nil {
			return err
		}
		if err = enc.Encode(h.Apply(s)); err != nil {
			return err
		}
	}
}

// PeerRequest is the body of the requests about links to other Procy programs (share/session, Links).
type PeerRequest struct {
	Peer   string   `json:"peer,omitempty"`
	Link   string   `json:"link,omitempty"`
	Ticket string   `json:"ticket,omitempty"`
	SDP    []string `json:"sdp,omitempty"`
}

// PeerResponse is the answer.
type PeerResponse struct {
	Link string   `json:"link,omitempty"`
	SDP  []string `json:"sdp,omitempty"`
	Yes  bool     `json:"yes,omitempty"`
}

// Upgrade is the protocol of the requests that become a stream. After "expect", its first byte comes with the stream.
const Upgrade = "procy-peer"

// control is what the client asks for.
//
//	POST /offer           introduce.OfferRequest → introduce.OfferResponse
//	POST /relay           → a stream, for a browser that comes through the server
//	POST /state, /check   → introduce.State
//	POST /peers/link, busy, failed, offer, connect, has, answer    PeerRequest → PeerResponse
//	POST /peers/open, expect    PeerRequest → a stream
func (h *Host) control(secret string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /offer", func(w http.ResponseWriter, r *http.Request) {
		var req introduce.OfferRequest
		if !readBody(w, r, &req) {
			return
		}
		res, err := h.Offer(r.Context(), req)
		reply(w, res, err)
	})
	mux.HandleFunc("POST /relay", func(w http.ResponseWriter, r *http.Request) {
		if !readBody(w, r, &struct{}{}) { // upgrade wants nothing unread
			return
		}
		if c := upgrade(w); c != nil {
			h.Relay(c)
		}
	})
	mux.HandleFunc("POST /state", func(w http.ResponseWriter, _ *http.Request) { reply(w, h.State(), nil) })
	mux.HandleFunc("POST /check", func(w http.ResponseWriter, r *http.Request) { reply(w, h.Check(r.Context()), nil) })
	peers := func(name string, f func(context.Context, *direct.Peers, PeerRequest) (PeerResponse, error)) {
		mux.HandleFunc("POST /peers/"+name, func(w http.ResponseWriter, r *http.Request) {
			var req PeerRequest
			if !readBody(w, r, &req) {
				return
			}
			p, err := h.Peers()
			if err != nil {
				reply(w, nil, err)
				return
			}
			res, err := f(r.Context(), p, req)
			reply(w, res, err)
		})
	}
	peers("link", func(_ context.Context, p *direct.Peers, r PeerRequest) (PeerResponse, error) {
		return PeerResponse{Link: p.Link(r.Peer)}, nil
	})
	peers("busy", func(_ context.Context, p *direct.Peers, r PeerRequest) (PeerResponse, error) {
		return PeerResponse{Yes: p.Busy(r.Peer)}, nil
	})
	peers("failed", func(_ context.Context, p *direct.Peers, r PeerRequest) (PeerResponse, error) {
		return PeerResponse{Yes: p.Failed(r.Peer)}, nil
	})
	peers("has", func(_ context.Context, p *direct.Peers, r PeerRequest) (PeerResponse, error) {
		return PeerResponse{Yes: p.Has(r.Peer, r.Link)}, nil
	})
	peers("offer", func(ctx context.Context, p *direct.Peers, r PeerRequest) (PeerResponse, error) {
		link, sdp, err := p.Offer(ctx, r.Peer)
		return PeerResponse{Link: link, SDP: sdp}, err
	})
	peers("connect", func(ctx context.Context, p *direct.Peers, r PeerRequest) (PeerResponse, error) {
		return PeerResponse{}, p.Connect(ctx, r.Link, r.SDP)
	})
	peers("answer", func(ctx context.Context, p *direct.Peers, r PeerRequest) (PeerResponse, error) {
		sdp, err := p.Answer(ctx, r.Peer, r.Link, r.SDP)
		return PeerResponse{SDP: sdp}, err
	})
	mux.HandleFunc("POST /peers/open", h.open)
	mux.HandleFunc("POST /peers/expect", h.expect)
	want := sha256.Sum256([]byte("Bearer " + secret))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, introduce.MaxRequest)).Decode(v); err != nil {
		reply(w, nil, &direct.Error{Code: direct.CodeBadRequest, Message: "the request can't be read"})
		return false
	}
	return true
}

func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		if e := (interface{ DirectCode() string })(nil); errors.As(err, &e) {
			err = &direct.Error{Code: e.DirectCode(), Message: err.Error()}
		}
		direct.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func upgrade(w http.ResponseWriter) *net.TCPConn {
	c, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return nil
	}
	tc, ok := c.(*net.TCPConn)
	// the client sends nothing before the answer
	if !ok || rw.Reader.Buffered() > 0 {
		_ = c.Close()
		return nil
	}
	_ = tc.SetDeadline(time.Time{})
	if _, err = io.WriteString(tc, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: "+Upgrade+"\r\n\r\n"); err != nil {
		_ = tc.Close()
		return nil
	}
	return tc
}

func (h *Host) open(w http.ResponseWriter, r *http.Request) {
	var req PeerRequest
	if !readBody(w, r, &req) {
		return
	}
	p, err := h.Peers()
	if err != nil {
		reply(w, nil, err)
		return
	}
	s, err := p.Open(r.Context(), req.Link, req.Ticket)
	if err != nil {
		reply(w, nil, err)
		return
	}
	if c := upgrade(w); c != nil {
		join(c, s)
		return
	}
	_ = s.Close()
}

// expect announces a stream. The client closes the connection when it doesn't want it any more.
func (h *Host) expect(w http.ResponseWriter, r *http.Request) {
	var req PeerRequest
	if !readBody(w, r, &req) {
		return
	}
	p, err := h.Peers()
	if err != nil {
		reply(w, nil, err)
		return
	}
	take, forget := p.Expect(req.Ticket)
	defer forget()
	c := upgrade(w)
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), expectTimeout)
	defer cancel()
	// It sends nothing before the first byte from here, so that anything read is its end.
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		if _, err := c.Read(make([]byte, 1)); err != nil && !isTimeout(err) {
			cancel()
		}
	}()
	s, err := take(ctx)
	_ = c.SetReadDeadline(time.Unix(1, 0))
	<-watched
	if err != nil || ctx.Err() != nil {
		if s != nil {
			_ = s.Close()
		}
		_ = c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	if _, err = c.Write([]byte{1}); err != nil {
		_ = s.Close()
		_ = c.Close()
		return
	}
	join(c, s)
}

const expectTimeout = time.Minute

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// join copies both ways until both are done, or one breaks.
func join(c *net.TCPConn, s direct.PeerStream) {
	var wg sync.WaitGroup
	var once sync.Once
	broken := func() {
		once.Do(func() {
			_ = c.SetLinger(0) // not a clean end
			_ = c.Close()
			_ = s.Close()
		})
	}
	half := func(dst, src interface {
		io.ReadWriteCloser
		CloseWrite() error
	}) {
		if _, err := io.CopyBuffer(struct{ io.Writer }{dst}, struct{ io.Reader }{src}, make([]byte, 64<<10)); err != nil || dst.CloseWrite() != nil {
			broken()
		}
	}
	wg.Go(func() { half(s, c) })
	wg.Go(func() { half(c, s) })
	wg.Wait()
	_ = c.Close()
	_ = s.Close()
}
