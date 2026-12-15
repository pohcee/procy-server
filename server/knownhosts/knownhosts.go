// Package knownhosts remembers the SSH host keys of the machines reached through devices, per device and target, so
// that a changed key is noticed before a password is sent.
package knownhosts

import (
	"context"
	"net/http"
	"time"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
)

// Key is a remembered host key.
type Key struct {
	Algorithm string `db:"algorithm"`
	// Fingerprint is the SHA256:… fingerprint of the key.
	Fingerprint string `db:"fingerprint"`
	// PublicKey is the key in the SSH wire format (ssh.PublicKey.Marshal).
	PublicKey []byte    `db:"public_key"`
	AddedBy   string    `db:"added_by"`
	AddedAt   time.Time `db:"added_at"`
}

// ErrClientNotFound is returned by Put when the device doesn't exist.
var ErrClientNotFound = errors2.APIError{
	Message:    "client not found",
	HTTPStatus: http.StatusNotFound,
}

// Store stores the known host keys. Every method is scoped to the tenant carried by its context and fails with
// tenant.ErrMissing when there is none. host is compared as given: pass the one credentials.Credential.Address returns,
// so the device itself is always the same host. Keys are deleted with their device.
type Store interface {
	// Get returns the key of host:port reached through a device, nil when it is unknown.
	Get(ctx context.Context, clientID, host string, port int) (*Key, error)
	// Put remembers the key of host:port, replacing the one known. It returns ErrClientNotFound when the device
	// doesn't exist.
	Put(ctx context.Context, clientID, host string, port int, k Key) error
}
