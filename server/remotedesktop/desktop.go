package remotedesktop

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pohcee/procy-server/server/contain"
)

// How long guacd may take from the start to the bridge, and the desktop from there to the first picture.
const (
	bridgeTimeout = 15 * time.Second
	signInTimeout = 60 * time.Second
)

// guacdGrace is how long guacd may take to say why the connection to the machine has ended. It doesn't always notice:
// with an idle desktop it can go on forever.
const guacdGrace = 2 * time.Second

// goodbye is how long guacd may take to leave the machine when it is told to. Left to find out by itself that nobody is
// there any more, it keeps the desktop's memory and a busy processor for half a minute.
const goodbye = 2 * time.Second

// maxEarly bounds what is kept until there is a picture. It is the pointer, a few kilobytes.
const maxEarly = 4 << 20

// Errors of Connect, besides ErrUnavailable, ErrBusy, a *StatusError and those of DialFunc.
var (
	// ErrRefused: the machine didn't accept the username and password.
	ErrRefused = errors.New("sign-in refused")
	// ErrOtherCertificate: the machine showed another certificate than the one in Login. It got no password.
	ErrOtherCertificate = errors.New("the machine's certificate is not the expected one")
	// ErrTimeout: no picture came in time.
	ErrTimeout = errors.New("the remote desktop did not answer in time")
	// ErrDropped: the connection to the machine is gone and nobody said why. Desktop.Next returns it too.
	ErrDropped = errors.New("the connection to the machine was dropped")
)

// Desktop is an open desktop. It ends when it is closed, when the context of Connect ends, or at the other end.
type Desktop struct {
	conn    *guacConn
	cancel  context.CancelFunc
	crashed func(*contain.Panic)
	early   [][]byte // output that came before the desktop was known to work

	bridged    atomic.Bool   // guacd is connected to the machine
	leaving    atomic.Bool   // nothing but the goodbye is written any more
	bridgeOver chan struct{} // closed when it no longer is

	writeMu sync.Mutex
	in      inputFilter

	// noClipboard: what guacd sends of the clipboard is dropped (Options.NoClipboard); clipboards are its streams of
	// it. Only the reader of Next uses them.
	noClipboard bool
	clipboards  map[string]bool

	mu        sync.Mutex
	deviceErr error // why the connection to the machine ended, if it wasn't the machine that closed it
	dropped   bool  // guacd was closed because it didn't notice that the machine was gone
}

// Connect opens a desktop. It returns when there is a picture, or when it is known that there won't be one. The
// connection lives until ctx ends.
func (g *Guacd) Connect(ctx context.Context, dial DialFunc, l Login, o Options) (_ *Desktop, err error) {
	if l.Fingerprint == "" || l.Password == "" || l.Username == "" {
		return nil, errors.New("a desktop needs a username, a password and the fingerprint of the machine")
	}
	o.Width, o.Height = FitSize(o.Width, o.Height)

	lease, err := g.lease(ctx)
	if err != nil {
		return nil, err
	}
	started, works := false, false // for the end, also after a panic
	defer func() {
		if !started {
			lease.release()
		}
	}()
	b, err := newBridge(g.c.BridgeHost, lease.ports)
	if err != nil {
		return nil, err
	}
	b.crashed = func(p *contain.Panic) { g.c.Log.Errorf("a connection to the bridge of a remote desktop: %s", p) }
	defer func() {
		if !started {
			b.close()
		}
	}()
	conn, err := g.dial(ctx, lease.address)
	if err != nil {
		if ctx.Err() == nil {
			g.failed()
		}
		return nil, err
	}

	life, cancel := context.WithCancel(ctx)
	line, cut := context.WithCancel(context.WithoutCancel(ctx)) // lives as long as life and the goodbye
	d := &Desktop{conn: conn, cancel: cancel, bridgeOver: make(chan struct{}), crashed: o.Crashed, noClipboard: o.NoClipboard,
		in: inputFilter{noClipboard: o.NoClipboard}}
	if d.crashed == nil {
		d.crashed = func(p *contain.Panic) { g.c.Log.Errorf("a remote desktop: %s", p) }
	}
	context.AfterFunc(life, func() {
		d.contained(d.sayGoodbye)
		cut()
		_ = conn.Close()
		<-d.bridgeOver // also frees the bridge's port
		lease.release()
	})
	defer func() {
		if !works {
			cancel()
		}
	}()
	go func() {
		d.contained(func() { d.bridge(line, b, dial) })
		close(d.bridgeOver)
		d.contained(func() { d.bridgeEnded(life) })
	}()
	started = true
	if err = conn.start(l, o, g.c.BridgeHost, b.port(), b.secret); err != nil {
		return nil, d.explain(ctx, err)
	}
	go d.contained(func() { d.keepAwake(life) })
	if err = d.waitForPicture(); err != nil {
		return nil, d.explain(ctx, err)
	}
	works = true
	return d, nil
}

// contained runs a part of the work. If that panics, the desktop ends, and it returns false.
func (d *Desktop) contained(do func()) bool {
	p := contain.Do(do)
	if p != nil {
		defer d.cancel()
		d.crashed(p)
	}
	return p == nil
}

// bridge connects guacd to the machine.
func (d *Desktop) bridge(ctx context.Context, b *bridge, dial DialFunc) {
	waiting, stop := context.WithTimeout(ctx, bridgeTimeout)
	guacd, request, err := b.accept(waiting)
	stop()
	if err != nil {
		if ctx.Err() == nil {
			d.deviceEnded(err)
		}
		return
	}
	defer guacd.Close()
	// What calls the device is contained by itself: the panic must be known before its consequences are.
	var device io.ReadWriteCloser
	if !d.contained(func() { device, err = dial(ctx) }) {
		return
	}
	if err != nil {
		d.deviceEnded(err)
		return
	}
	hangUp := func() { d.contained(func() { _ = device.Close() }) }
	defer hangUp()
	unlink := context.AfterFunc(ctx, func() {
		_ = guacd.Close()
		hangUp()
	})
	defer unlink()
	d.bridged.Store(true)

	if !d.contained(func() { _, err = device.Write(request) }) {
		return
	}
	if err != nil {
		d.deviceEnded(err)
		return
	}
	over := make(chan struct{})
	go func() {
		defer close(over)
		d.contained(func() { _, _ = io.Copy(device, promptReader{guacd}) })
		hangUp() // a closed RDP client reads nothing more
	}()
	if !d.contained(func() { err = copyFromDevice(guacd, device) }) {
		hangUp() // or the other direction may never end
	}
	if err != nil && !errors.Is(err, net.ErrClosed) {
		select {
		case <-over: // closed here
		default:
			d.deviceEnded(err)
		}
	}
	_ = guacd.Close()
	<-over
}

// copyFromDevice copies what the machine sends to guacd, and returns why reading it failed, nil if the machine closed
// the connection, or guacd did: guacd hangs up when it refuses the machine (its certificate, say), and says why itself.
func copyFromDevice(guacd io.Writer, device io.Reader) error {
	from := &errReader{r: device}
	_, _ = io.Copy(guacd, from)
	return from.err
}

// errReader remembers why reading failed.
type errReader struct {
	r   io.Reader
	err error
}

func (e *errReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		e.err = err
	}
	return n, err
}

// sayGoodbye tells guacd to leave, and waits until it has closed its connection to the machine.
func (d *Desktop) sayGoodbye() {
	if !d.bridged.Load() {
		return
	}
	d.leaving.Store(true)
	_ = d.conn.SetWriteDeadline(time.Now().Add(goodbye)) // for a write that is stuck
	if d.writeGoodbye() != nil {
		return
	}
	select {
	case <-d.bridgeOver:
	case <-time.After(goodbye):
	}
}

func (d *Desktop) writeGoodbye() error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_ = d.conn.SetWriteDeadline(time.Now().Add(goodbye))
	_, err := d.conn.Write(appendInstruction(nil, "disconnect"))
	return err
}

// bridgeEnded ends the desktop if guacd doesn't.
func (d *Desktop) bridgeEnded(ctx context.Context) {
	select {
	case <-time.After(guacdGrace):
		d.mu.Lock()
		d.dropped = true
		d.mu.Unlock()
		d.cancel()
	case <-ctx.Done():
	}
}

func (d *Desktop) deviceEnded(err error) {
	d.mu.Lock()
	if d.deviceErr == nil {
		d.deviceErr = err
	}
	d.mu.Unlock()
}

// DeviceError is why the connection through the device broke, nil if it didn't, or if the machine closed it.
func (d *Desktop) DeviceError() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.deviceErr
}

func (d *Desktop) wasDropped() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dropped
}

// explain finds the reason for a failure: guacd only knows that its connection was closed.
func (d *Desktop) explain(ctx context.Context, err error) error {
	var status *StatusError
	device := d.DeviceError()
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case device != nil:
		return device
	case d.wasDropped():
		return ErrDropped
	case errors.As(err, &status) && status.Code == StatusUnauthorized:
		return ErrRefused
	case errors.As(err, &status) && strings.Contains(status.Message, "SSL/TLS"):
		return ErrOtherCertificate
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return ErrTimeout
	}
	return err
}

// keepAwake tells guacd that somebody is there.
func (d *Desktop) keepAwake(ctx context.Context) {
	ticker := time.NewTicker(keepGuacdEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if d.write(appendInstruction(nil, "nop")) != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// waitForPicture reads until guacd gives the screen its size, which it does once the machine has accepted the
// connection. What comes before is the pointer.
func (d *Desktop) waitForPicture() error {
	_ = d.conn.SetReadDeadline(time.Now().Add(signInTimeout))
	defer func() { _ = d.conn.SetReadDeadline(time.Time{}) }()
	size := 0
	for {
		raw, opcode, err := d.conn.in.next()
		if err != nil {
			return err
		}
		switch opcode {
		case "nop":
			continue
		case "error":
			return statusOf(raw)
		case "required": // a password is missing after all
			return ErrRefused
		case "disconnect":
			return io.EOF
		}
		if d.clipboardOut(raw, opcode) {
			continue
		}
		if size += len(raw); size > maxEarly {
			return errors.New("guacd sends too much before the first picture")
		}
		d.early = append(d.early, append([]byte(nil), raw...))
		if opcode == "size" {
			if i, _, err := splitInstruction(raw); err == nil && len(i) > 1 && i[1] == "0" {
				return nil
			}
		}
	}
}

// Next returns the next instruction for the browser. drawn is false for one that only keeps time. The instruction is
// valid until the next call. The error is a *StatusError if the machine or guacd said why the desktop has ended,
// ErrDropped if the connection to the machine is gone, and io.EOF otherwise.
func (d *Desktop) Next() (instruction []byte, drawn bool, err error) {
	if len(d.early) > 0 {
		instruction = d.early[0]
		d.early = d.early[1:]
		return instruction, true, nil
	}
	for {
		raw, opcode, err := d.conn.in.next()
		if err != nil {
			if d.wasDropped() {
				return nil, false, ErrDropped
			}
			return nil, false, io.EOF
		}
		switch opcode {
		case "nop":
			continue
		case "error":
			return nil, false, statusOf(raw)
		case "disconnect":
			return nil, false, io.EOF
		}
		if d.clipboardOut(raw, opcode) {
			continue
		}
		return raw, opcode != "sync", nil
	}
}

// clipboardOut reports whether an instruction of guacd is of the clipboard, without one: the clipboard instruction that
// opens a stream, and its blobs and end.
func (d *Desktop) clipboardOut(raw []byte, opcode string) bool {
	if !d.noClipboard || (opcode != "clipboard" && opcode != "blob" && opcode != "end") {
		return false
	}
	i, _, err := splitInstruction(raw)
	if err != nil || len(i) < 2 {
		return true
	}
	switch opcode {
	case "clipboard":
		if d.clipboards == nil {
			d.clipboards = map[string]bool{}
		}
		d.clipboards[i[1]] = true // guacd's streams are few: it reuses their numbers
		return true
	case "end":
		if d.clipboards[i[1]] {
			delete(d.clipboards, i[1])
			return true
		}
	}
	return d.clipboards[i[1]]
}

// Filter checks what the browser sent, whole instructions, and returns what Write may send. human is true if a person
// did something. The result is valid until the next call; only one goroutine may use Filter.
func (d *Desktop) Filter(message []byte) (out []byte, human bool, err error) {
	return d.in.filter(message)
}

// Pointer returns where the person's last mouse instruction put the pointer, and false if none came since it was asked
// last. Call it after Filter, from the same goroutine: guacd doesn't send this place back, so a recording learns it here.
func (d *Desktop) Pointer() (x, y int, moved bool) {
	moved, d.in.moved = d.in.moved, false
	return d.in.x, d.in.y, moved
}

// Write sends filtered instructions.
func (d *Desktop) Write(p []byte) (int, error) {
	if err := d.write(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (d *Desktop) write(p []byte) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_ = d.conn.SetWriteDeadline(time.Now().Add(guacdWrite))
	if d.leaving.Load() { // checked after the deadline was set, which must not undo that of sayGoodbye
		_ = d.conn.SetWriteDeadline(time.Now().Add(goodbye))
		return net.ErrClosed
	}
	_, err := d.conn.Write(p)
	return err
}

// Close ends the connection. The machine keeps the desktop, as after any lost connection.
func (d *Desktop) Close() { d.cancel() }
