package direct

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	sharedirect "github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/daemon"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/logger"
)

const (
	requestTimeout = 10 * time.Second
	minRestart     = time.Second
	maxRestart     = time.Minute
	// steady is how long the process must have run for the next restart to come soon again.
	steady = 10 * time.Minute
)

// Manager keeps the process running and brings it the settings and the offers. The process starts when something first
// needs it.
type Manager struct {
	device, dataDir string
	log             *logger.Logger
	path            string // the program and its arguments; tests replace them
	args            []string
	env             []string
	ctx             context.Context
	cancel          context.CancelFunc
	done            chan struct{}

	mu      sync.Mutex
	started bool
	set     introduce.Settings
	version int             // of set
	applied int             // the version that state is about
	state   introduce.State // of the running process
	control *daemon.Control // nil while there is none
	changed chan struct{}   // closed and made anew with every change of the above
	pid     int
	fails   int // starts in a row that came to nothing
}

// New makes one; nothing runs yet.
func New(deviceID, dataDir string, log *logger.Logger) (*Manager, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return newManager(deviceID, dataDir, log, exe, []string{Command}, nil)
}

func newManager(deviceID, dataDir string, log *logger.Logger, path string, args, env []string) (*Manager, error) {
	if deviceID == "" {
		return nil, errors.New("this device has no ID")
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{device: deviceID, dataDir: dataDir, log: log, path: path, args: args, env: env, ctx: ctx, cancel: cancel,
		done: make(chan struct{}), changed: make(chan struct{})}, nil
}

// update changes the guarded fields and tells whoever waits.
func (m *Manager) update(f func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f()
	close(m.changed)
	m.changed = make(chan struct{})
}

// wait returns when ok says so. It is called with the lock held.
func (m *Manager) wait(ctx context.Context, ok func() bool) error {
	for {
		m.mu.Lock()
		yes, changed, fails := ok(), m.changed, m.fails
		m.mu.Unlock()
		switch {
		case yes:
			return nil
		case fails > 1:
			return errors.New("direct connections don't start on this device: its log says why")
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		case <-m.ctx.Done():
			return m.ctx.Err()
		}
	}
}

func (m *Manager) start() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.started && m.ctx.Err() == nil {
		m.started = true
		go m.keep()
	}
}

// Apply takes the settings and says what came of them. The process isn't started for settings without anything to do.
func (m *Manager) Apply(ctx context.Context, s introduce.Settings) introduce.State {
	return m.Set(s)(ctx)
}

// Set takes the settings. The returned function waits for what comes of them.
func (m *Manager) Set(s introduce.Settings) func(ctx context.Context) introduce.State {
	var version int
	m.update(func() {
		m.version++
		version = m.version
		m.set = s
	})
	m.mu.Lock()
	idle := !m.started && s.Target == "" && s.UDPPort == 0
	m.mu.Unlock()
	if idle {
		return func(context.Context) introduce.State { return introduce.State{State: introduce.StateOff, Peers: true} }
	}
	m.start()
	return func(ctx context.Context) introduce.State {
		ctx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()
		if err := m.wait(ctx, func() bool { return m.applied >= version }); err != nil {
			return introduce.State{State: introduce.StateError, Detail: err.Error()}
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.state
	}
}

func (m *Manager) keep() {
	defer close(m.done)
	wait := minRestart
	for {
		started := time.Now()
		err := m.run()
		if m.ctx.Err() != nil {
			return
		}
		if time.Since(started) > steady {
			wait = minRestart
		}
		m.log.Errorf("direct connections stopped (%v), starting again in %s", err, wait)
		select {
		case <-time.After(wait):
		case <-m.ctx.Done():
			return
		}
		wait = min(2*wait, maxRestart)
	}
}

func (m *Manager) run() error {
	cmd := exec.Command(m.path, m.args...) // #nosec G204 -- this program itself
	if m.env != nil {
		cmd.Env = append(os.Environ(), m.env...)
	}
	cmd.WaitDelay = 5 * time.Second
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		m.update(func() { m.fails++ })
		return err
	}
	m.update(func() { m.pid = cmd.Process.Pid })
	// the end of its input stops it; if it doesn't, it is killed
	stop := context.AfterFunc(m.ctx, func() {
		_ = stdin.Close()
		time.AfterFunc(5*time.Second, func() { _ = cmd.Process.Kill() })
	})
	defer stop()
	var wg sync.WaitGroup
	last := ""
	wg.Go(func() {
		s := bufio.NewScanner(stderr)
		for s.Scan() {
			last = s.Text()
			m.log.Infof("%s", last)
			if strings.HasPrefix(last, "level=INFO ") {
				last = "" // not why it ended
			}
		}
	})
	terr := m.talk(stdin, stdout)
	_ = stdin.Close()
	_, _ = io.Copy(io.Discard, stdout)
	wg.Wait()
	err = cmd.Wait()
	m.update(func() {
		if m.control == nil {
			m.fails++
		}
		m.control, m.applied, m.pid = nil, 0, 0
	})
	if err == nil {
		err = terr
	}
	if last != "" {
		return fmt.Errorf("%w: %s", err, last)
	}
	return err
}

// talk brings the process its settings, now and with every change, until it is gone.
func (m *Manager) talk(in io.Writer, out io.Reader) error {
	enc := json.NewEncoder(in)
	if err := enc.Encode(daemon.Start{Device: m.device, DataDir: m.dataDir}); err != nil {
		return err
	}
	answers := make(chan json.RawMessage)
	ended := make(chan error, 1)
	quit := make(chan struct{})
	defer close(quit)
	go func() {
		dec := json.NewDecoder(out)
		for {
			var v json.RawMessage
			if err := dec.Decode(&v); err != nil {
				ended <- err
				return
			}
			select {
			case answers <- v:
			case <-quit:
				return
			}
		}
	}()
	ask := func(to any) error {
		select {
		case v := <-answers:
			return json.Unmarshal(v, to)
		case err := <-ended:
			return err
		}
	}
	var c daemon.Control
	if err := ask(&c); err != nil {
		return err
	}
	sent := -1
	for {
		m.mu.Lock()
		set, version, changed := m.set, m.version, m.changed
		m.mu.Unlock()
		if version == sent {
			select {
			case <-changed:
				continue
			case err := <-ended:
				return err
			}
		}
		if err := enc.Encode(set); err != nil {
			return err
		}
		var st introduce.State
		if err := ask(&st); err != nil {
			return err
		}
		sent = version
		m.update(func() { m.control, m.state, m.applied, m.fails = &c, st, version, 0 })
	}
}

// running returns the process's address, and starts it if it doesn't run.
func (m *Manager) running(ctx context.Context) (daemon.Control, error) {
	m.start()
	err := m.wait(ctx, func() bool { return m.control != nil })
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.control == nil {
		if err == nil {
			err = errors.New("direct connections are starting again on this device")
		}
		return daemon.Control{}, err
	}
	return *m.control, nil
}

// State is how it is now; with check the process looks at the program and the STUN servers too.
func (m *Manager) State(ctx context.Context, check bool) introduce.State {
	path := "/state"
	if check {
		path = "/check" // also without anything set: whether UDP gets out matters to links with other devices
	} else {
		m.mu.Lock()
		off := !m.started
		m.mu.Unlock()
		if off {
			return introduce.State{State: introduce.StateOff, Peers: true}
		}
	}
	var s introduce.State
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	if err := m.ask(ctx, path, struct{}{}, &s); err != nil {
		return introduce.State{State: introduce.StateError, Detail: err.Error()}
	}
	return s
}

// Offer brings a browser's offers to the process and returns its answer. A failure to do so is an answer too.
func (m *Manager) Offer(ctx context.Context, payload []byte) introduce.Answer {
	m.mu.Lock()
	off := !m.started
	m.mu.Unlock()
	var req introduce.OfferRequest
	if off && (json.Unmarshal(payload, &req) != nil || !req.Test) { // a test needs no tunnel
		return Failed(sharedirect.CodeNotSetUp, "the device has no direct tunnel for web pages")
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	c, err := m.running(ctx)
	if err != nil {
		return Failed(sharedirect.CodeUnavailable, "direct connections aren't ready on the device")
	}
	res, err := post(ctx, c, "/offer", payload)
	if err != nil {
		return Failed(sharedirect.CodeUnavailable, "direct connections don't answer on the device")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, introduce.MaxRequest+1))
	if err != nil || len(body) > introduce.MaxRequest || !json.Valid(body) {
		return Failed(sharedirect.CodeUnavailable, "the device's answer can't be used")
	}
	return introduce.Answer{Status: res.StatusCode, Body: body}
}

// Failed is an answer without a connection.
func Failed(code, message string) introduce.Answer {
	b, _ := json.Marshal(sharedirect.Error{Code: code, Message: message})
	return introduce.Answer{Status: http.StatusBadGateway, Body: b}
}

// Close stops the process, and with it every direct connection.
func (m *Manager) Close() {
	m.cancel()
	m.mu.Lock()
	started := m.started
	m.mu.Unlock()
	if started {
		<-m.done
	}
}
