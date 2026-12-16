package remotedesktop

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/contain"
	"github.com/pohcee/procy-server/share/logger"
)

// guacd has one process that accepts connections, and starts another one for each desktop. Those inherit everything
// that is open: the listening socket, and the connections of the desktops before them. So a machine that breaks into
// its process can take over the next connection, with the sign-in, or the other desktops, and no firewall or file
// permission is in the way.
//
// Where that matters, each desktop gets a guacd of its own (Config.Instances): a service with its own user and port.
// It serves one session at a time, and is restarted before it serves another one. What says that the restart has
// happened must not be under the control of the broken process, so it isn't guacd: it is whoever listens at
// Config.RestartSocket, the service manager in practice. It also has to keep the instances from handing each other open
// sockets, because the listening one would outlive the restart in another instance: each needs a network namespace of
// its own (opt/guacd/each).
//
// The protocol there: this side connects, sends the port of the instance and a line feed, and gets "ok" and a line feed
// once no process of the old instance is left and a new one listens at the port. With any other answer the instance
// isn't used, and asked for again later.

const (
	restartTimeout = 30 * time.Second
	restartAnswer  = "ok"
	// readyTimeout is how long a guacd that was just started may take to answer, asked every readyEvery.
	readyTimeout = 10 * time.Second
	readyEvery   = 20 * time.Millisecond
	// leaseTimeout is how long a desktop waits for an instance: all may be restarting.
	leaseTimeout = 15 * time.Second
	// setUpFor is how long after the start the service manager's socket may be missing: on a new machine the instances
	// may be installed while this server runs already.
	setUpFor = 5 * time.Minute
)

// Instance is a guacd for one desktop at a time.
type Instance struct {
	Address    string // host:port
	BridgePort int    // where only this one can connect to; 0: any
}

type slotState int

const (
	slotRenewing slotState = iota // being restarted, or it couldn't be so far
	slotFresh
	slotLeased
)

type slot struct {
	Instance
	state slotState
	known bool // renewed or failed once
	works bool

	waiting, reported bool // what the log says about it
	crashed           bool // the same, about a panic
}

// lease is the right to open one desktop.
type lease struct {
	address string
	ports   PortRange
	release func() // once, when nothing of the desktop is left on this side
}

// pool holds the instances.
type pool struct {
	ctx     context.Context
	renewed func(ctx context.Context, i Instance) error
	log     *logger.Logger
	since   time.Time

	retryEvery time.Duration

	mu      sync.Mutex
	slots   []*slot
	changed chan struct{} // closed at each change, and replaced
	asking  bool
	askedAt time.Time
}

func (p *pool) signal() {
	close(p.changed)
	p.changed = make(chan struct{})
}

// renew makes an instance usable again. It goes on trying, also after a panic.
func (p *pool) renew(s *slot) {
	for {
		err := errCrashed
		broken := contain.Do(func() { err = p.renewed(p.ctx, s.Instance) })
		if p.ctx.Err() != nil {
			return
		}
		if again := contain.Do(func() { p.settle(s, err) }); again != nil {
			broken, err = again, errCrashed
		}
		if broken != nil && !s.crashed {
			s.crashed = true
			p.log.Errorf("remote desktops: restarting guacd at %s: %s", s.Address, broken)
		}
		if err == nil {
			return
		}
		select {
		case <-time.After(p.retryEvery):
		case <-p.ctx.Done():
			return
		}
	}
}

// settle notes the result of a restart.
func (p *pool) settle(s *slot, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.report(s, err)
	s.known, s.works = true, err == nil
	p.signal()
	if err == nil {
		s.crashed = false
		s.state = slotFresh // last: from now on it is used
	}
}

// report logs when an instance begins or stops to be useless. p.mu is held.
func (p *pool) report(s *slot, err error) {
	switch {
	case err == nil:
		if s.reported {
			p.log.Infof("remote desktops: guacd at %s can be used again", s.Address)
		}
		s.waiting, s.reported = false, false
	case s.reported:
	case errors.Is(err, fs.ErrNotExist) && time.Since(p.since) < setUpFor:
		if !s.waiting {
			p.log.Infof("remote desktops: guacd at %s isn't there yet: %v", s.Address, err)
		}
		s.waiting = true
	default:
		p.log.Errorf("remote desktops: guacd at %s can't be used: %v", s.Address, err)
		s.reported = true
	}
}

// lease waits for a fresh instance.
func (p *pool) lease(ctx context.Context) (*lease, error) {
	timeout := time.NewTimer(leaseTimeout)
	defer timeout.Stop()
	for {
		p.mu.Lock()
		hope := false
		for _, s := range p.slots {
			if s.state == slotFresh {
				s.state = slotLeased
				p.mu.Unlock()
				return &lease{address: s.Address, ports: PortRange{s.BridgePort, s.BridgePort}, release: sync.OnceFunc(func() {
					p.mu.Lock()
					s.state = slotRenewing
					p.mu.Unlock()
					go p.renew(s)
				})}, nil
			}
			hope = hope || s.works || !s.known
		}
		changed := p.changed
		p.mu.Unlock()
		if !hope {
			return nil, ErrUnavailable
		}
		select {
		case <-changed:
		case <-timeout.C:
			return nil, ErrBusy
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-p.ctx.Done():
			return nil, ErrUnavailable
		}
	}
}

// available says whether any instance works. It waits only as long as none is known to, at the start.
func (p *pool) available(ctx context.Context, now time.Time, ask func(Instance) error) bool {
	timeout := time.NewTimer(guacdDialTimeout)
	defer timeout.Stop()
	for {
		p.mu.Lock()
		works, known := false, true
		for _, s := range p.slots {
			works, known = works || s.works, known && s.known
		}
		if p.askedAt.IsZero() {
			p.askedAt = now
		} else if !p.asking && now.Sub(p.askedAt) >= availableFor {
			p.asking, p.askedAt = true, now
			go p.askFresh(ask)
		}
		changed := p.changed
		p.mu.Unlock()
		if works || known {
			return works
		}
		select {
		case <-changed:
		case <-timeout.C:
			return false
		case <-ctx.Done():
			return false
		case <-p.ctx.Done():
			return false
		}
	}
}

// askFresh finds the instances that have died while they waited.
func (p *pool) askFresh(ask func(Instance) error) {
	p.mu.Lock()
	slots := append([]*slot(nil), p.slots...)
	p.mu.Unlock()
	for _, s := range slots {
		p.mu.Lock()
		waits := s.state == slotFresh
		p.mu.Unlock()
		err := errCrashed
		if !waits {
			continue
		}
		if broken := contain.Do(func() { err = ask(s.Instance) }); broken != nil {
			p.log.Errorf("remote desktops: asking guacd at %s: %s", s.Address, broken)
		}
		if err == nil {
			continue
		}
		p.mu.Lock()
		waits = s.state == slotFresh // not leased meanwhile
		if waits {
			s.state = slotRenewing
		}
		p.mu.Unlock()
		if waits {
			go p.renew(s)
		}
	}
	p.mu.Lock()
	p.asking = false
	p.mu.Unlock()
}

// restart asks for a new guacd in place of the one at i, and waits until it answers.
func (g *Guacd) restart(ctx context.Context, i Instance) error {
	asking, cancel := context.WithTimeout(ctx, restartTimeout)
	defer cancel()
	if err := askRestart(asking, g.c.RestartSocket, i.Address); err != nil {
		return fmt.Errorf("restarting it: %w", err)
	}
	ready, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	for {
		conn, err := g.dial(ready, i.Address)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		select {
		case <-time.After(readyEvery):
		case <-ready.Done():
			return err
		}
	}
}

func askRestart(ctx context.Context, socket, address string) error {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if _, err = io.WriteString(conn, port+"\n"); err != nil {
		return err
	}
	answer, err := bufio.NewReader(io.LimitReader(conn, 200)).ReadString('\n')
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case strings.TrimSpace(answer) == restartAnswer:
		return nil
	case err != nil && !errors.Is(err, io.EOF):
		return err
	}
	return fmt.Errorf("the service manager refused (answer %q)", strings.TrimSpace(answer))
}
