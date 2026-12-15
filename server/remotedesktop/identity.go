package remotedesktop

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// Errors of ReadIdentity.
var (
	errNotRDP = errors.New("not an RDP server")
	// ErrNotRDP: what answers isn't an RDP server.
	ErrNotRDP = errNotRDP
	// ErrNoTLS: the server only offers RDP's own encryption, which doesn't prove who it is.
	ErrNoTLS = errors.New("the RDP server offers no TLS")
)

// Identity is what an RDP server shows before anybody signs in.
type Identity struct {
	Certificate []byte // DER
	// Fingerprint is "sha256:" and the hash of the certificate as openssl and FreeRDP print it: ab:cd:….
	Fingerprint string
	// NLA: the server asks for the sign-in before it shows a screen (network level authentication).
	NLA bool
}

// Security protocols of the negotiation ([MS-RDPBCGR] 2.2.1.1.1).
const (
	protocolTLS = 1
	protocolNLA = 2

	negotiationRequest  = 1
	negotiationResponse = 2
	negotiationFailure  = 3

	failureTLSNotAllowed = 2
	failureNoCertificate = 3
)

// ReadIdentity asks an RDP server how to sign in, and reads its certificate in a TLS handshake, in which the server
// proves to own it. It sends nothing about the user, and closes conn.
func ReadIdentity(ctx context.Context, conn io.ReadWriteCloser) (*Identity, error) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	id, err := readIdentity(conn)
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return id, err
}

func readIdentity(conn io.ReadWriteCloser) (*Identity, error) {
	ask := []byte{negotiationRequest, 0, 8, 0, protocolTLS | protocolNLA, 0, 0, 0}
	if _, err := conn.Write(connectRequest(ask)); err != nil {
		return nil, err
	}
	msg, err := readTPKT(conn, maxConnectMsg)
	if err != nil {
		return nil, err
	}
	if msg[tpktHeader+1]&0xf0 != x224ConnectAnswer {
		return nil, ErrNotRDP
	}
	answer := msg[tpktHeader+x224Header:]
	if len(answer) < 8 { // it doesn't know of any other protocol than the old one
		return nil, ErrNoTLS
	}
	value := binary.LittleEndian.Uint32(answer[4:])
	id := &Identity{}
	switch {
	case answer[0] == negotiationResponse && value == protocolNLA:
		id.NLA = true
	case answer[0] == negotiationResponse && value == protocolTLS:
	case answer[0] == negotiationResponse && value == 0,
		answer[0] == negotiationFailure && (value == failureTLSNotAllowed || value == failureNoCertificate):
		return nil, ErrNoTLS
	default:
		return nil, fmt.Errorf("%w: unexpected negotiation answer %d, %d", ErrNotRDP, answer[0], value)
	}

	// Whether the certificate is the right one is for the caller to decide. Old servers are asked too: what the
	// password is sent over is decided by guacd's RDP client.
	var suites []uint16
	for _, s := range append(tls.CipherSuites(), tls.InsecureCipherSuites()...) {
		suites = append(suites, s.ID)
	}
	t := tls.Client(streamConn{conn}, &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // see above
		MinVersion:         tls.VersionTLS10,
		CipherSuites:       suites,
	})
	if err := t.Handshake(); err != nil {
		return nil, fmt.Errorf("TLS handshake: %w", err)
	}
	certs := t.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return nil, ErrNoTLS
	}
	id.Certificate = certs[0].Raw
	id.Fingerprint = fingerprint(certs[0].Raw)
	return id, nil
}

func fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02x", b)
	}
	return "sha256:" + strings.Join(parts, ":")
}

// streamConn makes a net.Conn of a stream, for the tls package, which uses neither the addresses nor the deadlines.
type streamConn struct{ io.ReadWriteCloser }

func (streamConn) LocalAddr() net.Addr              { return streamAddr{} }
func (streamConn) RemoteAddr() net.Addr             { return streamAddr{} }
func (streamConn) SetDeadline(time.Time) error      { return nil }
func (streamConn) SetReadDeadline(time.Time) error  { return nil }
func (streamConn) SetWriteDeadline(time.Time) error { return nil }

type streamAddr struct{}

func (streamAddr) Network() string { return "device" }
func (streamAddr) String() string  { return "device" }
