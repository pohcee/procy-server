// Package remotedesktop connects to the desktops of devices with guacd, the server part of Apache Guacamole, which
// speaks RDP and turns the screen into drawing instructions for a browser.
//
// guacd parses what remote machines send, in C, so it is treated as something that may be taken over: it runs apart,
// with access to nothing but the bridges of this package, and gets a password only for a machine whose certificate has
// been checked. Its desktops aren't apart from each other, though: whoever breaks into the process of one has all that
// this guacd serves, also those that come later. Only a guacd for each desktop helps against that (instances.go).
package remotedesktop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/contain"
	"github.com/pohcee/procy-server/share/logger"
)

const (
	guacdDialTimeout = 5 * time.Second
	guacdSaysNothing = 10 * time.Second // during the handshake
	guacdWrite       = 30 * time.Second
	// guacd drops a client that is silent for 15 seconds. The browser can't be relied on: it slows down the timers of a
	// tab in the background.
	keepGuacdEvery = 5 * time.Second

	// How long a working guacd is trusted to go on working, and how often a broken one is asked again.
	availableFor   = 5 * time.Minute
	unavailableFor = 15 * time.Second

	protocolVersion = "VERSION_1_5_0"
	clientName      = "Procy"
	rdpPort         = "port"
)

// neededParameters are those of guacd 1.6 without which a machine's identity couldn't be checked, or the bridge
// couldn't tell guacd from somebody else. An older guacd is refused.
var neededParameters = []string{"cert-fingerprints", "load-balance-info", "security", "password"}

// ErrUnavailable: guacd doesn't answer, or is too old.
var ErrUnavailable = errors.New("guacd is not available")

// errCrashed stands for a panic, which is logged where it happens.
var errCrashed = errors.New("the server has failed")

// ErrBusy: all ports for bridges are in use.
var ErrBusy = errNoFreePort

// StatusError is how guacd says that a connection failed or ended ("error" instruction).
type StatusError struct {
	Code    int
	Message string // of guacd; holds nothing the remote machine sent
}

func (e *StatusError) Error() string { return fmt.Sprintf("guacd: %s (%d)", e.Message, e.Code) }

// Status codes of the Guacamole protocol.
const (
	StatusUpstreamTimeout     = 0x202
	StatusUpstreamError       = 0x203
	StatusUpstreamNotFound    = 0x207
	StatusUpstreamUnavailable = 0x208
	StatusSessionConflict     = 0x209 // somebody else signed in to the same desktop
	StatusSessionTimeout      = 0x20a
	StatusSessionClosed       = 0x20b
	StatusUnauthorized        = 0x301
	StatusForbidden           = 0x303
)

// Config says where guacd is, and where it can reach this process.
type Config struct {
	// Address (host:port) and BridgePorts are for one guacd that serves all desktops.
	Address     string
	BridgePorts PortRange
	// Instances, if any, are used in place of Address: one for each desktop, restarted in between through the Unix
	// socket RestartSocket.
	Instances     []Instance
	RestartSocket string

	retryEvery time.Duration // for an instance that can't be restarted; 0: unavailableFor

	BridgeHost string // an IP address of this machine
	Log        *logger.Logger
}

// Guacd opens desktops.
type Guacd struct {
	c    Config
	pool *pool // nil with one guacd for all
	stop context.CancelFunc

	mu        sync.Mutex
	asking    chan struct{} // closed when the question under way is answered, nil if there is none
	askedAt   time.Time
	available bool
	now       func() time.Time
}

// New returns a Guacd. Its instances, if any, are restarted right away: a server before this one may have used them.
func New(c Config) *Guacd {
	if c.Log == nil {
		c.Log = logger.NewLogger("", logger.LogOutput{}, logger.LogLevelError) // writes nowhere
	}
	ctx, stop := context.WithCancel(context.Background())
	g := &Guacd{c: c, now: time.Now, stop: stop}
	if len(c.Instances) > 0 {
		g.pool = &pool{ctx: ctx, renewed: g.restart, log: c.Log, since: time.Now(), retryEvery: cmp.Or(c.retryEvery, unavailableFor), changed: make(chan struct{})}
		for _, i := range c.Instances {
			g.pool.slots = append(g.pool.slots, &slot{Instance: i})
		}
		for _, s := range g.pool.slots {
			go g.pool.renew(s)
		}
	}
	return g
}

// Close stops taking care of the instances. No desktop can be opened with them then.
func (g *Guacd) Close() { g.stop() }

// lease returns the guacd for one desktop.
func (g *Guacd) lease(ctx context.Context) (*lease, error) {
	if g.pool != nil {
		return g.pool.lease(ctx)
	}
	return &lease{address: g.c.Address, ports: g.c.BridgePorts, release: func() {}}, nil
}

// Available says whether desktops can be opened, without waiting: the answer is at most a few minutes old, and asking
// for it makes a new one if needed. Only the first calls wait, for at most a few seconds.
func (g *Guacd) Available(ctx context.Context) bool {
	if g.pool != nil {
		return g.pool.available(ctx, g.now(), func(i Instance) error {
			conn, err := g.dial(g.pool.ctx, i.Address)
			if err == nil {
				_ = conn.Close()
			}
			return err
		})
	}
	g.mu.Lock()
	age, known := g.now().Sub(g.askedAt), !g.askedAt.IsZero()
	fresh := known && (age < unavailableFor || g.available && age < availableFor)
	if !fresh && g.asking == nil {
		g.asking = make(chan struct{})
		go g.ask() //nolint:gosec // G118: for everybody who asks, so not with the context of one
	}
	answer, last := g.asking, g.available
	g.mu.Unlock()
	if known {
		return last
	}

	select {
	case <-answer:
	case <-ctx.Done():
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.available
}

func (g *Guacd) ask() {
	ctx, cancel := context.WithTimeout(context.Background(), guacdDialTimeout)
	defer cancel()
	err := errCrashed
	if p := contain.Do(func() {
		var conn *guacConn
		if conn, err = g.dial(ctx, g.c.Address); err == nil {
			_ = conn.Close()
		}
	}); p != nil {
		g.c.Log.Errorf("asking guacd: %s", p)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if changed := g.askedAt.IsZero() || g.available != (err == nil); changed && err != nil {
		g.c.Log.Errorf("no remote desktops in the browser: %v", err)
	} else if changed {
		g.c.Log.Infof("remote desktops in the browser: guacd answers at %s", g.c.Address)
	}
	close(g.asking)
	g.asking, g.askedAt, g.available = nil, g.now(), err == nil
}

// failed makes Available ask again soon.
func (g *Guacd) failed() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.askedAt, g.available = g.now(), false
}

// guacConn is a connection to guacd before or after its handshake.
type guacConn struct {
	net.Conn
	in   *instructionReader
	args []string // the names of the parameters guacd wants, the protocol version first
}

func (c *guacConn) send(elements ...string) error {
	_ = c.SetWriteDeadline(time.Now().Add(guacdWrite))
	_, err := c.Write(appendInstruction(nil, elements...))
	return err
}

// dial connects and asks for RDP.
func (g *Guacd) dial(ctx context.Context, address string) (*guacConn, error) {
	d := net.Dialer{Timeout: guacdDialTimeout}
	tcp, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	c := &guacConn{Conn: tcp, in: newInstructionReader(tcp)}
	stop := context.AfterFunc(ctx, func() { _ = tcp.Close() })
	defer stop()
	if err := c.hello(); err != nil {
		_ = tcp.Close()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return c, nil
}

func (c *guacConn) hello() error {
	if err := c.send("select", "rdp"); err != nil {
		return err
	}
	_ = c.SetReadDeadline(time.Now().Add(guacdSaysNothing))
	raw, opcode, err := c.in.next()
	if err != nil {
		return err
	}
	if opcode != "args" {
		return fmt.Errorf("unexpected answer %q", opcode)
	}
	elements, _, err := splitInstruction(raw)
	if err != nil {
		return err
	}
	c.args = elements[1:]
	for _, name := range neededParameters {
		if !slices.Contains(c.args, name) {
			return fmt.Errorf("it is too old: version 1.6 or later is needed (no parameter %q)", name)
		}
	}
	return nil
}

// Qualities of the picture, from the least data to the best looking.
const (
	QualityLow      = "low"
	QualityBalanced = "balanced"
	QualityBest     = "best"
)

// Options are the choices of the person in front of the browser.
type Options struct {
	Width, Height int    // pixels
	Keyboard      string // one of Keyboards; "" is the US one
	Timezone      string // such as Europe/Berlin
	Quality       string // "" is QualityBalanced
	Sound         bool
	// NoClipboard: nothing is copied or pasted, either way. guacd is told so, and what passes anyway is dropped.
	NoClipboard bool

	// Crashed is called, possibly more than once, if something for the desktop has panicked. It ends then. nil: that is
	// only logged.
	Crashed func(*contain.Panic)
}

// Login is how to sign in.
type Login struct {
	Username, Domain, Password string
	// Fingerprint is the one of Identity. The password is sent to no other machine.
	Fingerprint string
	// NLA: sign in before the server shows anything; the password isn't sent as such then. Without it, TLS.
	NLA     bool
	Console bool
}

// Keyboards are the layouts that guacd can type with.
var Keyboards = []string{
	"cs-cz-qwertz", "da-dk-qwerty", "de-ch-qwertz", "de-de-qwertz", "en-gb-qwerty", "en-us-qwerty", "es-es-qwerty",
	"es-latam-qwerty", "failsafe", "fr-be-azerty", "fr-ca-qwerty", "fr-ch-qwertz", "fr-fr-azerty", "hu-hu-qwertz",
	"it-it-qwerty", "ja-jp-qwerty", "no-no-qwerty", "pl-pl-qwerty", "pt-br-qwerty", "pt-pt-qwerty", "ro-ro-qwerty",
	"sv-se-qwerty", "tr-tr-qwerty",
}

const (
	defaultKeyboard = "en-us-qwerty"
	dpi             = "96"
)

func yes(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// parameters are the values of guacd's parameters. Those that are missing here get "", which is their default: no
// drive, no printer, no microphone, no recording, no gateway.
func parameters(l Login, o Options, host string, port int, secret string) map[string]string {
	security := "tls"
	if l.NLA {
		security = "nla"
	}
	keyboard := o.Keyboard
	if !slices.Contains(Keyboards, keyboard) {
		keyboard = defaultKeyboard
	}
	low, best := o.Quality == QualityLow, o.Quality == QualityBest
	depth := "32"
	if low {
		depth = "16"
	}
	return map[string]string{
		"hostname": host,
		rdpPort:    strconv.Itoa(port),
		"timeout":  "20",
		"username": l.Username, "password": l.Password, "domain": l.Domain,
		"security":          security,
		"ignore-cert":       "false",
		"cert-tofu":         "false",
		"cert-fingerprints": l.Fingerprint,
		"disable-auth":      "false",
		"load-balance-info": secret,
		"console":           yes(l.Console),
		"client-name":       clientName,
		"server-layout":     keyboard,
		"timezone":          o.Timezone,
		"width":             strconv.Itoa(o.Width), "height": strconv.Itoa(o.Height), "dpi": dpi,
		"resize-method":              "display-update",
		"disable-audio":              yes(!o.Sound),
		"color-depth":                depth,
		"enable-font-smoothing":      yes(!low),
		"enable-theming":             yes(!low),
		"enable-wallpaper":           yes(best),
		"enable-full-window-drag":    yes(best),
		"enable-desktop-composition": yes(best),
		"enable-menu-animations":     yes(best),
		"enable-drive":               "false",
		"enable-printing":            "false",
		"enable-sftp":                "false",
		"enable-audio-input":         "false",
		"disable-download":           "true",
		"disable-upload":             "true",
		"disable-copy":               yes(o.NoClipboard),
		"disable-paste":              yes(o.NoClipboard),
		"wol-send-packet":            "false",
	}
}

// start ends the handshake. guacd connects to the desktop then.
func (c *guacConn) start(l Login, o Options, host string, port int, secret string) error {
	values := parameters(l, o, host, port, secret)
	connect := []string{"connect"}
	for _, name := range c.args {
		if strings.HasPrefix(name, "VERSION_") {
			connect = append(connect, protocolVersion)
			continue
		}
		connect = append(connect, values[name])
	}
	audio := []string{"audio"}
	if o.Sound {
		audio = append(audio, "audio/L16")
	}
	for _, instruction := range [][]string{
		{"size", strconv.Itoa(o.Width), strconv.Itoa(o.Height), dpi},
		audio,
		{"video"},
		{"image", "image/png", "image/jpeg", "image/webp"},
		{"timezone", o.Timezone},
		connect,
	} {
		if err := c.send(instruction...); err != nil {
			return err
		}
	}
	_ = c.SetReadDeadline(time.Now().Add(guacdSaysNothing))
	raw, opcode, err := c.in.next()
	_ = c.SetReadDeadline(time.Time{})
	switch {
	case err != nil:
		return err
	case opcode == "error":
		return statusOf(raw)
	case opcode != "ready":
		return fmt.Errorf("unexpected answer %q", opcode)
	}
	// Once connected, guacd waits for the network for up to a second, although FreeRDP has often read the first picture
	// already (guac_rdp_handle_connection in guacd 1.6). It doesn't wait if somebody has done something. This is
	// nothing: a mouse button that doesn't exist goes down and up again, of which guacd tells the desktop nothing.
	for _, buttons := range []string{"128", "0"} {
		if err = c.send("mouse", "0", "0", buttons); err != nil {
			return err
		}
	}
	return nil
}

func statusOf(raw []byte) *StatusError {
	e := &StatusError{Code: StatusUpstreamError, Message: "unknown"}
	if elements, _, err := splitInstruction(raw); err == nil && len(elements) >= 3 {
		e.Message = elements[1]
		if code, err := strconv.Atoi(elements[2]); err == nil {
			e.Code = code
		}
	}
	return e
}

// DialFunc connects to the desktop through the device.
type DialFunc func(ctx context.Context) (io.ReadWriteCloser, error)
