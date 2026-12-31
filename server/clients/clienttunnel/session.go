package clienttunnel

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/session"
)

// SessionRequest asks for a person's connection to Host:Port through the device: encrypted to the device
// (a procy-connect channel, share/session) when the device and the request allow it, else a plain stream as
// OpenStream, unless EndToEnd.
type SessionRequest struct {
	StreamRequest        // host, port, scheme, the person's address
	Username      string `json:"username"`      // the person, for the activity and the device's log
	PersonKey     string `json:"person_key"`    // the person key's fingerprint, SHA256:…; "" → plain only
	EndToEnd      bool   `json:"end_to_end"`    // refuse plain: ErrDeviceOld
	ConnectionID  string `json:"connection_id"` // the activity record's key
	// ResumeOf makes the session an attachment of the resumable stream that started with this connection id
	// (share/session ChannelRequest.ResumeOf). Omitted when "": it goes between nodes only on the resume path, which a
	// node before it doesn't have.
	ResumeOf string `json:"resume_of,omitempty"`
	// Resumable is set by the process holding the device: it routes attachments ([connect] resume), so a session may
	// be made resumable. Never sent between nodes.
	Resumable bool `json:"-"`
}

// Session is a person's connection through a device. Its JSON, without the stream, goes between nodes.
type Session struct {
	io.ReadWriteCloser `json:"-"`
	Encrypted          bool   `json:"encrypted"`  // encrypted from the person's computer to the device
	DeviceKey          string `json:"device_key"` // the device key's fingerprint, when Encrypted
	Reason             string `json:"reason"`     // why not Encrypted: one of the Reason constants
	// HalfClose: the stream has CloseWrite, which passes the end of the person's direction on to the device's rport
	// channel as its EOF, and the stream keeps reading until the device's side ends (a plain session; a device
	// session carries its end inside TLS). Optional in JSON: a node before it leaves it out, and its streams end
	// both ways at the end of the person's direction.
	HalfClose bool `json:"half_close,omitempty"`
	// Resume: the session's channel said that the connection may be made resumable, or that it is an attachment of a
	// resumable stream (share/session ChannelRequest.Resume, ResumeOf); the device's result says whether it is
	// (ResumeResult). Optional in JSON: a node before it leaves it out, and an api process before it ignores it.
	Resume bool `json:"resume,omitempty"`

	resumeResult <-chan bool  // the device's Result.Resume; nil: none comes
	final        *atomic.Bool // the attachment ends for good (MarkFinal); nil: not resumable
}

// ResumeResult gives the device's answer once it arrives: whether it made the connection resumable, or continued the
// stream (an attachment). It is closed without a value when none came, or the session isn't Resume.
func (s *Session) ResumeResult() <-chan bool {
	if s.resumeResult == nil {
		c := make(chan bool)
		close(c)
		return c
	}
	return s.resumeResult
}

// SetResumeResult sets what ResumeResult gives: a session opened on another node learns it with another call.
func (s *Session) SetResumeResult(c <-chan bool) { s.resumeResult = c }

// MarkFinal says that the stream this session belongs to ends for good (a recheck refused it): its activity record
// doesn't say that it detached.
func (s *Session) MarkFinal() {
	if s.final != nil {
		s.final.Store(true)
	}
}

// Activity reasons of the attachments of a resumable stream (tunnel activity; free text).
const (
	// ReasonDetached ends the record of an attachment that ended while its stream went on (the device holds it).
	ReasonDetached = "detached"
	// ReasonResumeOf starts the reason of an attachment's record, followed by the stream's first connection id.
	ReasonResumeOf = "resume_of:"
)

// ErrResumeUnknown: the device holds no such stream (or not for this person, key and target), or can't hold any.
var ErrResumeUnknown = errors.New("the device holds no such connection")

// resumeRejectedPrefix starts the device's rejection of an attachment channel for a stream it doesn't hold.
const resumeRejectedPrefix = "procy-resume:"

// Reasons of a Session that isn't encrypted to the device.
const (
	ReasonDeviceOld        = "device_old"         // the device's client can't take procy-connect channels
	ReasonDeviceKeyMissing = "device_key_missing" // its client can, but reported no device key
	ReasonNoPersonKey      = "no_person_key"      // the request has no PersonKey
	ReasonNodeOld          = "node_old"           // the node holding the device can't open sessions (set by the caller)
)

// ErrDeviceOld: EndToEnd, and the device can't be reached encrypted to itself.
var ErrDeviceOld = errors.New("the device can't be reached encrypted to itself")

// DeviceConnect is what the device's client said at connect (clientdata.Client's ConnectVersion, DeviceKey and
// ResumeVersion).
type DeviceConnect struct {
	Version       int
	DeviceKey     string
	ResumeVersion int
}

// takesSessions: the client can take procy-connect channels. Only then is one ever opened on its connection: a
// client before procy-connect reads any channel's data as an address.
func (d DeviceConnect) takesSessions() bool {
	return d.Version >= session.Version && d.DeviceKey != ""
}

// codeNoResult is the activity's reason of a device session that ended without the device's result.
const codeNoResult = "no_result"

// resultWait bounds how long the activity record waits for the device's result after the channel was closed.
const resultWait = time.Second

// OpenSession connects a person to req's target through the device's SSH connection: a procy-connect channel,
// encrypted to the device, when dev takes sessions and req has a PersonKey; else, unless req.EndToEnd (ErrDeviceOld,
// and no channel is opened), an rport channel as OpenStream's, with Reason saying why. It doesn't wait to learn
// whether the target was reached: a device session says so inside its TLS, a plain one by its stream's Read
// (ErrTargetUnreachable). The session is metered, limited and recorded (ProtocolConnect, the person, the encryption,
// req.ConnectionID as the record's key) as o says. The caller must close it.
func OpenSession(ctx context.Context, conn ssh.Conn, dev DeviceConnect, req SessionRequest, o StreamOptions) (*Session, error) {
	if req.PersonKey != "" && !validFingerprint(req.PersonKey) {
		return nil, ErrBadPersonKey
	}
	reason := ""
	switch {
	case dev.Version < session.Version:
		reason = ReasonDeviceOld
	case dev.DeviceKey == "":
		reason = ReasonDeviceKeyMissing
	case req.PersonKey == "":
		reason = ReasonNoPersonKey
	}
	if reason != "" && req.EndToEnd {
		return nil, ErrDeviceOld
	}
	// resumable: the device holds streams, and the process holding it routes attachments
	resume := reason == "" && dev.ResumeVersion >= session.ResumeVersion && req.Resumable
	if req.ResumeOf != "" && (!resume || !validResumeOf(req.ResumeOf)) {
		return nil, ErrResumeUnknown // nothing is opened: an attachment is never plain, nor sent to a device without it
	}
	o.activityKey, o.noFirstAnswer = req.ConnectionID, true
	o.Activity = o.Activity.WithProtocol(tunnelactivity.ProtocolConnect)

	if reason != "" {
		o.Activity = o.Activity.WithPerson(req.Username, tunnelactivity.EncryptionServer)
		s, err := openPlain(ctx, conn, req.StreamRequest, o)
		if err != nil {
			return nil, err
		}
		return &Session{ReadWriteCloser: halfCloser{s}, Reason: reason, HalfClose: true}, nil
	}
	if !dev.takesSessions() { // unreachable; kept next to the open as the rule's guard
		return nil, ErrDeviceOld
	}

	target := net.JoinHostPort(req.Host, strconv.Itoa(req.Port))
	cr := session.ChannelRequest{
		V: session.Version, ALPN: session.ALPNPerson, Person: req.Username, PersonKey: req.PersonKey,
		Target: target, ConnectionID: req.ConnectionID,
	}
	if resume { // both omitted otherwise: a device without it gets the channel of before
		cr.Resume, cr.ResumeOf = req.ResumeOf == "", req.ResumeOf
	}
	data, err := json.Marshal(cr)
	if err != nil {
		return nil, err
	}
	res := &deviceResult{done: make(chan struct{})}
	sess := &Session{Encrypted: true, DeviceKey: dev.DeviceKey, Resume: resume}
	if resume {
		results := make(chan bool, 1)
		res.resume = results
		sess.resumeResult = results
		sess.final = &atomic.Bool{}
		o.reason = func(deviceEOF bool) string {
			return attachmentReason(req.ResumeOf, !deviceEOF && res.resumed() && !sess.final.Load())
		}
	}
	o.outcome = res.outcome
	o.Activity = o.Activity.WithPerson(req.Username, tunnelactivity.EncryptionDevice)
	if resume { // a silent loss of the device's connection must pause procy's stream (keepAlive)
		o.onEnd = keepAlive(conn)
	}
	s, err := openStream(ctx, conn, req.StreamRequest, o, streamChannel{
		kind: session.ChannelType, data: data, halfClose: true, requests: res.serve,
	})
	if err != nil {
		return nil, err
	}
	res.record(s.rec)
	sess.ReadWriteCloser = halfCloser{s}
	return sess, nil
}

// attachmentReason is the activity reason of a resumable connection's record: resume_of:<id> for an attachment, and
// detached when it ended while the stream went on.
func attachmentReason(resumeOf string, detached bool) string {
	var parts []string
	if detached {
		parts = append(parts, ReasonDetached)
	}
	if resumeOf != "" {
		parts = append(parts, ReasonResumeOf+resumeOf)
	}
	return strings.Join(parts, "; ")
}

// validResumeOf: a connection id as the API makes them, at most 64 characters of [0-9a-zA-Z_-].
func validResumeOf(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// ValidConnectionID tells whether s may name a stream (a connection id as the API makes them).
func ValidConnectionID(s string) bool { return validResumeOf(s) }

// ErrBadPersonKey: a session request's PersonKey isn't a fingerprint (SHA256:…).
var ErrBadPersonKey = errors.New("the person key isn't a key's fingerprint (SHA256:…)")

// validFingerprint: "SHA256:" and 43 characters of unpadded standard base64 (share/session's form).
func validFingerprint(s string) bool {
	rest, ok := strings.CutPrefix(s, "SHA256:")
	if !ok || len(rest) != 43 {
		return false
	}
	b, err := base64.RawStdEncoding.DecodeString(rest)
	return err == nil && len(b) == sha256.Size
}

// halfCloser is a session's stream, which passes on the end of the person's direction: inside a procy-connect
// channel, or as the EOF of a plain session's rport channel. Every client (0.26.0, openrport and today's) ends an rport
// channel both ways at its EOF (chshare.Pipe): what it sent before still arrives, the target's later answer doesn't,
// as for a port tunnel.
type halfCloser struct{ *stream }

func (h halfCloser) CloseWrite() error { return h.closeWrite() }

// deviceResult is the device's procy-connect-result: its first one counts. It also takes the device's reports of what
// went directly between it and the person.
type deviceResult struct {
	mu     sync.Mutex
	result *session.Result
	done   chan struct{}      // the channel's requests are over
	resume chan bool          // gets the first result's Resume, then is closed; nil: not asked
	path   session.PathReport // the last one with PathDirect
	rec    *tunnelactivity.Conn
}

// record has the reports go to rec, also those that came before.
func (r *deviceResult) record(rec *tunnelactivity.Conn) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec = rec
	r.direct()
}

// direct passes the last report on, with r.mu held.
func (r *deviceResult) direct() {
	if r.path.Path == session.PathDirect {
		r.rec.Direct(r.path.Received, r.path.Sent)
	}
}

func (r *deviceResult) serve(reqs <-chan *ssh.Request) {
	defer close(r.done)
	defer r.tell(false) // no result came
	for req := range reqs {
		if req.Type == session.ResultRequest {
			var res session.Result
			if json.Unmarshal(req.Payload, &res) == nil {
				r.mu.Lock()
				first := r.result == nil
				if first {
					r.result = &res
				}
				r.mu.Unlock()
				if first {
					r.tell(res.OK && res.Resume)
				}
			}
		}
		if req.Type == session.PathRequest {
			var p session.PathReport
			if json.Unmarshal(req.Payload, &p) == nil && p.Path == session.PathDirect {
				r.mu.Lock()
				r.path = p
				r.direct()
				r.mu.Unlock()
			}
		}
		if req.WantReply {
			_ = req.Reply(false, nil)
		}
	}
}

// tell gives the first answer to ResumeResult, once.
func (r *deviceResult) tell(resumed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.resume == nil {
		return
	}
	if resumed {
		r.resume <- true
	}
	close(r.resume)
	r.resume = nil
}

// resumed: the device said that it made the connection resumable, or continued the stream.
func (r *deviceResult) resumed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.result != nil && r.result.OK && r.result.Resume
}

func (r *deviceResult) outcome() (string, bool) {
	select {
	case <-r.done:
	case <-time.After(resultWait):
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.result == nil { // the device's setup took too long, or the person left during it
		return codeNoResult, true
	}
	if r.result.OK {
		return "", false
	}
	code := r.result.Code
	if code == "" {
		code = "failed"
	}
	return code, true
}
