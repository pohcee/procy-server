// Package preferences keeps the settings of API users that follow them to every browser: one JSON object per user.
package preferences

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"unicode/utf8"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
)

// MaxBytes is the largest document stored for a user.
const MaxBytes = 64 * 1024

// Empty is the document of a user without preferences.
const Empty = "{}"

var (
	// ErrInvalid is returned by Merge for a patch that is not a JSON object.
	ErrInvalid = errors2.APIError{
		Message:    "preferences must be a JSON object",
		HTTPStatus: http.StatusBadRequest,
	}
	// ErrTooLarge is returned by Merge when the document would be larger than MaxBytes.
	ErrTooLarge = errors2.APIError{
		Message:    "preferences are limited to 64 KiB",
		HTTPStatus: http.StatusRequestEntityTooLarge,
	}
	// ErrUserNotFound is returned by Merge for a user who doesn't exist, where the storage knows the users.
	ErrUserNotFound = errors2.APIError{
		Message:    "user not found",
		HTTPStatus: http.StatusNotFound,
	}
)

// Store stores the preferences. Every method is scoped to the tenant carried by its context and fails with
// tenant.ErrMissing when there is none.
type Store interface {
	// Get returns the user's document, Empty when there is none.
	Get(ctx context.Context, username string) (json.RawMessage, error)
	// Merge puts the top-level members of patch into the user's document, removing those that are null, and returns
	// the result. Concurrent merges of different members are both kept.
	Merge(ctx context.Context, username string, patch json.RawMessage) (json.RawMessage, error)
	// Delete removes the user's document, if there is one.
	Delete(ctx context.Context, username string) error
}

// Apply returns doc with the top-level members of patch: for Store implementations.
func Apply(doc, patch json.RawMessage) (json.RawMessage, error) {
	var changes map[string]json.RawMessage
	if !utf8.Valid(patch) || json.Unmarshal(patch, &changes) != nil || changes == nil {
		return nil, ErrInvalid
	}
	members := map[string]json.RawMessage{}
	if err := json.Unmarshal(doc, &members); err != nil {
		return nil, err
	}
	for k, v := range changes {
		if bytes.Equal(v, []byte("null")) {
			delete(members, k)
			continue
		}
		members[k] = v
	}
	merged, err := json.Marshal(members)
	if err != nil {
		return nil, err
	}
	if len(merged) > MaxBytes {
		return nil, ErrTooLarge
	}
	return merged, nil
}
