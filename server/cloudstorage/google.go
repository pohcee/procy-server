package cloudstorage

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"strings"

	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
)

// Google is what the service needs of Google Cloud Storage (share/storage/gcs): tokens for devices, and the check of
// a location's access. key is a service-account key (JSON); it never leaves this process.
type Google interface {
	// Token returns an OAuth2 access token from key, downscoped (Credential Access Boundary) to bucket and prefix:
	// read only (objectViewer) unless write (objectUser).
	Token(ctx context.Context, key []byte, bucket, prefix string, write bool) (storage.Token, error)
	// Check tries key on bucket and prefix: list one object, write and delete a 1-byte object under prefix, and read
	// the bucket's soft delete policy.
	Check(ctx context.Context, key []byte, bucket, prefix string) CheckResult
}

// CheckResult is what POST /storage/locations/{id}/check answers in key mode.
type CheckResult struct {
	Read   bool `json:"read"`
	Write  bool `json:"write"`
	Delete bool `json:"delete"`
	// SoftDeleteDays is how long deleted objects can be recovered (the bucket's soft delete policy, 0 = off); nil when
	// it couldn't be read.
	SoftDeleteDays *int `json:"soft_delete_days"`
	// AddOnly: the location is add-only; DeviceDelete is whether a device's token could delete the check object
	// (false is good; nil when not tried).
	AddOnly      bool  `json:"add_only"`
	DeviceDelete *bool `json:"device_delete"`
	// Marked: the bucket has the organization's label (locations without a key; nil otherwise or not read).
	Marked *bool `json:"marked"`
	// Error is the first thing that failed, in words; "" when all worked.
	Error string `json:"error,omitempty"`
}

// ErrNoGoogle is the answer of a server built without Google Cloud Storage access (NoGoogle).
var ErrNoGoogle = errors.New("this server can't reach Google Cloud Storage")

// NoGoogle is a Google that can do nothing (a server without it).
type NoGoogle struct{}

func (NoGoogle) Token(context.Context, []byte, string, string, bool) (storage.Token, error) {
	return storage.Token{}, ErrNoGoogle
}

func (NoGoogle) Check(context.Context, []byte, string, string) CheckResult {
	return CheckResult{Error: ErrNoGoogle.Error()}
}

// MaxKeyBytes is the most a service-account key may have.
const MaxKeyBytes = 16 * 1024

// serviceAccountKey is the part of a Google service-account key file that is checked.
type serviceAccountKey struct {
	Type        string `json:"type"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"` //nolint:gosec // G117: read to check it, never stored apart from the vault
	TokenURI    string `json:"token_uri"`
}

// ParseKey checks a Google service-account key (the JSON file the console downloads) and returns who it acts as
// (client_email). Its errors never quote the key.
func ParseKey(key []byte) (email string, err error) {
	bad := func(why string) (string, error) {
		return "", invalid("key", "not a Google service account key (JSON): %s", why)
	}
	if len(key) == 0 {
		return bad("empty")
	}
	if len(key) > MaxKeyBytes {
		return bad("too long")
	}
	var k serviceAccountKey
	if json.Unmarshal(key, &k) != nil { // its error may quote the key
		return bad("not JSON")
	}
	if k.Type != "service_account" {
		return bad(`"type" isn't "service_account"`)
	}
	if k.ClientEmail == "" || !strings.Contains(k.ClientEmail, "@") || hasControl(k.ClientEmail) {
		return bad(`no "client_email"`)
	}
	block, _ := pem.Decode([]byte(k.PrivateKey))
	if block == nil {
		return bad(`"private_key" isn't a PEM private key`)
	}
	if _, err := x509.ParsePKCS8PrivateKey(block.Bytes); err != nil {
		if _, err := x509.ParsePKCS1PrivateKey(block.Bytes); err != nil {
			return bad(`"private_key" can't be read`)
		}
	}
	// an RSA key and a Google token_uri (a key can't send a signed request elsewhere); gcs's errors never quote values
	if _, err := gcs.ServiceAccountKey(key, gcs.ScopeCloudPlatform); err != nil {
		return bad(strings.TrimPrefix(err.Error(), "gcs: "))
	}
	return k.ClientEmail, nil
}
