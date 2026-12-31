package connect

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/dispatch"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// Sizes and times of the relay. The buffers are the knobs for throughput: one copy buffer per direction.
const (
	// MaxFrame is the largest binary frame procy may send (PROTOCOL.md: at most 64 KiB).
	MaxFrame = 64 << 10
	// ToPersonChunk is the most bytes of the device sent in one binary frame.
	ToPersonChunk = 32 << 10
	// WSBuffer is the websocket's read and write buffer: big enough for a frame at once (the API's own upgrader has
	// 1 KiB, which costs a write per KiB).
	WSBuffer = 64 << 10

	DefaultRecheckEvery = 30 * time.Second
	DefaultPingEvery    = 30 * time.Second
	DefaultSilence      = 75 * time.Second
	// DefaultRecheckTimeout bounds one recheck: a hung store or resolver doesn't stall the relay's other duties.
	DefaultRecheckTimeout = 10 * time.Second
	// DefaultCloseWait bounds how long an ended connection waits for procy's close.
	DefaultCloseWait = 5 * time.Second
	// RecheckFailures rechecks that fail in a row (not refusals: the check itself failed) end the connection with
	// server_error, about 90 s at the default interval.
	RecheckFailures = 3
	// writeTimeout bounds one frame's write: procy stopped reading, or the network is gone.
	writeTimeout = DefaultSilence
)

// Upgrader is the websocket upgrader of /api/v1/ws/connect. Its origin check refuses browsers of other sites; procy
// sends no Origin.
var Upgrader = websocket.Upgrader{ReadBufferSize: WSBuffer, WriteBufferSize: WSBuffer}

// copyBuffers are the person → device copy buffers.
var copyBuffers = sync.Pool{New: func() any { b := make([]byte, ToPersonChunk); return &b }}

// Backend is what a connection needs of the server: the checks of the person, and the device. The dispatcher has
// OpenSession and OpenStream.
type Backend interface {
	// Recheck checks the person and their access to the device again: organization active, sign-in valid (and
	// extended as for terminals), tunnels permission, access to the device, no Plus tunnel rules, transfer allowed.
	// A refusal is a *Refusal; any other error is a failure to check: once the connection is open, RecheckFailures of
	// them in a row end it with server_error.
	Recheck(ctx context.Context) error
	OpenSession(ctx context.Context, clientID string, req dispatch.SessionRequest) (*dispatch.Session, error)
	OpenStream(ctx context.Context, clientID string, req dispatch.StreamRequest) (io.ReadWriteCloser, error)
	// DropHeld asks the device to end held streams (dispatch.Dispatcher.DropHeld): person "" always, else only
	// those this server opened for person.
	DropHeld(ctx context.Context, clientID, person string, drops []session.Drop) error
}

// Deadliner is a Backend whose access may end at a set time (an approved access request): AccessEnds says when, as
// of the last Recheck (zero: no set end), and the connection is checked again then.
type Deadliner interface {
	AccessEnds() time.Time
}

// Request is one connection's request, as the API handler checked it.
type Request struct {
	Tenant     tenant.ID
	Username   string
	ClientID   string
	ClientName string
	// Session's ConnectionID is made by Serve; with ResumeOf it is an attachment of that stream (/ws/resume).
	Session dispatch.SessionRequest
	// RefusesServer: the device said at connect that it refuses connections made by the server ([connections]
	// accept_from_server = false), so the connection is only ever encrypted to the device.
	RefusesServer bool
	// Direct goes with the answer of a connection encrypted to the device; nil: not offered.
	Direct *Direct
}

// Options of Serve; zero values are the defaults.
type Options struct {
	RecheckEvery, PingEvery, Silence time.Duration
	RecheckTimeout                   time.Duration   // bounds one recheck
	CloseWait                        time.Duration   // bounds the wait for procy's close after ours
	Limits                           *Limits         // nil: none
	Stopping                         <-chan struct{} // closed when the server stops: connections end with server_stopping
	// Stopper, instead of Stopping, also lets the server wait for the connections to say so.
	Stopper *Stopper
	// Resume: this process serves /ws/resume ([connect] resume), so answers may say resume.
	Resume   bool
	Attempts *Attempts // bounds attempts per stream (nil: none)
	Log      *logger.Logger
}

// dropWait bounds asking the device to drop a held stream.
const dropWait = 10 * time.Second

// Serve runs one connection on ws until it ends, and closes ws.
func Serve(ctx context.Context, ws *websocket.Conn, b Backend, req Request, o Options) {
	if o.RecheckEvery <= 0 {
		o.RecheckEvery = DefaultRecheckEvery
	}
	if o.PingEvery <= 0 {
		o.PingEvery = DefaultPingEvery
	}
	if o.Silence <= 0 {
		o.Silence = DefaultSilence
	}
	if o.RecheckTimeout <= 0 {
		o.RecheckTimeout = DefaultRecheckTimeout
	}
	if o.CloseWait <= 0 {
		o.CloseWait = DefaultCloseWait
	}
	if o.Log == nil {
		o.Log = logger.NewLogger("connect", logger.LogOutput{}, logger.LogLevelError)
	}
	if o.Stopping == nil {
		o.Stopping = o.Stopper.stopping()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c := &conn{ws: ws, o: o, req: req, gone: make(chan error, 1)}
	leave, entered := o.Stopper.enter()
	if entered {
		defer leave() // after the hang-up below: the server waits for it
	}
	defer c.hangUp()
	if !entered {
		c.refuse(&Refusal{Code: CodeServerStopping})
		return
	}

	resumeOf := req.Session.ResumeOf
	if resumeOf != "" {
		switch {
		case !o.Resume:
			c.refuse(dispatch.ErrResumeUnknown)
			return
		case !clienttunnel.ValidConnectionID(resumeOf) || req.Session.PersonKey == "":
			c.refuse(&Refusal{Code: CodeBadRequest, Message: "resume_of must be a connection's id, and key is required"})
			return
		}
	}
	release, ok := o.Limits.acquire(req.Tenant, req.Username)
	if !ok {
		c.refuse(&Refusal{Code: CodeLimit})
		return
	}
	defer release()

	req.Session.ConnectionID = newConnectionID()
	if err := b.Recheck(ctx); err != nil {
		c.refuse(err)
		if resumeOf != "" {
			c.dropRefused(ctx, b, resumeOf, err)
		}
		return
	}
	if resumeOf != "" && !o.Attempts.allow(req.Tenant, req.Username, resumeOf) { // only the person's own attempts
		c.refuse(&Refusal{Code: CodeLimit, Message: "Too many attempts to continue this connection. Try again in a minute."})
		return
	}
	s, err := open(ctx, b, req)
	if err != nil {
		c.refuse(err)
		return
	}
	defer s.Close()
	mode := ModeServer
	if s.Encrypted {
		mode = ModeDevice
	}
	_, canCloseWrite := s.ReadWriteCloser.(interface{ CloseWrite() error })
	a := answer{
		Type: "answer", V: Version, OK: true, Mode: mode, ClientID: req.ClientID, ClientName: req.ClientName,
		User: req.Username, DeviceKey: s.DeviceKey, Reason: s.Reason, ConnectionID: req.Session.ConnectionID,
		HalfClose: mode == ModeServer && s.HalfClose && canCloseWrite, ResumeOf: resumeOf,
	}
	if mode == ModeDevice {
		a.Direct = req.Direct
	}
	if mode == ModeDevice && o.Resume && s.Resume {
		a.Resume = ResumeVersion
		c.stream, c.result = req.Session.ConnectionID, s.ResumeResult()
		if resumeOf != "" {
			c.stream, c.attachment = resumeOf, true
		}
	}
	if err := c.writeJSON(a); err != nil {
		return
	}
	target := net.JoinHostPort(req.Session.Host, strconv.Itoa(req.Session.Port))
	of := ""
	if resumeOf != "" {
		of = ", continues " + resumeOf
	}
	o.Log.Infof("connection %s: %s to %s %s (%s), mode %s %s%s", req.Session.ConnectionID, req.Username, req.ClientID, target,
		req.Session.Scheme, mode, s.Reason, of)
	end := c.relay(ctx, b, s)
	o.Log.Infof("connection %s ended: %s", req.Session.ConnectionID, end)
}

// dropRefused asks the device to drop the held stream when the checks of an attempt to continue it refused the
// person for good. Only the streams the server opened for this person are dropped: anyone else's attempt leaves
// them to the held check.
func (c *conn) dropRefused(ctx context.Context, b Backend, stream string, err error) {
	var r *Refusal
	if !errors.As(err, &r) {
		return
	}
	switch r.Code {
	case CodeUnauthorized, CodeForbidden, CodeNoAccess, CodeRestrictedTunnels, CodeDevicePaused, CodeTransferLimit,
		CodeDeviceRefuses:
	default:
		return
	}
	c.drop(ctx, b, c.req.Username, stream, endCode(r.Code))
}

// drop asks the device to end the held stream with code.
func (c *conn) drop(ctx context.Context, b Backend, person, stream, code string) {
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dropWait)
	defer cancel()
	if err := b.DropHeld(dctx, c.req.ClientID, person, []session.Drop{{ConnectionID: stream, Code: code}}); err != nil {
		c.o.Log.Debugf("connection %s: dropping the held stream %s: %v", c.req.Session.ConnectionID, stream, err)
	}
}

// open opens the session: plain on a node too old for sessions (unless end to end), never plain with end to end or
// to a device that refuses the server. What a device refuses is a *Refusal with device_refuses.
func open(ctx context.Context, b Backend, req Request) (*dispatch.Session, error) {
	if req.RefusesServer {
		if req.Session.PersonKey == "" { // it could only be plain
			return nil, DeviceRefusal(req.ClientName, chshare.RefuseServer)
		}
		req.Session.EndToEnd = true // also on the device's node
	}
	s, err := openSession(ctx, b, req)
	switch {
	case errors.Is(err, dispatch.ErrDeviceRefuses):
		return nil, DeviceRefusal(req.ClientName, clienttunnel.RefusedWhat(err))
	case req.RefusesServer && (errors.Is(err, dispatch.ErrDeviceOld) || errors.Is(err, dispatch.ErrStreamUnsupported)):
		return nil, DeviceRefusal(req.ClientName, chshare.RefuseServer)
	}
	return s, err
}

func openSession(ctx context.Context, b Backend, req Request) (*dispatch.Session, error) {
	s, err := b.OpenSession(ctx, req.ClientID, req.Session)
	if req.Session.ResumeOf != "" { // an attachment: only ever to the device itself, never a new connection
		switch {
		case err != nil:
			return nil, err // a node before resuming: node_updating
		case !s.Encrypted || !s.Resume:
			_ = s.Close()
			return nil, dispatch.ErrResumeUnknown
		}
		return s, nil
	}
	switch {
	case errors.Is(err, dispatch.ErrStreamUnsupported) && !req.Session.EndToEnd:
		st, err := b.OpenStream(ctx, req.ClientID, req.Session.StreamRequest)
		if err != nil {
			return nil, err
		}
		return &dispatch.Session{ReadWriteCloser: st, Reason: clienttunnel.ReasonNodeOld}, nil
	case err != nil:
		return nil, err
	case req.Session.EndToEnd && !s.Encrypted: // a node that ignored end_to_end
		_ = s.Close()
		return nil, dispatch.ErrDeviceOld
	}
	return s, nil
}

func newConnectionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// conn is the websocket's side of one connection.
type conn struct {
	ws      *websocket.Conn
	o       Options
	req     Request
	writeMu sync.Mutex
	gone    chan error // the websocket ended after procy's eof

	closeSent bool          // by the goroutine of Serve
	reading   chan struct{} // closed when the relay's reading of the websocket ended; nil before the relay

	// a connection that may be resumable: its stream (the first connection's id), and the device's result
	stream    string
	result    <-chan bool // nil once read
	resumable bool        // the device made it resumable
	// attachment: the stream exists and procy and the device hold it, whatever this attachment's result says
	attachment bool
}

// resultWaitAtStop bounds the wait for a new connection's pending result when the server stops.
const resultWaitAtStop = time.Second

// mayPause: procy may attach again instead of ending. An attachment always may: the stream existed before it, and
// a pending or lost result of this attachment doesn't change that.
func (c *conn) mayPause() bool {
	return c.attachment || c.isResumable()
}

// isResumable: the device said that the connection is resumable (as of now).
func (c *conn) isResumable() bool {
	if c.result != nil {
		select {
		case r, ok := <-c.result:
			c.resumable, c.result = ok && r, nil
		default:
		}
	}
	return c.resumable
}

// endAndDrop ends the connection with code, and asks the device to drop the stream too: for anyone when the device
// said the stream is this connection's, else only if it is this person's.
func (c *conn) endAndDrop(ctx context.Context, b Backend, code string) {
	c.end(code)
	if c.stream == "" {
		return
	}
	person := c.req.Username
	if c.isResumable() {
		person = ""
	}
	c.drop(ctx, b, person, c.stream, code)
}

// pause tells procy that the stream goes on elsewhere, and closes.
func (c *conn) pause(code string) {
	_ = c.writeJSON(control{Type: "pause", Code: code, Message: messages[code]})
	c.closeNormal()
}

// stop ends the connection as the server stops: a resumable one is paused.
func (c *conn) stop() {
	if c.result != nil && !c.attachment { // a new connection whose result is on its way: a moment for it
		t := time.NewTimer(resultWaitAtStop)
		select {
		case r, ok := <-c.result:
			c.resumable, c.result = ok && r, nil
		case <-t.C:
		}
		t.Stop()
	}
	if c.mayPause() {
		c.pause(CodeServerStopping)
		return
	}
	c.end(CodeServerStopping)
}

func (c *conn) write(kind int, b []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
	return c.ws.WriteMessage(kind, b)
}

func (c *conn) writeJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.write(websocket.TextMessage, b)
}

// closeNormal ends the websocket with close 1000.
func (c *conn) closeNormal() {
	c.closeSent = true
	_ = c.ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
		time.Now().Add(time.Second))
}

// hangUp closes the network connection. After our close it first waits for procy's, for at most CloseWait: a load
// balancer in between may drop the last frames that it hasn't passed on yet when the server's side goes away first
// (Google's does, so that procy saw close 1006 instead of the end).
func (c *conn) hangUp() {
	defer c.ws.Close()
	if !c.closeSent {
		return
	}
	if c.reading != nil {
		t := time.NewTimer(c.o.CloseWait)
		defer t.Stop()
		select {
		case <-c.reading:
		case <-t.C:
		}
		return
	}
	_ = c.ws.SetReadDeadline(time.Now().Add(c.o.CloseWait))
	for {
		if _, _, err := c.ws.NextReader(); err != nil {
			return
		}
	}
}

// refuse answers a refusal and closes.
func (c *conn) refuse(err error) {
	code, msg := refusalOf(err)
	if code == CodeServerError {
		c.o.Log.Errorf("connection of %s to %s: %v", c.req.Username, c.req.ClientID, err)
	}
	_ = c.writeJSON(answer{Type: "answer", V: Version, Code: code, Message: msg})
	c.closeNormal()
}

// end sends an end and closes.
func (c *conn) end(code string) {
	c.endWith(code, messages[code])
}

func (c *conn) endWith(code, message string) {
	_ = c.writeJSON(control{Type: "end", Code: code, Message: message})
	c.closeNormal()
}

// relay copies both ways until both are over, the websocket breaks, a recheck refuses, or the server stops. It
// returns why it ended.
func (c *conn) relay(ctx context.Context, b Backend, s *dispatch.Session) string {
	fromPerson := make(chan error, 1) // nil: the person sent eof
	fromDevice := make(chan error, 1) // nil: the device's end of its direction
	c.reading = make(chan struct{})
	go func() {
		err := c.toDevice(s)
		if err != nil { // else drain reads on
			close(c.reading)
		}
		fromPerson <- err
	}()
	go func() { fromDevice <- c.toPerson(s) }()

	recheck := time.NewTicker(c.o.RecheckEvery)
	defer recheck.Stop()
	// the end time of an approval that the access relies on (Deadliner): checked again then
	deadline := time.NewTimer(time.Hour)
	deadline.Stop()
	defer deadline.Stop()
	arm := func() {
		if d, ok := b.(Deadliner); ok {
			deadline.Stop()
			if t := d.AccessEnds(); !t.IsZero() {
				deadline.Reset(max(time.Until(t), 0))
			}
		}
	}
	arm()
	// ended tells whether the approval the access relied on at the last check that passed has ended
	ended := func() bool {
		d, ok := b.(Deadliner)
		if !ok {
			return false
		}
		t := d.AccessEnds()
		return !t.IsZero() && !time.Now().Before(t)
	}
	failed := 0 // rechecks that failed in a row
	// again checks again; it returns why the connection ended, or "" while it goes on
	again := func() string {
		rctx, cancel := context.WithTimeout(ctx, c.o.RecheckTimeout)
		err := b.Recheck(rctx)
		cancel()
		var r *Refusal
		if errors.As(err, &r) {
			code := endCode(r.Code)
			c.endAndDrop(ctx, b, code)
			return "recheck: " + code
		}
		if err == nil {
			failed = 0
			arm()
			return ""
		}
		if ended() {
			// past the end of the approval: a check that can't tell whether another one runs doesn't keep it open
			c.o.Log.Errorf("connection %s: checking again after its approval ended failed: %v", c.req.Session.ConnectionID, err)
			c.endAndDrop(ctx, b, CodeAccessLost)
			return "recheck: approval ended"
		}
		failed++
		c.o.Log.Errorf("connection %s: checking again failed (%d in a row): %v", c.req.Session.ConnectionID, failed, err)
		if failed >= RecheckFailures {
			c.endAndDrop(ctx, b, CodeServerError)
			return "recheck: " + CodeServerError
		}
		return ""
	}
	ping := time.NewTicker(c.o.PingEvery)
	defer ping.Stop()
	personDone, deviceDone := false, false
	for {
		select {
		case err := <-fromPerson:
			if err != nil { // the websocket ended or broke: nothing more can be sent to procy
				return "websocket: " + err.Error()
			}
			personDone = true
			fromPerson = nil
		case err := <-fromDevice:
			if err != nil {
				code, _ := refusalOf(err)
				if errors.Is(err, dispatch.ErrClientNotConnected) || code == CodeServerError {
					// the stream through the device broke: the device may be reconnecting
					if c.mayPause() {
						c.pause(CodeDeviceReconnecting)
						return "device: " + err.Error() + " (paused)"
					}
					c.endWith(CodeDeviceOffline, msgDeviceBroke)
					return "device: " + err.Error()
				}
				c.end(code)
				return "device: " + err.Error()
			}
			deviceDone = true
			fromDevice = nil
		case <-recheck.C:
			if reason := again(); reason != "" {
				return reason
			}
		case <-deadline.C:
			if reason := again(); reason != "" {
				return reason
			}
		case err := <-c.gone:
			return "websocket: " + err.Error()
		case <-ping.C:
			_ = c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout))
		case r, ok := <-c.result:
			c.resumable, c.result = ok && r, nil
		case <-c.o.Stopping:
			c.stop()
			return CodeServerStopping
		case <-ctx.Done():
			c.stop()
			return "context: " + ctx.Err().Error()
		}
		if personDone && deviceDone {
			c.closeNormal()
			return "done"
		}
	}
}

// toDevice copies procy's binary frames to s until procy's eof (nil) or the websocket's end (an error). Frames
// arrive within Silence of each other, pings and pongs included.
func (c *conn) toDevice(s *dispatch.Session) error {
	c.ws.SetReadLimit(MaxFrame)
	alive := func(string) error { return c.ws.SetReadDeadline(time.Now().Add(c.o.Silence)) }
	c.ws.SetPongHandler(alive)
	c.ws.SetPingHandler(func(data string) error {
		_ = alive(data)
		err := c.ws.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(writeTimeout))
		if errors.Is(err, websocket.ErrCloseSent) {
			return nil
		}
		return err
	})
	bp := copyBuffers.Get().(*[]byte)
	defer copyBuffers.Put(bp)
	for {
		_ = alive("")
		kind, r, err := c.ws.NextReader()
		if err != nil {
			return err
		}
		switch kind {
		case websocket.BinaryMessage:
			if _, err := io.CopyBuffer(writerOnly{s}, r, *bp); err != nil {
				var ce *websocket.CloseError
				if errors.As(err, &ce) || errors.Is(err, websocket.ErrReadLimit) {
					return err
				}
				// the device's end is gone: what follows is dropped until the device's side ends too
				continue
			}
		case websocket.TextMessage:
			var m control
			if json.NewDecoder(io.LimitReader(r, MaxFrame)).Decode(&m) != nil || m.Type != "eof" {
				continue
			}
			// passed on where the stream can (a device session; a plain one that the answer said half_close for);
			// elsewhere ignored, and procy closes the websocket instead
			if hc, ok := s.ReadWriteCloser.(interface{ CloseWrite() error }); ok {
				_ = hc.CloseWrite()
			}
			c.drain() // procy sends nothing more, but its pongs and close keep coming
			return nil
		}
	}
}

// drain reads the websocket after procy's eof, for its control frames, until it ends, which the relay learns from
// c.gone.
func (c *conn) drain() {
	go func() {
		defer close(c.reading)
		for {
			_ = c.ws.SetReadDeadline(time.Now().Add(c.o.Silence))
			if _, _, err := c.ws.NextReader(); err != nil {
				c.gone <- err
				return
			}
		}
	}()
}

// toPerson copies what s sends into binary frames until s's end (nil, after an eof frame) or an error.
func (c *conn) toPerson(s *dispatch.Session) error {
	buf := make([]byte, ToPersonChunk)
	for {
		n, err := s.Read(buf)
		if n > 0 {
			if werr := c.write(websocket.BinaryMessage, buf[:n]); werr != nil {
				return nil // the websocket is gone: toDevice reports it
			}
		}
		if errors.Is(err, io.EOF) {
			_ = c.writeJSON(control{Type: "eof"})
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// writerOnly hides ReadFrom, so that io.CopyBuffer uses the buffer.
type writerOnly struct{ io.Writer }
