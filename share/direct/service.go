package direct

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/direct/introduce"
)

// Defaults of Config.
const (
	DefaultMaxSessions = 16
	DefaultIdle        = 15 * time.Minute
	// gatherTimeout bounds the wait for the STUN servers: the answer then goes without what they would have said.
	gatherTimeout = 3 * time.Second
	// connectTimeout is how long a connection may take from its answer until its channels are open.
	connectTimeout = 20 * time.Second
	// provenTimeout is how long a session may stay without a byte from the program: it hasn't accepted the browser.
	provenTimeout = 2 * time.Minute
	// testLife is how long a connection of AnswerTest stays.
	testLife = time.Minute
	// keepEnded is how long an ended session stays in Sessions.
	keepEnded    = time.Hour
	maxKeptEnded = 1000
)

// Config is a Service's configuration.
type Config struct {
	Identity *Identity
	// Target is where streams go: one loopback address with a port, "127.0.0.1:8090". Nobody else can choose another.
	Target string
	// Secret is in the Preamble of every stream, and is needed for API.
	Secret string
	// CheckToken, when set, checks the token that comes with offers, whatever the introducing server checked.
	CheckToken func(token, fingerprint string) error
	// CheckRelay is CheckToken for a browser that comes through the server.
	CheckRelay func(token, fingerprint string) error
	// Test: its sessions are tests only (AnswerTest, Relay with Test). They reach no program, but measure the speed.
	Test bool
	// STUN are the servers that tell the device its public address ("stun:host:port").
	STUN []string
	// Port is a UDP port that the site forwards to the device.
	Port Port
	// Net takes the place of STUN and Port when others use it too. Whoever made it closes it.
	Net *Net
	// MaxSessions is how many browsers may be connected at once.
	MaxSessions int
	// Idle ends a session that had no stream open for that time.
	Idle   time.Duration
	Logger *slog.Logger
}

// Service answers offers and joins streams to the target.
type Service struct {
	cfg Config
	net *Net
	own bool // Close closes net
	log *slog.Logger

	mu       sync.Mutex
	closed   bool
	pending  int // sessions being made
	sessions map[string]*session
	ended    []Status
}

// New makes a Service.
func New(cfg Config) (*Service, error) {
	if cfg.Identity == nil {
		return nil, errors.New("an identity is required")
	}
	if !cfg.Test && len(cfg.Secret) < MinSecret {
		return nil, fmt.Errorf("the secret needs at least %d characters", MinSecret)
	}
	if !cfg.Test && !loopbackAddr(cfg.Target) {
		return nil, errors.New("the target must be a loopback address with a port, such as 127.0.0.1:8090")
	}
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = DefaultMaxSessions
	}
	if cfg.Idle <= 0 {
		cfg.Idle = DefaultIdle
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	n := cfg.Net
	if n == nil {
		var err error
		if n, err = NewNet(cfg.STUN, cfg.Port, cfg.Logger); err != nil {
			return nil, err
		}
	}
	return &Service{
		cfg: cfg, log: cfg.Logger, net: n, own: cfg.Net == nil,
		sessions: map[string]*session{},
	}, nil
}

// Fingerprint is that of the device's key, which the browser must be told by whoever sent it here.
func (s *Service) Fingerprint() string { return s.cfg.Identity.Fingerprint() }

// Answer answers the offers (SDP) of one browser, one connection each, all made with the same key. The session it returns
// the ID of goes on by itself.
func (s *Service) Answer(ctx context.Context, token string, offers []string) (answers []string, id string, err error) {
	if s.cfg.Test {
		return nil, "", &Error{CodeBadRequest, "for tests only"}
	}
	if len(offers) == 0 || len(offers) > introduce.MaxOffers {
		return nil, "", &Error{CodeBadRequest, fmt.Sprintf("from 1 to %d offers", introduce.MaxOffers)}
	}
	fp, err := introduce.OfferFingerprint(offers)
	if err != nil {
		return nil, "", &Error{CodeBadRequest, err.Error()}
	}
	if s.cfg.CheckToken != nil {
		if err = s.cfg.CheckToken(token, fp); err != nil {
			return nil, "", &Error{CodeRefused, err.Error()}
		}
	}
	if err = s.reserve(); err != nil {
		return nil, "", err
	}
	defer s.unreserve()
	return s.connect(ctx, fp, offers)
}

// AnswerTest answers the offers of a browser that only finds out whether a connection can be made: it carries nothing to
// a program, and ends after a short while. It needs no token; whoever calls it says who may test.
func (s *Service) AnswerTest(ctx context.Context, offers []string) (answers []string, id string, err error) {
	if !s.cfg.Test || len(offers) == 0 || len(offers) > introduce.MaxOffers {
		return nil, "", &Error{CodeBadRequest, fmt.Sprintf("a test has from 1 to %d offers", introduce.MaxOffers)}
	}
	fp, err := introduce.OfferFingerprint(offers)
	if err != nil {
		return nil, "", &Error{CodeBadRequest, err.Error()}
	}
	if err = s.reserve(); err != nil {
		return nil, "", err
	}
	defer s.unreserve()
	return s.connect(ctx, fp, offers)
}

func (s *Service) connect(ctx context.Context, fp string, offers []string) (answers []string, id string, err error) {
	sess := s.newSession(fp)
	answers, err = sess.answer(ctx, offers)
	if err != nil {
		sess.end(CodeBadRequest)
		return nil, "", &Error{CodeBadRequest, "the offer can't be used"}
	}
	if !s.add(sess) {
		sess.end(CodeClosed)
		return nil, "", &Error{CodeClosed, "the service is stopping"}
	}
	sess.start()
	return answers, sess.id, nil
}

func (s *Service) reserve() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return &Error{CodeClosed, "the service is stopping"}
	}
	if len(s.sessions)+s.pending >= s.cfg.MaxSessions {
		return &Error{CodeBusy, "too many browsers are connected"}
	}
	s.pending++
	return nil
}

func (s *Service) unreserve() {
	s.mu.Lock()
	s.pending--
	s.mu.Unlock()
}

func (s *Service) add(sess *session) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.sessions[sess.id] = sess
	return true
}

func (s *Service) remove(st Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions[st.ID] == nil {
		return
	}
	delete(s.sessions, st.ID)
	s.ended = append(s.ended, st)
	s.dropEnded()
}

func (s *Service) dropEnded() {
	n := max(0, len(s.ended)-maxKeptEnded)
	for n < len(s.ended) && time.Since(*s.ended[n].Ended) > keepEnded {
		n++
	}
	s.ended = slices.Delete(s.ended, 0, n)
}

func (s *Service) all(match func(*session) bool) []*session {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*session
	for _, sess := range s.sessions {
		if match(sess) {
			out = append(out, sess)
		}
	}
	return out
}

func end(all []*session) int {
	var wg sync.WaitGroup
	for _, sess := range all {
		wg.Go(func() { sess.end(CodeClosed) })
	}
	wg.Wait()
	return len(all)
}

// Browsers is how many are connected, without tests.
func (s *Service) Browsers() int {
	return len(s.all(func(x *session) bool {
		x.mu.Lock()
		defer x.mu.Unlock()
		return !x.test && x.open > 0
	}))
}

// End ends a session, and says whether there was one.
func (s *Service) End(id string) bool {
	return end(s.all(func(x *session) bool { return x.id == id })) > 0
}

// EndAll ends every session, and says how many.
func (s *Service) EndAll() int { return end(s.all(func(*session) bool { return true })) }

// Status is a session in numbers. It has no IP address.
type Status struct {
	ID    string     `json:"id"`
	Since time.Time  `json:"since"`
	Ended *time.Time `json:"ended,omitempty"`
	// Code is why it ended.
	Code string `json:"code,omitempty"`
	// Links is how many connections are open.
	Links int `json:"links"`
	// Path is how the two ends reach each other: the kinds of the device's and the browser's address, "srflx/prflx".
	Path string `json:"path,omitempty"`
	// Streams is how many are open.
	Streams int `json:"streams"`
	// Sent and Received are bytes of streams, to and from the browser.
	Sent     int64 `json:"sent"`
	Received int64 `json:"received"`
}

// Sessions lists the sessions, oldest first, with those that ended in the last hour.
func (s *Service) Sessions() []Status {
	all := s.all(func(*session) bool { return true })
	s.mu.Lock()
	s.dropEnded()
	out := slices.Clone(s.ended)
	s.mu.Unlock()
	for _, sess := range all {
		if !slices.ContainsFunc(out, func(st Status) bool { return st.ID == sess.id }) {
			out = append(out, sess.status())
		}
	}
	slices.SortFunc(out, func(a, b Status) int { return a.Since.Compare(b.Since) })
	return out
}

// Close ends every session and closes the UDP port.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.EndAll()
	if s.own {
		s.net.Close()
	}
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

func loopbackAddr(hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	ip := net.ParseIP(host)
	return err == nil && port != "" && port != "0" && ip != nil && ip.IsLoopback()
}
