// Package sshkeys keeps the personal SSH keys of API users: private keys that sign in to devices as their owner, and
// that nobody else can use or read. The private half is encrypted with the vault's key, and additionally locked with
// the owner's passphrase if there is one, which is never stored.
//
// Nothing in this package returns a private key except Service.PrivateKey, which is for signing in.
package sshkeys

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
)

// Key is a personal key without its private half.
type Key struct {
	ID   int64  `json:"id" db:"id"`
	Name string `json:"name" db:"name"`
	// Login is the username to sign in with on every device; "" for one that depends on the device.
	Login string `json:"username" db:"login"`
	// PublicKey is the public half as a line of authorized_keys.
	PublicKey string `json:"public_key" db:"public_key"`
	// Fingerprint is the SHA256:… fingerprint of the public half.
	Fingerprint string `json:"fingerprint" db:"fingerprint"`
	// HasPassphrase: the private half is stored locked, and its passphrase is asked for when the key is used.
	HasPassphrase bool `json:"has_passphrase" db:"has_passphrase"`
	Default       bool `json:"default" db:"is_default"`
	// CLI: the procy command line may sign in with it (POST /me/ssh-keys/{id}/sign), its owner's choice.
	CLI        bool       `json:"cli" db:"cli"`
	CreatedAt  time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at" db:"updated_at"`
	LastUsedAt *time.Time `json:"last_used_at" db:"last_used_at"`
	// Choice is the id of the choice of how the user signs in that a key without a passphrase belongs to (Service.Use).
	Choice string `json:"-" db:"choice"`
}

// Summary is what administrators see of a member's key.
type Summary struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Fingerprint string     `json:"fingerprint"`
	CreatedAt   time.Time  `json:"created_at"`
	LastUsedAt  *time.Time `json:"last_used_at"`
}

// Summary returns what administrators see of k.
func (k Key) Summary() Summary {
	return Summary{ID: k.ID, Name: k.Name, Fingerprint: k.Fingerprint, CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt}
}

// Input is what a user gives to add a key.
type Input struct {
	Name    string `json:"name"`
	Login   string `json:"username"`
	Default bool   `json:"default"`
	// Generate makes a new Ed25519 key; otherwise PrivateKey is the key to keep.
	Generate   bool   `json:"generate"`
	PrivateKey string `json:"private_key"`
	// Passphrase locks the stored key. It must be the one of PrivateKey if that is encrypted.
	Passphrase string `json:"passphrase"`
	// CLI lets the procy command line sign in with the key (Key.CLI). nil: true for a generated key, false for an
	// imported one, which may be used elsewhere too.
	CLI *bool `json:"cli"`
}

const redacted = "[redacted]"

// String hides the secrets from logs and error messages.
func (in Input) String() string {
	return fmt.Sprintf("ssh key input (%q, secrets %s)", in.Name, redacted)
}

// GoString is String.
func (in Input) GoString() string { return in.String() }

// MarshalJSON hides the secrets: they never belong in an audit log entry.
func (in Input) MarshalJSON() ([]byte, error) { return json.Marshal(in.String()) }

// Change is what can be changed of a key.
type Change struct {
	Name    string `json:"name"`
	Login   string `json:"username"`
	Default bool   `json:"default"`
	// CLI changes Key.CLI; nil leaves it as it is.
	CLI *bool `json:"cli"`
}

// MaxPerUser is how many keys a user may have in an organization.
const MaxPerUser = 20

// Record is a stored key.
type Record struct {
	Key
	// Secret is the encrypted private half.
	Secret string `json:"-" db:"secret"`
}

// String hides the secret, encrypted as it is.
func (r Record) String() string { return fmt.Sprintf("ssh key %d %s", r.ID, r.Fingerprint) }

// GoString is String.
func (r Record) GoString() string { return r.String() }

var (
	// ErrNotFound is returned for a key that the user doesn't have.
	ErrNotFound = errors2.APIError{Message: "SSH key not found", HTTPStatus: http.StatusNotFound}
	// ErrExists is returned by Store.Insert for a key that the user has already.
	ErrExists = errors2.APIError{Message: "you have added this SSH key already", HTTPStatus: http.StatusConflict}
	// ErrTooMany is returned by Store.Insert for a user with MaxPerUser keys.
	ErrTooMany = errors2.APIError{Message: fmt.Sprintf("you can have at most %d SSH keys: delete one first", MaxPerUser), HTTPStatus: http.StatusConflict}
	// ErrUserNotFound is returned by Store.Insert for a user who doesn't exist, where the storage knows the users.
	ErrUserNotFound = errors2.APIError{Message: "user not found", HTTPStatus: http.StatusNotFound}
)

// Target is an address reached through a device.
type Target struct {
	ClientID string
	Host     string
	Port     int
}

// Store stores the keys of users, and what else is known of how they sign in. Every method is scoped to the tenant
// carried by its context and fails with tenant.ErrMissing when there is none, and never reaches another user's key.
//
// A user with keys has exactly one default among them, also with concurrent writes. Keys are deleted with their user
// where the storage knows the users; elsewhere the caller does it.
type Store interface {
	// List returns the keys of a user, the default first, then the oldest first.
	List(ctx context.Context, username string) ([]Key, error)
	// Get returns a key of a user, nil when there is none.
	Get(ctx context.Context, username string, id int64) (*Record, error)
	// Insert stores r and sets its ID and Default: the first key of a user is the default, and one given as the
	// default takes it over.
	Insert(ctx context.Context, username string, r *Record) error
	// Update changes the name, login, CLI and UpdatedAt of key k.ID and reports whether it exists. Default true moves the
	// default here, false leaves it where it is.
	Update(ctx context.Context, username string, k *Key) (bool, error)
	// Delete deletes a key and reports whether it existed. The oldest one left becomes the default if it was.
	Delete(ctx context.Context, username string, id int64) (bool, error)
	// DeleteAll deletes the keys of a user, and everything else that the store keeps of them, and returns the keys.
	DeleteAll(ctx context.Context, username string) ([]Key, error)
	// DeleteUnlocked deletes the keys without a passphrase of a user that have another Choice, all with "", and returns
	// them.
	DeleteUnlocked(ctx context.Context, username, choice string) ([]Key, error)
	// Touch sets when a key was last used and reports whether the user still has the key.
	Touch(ctx context.Context, username string, id int64, at time.Time) (bool, error)
	// Rename gives everything of a user to another username, in place of what that had. It does nothing where the
	// storage renames it with the user.
	Rename(ctx context.Context, from, to string) error

	// LastLogin returns the username that the user last chose to sign in with at a target, "" when none is known.
	LastLogin(ctx context.Context, username string, t Target) (string, error)
	// SetLastLogin remembers it.
	SetLastLogin(ctx context.Context, username string, t Target, login string) error

	// ForeignPassword returns what the service knows of who chose how the user's login signs in, "" for
	// nothing. It belongs to the login, in every organization it is a member of.
	ForeignPassword(ctx context.Context, username string) (string, error)
	// SetForeignPassword stores that.
	SetForeignPassword(ctx context.Context, username, mark string) error
	// SwapForeignPassword stores mark if was is still what ForeignPassword returns, and reports whether it is.
	SwapForeignPassword(ctx context.Context, username, was, mark string) (bool, error)
}
