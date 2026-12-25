package cloudstorage

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"golang.org/x/crypto/nacl/box"

	"github.com/pohcee/procy-server/share/storage"
)

// Seal returns the JSON of secrets sealed to a device's secrets key (standard base64 of its 32-byte X25519 public
// key) with nacl/box.SealAnonymous: only the holder of the private key can open it; whoever relays it (a device
// process, a peer) can't.
func Seal(secrets storage.Secrets, secretsKey string) ([]byte, error) {
	pub, err := parseSecretsKey(secretsKey)
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(secrets) //nolint:gosec // G117: sealed below
	if err != nil {
		return nil, errors.New("cloud storage: the secrets can't be encoded")
	}
	sealed, err := box.SealAnonymous(nil, plain, pub, rand.Reader)
	clear(plain)
	if err != nil {
		return nil, fmt.Errorf("cloud storage: sealing: %w", err)
	}
	return sealed, nil
}

// Open opens what Seal sealed, with the device's private key (tests; the device client does the same).
func Open(sealed []byte, pub, priv *[32]byte) (storage.Secrets, error) {
	plain, ok := box.OpenAnonymous(nil, sealed, pub, priv)
	if !ok {
		return storage.Secrets{}, errors.New("cloud storage: the secrets can't be opened with this key")
	}
	var s storage.Secrets
	if err := json.Unmarshal(plain, &s); err != nil {
		return storage.Secrets{}, errors.New("cloud storage: the opened secrets can't be read")
	}
	return s, nil
}

func parseSecretsKey(k string) (*[32]byte, error) {
	b, err := base64.StdEncoding.DecodeString(k)
	if err != nil || len(b) != 32 {
		return nil, errors.New("cloud storage: the device's secrets key isn't standard base64 of 32 bytes")
	}
	var pub [32]byte
	copy(pub[:], b)
	return &pub, nil
}
