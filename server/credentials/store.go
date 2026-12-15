package credentials

import (
	"context"
	"net/http"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
)

// Record is a stored credential.
type Record struct {
	Credential
	// Secret is the encrypted secret, "" without one (SecretNone).
	Secret string `json:"-" db:"secret"`
}

// ErrClientNotFound is returned by a Store when the device a credential is for doesn't exist.
var ErrClientNotFound = errors2.APIError{
	Message:    "client not found",
	HTTPStatus: http.StatusNotFound,
}

// Store stores the credentials of devices. Every method is scoped to the tenant carried by its context and fails with
// tenant.ErrMissing when there is none.
//
// The store keeps the defaults: a device with credentials of a type has exactly one default among them, also with
// concurrent writes. Credentials are deleted with their device.
type Store interface {
	// List returns the credentials of a device, defaults first, then by id (the oldest first).
	List(ctx context.Context, clientID string) ([]Record, error)
	// Get returns the credential id of a device, nil when there is none.
	Get(ctx context.Context, clientID string, id int64) (*Record, error)
	// Insert stores r and sets its ID and Default: the first credential of its type is the default, and one given as
	// the default takes it over. It returns ErrClientNotFound when the device doesn't exist.
	Insert(ctx context.Context, r *Record) error
	// InsertFirst is Insert only if the device has no credential of r's type yet; it reports whether it stored r.
	InsertFirst(ctx context.Context, r *Record) (bool, error)
	// Update changes the credential r.ID of device r.ClientID and reports whether it exists. Type, CreatedAt and
	// CreatedBy are never changed, and the fields of the secret (Secret, SecretKind, HasPassphrase, Fingerprint) only
	// with withSecret. Default true moves the default here, false leaves it where it is.
	Update(ctx context.Context, r *Record, withSecret bool) (bool, error)
	// Delete deletes a credential and reports whether it existed. Without it, the oldest one left of its type becomes
	// the default if it was.
	Delete(ctx context.Context, clientID string, id int64) (bool, error)
}
