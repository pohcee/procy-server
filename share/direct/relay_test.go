package direct

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/direct/introduce"
)

// relayBrowser is what web/src/relay.ts does.
type relayBrowser struct {
	t    *testing.T
	conn net.Conn
	keys relayKeys
	sent uint64
	got  uint64
}

// dialRelay connects to s with the token; code is the refusal.
func dialRelay(t *testing.T, s *Service, token string, test bool) (b *relayBrowser, code string) {
	t.Helper()
	mine, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub := mine.PublicKey().Bytes()
	c, d := net.Pipe()
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	go s.Relay(context.Background(), introduce.RelayRequest{Token: token, Key: base64.RawURLEncoding.EncodeToString(pub), Test: test}, d)
	first, err := introduce.ReadFrame(c)
	if err != nil {
		t.Fatal(err)
	}
	var a struct {
		relayAnswer
		Error
	}
	if err = json.Unmarshal(first, &a); err != nil {
		t.Fatal(err)
	}
	if a.Code != "" {
		return nil, a.Code
	}
	dec := func(s string) []byte {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	cert, key, sig := dec(a.Cert), dec(a.Key), dec(a.Sig)
	if introduce.KeyFingerprint(cert) != introduce.NormalFingerprint(s.Fingerprint()) {
		t.Fatal("another device's certificate")
	}
	x, err := x509.ParseCertificate(cert)
	if err != nil {
		t.Fatal(err)
	}
	tr := relayTranscript(pub, key, cert, token)
	digest := sha256.Sum256(tr)
	if !ecdsa.Verify(x.PublicKey.(*ecdsa.PublicKey), digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("the signature is wrong")
	}
	theirs, err := ecdh.P256().NewPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := mine.ECDH(theirs)
	if err != nil {
		t.Fatal(err)
	}
	b = &relayBrowser{t: t, conn: c}
	if b.keys, err = newRelayKeys(shared, tr); err != nil {
		t.Fatal(err)
	}
	return b, ""
}

func (b *relayBrowser) send(stream uint32, kind byte, data string) {
	b.t.Helper()
	p := append(binary.BigEndian.AppendUint32(nil, stream), kind)
	p = append(p, data...)
	if err := introduce.WriteFrame(b.conn, b.keys.toDevice.Seal(nil, nonce(b.sent), p, nil)); err != nil {
		b.t.Fatal(err)
	}
	b.sent++
}

func (b *relayBrowser) read() (stream uint32, kind byte, data string, err error) {
	f, err := introduce.ReadFrame(b.conn)
	if err != nil {
		return 0, 0, "", err
	}
	p, err := b.keys.toBrowser.Open(nil, nonce(b.got), f, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	b.got++
	return binary.BigEndian.Uint32(p), p[4], string(p[5:]), nil
}

func TestRelay(t *testing.T) {
	addr, seen := echo(t)
	s := newService(t, func(c *Config) {
		c.Target = addr
		c.CheckRelay = func(token, fp string) error {
			if token != "good" || len(fp) != 95 {
				return errors.New("no")
			}
			return nil
		}
	})
	if _, code := dialRelay(t, s, "bad", false); code != CodeRefused {
		t.Errorf("another token: %q", code)
	}
	if _, code := dialRelay(t, s, "good", true); code != CodeBadRequest {
		t.Errorf("a test at a program's service: %q", code)
	}
	b, code := dialRelay(t, s, "good", false)
	if code != "" {
		t.Fatal(code)
	}
	b.send(0, kindText, message{Hello: Version}.encode())
	if id, _, text, err := b.read(); err != nil || id != 0 || !strings.Contains(text, "hello") {
		t.Fatalf("%d %q %v", id, text, err)
	}
	b.send(1, kindText, message{More: 1 << 20}.encode())
	b.send(1, kindBinary, "ping")
	got := ""
	for got != "ping" {
		id, kind, data, err := b.read()
		if err != nil {
			t.Fatal(err)
		}
		if id == 1 && kind == kindBinary {
			got += data
		}
	}
	if p := <-seen; p.Secret != testSecret {
		t.Errorf("the program saw %+v", p)
	}
	if st := s.Sessions(); len(st) != 1 || st[0].Path != "relay" || st[0].Received != 4 {
		t.Errorf("%+v", st)
	}
	if made, failed := s.net.Luck(); made != nil || failed != nil {
		t.Error("it says nothing about direct connections")
	}
	// a frame that somebody between changed ends the connection
	f := b.keys.toDevice.Seal(nil, nonce(b.sent), []byte{0, 0, 0, 1, kindBinary, 'x'}, nil)
	f[0] ^= 1
	_ = introduce.WriteFrame(b.conn, f)
	for {
		if _, _, _, err := b.read(); err != nil {
			break
		}
	}
	for start := time.Now(); s.Browsers() > 0; time.Sleep(5 * time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatal("the session is still there")
		}
	}
}

func TestSpeedProgram(t *testing.T) {
	p := newSpeedProgram()
	_, _ = p.Write([]byte("u"))
	_, _ = p.Write([]byte("p\nabc"))
	_, _ = p.Write(bytes.Repeat([]byte("x"), 1000))
	_ = p.CloseWrite()
	b := make([]byte, 100)
	if n, err := p.Read(b); err != nil || string(b[:n]) != `{"bytes":1003}` {
		t.Errorf("%q %v", b[:n], err)
	}
	_ = p.Close()
	p = newSpeedProgram()
	if _, err := p.Write([]byte("GET / HTTP/1.1\r\n")); err == nil {
		t.Error("something else was taken")
	}
	_ = p.Close()
}

func TestShareProgram(t *testing.T) {
	path := t.TempDir() + "/" + ProgramFile
	p, err := WriteProgram(path, "", Program{Target: "127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	if err = ShareProgram(path, "", p); err != nil {
		t.Error(err)
	}
}
