package direct

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"
)

// Identity is the device's permanent key, with its certificate. The browser knows the certificate's
// fingerprint from whoever sends it here, and refuses any other: so nobody in between can pose as the device.
type Identity struct {
	key  *ecdsa.PrivateKey
	cert *x509.Certificate
}

// LoadOrCreateIdentity reads the identity from a PEM file, and makes it if there is no such file. A damaged file is an
// error and is never replaced.
func LoadOrCreateIdentity(path string) (*Identity, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return createIdentity(path)
	}
	if err != nil {
		return nil, err
	}
	id := &Identity{}
	for {
		var p *pem.Block
		if p, b = pem.Decode(b); p == nil {
			break
		}
		switch p.Type {
		case "PRIVATE KEY":
			k, kerr := x509.ParsePKCS8PrivateKey(p.Bytes)
			if kerr != nil {
				return nil, fmt.Errorf("%s: %w", path, kerr)
			}
			id.key, _ = k.(*ecdsa.PrivateKey)
		case "CERTIFICATE":
			if id.cert, err = x509.ParseCertificate(p.Bytes); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
		}
	}
	if id.key == nil || id.cert == nil || !id.key.PublicKey.Equal(id.cert.PublicKey) {
		return nil, fmt.Errorf("%s doesn't hold a key and its certificate", path)
	}
	return id, nil
}

// NewIdentity makes an identity that isn't kept.
func NewIdentity() (*Identity, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, err
	}
	tpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "WebRTC"},
		// only the fingerprint counts; clocks of devices are often wrong
		NotBefore: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &Identity{key: key, cert: cert}, nil
}

func createIdentity(path string) (*Identity, error) {
	id, err := NewIdentity()
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(id.key)
	if err != nil {
		return nil, err
	}
	out := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: id.cert.Raw})...)
	// whole or not at all: a half-written key would never be replaced
	if err = writePrivate(path, "", out); err != nil {
		return nil, err
	}
	return id, nil
}

// Fingerprint is the certificate's, with SHA-256: "AB:CD:…".
func (i *Identity) Fingerprint() string {
	sum := sha256.Sum256(i.cert.Raw)
	parts := make([]string, len(sum))
	for n, b := range sum {
		parts[n] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// NormalFingerprint is a SHA-256 fingerprint as this package writes it, "AB:CD:…", also from "sha-256 ab:cd:…" as in SDP.
func NormalFingerprint(s string) string {
	s, _ = cutPrefixFold(strings.TrimSpace(s), "sha-256 ")
	return strings.ToUpper(strings.TrimSpace(s))
}

func (i *Identity) certificate() webrtc.Certificate {
	return webrtc.CertificateFromX509(i.key, i.cert)
}
