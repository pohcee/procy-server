package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/introduce"
)

// programAddr is where the program on the device finds the API, if nobody else has the port. It reads the address from
// program.json.
const programAddr = "127.0.0.1:7650"

const (
	maxBrowsers = 64
	maxTests    = 8
)

// Host is the direct connections of a device with a Procy client: its settings come from the server and may change while
// it runs. What a change doesn't concern goes on.
type Host struct {
	device  string
	dataDir string
	log     *slog.Logger
	keys    atomic.Pointer[introduce.Keys]

	mu     sync.Mutex
	closed bool
	set    introduce.Settings
	state  introduce.State
	net    *direct.Net
	netErr error
	peers  *direct.Peers
	web    *web
	tests  *direct.Service                      // for browsers that only find out how they reach this device
	dir    func(dataDir string) (string, error) // tests replace it
	addr   string
}

// web is the service for browsers.
type web struct {
	svc  *direct.Service
	prog direct.Program
	dir  string
	srv  *http.Server
	l    net.Listener
}

func (w *web) close() {
	w.svc.Close()
	_ = w.srv.Close()
}

// NewHost makes one without settings.
func NewHost(device, dataDir string, log *slog.Logger) *Host {
	h := &Host{device: device, dataDir: dataDir, log: log, dir: direct.ProgramDir, addr: programAddr}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.openNet()
	h.setState(introduce.State{State: introduce.StateOff})
	return h
}

func (h *Host) openNet() {
	stun := make([]string, len(h.set.STUN))
	for i, s := range h.set.STUN {
		stun[i] = "stun:" + s
	}
	f := h.set.Forwarded
	h.net, h.netErr = direct.NewNet(stun, direct.Port{Number: f.UDPPort, Outside: f.OutsidePort, Addresses: f.OutsideAddresses}, h.log)
	if h.netErr != nil {
		// the port is taken: without it, connections work wherever they do without a forwarded port
		h.netErr = fmt.Errorf("the UDP port %d can't be opened: %w", f.UDPPort, h.netErr)
		h.log.Error(h.netErr.Error())
		var err error
		if h.net, err = direct.NewNet(stun, direct.Port{}, h.log); err != nil {
			h.netErr = err
			return
		}
	}
	p, err := direct.NewPeers(h.net)
	if err != nil {
		h.log.Error("no direct connections with other devices", "err", err)
		return
	}
	h.peers = p
	if id, err := direct.NewIdentity(); err == nil {
		h.tests, err = direct.New(direct.Config{Identity: id, Net: h.net, Logger: h.log, MaxSessions: maxTests, Test: true})
		if err != nil {
			h.log.Error("no tests of direct connections", "err", err)
		}
	}
}

func (h *Host) closeNet() {
	h.closeWeb()
	if h.tests != nil {
		h.tests.Close()
		h.tests = nil
	}
	if h.peers != nil {
		h.peers.Close()
		h.peers = nil
	}
	if h.net != nil {
		h.net.Close()
		h.net = nil
	}
}

func (h *Host) closeWeb() {
	if h.web != nil {
		h.web.close()
		h.web = nil
	}
}

func (h *Host) setState(s introduce.State) {
	s.Peers = h.peers != nil
	h.state = s
}

// Apply takes the settings and says how it is then. Only a change of the address or the port ends connections.
func (h *Host) Apply(s introduce.Settings) introduce.State {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return introduce.State{State: introduce.StateError, Detail: "it is stopping"}
	}
	if err := s.Validate(); err != nil {
		h.closeWeb()
		h.setState(introduce.State{State: introduce.StateError, Detail: err.Error()})
		return h.state
	}
	was := h.set
	h.set = s
	if !slices.Equal(was.STUN, s.STUN) || !reflect.DeepEqual(was.Forwarded, s.Forwarded) || h.net == nil || h.netErr != nil {
		h.closeNet()
		h.openNet()
	}
	if s.Target == "" {
		h.closeWeb()
		h.setState(introduce.State{State: introduce.StateOff, Detail: detail(h.netErr)})
		return h.state
	}
	keys, _ := introduce.ParseKeys(s.Keys) // validated
	h.keys.Store(&keys)
	if h.web != nil && (was.Target != s.Target || was.ProgramGroup != s.ProgramGroup) {
		h.closeWeb()
	}
	if h.web == nil {
		w, err := h.openWeb()
		if err != nil {
			h.log.Error("direct connections with browsers can't start", "err", err)
			h.setState(introduce.State{State: introduce.StateError, Detail: err.Error()})
			return h.state
		}
		h.web = w
	} else {
		h.shareProgram()
	}
	h.setState(introduce.State{State: introduce.StateReady, Target: s.Target, Fingerprint: h.web.svc.Fingerprint(),
		ProgramFile: filepath.Join(h.web.dir, direct.ProgramFile), Detail: detail(h.netErr)})
	return h.state
}

// shareProgram gives the program's file to the group that may read it now: a folder's can change at any time, by an
// installer. The caller holds the lock.
func (h *Host) shareProgram() {
	if h.web == nil {
		return
	}
	if err := direct.ShareProgram(filepath.Join(h.web.dir, direct.ProgramFile), h.set.ProgramGroup, h.web.prog); err != nil {
		h.log.Error("the program's file can't be given to its group", "err", err)
	}
}

func detail(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (h *Host) openWeb() (*web, error) {
	if h.net == nil {
		return nil, h.netErr
	}
	dir, err := h.dir(h.dataDir)
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", h.addr)
	if err != nil {
		if l, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return nil, err
		}
	}
	w := &web{dir: dir, l: l}
	w.svc, w.prog, err = openService(dir, h.set.ProgramGroup, h.device, l.Addr().String(),
		direct.Config{Target: h.set.Target, Net: h.net, Logger: h.log, MaxSessions: maxBrowsers, CheckToken: h.checkToken,
			CheckRelay: func(token, fp string) error { return checkRelay(*h.keys.Load(), h.device, token, fp) }})
	if err != nil {
		_ = l.Close()
		return nil, err
	}
	w.srv = &http.Server{Handler: w.svc.API(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = w.srv.Serve(l) }()
	h.log.Info("ready for browsers", "target", h.set.Target, "key", w.svc.Fingerprint())
	return w, nil
}

func (h *Host) checkToken(token, fingerprint string) error {
	return checkToken(*h.keys.Load(), h.device, token, fingerprint)
}

// Offer answers a browser's offers.
func (h *Host) Offer(ctx context.Context, req introduce.OfferRequest) (introduce.OfferResponse, error) {
	h.mu.Lock()
	w, st, tests := h.web, h.state, h.tests
	h.mu.Unlock()
	if req.Test { // whether a connection can be made doesn't depend on a tunnel
		if tests == nil {
			return introduce.OfferResponse{}, &direct.Error{Code: direct.CodeUnavailable, Message: "direct connections don't work on the device: Procy says why"}
		}
		answers, id, err := tests.AnswerTest(ctx, req.Offers)
		return introduce.OfferResponse{Connection: id, Answers: answers}, err
	}
	if w == nil {
		if st.State == introduce.StateError {
			return introduce.OfferResponse{}, &direct.Error{Code: direct.CodeUnavailable, Message: "direct connections don't work on the device: Procy says why"}
		}
		return introduce.OfferResponse{}, &direct.Error{Code: direct.CodeNotSetUp, Message: "the device has no direct tunnel"}
	}
	answers, id, err := w.svc.Answer(ctx, req.Token, req.Offers)
	return introduce.OfferResponse{Connection: id, Answers: answers}, err
}

// Relay serves a browser that comes through Procy's server, until it ends.
func (h *Host) Relay(conn io.ReadWriteCloser) {
	first, err := introduce.ReadFrame(conn)
	var req introduce.RelayRequest
	if err != nil || json.Unmarshal(first, &req) != nil {
		_ = conn.Close()
		return
	}
	h.mu.Lock()
	svc := h.tests
	if !req.Test {
		svc = nil
		if h.web != nil {
			svc = h.web.svc
		}
	}
	code := direct.CodeNotSetUp
	if req.Test || h.state.State == introduce.StateError {
		code = direct.CodeUnavailable
	}
	h.mu.Unlock()
	if svc == nil {
		b, _ := json.Marshal(direct.Error{Code: code, Message: "the device has no direct tunnel that works"})
		_ = introduce.WriteFrame(conn, b)
		_ = conn.Close()
		return
	}
	svc.Relay(context.Background(), req, conn)
}

// Peers are the links to other Procy programs. They change with the forwarded port and the STUN servers.
func (h *Host) Peers() (*direct.Peers, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.peers == nil || h.closed {
		return nil, errors.New("no direct connections with other devices now")
	}
	return h.peers, nil
}

// State is how it is now.
func (h *Host) State() introduce.State {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.state
	if h.web != nil {
		s.Browsers = h.web.svc.Browsers()
	}
	return s
}

// Check looks whether the program takes connections and the STUN servers answer. It touches no connection.
func (h *Host) Check(ctx context.Context) introduce.State {
	s := h.State()
	h.mu.Lock()
	h.shareProgram()
	stun := h.set.STUN
	if h.net != nil {
		s.LastDirect, s.LastFailed = h.net.Luck()
	}
	h.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	if s.State == introduce.StateReady {
		wg.Go(func() {
			c, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.Target)
			ok := err == nil
			if ok {
				_ = c.Close()
			}
			s.Program = &ok
		})
	}
	if len(stun) > 0 {
		wg.Go(func() { s.STUN, s.SamePort = askSTUN(ctx, stun) })
	}
	wg.Wait()
	now := time.Now().UTC().Truncate(time.Second)
	s.At = &now
	return s
}

// Close ends everything.
func (h *Host) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	h.closeNet()
}
