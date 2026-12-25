package storage

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/storage"
)

// Helper timings.
const (
	// CapabilitiesTimeout is how long `procy storage capabilities` may take.
	CapabilitiesTimeout = 10 * time.Second
	// RemoveDeadline is how long a removed drive's helper may upload what waits before it unmounts.
	RemoveDeadline = 600 * time.Second
	// ShutdownDeadline is how long a helper has when the client stops before it is killed: its cache keeps what isn't
	// uploaded, and the next start uploads it.
	ShutdownDeadline = 3 * time.Second
	// shutdownStop is the deadline_s the helper is told then: less than ShutdownDeadline, so that it unmounts and
	// exits before it is killed.
	shutdownStop     = time.Second
	minHelperBackoff = time.Second
	maxHelperBackoff = 5 * time.Minute
	// helperHealthy: a helper that ran this long starts again after minHelperBackoff.
	helperHealthy = 5 * time.Minute
)

// helperInfo is what is known of the procy program.
type helperInfo struct {
	Path    string
	Caps    storage.HelperCapabilities
	Err     error
	Checked time.Time
}

// usable reports whether the helper can run drives.
func (h helperInfo) usable() bool {
	return h.Err == nil && h.Path != "" && h.Caps.Version >= storage.HelperVersion && slices.Contains(h.Caps.Features, "drive")
}

// why is the reason drives are unsupported.
func (h helperInfo) why() string {
	switch {
	case h.Err != nil:
		return h.Err.Error()
	case h.Caps.Version < storage.HelperVersion:
		return fmt.Sprintf("the procy program %s (%s) is too old for cloud drives: update the Procy client", h.Path, h.Caps.Procy)
	default:
		return fmt.Sprintf("the procy program %s can't make cloud drives on this computer", h.Path)
	}
}

// helperCandidates are where procy is looked for: beside the rport executable, then [storage] procy_path.
func helperCandidates(procyPath string) []string {
	name := "procy"
	if runtime.GOOS == "windows" {
		name = "procy.exe"
	}
	var out []string
	if exe, err := os.Executable(); err == nil {
		if res, err := filepath.EvalSymlinks(exe); err == nil {
			exe = res
		}
		out = append(out, filepath.Join(filepath.Dir(exe), name))
	}
	if procyPath != "" {
		out = append(out, procyPath)
	}
	return out
}

// findHelper runs `procy storage capabilities` of the first candidate that exists.
func findHelper(ctx context.Context, candidates []string) helperInfo {
	for _, p := range candidates {
		if fi, err := os.Stat(p); err != nil || fi.IsDir() {
			continue
		}
		caps, err := probeHelper(ctx, p)
		return helperInfo{Path: p, Caps: caps, Err: err}
	}
	return helperInfo{Err: errors.New("the procy program isn't next to rport (or at [storage] procy_path): install the " +
		"Procy client's package, which has it")}
}

func probeHelper(ctx context.Context, path string) (storage.HelperCapabilities, error) {
	var caps storage.HelperCapabilities
	ctx, cancel := context.WithTimeout(ctx, CapabilitiesTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "storage", "capabilities") // #nosec G204 -- the client's own procy program
	hideWindow(cmd)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return caps, fmt.Errorf("%s storage capabilities didn't answer within %s", path, CapabilitiesTimeout)
		}
		return caps, fmt.Errorf("the procy program %s can't run cloud drives (too old?): %v %s", path, err,
			bytes.TrimSpace(stderr.Bytes()))
	}
	if err := json.Unmarshal(out.Bytes(), &caps); err != nil {
		return caps, fmt.Errorf("the procy program %s gave no capabilities (too old?): %v", path, err)
	}
	return caps, nil
}

// helperProc is a running `procy storage drive`. Messages to it go through a writer goroutine, so that a procy that
// stops reading never blocks the client (its stop or its shutdown).
type helperProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	out    chan []byte
	tree   *procTree
	status chan storage.DriveStatus
	exited chan struct{}
	err    error // after exited
}

func startHelper(path string, proxy *url.URL, log *logger.Logger) (*helperProc, error) {
	cmd := exec.Command(path, "storage", "drive") // #nosec G204 -- the client's own procy program
	cmd.Env = helperEnv(os.Environ(), proxy)
	hideWindow(cmd)
	newGroup(cmd)
	// A child of procy that keeps its output open doesn't hide procy's exit.
	cmd.WaitDelay = 5 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &helperProc{cmd: cmd, stdin: stdin, out: make(chan []byte, 32), status: make(chan storage.DriveStatus, 16),
		exited: make(chan struct{})}
	p.tree = adoptTree(cmd)
	if p.tree.failed != nil {
		log.Errorf("procy's child processes can't be tied to it (%v): only procy itself is stopped with the drive", p.tree.failed)
	}
	go func() {
		for {
			select {
			case b := <-p.out:
				if _, err := stdin.Write(b); err != nil {
					return
				}
			case <-p.exited:
				return
			}
		}
	}()
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			log.Infof("%s", sc.Text())
		}
	}()
	go func() {
		defer readers.Done()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			var m storage.HelperMessage
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
				log.Errorf("procy said something that isn't a message: %.200q", sc.Text())
				continue
			}
			if m.Type == storage.HelperStatus && m.Status != nil {
				select {
				case p.status <- *m.Status:
				default: // the runner is behind: a newer status comes within 10 s
				}
			}
		}
	}()
	go func() {
		p.err = cmd.Wait()
		readers.Wait()
		p.tree.close()
		close(p.exited)
	}()
	return p, nil
}

// errNotReading: procy hasn't read the messages before.
var errNotReading = errors.New("procy doesn't read its input")

// send queues one message line; it never blocks.
func (p *helperProc) send(m storage.HelperMessage) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	select {
	case p.out <- append(b, '\n'):
		return nil
	case <-p.exited:
		return errors.New("procy has stopped")
	default:
		return errNotReading
	}
}

// end asks the helper to stop within deadline, waits that and grace more, then kills its process tree. When ctx ends
// meanwhile (the client stops), the wait is cut to ShutdownDeadline. It reports whether the helper exited by itself
// with status 0.
func (p *helperProc) end(ctx context.Context, deadline, grace time.Duration) bool {
	_ = p.send(storage.HelperMessage{Type: storage.HelperStop, DeadlineS: max(int(deadline/time.Second), 1)})
	timer := time.NewTimer(deadline + grace)
	defer timer.Stop()
	select {
	case <-p.exited:
		return p.err == nil
	case <-timer.C:
	case <-ctx.Done():
		if deadline > shutdownStop {
			// the client stops: tell the helper to hurry, so that it unmounts before it is killed
			_ = p.send(storage.HelperMessage{Type: storage.HelperStop, DeadlineS: int(shutdownStop / time.Second)})
		}
		select {
		case <-p.exited:
			return p.err == nil
		case <-time.After(ShutdownDeadline):
		}
	}
	p.kill()
	<-p.exited
	return false
}

func (p *helperProc) kill() {
	_ = p.stdin.Close() // ends a write that waits
	p.tree.kill()
	_ = p.cmd.Process.Kill()
}

// driveRunner keeps one cloud drive's helper running.
type driveRunner struct {
	m   *Manager
	id  string
	log *logger.Logger

	mu       sync.Mutex
	drive    storage.Drive
	loc      storage.Location
	st       storage.DriveStatus
	sentCfg  *storage.HelperMessage
	sentTok  string
	update   chan struct{}
	stopReq  chan time.Duration
	done     chan struct{}
	stopOnce sync.Once
	// keepCache: stopped by suspend, not removed; the cache stays even when everything was uploaded
	keepCache bool
}

func newDriveRunner(m *Manager, d storage.Drive, loc storage.Location) *driveRunner {
	return &driveRunner{
		m: m, id: d.ID, log: m.log.Fork("drive " + d.ID), drive: d, loc: loc,
		st:     storage.DriveStatus{ID: d.ID, State: storage.DriveMounting},
		update: make(chan struct{}, 1), stopReq: make(chan time.Duration, 1), done: make(chan struct{}),
	}
}

func (r *driveRunner) set(d storage.Drive, loc storage.Location) {
	r.mu.Lock()
	r.drive, r.loc = d, loc
	r.mu.Unlock()
	r.poke()
}

func (r *driveRunner) poke() {
	select {
	case r.update <- struct{}{}:
	default:
	}
}

// remove stops the drive: the helper uploads what waits for up to deadline.
func (r *driveRunner) remove(deadline time.Duration) {
	r.stopOnce.Do(func() { r.stopReq <- deadline })
}

// suspend stops the drive like remove, but its cache stays.
func (r *driveRunner) suspend(deadline time.Duration) {
	r.mu.Lock()
	r.keepCache = true
	r.mu.Unlock()
	r.remove(deadline)
}

func (r *driveRunner) setStatus(s storage.DriveStatus) {
	s.ID = r.id
	r.mu.Lock()
	changed := s.State != r.st.State || s.Message != r.st.Message
	r.st = s
	r.mu.Unlock()
	if changed {
		r.m.changed()
	}
}

func (r *driveRunner) notMounted(msg string) {
	r.mu.Lock()
	s := r.st
	r.mu.Unlock()
	s.State, s.Message = storage.DriveNotMounted, msg
	r.setStatus(s)
}

func (r *driveRunner) status() storage.DriveStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st
}

// active reports whether the drive has work: mounting, stopping, or files to upload.
func (r *driveRunner) active() bool {
	s := r.status()
	return s.State == storage.DriveMounting || s.State == storage.DriveStopping || s.UnsavedN > 0
}

func (r *driveRunner) cacheDir() string {
	return filepath.Join(r.m.dir, "drives", r.id)
}

// run is the drive's goroutine. ctx ends when the client stops. prev, if not nil, is the runner of a drive of the
// same ID that is being removed: this one starts when it is done.
func (r *driveRunner) run(ctx context.Context, prev *driveRunner) {
	defer close(r.done)
	if prev != nil {
		select {
		case <-prev.done:
		case <-ctx.Done():
			return
		}
	}
	backoff := minHelperBackoff
	var removing time.Duration // > 0: the drive was removed while procy wasn't running
	for {
		h := r.m.helper()
		if !h.usable() {
			r.notMounted(h.why())
			if removing > 0 {
				r.removed(false)
				return
			}
			end, rm := r.idle(ctx, time.Minute)
			if end {
				return
			}
			removing = max(removing, rm)
			r.m.recheckHelper(ctx)
			continue
		}
		var p *helperProc
		r.mu.Lock()
		mount := r.drive.Mount
		r.mu.Unlock()
		// checked again before every start: a part of the folder may have become a link since it was accepted
		err := r.m.rules.folder(mount, true)
		if err == nil {
			err = os.MkdirAll(r.cacheDir(), 0o700)
		}
		if err == nil {
			p, err = startHelper(h.Path, r.m.proxy, r.log)
		}
		if err != nil {
			r.notMounted(fmt.Sprintf("can't start the drive: %v", err))
			if removing > 0 {
				r.removed(false)
				return
			}
			end, rm := r.idle(ctx, backoff)
			if end {
				return
			}
			removing = max(removing, rm)
			backoff = min(backoff*2, maxHelperBackoff)
			continue
		}
		started := r.m.clock.Now()
		r.mu.Lock()
		r.sentCfg, r.sentTok = nil, ""
		r.mu.Unlock()
		r.setStatus(storage.DriveStatus{State: storage.DriveMounting})
		r.sendUpdates(p)
		if removing > 0 {
			r.finish(ctx, p, removing)
			return
		}
		if ended := r.supervise(ctx, p); ended {
			return
		}
		if r.m.clock.Now().Sub(started) >= helperHealthy {
			backoff = minHelperBackoff
		}
		r.log.Errorf("procy stopped (%v); starting it again in %s", p.err, backoff)
		r.notMounted(fmt.Sprintf("procy stopped (%v); starting it again", p.err))
		end, rm := r.idle(ctx, backoff)
		if end {
			return
		}
		removing = max(removing, rm)
		backoff = min(backoff*2, maxHelperBackoff)
	}
}

// idle waits d. It reports end when the client stops, and the deadline when the drive was removed meanwhile (then
// procy starts at once, to upload what waits).
func (r *driveRunner) idle(ctx context.Context, d time.Duration) (end bool, remove time.Duration) {
	select {
	case <-ctx.Done():
		return true, 0
	case rm := <-r.stopReq:
		return false, rm
	case <-r.m.clock.After(d):
		return false, 0
	}
}

// supervise runs until the helper exits (false) or the drive ends (true).
func (r *driveRunner) supervise(ctx context.Context, p *helperProc) bool {
	for {
		select {
		case s := <-p.status:
			r.setStatus(s)
		case <-r.update:
			r.sendUpdates(p)
		case d := <-r.stopReq:
			r.finish(ctx, p, d)
			return true
		case <-ctx.Done():
			p.end(ctx, shutdownStop, 2*time.Second)
			return true
		case <-p.exited:
			return false
		}
	}
}

// finish stops a removed drive's helper: it uploads what waits for up to d.
func (r *driveRunner) finish(ctx context.Context, p *helperProc, d time.Duration) {
	st := r.status()
	r.setStatus(storage.DriveStatus{State: storage.DriveStopping, UnsavedN: st.UnsavedN, UnsavedB: st.UnsavedB,
		CacheBytes: st.CacheBytes})
	r.removed(p.end(ctx, d, 30*time.Second))
}

// removed forgets a removed drive's cache when its helper uploaded everything and stopped by itself; otherwise the
// cache stays, so that nothing written to the drive is lost.
func (r *driveRunner) removed(clean bool) {
	r.mu.Lock()
	keep := r.keepCache
	r.mu.Unlock()
	if keep {
		if !clean {
			r.log.Errorf("The cloud drive stopped before it uploaded everything; its cache %s stays", r.cacheDir())
		}
		return
	}
	if clean {
		if err := os.RemoveAll(r.cacheDir()); err != nil {
			r.log.Errorf("Can't remove the cache %s: %v", r.cacheDir(), err)
		}
		return
	}
	r.log.Errorf("The removed cloud drive didn't upload everything before it stopped; its cache %s stays", r.cacheDir())
}

// sendUpdates sends the config and the token when they changed.
func (r *driveRunner) sendUpdates(p *helperProc) {
	r.mu.Lock()
	d, loc := r.drive, r.loc
	cfg := storage.HelperMessage{Type: storage.HelperConfig, Drive: &d, Location: &loc, CacheDir: r.cacheDir()}
	if loc.Access == storage.AccessDevice {
		cfg.GoogleCredentials = r.m.cfg.GoogleCredentials
	}
	sendCfg := r.sentCfg == nil || !sameConfig(*r.sentCfg, cfg)
	if sendCfg {
		r.sentCfg = &cfg
		// procy forgets its token when the location changes: always follow new settings with the token.
		r.sentTok = ""
	}
	r.mu.Unlock()
	if sendCfg {
		if err := p.send(cfg); err != nil {
			r.log.Errorf("Can't send the drive's settings to procy: %v", err)
			r.mu.Lock()
			r.sentCfg = nil // again at the next update
			r.mu.Unlock()
		}
	}
	if loc.Access != storage.AccessKey {
		return
	}
	key := storage.TokenKey(loc.ID, !d.ReadOnly)
	t, ok := r.m.secrets.token(key)
	if !ok {
		r.m.needSecrets(ReasonStart)
		return
	}
	r.mu.Lock()
	send := t.AccessToken != r.sentTok
	r.sentTok = t.AccessToken
	r.mu.Unlock()
	if send {
		if err := p.send(storage.HelperMessage{Type: storage.HelperToken, Token: &t}); err != nil {
			r.log.Errorf("Can't send a token to procy: %v", err)
			r.mu.Lock()
			r.sentTok = ""
			r.mu.Unlock()
		}
	}
}

func sameConfig(a, b storage.HelperMessage) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return bytes.Equal(ja, jb)
}

// helperEnv is the environment of a procy helper: the client's, with [client] proxy as HTTPS_PROXY (and HTTP_PROXY)
// when set, so that cloud drives reach Google the way copies do.
func helperEnv(env []string, proxy *url.URL) []string {
	if proxy == nil {
		return env
	}
	out := make([]string, 0, len(env)+2)
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "HTTPS_PROXY", "HTTP_PROXY":
			continue
		}
		out = append(out, kv)
	}
	return append(out, "HTTPS_PROXY="+proxy.String(), "HTTP_PROXY="+proxy.String())
}
