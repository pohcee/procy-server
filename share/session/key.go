// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Key is a device's or a person's Ed25519 key. The zero Key has no fingerprint and no certificate.
type Key struct{ k *keyData }

type keyData struct {
	fingerprint string
	cert        tls.Certificate
}

const fingerprintPrefix = "SHA256:"

// errKeyExists is what writeNewKeyFile returns when the file appeared meanwhile.
var errKeyExists = errors.New("key file exists")

// LoadOrCreateKey reads the key at path, and creates it only if the file doesn't exist (with its folder, 0700). A
// damaged or unreadable file is an error that names the file, and the file stays as it is.
func LoadOrCreateKey(path string) (Key, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		return parseKey(path, b)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return Key{}, fmt.Errorf("can't read the key %s: %w", path, err)
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Key{}, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return Key{}, err
	}
	b = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Key{}, fmt.Errorf("can't make the folder of the key %s: %w", path, err)
	}
	switch err := writeNewKeyFile(path, b); {
	case errors.Is(err, errKeyExists):
		// Another program made it meanwhile: use that one.
		if b, err = os.ReadFile(path); err != nil {
			return Key{}, fmt.Errorf("can't read the key %s: %w", path, err)
		}
	case err != nil:
		return Key{}, fmt.Errorf("can't write the key %s: %w", path, err)
	}
	return parseKey(path, b)
}

func parseKey(path string, b []byte) (Key, error) {
	block, _ := pem.Decode(b)
	if block == nil || block.Type != "PRIVATE KEY" {
		return Key{}, fmt.Errorf("the key %s is damaged: no PKCS#8 PEM block", path)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return Key{}, fmt.Errorf("the key %s is damaged: %w", path, err)
	}
	priv, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return Key{}, fmt.Errorf("the key %s isn't an Ed25519 key", path)
	}
	return newKey(priv)
}

func newKey(priv ed25519.PrivateKey) (Key, error) {
	pub := priv.Public().(ed25519.PublicKey)
	spki, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return Key{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "procy"},
		NotBefore:             time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return Key{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return Key{}, err
	}
	return Key{&keyData{
		fingerprint: fingerprintOfSPKI(spki),
		cert:        tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv, Leaf: leaf},
	}}, nil
}

// Fingerprint is "SHA256:" and the unpadded base64 of the SHA-256 of the key's SPKI DER.
func (k Key) Fingerprint() string {
	if k.k == nil {
		return ""
	}
	return k.k.fingerprint
}

// Certificate is self-signed and valid from 1970 to 9999; its dates are never checked.
func (k Key) Certificate() tls.Certificate {
	if k.k == nil {
		return tls.Certificate{}
	}
	return k.k.cert
}

func (k Key) isZero() bool { return k.k == nil }

func fingerprintOfSPKI(spki []byte) string {
	sum := sha256.Sum256(spki)
	return fingerprintPrefix + base64.RawStdEncoding.EncodeToString(sum[:])
}

// ParseFingerprint checks the form of a fingerprint ("SHA256:" and 43 characters of unpadded standard base64 of 32
// bytes) and returns it unchanged.
func ParseFingerprint(s string) (string, error) {
	body, ok := strings.CutPrefix(s, fingerprintPrefix)
	if !ok || len(body) != 43 {
		return "", fmt.Errorf("%q isn't a key fingerprint (SHA256: and 43 characters)", s)
	}
	if b, err := base64.RawStdEncoding.Strict().DecodeString(body); err != nil || len(b) != sha256.Size {
		return "", fmt.Errorf("%q isn't a key fingerprint (SHA256: and 43 characters)", s)
	}
	return s, nil
}

// FingerprintOf is the fingerprint of the key of cert; "" for nil.
func FingerprintOf(cert *x509.Certificate) string {
	if cert == nil {
		return ""
	}
	return fingerprintOfSPKI(cert.RawSubjectPublicKeyInfo)
}

// tempKeyPath is a new file name next to path.
func tempKeyPath(path string) string {
	var r [8]byte
	_, _ = rand.Read(r[:])
	return path + ".tmp-" + hex.EncodeToString(r[:])
}
