// Package direct runs the device side of direct connections ([direct], share/direct) in a process of its own: rport starts
// itself again as "rport direct". A crash there, or one that is caused from outside, doesn't touch the connection to the
// server.
package direct

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/pohcee/procy-server/share/clientconfig"
	sharedirect "github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/daemon"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/logger"
)

// Command is the first argument with which rport is the process for direct connections.
const Command = "direct"

const (
	offerTimeout = 10 * time.Second
	minRestart   = time.Second
	maxRestart   = time.Minute
	// steady is how long the process must have run for the next restart to come soon again.
	steady = 10 * time.Minute
)

// Child is "rport direct". It reads its daemon.Config from the first line of its input, writes a sharedirect.Program as
// a line when it is ready, and ends when its input does: rport is gone then, however it ended.
func Child() int {
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadBytes('\n')
	var cfg daemon.Config
	if err == nil {
		err = json.Unmarshal(line, &cfg)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "this is started by rport for direct connections, and isn't for the command line")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		_, _ = io.Copy(io.Discard, in)
		cancel()
	}()
	// rport's log has the time
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}))
	err = daemon.Run(ctx, cfg, log, func(p sharedirect.Program) {
		_ = json.NewEncoder(os.Stdout).Encode(p) // #nosec G117 -- a pipe to rport, which needs the secret
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// Manager keeps the process running and brings it the offers.
type Manager struct {
	cfg    daemon.Config
	log    *logger.Logger
	path   string // the program and its arguments; tests replace them
	args   []string
	env    []string
	http   http.Client
	cancel context.CancelFunc
	done   chan struct{}

	mu      sync.Mutex
	program *sharedirect.Program // nil while it isn't ready
	pid     int
}

// Start starts the process and keeps it running until Close.
func Start(cfg clientconfig.DirectConfig, deviceID, dataDir string, log *logger.Logger) (*Manager, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return start(cfg, deviceID, dataDir, log, exe, []string{Command}, nil)
}

func start(cfg clientconfig.DirectConfig, deviceID, dataDir string, log *logger.Logger, path string, args, env []string) (*Manager, error) {
	keys, err := cfg.KeyMap()
	if err != nil {
		return nil, err
	}
	if deviceID == "" {
		return nil, errors.New("this device has no ID")
	}
	d := daemon.Config{
		Listen: cfg.Listen, Target: cfg.Target, Dir: cfg.Dir, ProgramGroup: cfg.ProgramGroup, Device: deviceID, Keys: keys,
		UDPPort: cfg.UDPPort, OutsidePort: cfg.OutsidePort, OutsideAddresses: cfg.OutsideAddresses,
		MaxBrowsers: cfg.MaxBrowsers, IdleSeconds: int(cfg.Idle.Seconds()),
	}
	if d.Dir == "" {
		d.Dir = filepath.Join(dataDir, "direct")
	}
	for _, s := range cfg.STUN {
		d.STUN = append(d.STUN, "stun:"+s)
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{cfg: d, log: log, path: path, args: args, env: env, cancel: cancel, done: make(chan struct{})}
	// never through a proxy: it is on this device
	m.http.Transport = &http.Transport{DialContext: (&net.Dialer{Timeout: offerTimeout}).DialContext}
	go m.keep(ctx)
	return m, nil
}

func (m *Manager) keep(ctx context.Context) {
	defer close(m.done)
	wait := minRestart
	for {
		started := time.Now()
		err := m.run(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > steady {
			wait = minRestart
		}
		m.log.Errorf("direct connections stopped (%v), starting again in %s", err, wait)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
		wait = min(2*wait, maxRestart)
	}
}

func (m *Manager) run(ctx context.Context) error {
	cfg, err := json.Marshal(m.cfg)
	if err != nil {
		return err
	}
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
		return err
	}
	m.mu.Lock()
	m.pid = cmd.Process.Pid
	m.mu.Unlock()
	// the end of its input stops it; if it doesn't, it is killed
	stop := context.AfterFunc(ctx, func() {
		_ = stdin.Close()
		time.AfterFunc(5*time.Second, func() { _ = cmd.Process.Kill() })
	})
	defer stop()
	_, werr := stdin.Write(append(cfg, '\n'))
	var wg sync.WaitGroup
	wg.Go(func() {
		s := bufio.NewScanner(stdout)
		for s.Scan() {
			var p sharedirect.Program
			if json.Unmarshal(s.Bytes(), &p) == nil && p.API != "" {
				m.set(&p)
			}
		}
	})
	last := ""
	wg.Go(func() {
		s := bufio.NewScanner(stderr)
		for s.Scan() {
			last = s.Text()
			m.log.Infof("%s", last)
		}
	})
	wg.Wait()
	err = cmd.Wait()
	m.set(nil)
	_ = stdin.Close()
	if werr != nil {
		return werr
	}
	if last != "" {
		return fmt.Errorf("%w: %s", err, last)
	}
	return err
}

func (m *Manager) set(p *sharedirect.Program) {
	m.mu.Lock()
	m.program = p
	m.mu.Unlock()
}

// Offer brings a browser's offers to the process and returns its answer. A failure to do so is an answer too.
func (m *Manager) Offer(ctx context.Context, payload []byte) introduce.Answer {
	m.mu.Lock()
	p := m.program
	m.mu.Unlock()
	if p == nil {
		return failed("direct connections aren't ready on the device")
	}
	ctx, cancel := context.WithTimeout(ctx, offerTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.API+"/v1/offer", bytes.NewReader(payload)) // #nosec G704 -- the loopback address of [direct] listen
	if err != nil {
		return failed("the request can't be made")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.Secret)
	res, err := m.http.Do(req) // #nosec G704 -- as above
	if err != nil {
		return failed("direct connections don't answer on the device")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, introduce.MaxRequest+1))
	if err != nil || len(body) > introduce.MaxRequest || !json.Valid(body) {
		return failed("the device's answer can't be used")
	}
	return introduce.Answer{Status: res.StatusCode, Body: body}
}

func failed(message string) introduce.Answer {
	b, _ := json.Marshal(sharedirect.Error{Code: sharedirect.CodeUnavailable, Message: message})
	return introduce.Answer{Status: http.StatusBadGateway, Body: b}
}

// Close stops the process, and with it every direct connection.
func (m *Manager) Close() {
	m.cancel()
	<-m.done
}
