package direct

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"

	"github.com/pohcee/procy-server/share/direct/introduce"
)

// A session through Procy's server, for networks that allow no direct connection (PROTOCOL.md, "Through Procy"). The same
// streams go over one connection through the server, encrypted between the browser and the device: the server passes on
// what it can't read. The browser is who it says because only it has the key that its token names, the device because it
// signs with its permanent key.

const (
	relayHandshake = 15 * time.Second
	relayPing      = 20 * time.Second
	// frameHead is the stream's number and the kind in front of what a frame carries.
	frameHead = 5

	kindText   = 1
	kindBinary = 2
	kindClose  = 3
)

var errRelay = errors.New("the connection through the server broke")

// relayKeys are what both ends make of the handshake.
type relayKeys struct{ toDevice, toBrowser cipher.AEAD }

// relayTranscript is what the device signs and the keys are bound to.
func relayTranscript(browser, device, cert []byte, token string) []byte {
	h := sha256.New()
	h.Write([]byte("procy-direct-relay/1\n"))
	h.Write(browser)
	h.Write(device)
	t, c := sha256.Sum256([]byte(token)), sha256.Sum256(cert)
	h.Write(t[:])
	h.Write(c[:])
	return h.Sum(nil)
}

func newRelayKeys(shared, transcript []byte) (k relayKeys, err error) {
	one := func(info string) (cipher.AEAD, error) {
		b, err := hkdf.Key(sha256.New, shared, transcript, info, 32)
		if err != nil {
			return nil, err
		}
		c, err := aes.NewCipher(b)
		if err != nil {
			return nil, err
		}
		return cipher.NewGCM(c)
	}
	if k.toDevice, err = one("to device"); err == nil {
		k.toBrowser, err = one("to browser")
	}
	return k, err
}

// relayAnswer is the device's first message.
type relayAnswer struct {
	Cert string `json:"cert"`
	Key  string `json:"key"`
	Sig  string `json:"sig"` // of the transcript, r and s with 32 bytes each
}

// sign is the device's part of the handshake.
func (i *Identity) sign(browser []byte, token string) (relayAnswer, relayKeys, error) {
	var out relayAnswer
	theirs, err := ecdh.P256().NewPublicKey(browser)
	if err != nil {
		return out, relayKeys{}, err
	}
	mine, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return out, relayKeys{}, err
	}
	shared, err := mine.ECDH(theirs)
	if err != nil {
		return out, relayKeys{}, err
	}
	t := relayTranscript(browser, mine.PublicKey().Bytes(), i.cert.Raw, token)
	digest := sha256.Sum256(t)
	r, s, err := ecdsa.Sign(rand.Reader, i.key, digest[:])
	if err != nil {
		return out, relayKeys{}, err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	b64 := base64.RawURLEncoding.EncodeToString
	out = relayAnswer{Cert: b64(i.cert.Raw), Key: b64(mine.PublicKey().Bytes()), Sig: b64(sig)}
	k, err := newRelayKeys(shared, t)
	return out, k, err
}

// Relay serves a browser whose bytes come through the server, until it ends. req was the first frame of conn. The first
// one back is the device's answer, or an Error.
func (s *Service) Relay(ctx context.Context, req introduce.RelayRequest, conn io.ReadWriteCloser) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	slow := time.AfterFunc(relayHandshake, func() { _ = conn.Close() })
	defer slow.Stop()

	refuse := func(err error) {
		var e *Error
		if !errors.As(err, &e) {
			e = &Error{CodeUnavailable, "the device can't"}
		}
		b, _ := json.Marshal(e)
		_ = introduce.WriteFrame(conn, b)
	}
	browser, err := base64.RawURLEncoding.DecodeString(req.Key)
	if err != nil {
		refuse(&Error{CodeBadRequest, "the key can't be read"})
		return
	}
	fp := introduce.KeyFingerprint(browser)
	if req.Test != s.cfg.Test {
		refuse(&Error{CodeBadRequest, "a test isn't a connection"})
		return
	}
	if s.cfg.CheckRelay != nil {
		if err = s.cfg.CheckRelay(req.Token, fp); err != nil {
			refuse(&Error{CodeRefused, err.Error()})
			return
		}
	}
	if err = s.reserve(); err != nil {
		refuse(err)
		return
	}
	answer, keys, err := s.cfg.Identity.sign(browser, req.Token)
	if err != nil {
		s.unreserve()
		refuse(&Error{CodeBadRequest, "the key can't be used"})
		return
	}
	sess := s.newSession(fp)
	l := newLink(sess)
	r := &relay{link: l, conn: conn, keys: keys, chans: map[uint32]*relayChannel{}}
	l.relay = r
	sess.links = []*link{l}
	sess.notePath("relay")
	added := s.add(sess)
	s.unreserve()
	if !added {
		refuse(&Error{CodeClosed, "the service is stopping"})
		return
	}
	defer context.AfterFunc(l.ctx, func() { _ = conn.Close() })()
	b, _ := json.Marshal(answer)
	if introduce.WriteFrame(conn, b) != nil {
		sess.end(CodeClosed)
		return
	}
	sess.start()
	r.read(func() {
		slow.Stop() // the first frame that opens proves the browser's key
		r.text(0, message{Hello: Version}.encode())
		close(l.opened)
	})
	l.stop()
	<-sess.ctx.Done()
}

// relay is a link through the server.
type relay struct {
	link *link
	conn io.ReadWriteCloser
	keys relayKeys

	wmu  sync.Mutex
	sent uint64
	werr error

	mu    sync.Mutex
	chans map[uint32]*relayChannel
}

func nonce(n uint64) []byte {
	b := make([]byte, 12)
	binary.BigEndian.PutUint64(b[4:], n)
	return b
}

func (r *relay) write(stream uint32, kind byte, data []byte) error {
	r.wmu.Lock()
	defer r.wmu.Unlock()
	if r.werr != nil {
		return r.werr
	}
	plain := make([]byte, frameHead, frameHead+len(data)+16)
	binary.BigEndian.PutUint32(plain, stream)
	plain[4] = kind
	plain = append(plain, data...)
	r.werr = introduce.WriteFrame(r.conn, r.keys.toBrowser.Seal(plain[:0], nonce(r.sent), plain, nil))
	r.sent++
	return r.werr
}

func (r *relay) text(stream uint32, s string) { _ = r.write(stream, kindText, []byte(s)) }

func (r *relay) read(proven func()) {
	for n := uint64(0); ; n++ {
		b, err := introduce.ReadFrame(r.conn)
		if err != nil {
			return
		}
		if b, err = r.keys.toDevice.Open(b[:0], nonce(n), b, nil); err != nil || len(b) < frameHead {
			return
		}
		if n == 0 {
			proven()
			go r.ping()
		}
		if id := binary.BigEndian.Uint32(b); id != 0 && !r.got(id, b[4], b[frameHead:]) {
			return
		}
	}
}

// ping keeps what is between from closing a silent connection.
func (r *relay) ping() {
	t := time.NewTicker(relayPing)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			r.text(0, "{}")
		case <-r.link.ctx.Done():
			return
		}
	}
}

// got brings a frame to its channel, and makes the channel with the first.
func (r *relay) got(id uint32, kind byte, data []byte) bool {
	r.mu.Lock()
	c := r.chans[id]
	made := false
	if c == nil && kind != kindClose {
		if len(r.chans) >= 2*MaxStreams { // more than a session may use, with those that are ending
			r.mu.Unlock()
			return false
		}
		c, made = &relayChannel{r: r, id: id}, true
		r.chans[id] = c
	}
	r.mu.Unlock()
	if c == nil {
		return true
	}
	if made {
		c.s = makeStream(r.link, c)
		go c.s.run()
	}
	switch kind {
	case kindText, kindBinary:
		c.s.onMessage(webrtc.DataChannelMessage{IsString: kind == kindText, Data: data})
	case kindClose:
		r.forget(id)
		c.s.onClose()
	default:
		return false
	}
	return true
}

func (r *relay) forget(id uint32) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	was := r.chans[id] != nil
	delete(r.chans, id)
	return was
}

func (r *relay) close(code string) {
	if code != "" {
		done := make(chan struct{})
		go func() {
			r.text(0, message{Error: code}.encode())
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond): // it doesn't read
		}
	}
	_ = r.conn.Close()
}

// relayChannel is what a data channel is to a stream.
type relayChannel struct {
	r  *relay
	id uint32
	s  *stream
}

func (c *relayChannel) Send(b []byte) error     { return c.r.write(c.id, kindBinary, b) }
func (c *relayChannel) SendText(s string) error { return c.r.write(c.id, kindText, []byte(s)) }

func (c *relayChannel) Close() error {
	if c.r.forget(c.id) {
		return c.r.write(c.id, kindClose, nil)
	}
	return nil
}
