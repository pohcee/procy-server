package introduce

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	// RelayVersion is the DeviceVersion from which a client takes browsers through the server.
	RelayVersion = 2
	// RelayHost and RelayPort are the address of the stream that the server opens to such a client for a browser. No
	// client reads it as an address.
	RelayHost = "procy-direct"
	RelayPort = 1
	// MaxFrame is the most bytes of a frame: 32 KiB of a stream, and what is around it.
	MaxFrame = 64 << 10
)

// RelayRequest is the first frame to the device: which browser comes through the server.
type RelayRequest struct {
	Token string `json:"token"`
	// Key is the browser's public key (P-256, 65 bytes) in base64url. The token has its KeyFingerprint.
	Key string `json:"key"`
	// Test is as in OfferRequest.
	Test bool `json:"test,omitempty"`
}

// KeyFingerprint is that of a browser's key for a connection through the server, written as those of certificates.
func KeyFingerprint(key []byte) string {
	sum := sha256.Sum256(key)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// WriteFrame writes b with its length in front, in one piece.
func WriteFrame(w io.Writer, b []byte) error {
	if len(b) > MaxFrame {
		return errors.New("the frame is too large")
	}
	out := make([]byte, 4, 4+len(b))
	binary.BigEndian.PutUint32(out, uint32(len(b))) // #nosec G115 -- checked
	_, err := w.Write(append(out, b...))
	return err
}

// ReadFrame reads what WriteFrame wrote.
func ReadFrame(r io.Reader) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n > MaxFrame {
		return nil, errors.New("the frame is too large")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}
