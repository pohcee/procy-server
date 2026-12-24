// Package rdtest plays guacd and machines with Remote Desktop in tests: enough of both to check who is sent what.
// They don't speak RDP after the TLS handshake but one line for the sign-in.
package rdtest

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"fmt"
	"io"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

// Machine is a fake RDP server.
type Machine struct {
	ln net.Listener

	mu       sync.Mutex
	cert     tls.Certificate
	nla      bool
	noTLS    bool
	password string
	secrets  []string
	requests [][]byte
	conns    []net.Conn
}

// NewMachine starts a machine that asks for NLA and accepts password for every user.
func NewMachine(t testing.TB, password string) *Machine {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m := &Machine{ln: ln, cert: NewCertificate(t, big.NewInt(1)), nla: true, password: password}
	t.Cleanup(func() {
		_ = ln.Close()
		m.Drop()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			m.mu.Lock()
			m.conns = append(m.conns, c)
			m.mu.Unlock()
			go m.serve(c)
		}
	}()
	return m
}

// NewCertificate returns a self-signed certificate. Its serial number may be negative, from -1 to -128; its own
// signature isn't valid then.
func NewCertificate(t testing.TB, serial *big.Int) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	number := serial
	if serial.Sign() < 0 {
		number = big.NewInt(0x55)
	}
	template := &x509.Certificate{SerialNumber: number, Subject: pkix.Name{CommonName: "machine"}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	if serial.Sign() < 0 {
		i := bytes.Index(der, []byte{2, 1, 0x55})
		der[i+2] = byte(serial.Int64()) //nolint:gosec // G115: see above
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// Fingerprint returns that of the certificate in use.
func (m *Machine) Fingerprint() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fingerprint(m.cert.Certificate[0])
}

func fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return "sha256:" + strings.ReplaceAll(strings.TrimSpace(fmt.Sprintf("% x", sum)), " ", ":")
}

// Port returns where the machine listens, at 127.0.0.1.
func (m *Machine) Port() int { return m.ln.Addr().(*net.TCPAddr).Port }

// SetCertificate changes the certificate, as a renewal or an impostor would.
func (m *Machine) SetCertificate(c tls.Certificate) { m.set(func() { m.cert = c }) }

// SetPassword changes the password.
func (m *Machine) SetPassword(p string) { m.set(func() { m.password = p }) }

// OfferNLA says whether the machine asks for NLA; without it, for TLS.
func (m *Machine) OfferNLA(on bool) { m.set(func() { m.nla = on }) }

// OfferNoTLS makes it an old machine.
func (m *Machine) OfferNoTLS() { m.set(func() { m.noTLS = true }) }

func (m *Machine) set(f func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f()
}

// Received returns what was sent to the machine after the TLS handshakes: "domain\user password layout" for each
// sign-in.
func (m *Machine) Received() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.secrets...)
}

// Requests returns the first message of each connection.
func (m *Machine) Requests() [][]byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([][]byte(nil), m.requests...)
}

// Drop closes all connections.
func (m *Machine) Drop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.conns {
		_ = c.Close()
	}
	m.conns = nil
}

func (m *Machine) serve(c net.Conn) {
	defer c.Close()
	request := readMessage(c)
	if request == nil {
		return
	}
	m.mu.Lock()
	m.requests = append(m.requests, request)
	cert, nla, noTLS := m.cert, m.nla, m.noTLS
	m.mu.Unlock()
	asked := uint32(0)
	if n := len(request); n >= 8 && request[n-8] == 1 {
		asked = binary.LittleEndian.Uint32(request[n-4:])
	}
	chosen := uint32(1)
	if nla {
		chosen = 2
	}
	if noTLS {
		_, _ = c.Write([]byte{3, 0, 0, 11, 6, 0xd0, 0, 0, 0, 0, 0})
		return
	}
	answer := []byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0, 0, 0, 2, 0, 8, 0, 0, 0, 0, 0}
	if asked&chosen == 0 {
		answer[11], answer[15] = 3, 5 // HYBRID_REQUIRED_BY_SERVER
		_, _ = c.Write(answer)
		return
	}
	binary.LittleEndian.PutUint32(answer[15:], chosen)
	if _, err := c.Write(answer); err != nil {
		return
	}
	s := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
	if s.Handshake() != nil {
		return
	}
	line, err := bufio.NewReader(s).ReadString('\n')
	if line != "" {
		m.mu.Lock()
		m.secrets = append(m.secrets, strings.TrimSpace(line))
		m.mu.Unlock()
	}
	if err != nil {
		return
	}
	m.mu.Lock()
	ok := strings.Fields(line)[1] == m.password
	m.mu.Unlock()
	if !ok {
		_, _ = io.WriteString(s, "refused\n")
		return
	}
	_, _ = io.WriteString(s, "welcome\n")
	_, _ = io.Copy(io.Discard, s)
}

// readMessage reads a TPKT message.
func readMessage(r io.Reader) []byte {
	msg := make([]byte, 4)
	if _, err := io.ReadFull(r, msg); err != nil {
		return nil
	}
	size := int(msg[2])<<8 | int(msg[3])
	if msg[0] != 3 || size < 11 {
		return nil
	}
	msg = append(msg, make([]byte, size-4)...)
	if _, err := io.ReadFull(r, msg[4:]); err != nil {
		return nil
	}
	return msg
}

// Guacd is a fake guacd.
type Guacd struct {
	ln net.Listener
	// BeforeDial, if set, runs before the desktop is dialed, with its address.
	BeforeDial func(address string)

	// Deaf makes it miss the end of the connection to the machine, as the real one sometimes does.
	Deaf atomic.Bool
	// Slow makes it go on drawing when it is told to leave, until its connection is closed.
	Slow atomic.Bool
	// Chatty makes it send pointers without end in place of the desktop.
	Chatty atomic.Bool

	mu       sync.Mutex
	args     []string
	goodbyes int
	received [][]string
	conns    []*user
	connects []map[string]string
}

// user is a connection of the server to guacd, with a desktop if machine is set.
type user struct {
	c       net.Conn
	mu      sync.Mutex
	machine net.Conn
	input   chan struct{} // somebody has done something
}

// Args are those of guacd 1.6 that matter.
var Args = []string{"VERSION_1_5_0", "hostname", "port", "domain", "username", "password", "width", "height", "console",
	"server-layout", "security", "ignore-cert", "cert-tofu", "cert-fingerprints", "timezone", "color-depth",
	"disable-audio", "load-balance-info", "resize-method", "recording-path", "enable-drive", "disable-copy", "disable-paste"}

// NewGuacd starts a fake guacd.
func NewGuacd(t testing.TB) *Guacd {
	t.Helper()
	g, err := listenGuacd("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Stop)
	return g
}

func listenGuacd(address string) (*Guacd, error) {
	ln, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	g := &Guacd{ln: ln, args: Args}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			u := &user{c: c, input: make(chan struct{}, 1)}
			g.mu.Lock()
			g.conns = append(g.conns, u)
			g.mu.Unlock()
			go g.serve(u)
		}
	}()
	return g, nil
}

// Address is where it listens.
func (g *Guacd) Address() string { return g.ln.Addr().String() }

// SetArgs changes the parameters it knows, as another version would.
func (g *Guacd) SetArgs(args []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.args = args
}

// Stop ends it and all connections.
func (g *Guacd) Stop() {
	_ = g.ln.Close()
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, u := range g.conns {
		u.close()
	}
}

func (u *user) close() {
	u.mu.Lock()
	defer u.mu.Unlock()
	_ = u.c.Close()
	if u.machine != nil {
		_ = u.machine.Close()
	}
}

// Desktops returns how many desktops are open.
func (g *Guacd) Desktops() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, u := range g.conns {
		u.mu.Lock()
		if u.machine != nil {
			n++
		}
		u.mu.Unlock()
	}
	return n
}

// Connects returns the parameters of each desktop.
func (g *Guacd) Connects() []map[string]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]map[string]string(nil), g.connects...)
}

// Goodbyes returns how many desktops were ended properly.
func (g *Guacd) Goodbyes() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.goodbyes
}

// Received returns the instructions sent to guacd after the handshakes, without those that only keep it awake.
func (g *Guacd) Received() [][]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([][]string(nil), g.received...)
}

// Send sends an instruction to everybody with a desktop.
func (g *Guacd) Send(elements ...string) {
	g.mu.Lock()
	conns := append([]*user(nil), g.conns...)
	g.mu.Unlock()
	for _, u := range conns {
		u.mu.Lock()
		if u.machine != nil {
			_, _ = u.c.Write(Instruction(elements...))
		}
		u.mu.Unlock()
	}
}

// Instruction returns an instruction as it is sent.
func Instruction(elements ...string) []byte {
	var b strings.Builder
	for i, e := range elements {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%d.%s", utf8.RuneCountInString(e), e)
	}
	b.WriteByte(';')
	return []byte(b.String())
}

// ReadInstruction reads one instruction.
func ReadInstruction(r *bufio.Reader) ([]string, error) {
	var elements []string
	for {
		n, err := r.ReadString('.')
		if err != nil {
			return nil, err
		}
		size, err := strconv.Atoi(strings.TrimSuffix(n, "."))
		if err != nil {
			return nil, err
		}
		var e strings.Builder
		for range size {
			c, _, err := r.ReadRune()
			if err != nil {
				return nil, err
			}
			e.WriteRune(c)
		}
		elements = append(elements, e.String())
		c, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		if c == ';' {
			return elements, nil
		}
	}
}

func (g *Guacd) serve(u *user) {
	defer func() {
		u.close()
		u.mu.Lock()
		u.machine = nil
		u.mu.Unlock()
	}()
	r := bufio.NewReader(u.c)
	send := func(elements ...string) {
		u.mu.Lock()
		defer u.mu.Unlock()
		_, _ = u.c.Write(Instruction(elements...))
	}
	i, err := ReadInstruction(r)
	if err != nil || i[0] != "select" || i[1] != "rdp" {
		return
	}
	g.mu.Lock()
	args := g.args
	g.mu.Unlock()
	send(append([]string{"args"}, args...)...)
	for i[0] != "connect" {
		if i, err = ReadInstruction(r); err != nil {
			return
		}
	}
	p := map[string]string{}
	for n, name := range args {
		p[name] = i[n+1]
	}
	g.mu.Lock()
	g.connects = append(g.connects, p)
	g.mu.Unlock()
	send("ready", "$connection")
	send("cursor", "0", "0", "-2", "0", "0", "64", "64")
	send("nop")
	for g.Chatty.Load() {
		if _, err = u.c.Write(Instruction("cursor", strings.Repeat("x", 4000))); err != nil {
			return
		}
	}
	go g.desktop(u, p, send)
	for {
		if i, err = ReadInstruction(r); err != nil {
			return
		}
		if i[0] == "disconnect" {
			g.mu.Lock()
			g.goodbyes++
			g.mu.Unlock()
			for g.Slow.Load() {
				if _, err = u.c.Write(Instruction("rect", "stale")); err != nil {
					return
				}
				time.Sleep(time.Millisecond)
			}
			return
		}
		if i[0] == "mouse" || i[0] == "key" {
			select {
			case u.input <- struct{}{}:
			default:
			}
		}
		if i[0] != "nop" {
			g.mu.Lock()
			g.received = append(g.received, i)
			g.mu.Unlock()
		}
	}
}

func (g *Guacd) desktop(u *user, p map[string]string, send func(...string)) {
	address := net.JoinHostPort(p["hostname"], p["port"])
	if g.BeforeDial != nil {
		g.BeforeDial(address)
	}
	c, err := net.Dial("tcp", address)
	if err != nil {
		send("error", "Connection failed (server unreachable?)", "519")
		return
	}
	defer c.Close()
	token := p["load-balance-info"] + "\r\n"
	protocol := byte(1)
	if p["security"] == "nla" {
		protocol = 2
	}
	//nolint:gosec // G115: the token is short
	request := append([]byte{3, 0, 0, byte(19 + len(token)), byte(14 + len(token)), 0xe0, 0, 0, 0, 0, 0}, token...)
	request = append(request, 1, 0, 8, 0, protocol, 0, 0, 0)
	if _, err = c.Write(request); err != nil {
		return
	}
	answer := readMessage(c)
	if len(answer) < 19 || answer[11] != 2 || answer[15] != protocol {
		send("error", "Server refused connection (wrong security type?)", "519")
		return
	}
	s := tls.Client(c, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // checked here
	if s.Handshake() != nil || p["ignore-cert"] == "true" ||
		fingerprint(s.ConnectionState().PeerCertificates[0].Raw) != p["cert-fingerprints"] {
		send("error", "SSL/TLS connection failed (untrusted/self-signed certificate?)", "519")
		return
	}
	_, _ = fmt.Fprintf(s, "%s\\%s %s %s\n", p["domain"], p["username"], p["password"], p["server-layout"])
	line, err := bufio.NewReader(s).ReadString('\n')
	if err != nil || line != "welcome\n" {
		send("error", "Authentication failure (invalid credentials?)", "769")
		return
	}
	u.mu.Lock()
	u.machine = c
	u.mu.Unlock()
	// The real one now waits for the network, although it has the picture already, until a second is over or somebody
	// has done something.
	select {
	case <-u.input:
	case <-time.After(time.Second):
	}
	send("size", "-2", "11", "16")
	send("size", "0", p["width"], p["height"])
	send("sync", "1", "1")
	_, _ = io.Copy(io.Discard, s)
	if !g.Deaf.Load() {
		send("error", "Upstream error.", "515")
	}
}
