// Package storage runs a device's cloud storage (share/storage): copies between folders or shared drives and a Google
// Cloud Storage bucket, and cloud drives through the procy program. The server sends the whole desired set
// (put_storage); the work goes on while the client is disconnected, and only short-lived tokens need the server.
package storage

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/crypto/nacl/box"

	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/storage"
)

// KeyFile is the name of the secrets key in data_dir.
const KeyFile = "storage.key"

// KeyPath is the secrets key's path in dataDir.
func KeyPath(dataDir string) string { return filepath.Join(dataDir, KeyFile) }

// SecretsKey is the device's X25519 key to which the server seals secrets (nacl/box.SealAnonymous): tokens and share
// passwords. Only this client can open them; the server's device processes and peers relay them.
type SecretsKey struct {
	pub, priv [32]byte
}

// LoadOrCreateKey reads the secrets key in dataDir and makes it if there is none, readable only by its owner (as the
// device key). A damaged or unreadable key is an error and is never replaced: the server seals to the public key of
// the connection request, so a new key only needs a restart, but replacing a file we can't read could hide a mistake.
func LoadOrCreateKey(dataDir string) (*SecretsKey, error) {
	if dataDir == "" {
		return nil, errors.New("no data_dir is set")
	}
	if _, err := os.Stat(dataDir); err != nil {
		return nil, fmt.Errorf("the data folder for %s: %w", KeyPath(dataDir), err)
	}
	path := KeyPath(dataDir)
	b, err := session.ReadPrivateFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		priv, gerr := ecdh.X25519().GenerateKey(rand.Reader)
		if gerr != nil {
			return nil, gerr
		}
		der, merr := x509.MarshalPKCS8PrivateKey(priv)
		if merr != nil {
			return nil, merr
		}
		b = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
		switch werr := session.WritePrivateFile(path, b); {
		case errors.Is(werr, session.ErrFileExists):
			b, err = session.ReadPrivateFile(path) // made meanwhile: use that one
		case werr != nil:
			return nil, fmt.Errorf("can't write the secrets key %s: %w", path, werr)
		default:
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}
	return parseKey(path, b)
}

func parseKey(path string, b []byte) (*SecretsKey, error) {
	block, _ := pem.Decode(b)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("the secrets key %s is damaged: no PKCS#8 PEM block", path)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("the secrets key %s is damaged: %w", path, err)
	}
	priv, ok := parsed.(*ecdh.PrivateKey)
	if !ok || priv.Curve() != ecdh.X25519() {
		return nil, fmt.Errorf("the secrets key %s isn't an X25519 key", path)
	}
	k := &SecretsKey{}
	copy(k.priv[:], priv.Bytes())
	copy(k.pub[:], priv.PublicKey().Bytes())
	return k, nil
}

// Public is the public key as the connection request carries it (SecretsKey): standard base64 of 32 bytes.
func (k *SecretsKey) Public() string { return base64.StdEncoding.EncodeToString(k.pub[:]) }

// Open opens Put.Sealed.
func (k *SecretsKey) Open(sealed []byte) (storage.Secrets, error) {
	var s storage.Secrets
	plain, ok := box.OpenAnonymous(nil, sealed, &k.pub, &k.priv)
	if !ok {
		return s, errors.New("the secrets weren't sealed to this device's secrets key")
	}
	if err := json.Unmarshal(plain, &s); err != nil {
		return s, fmt.Errorf("the secrets can't be read: %w", err)
	}
	return s, nil
}

// Seal is what the server does: for tests, and for a tool that checks a device's key.
func Seal(publicKey string, s storage.Secrets) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(raw) != 32 {
		return nil, errors.New("not a secrets key")
	}
	var pub [32]byte
	copy(pub[:], raw)
	plain, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return box.SealAnonymous(nil, plain, &pub, rand.Reader)
}
