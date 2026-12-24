// Package blobstore keeps blobs (the parts of desktop recordings) outside the database: in a directory, or in a Google
// Cloud Storage bucket. Blobs are written once and never replaced. What they hold is sealed by the caller before it
// gets here: a store sees only names, sizes and encrypted bytes.
package blobstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Errors of a Store.
var (
	// ErrExists: Put found a blob of that name. Nothing was written.
	ErrExists = errors.New("blobstore: the blob exists already")
	// ErrNotFound: Get found no blob of that name.
	ErrNotFound = errors.New("blobstore: no such blob")
	// ErrInvalidName: the name or prefix is not one that a store takes (see ValidName).
	ErrInvalidName = errors.New("blobstore: invalid name")
	// ErrTooLarge: the blob is larger than MaxBlobBytes.
	ErrTooLarge = errors.New("blobstore: the blob is too large")
)

// MaxBlobBytes is the largest blob a store takes or returns. Blobs are sent and checked in one piece, so that a
// failure costs at most one blob sent again.
const MaxBlobBytes = 32 << 20

// Info describes a stored blob.
type Info struct {
	Name string
	Size int64
	// Modified is when the blob was written, by the store's clock.
	Modified time.Time
}

// Store keeps blobs. Names are checked with ValidName; a name that fails the check is refused with ErrInvalidName, so
// no name reaches outside the store.
type Store interface {
	// Put writes a blob that doesn't exist yet. It returns ErrExists, and changes nothing, if one of that name exists.
	// When Put returns nil, the blob is stored durably and Get returns it whole.
	Put(ctx context.Context, name string, data []byte) error
	// Get returns a blob, or ErrNotFound.
	Get(ctx context.Context, name string) ([]byte, error)
	// Delete deletes a blob. A blob that doesn't exist is not an error.
	Delete(ctx context.Context, name string) error
	// List calls fn for every blob whose name starts with prefix, in no particular order, until fn returns an error,
	// which List returns. A blob written or deleted while List runs may be seen or not.
	List(ctx context.Context, prefix string, fn func(Info) error) error
}

// Cleaner is implemented by stores that can be left with parts of interrupted writes (a directory).
type Cleaner interface {
	// RemoveLeftovers removes what interrupted writes that started before then left behind, and returns how many.
	RemoveLeftovers(ctx context.Context, before time.Time) (int, error)
}

// Limits of names. A bucket takes names of up to 1024 bytes; a file system names of up to 255 bytes per part.
const (
	maxNameBytes    = 1024
	maxSegmentBytes = 200
)

// ValidName checks a blob name: parts separated by '/', each of 1 to 200 bytes of a-z, 0-9, '_', '-', '=' and '.',
// not starting with '.'. Lower case only, so that names stay apart on file systems that ignore case; no part starts
// with '.', so that no name is "." or "..", and a directory's own temporary files (".tmp-") can't be named.
func ValidName(name string) error {
	if name == "" || len(name) > maxNameBytes {
		return fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	for _, seg := range strings.Split(name, "/") {
		if !validSegment(seg) {
			return fmt.Errorf("%w: %q", ErrInvalidName, name)
		}
	}
	return nil
}

func validSegment(seg string) bool {
	if seg == "" || len(seg) > maxSegmentBytes || seg[0] == '.' {
		return false
	}
	for i := 0; i < len(seg); i++ {
		if !nameByte(seg[i]) {
			return false
		}
	}
	return true
}

func nameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '=' || c == '.'
}

// ValidPrefix checks a prefix of List: "" (everything), or the start of a valid name, which may end with '/'.
func ValidPrefix(prefix string) error {
	if prefix == "" {
		return nil
	}
	if err := ValidName(strings.TrimSuffix(prefix, "/")); err != nil {
		return fmt.Errorf("%w: prefix %q", ErrInvalidName, prefix)
	}
	return nil
}

// checkPrefix is where Check writes.
const checkPrefix = "check/"

// Check writes a blob to s, reads it back, finds it in a list, deletes it and makes sure it is gone. It returns an
// error that says which of these failed.
func Check(ctx context.Context, s Store) error {
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	name := checkPrefix + hex.EncodeToString(nonce)
	data := []byte("procy blob store check " + hex.EncodeToString(nonce))
	if err := s.Put(ctx, name, data); err != nil {
		return fmt.Errorf("can't write to the store: %w", err)
	}
	if err := s.Put(ctx, name, []byte("other")); !errors.Is(err, ErrExists) {
		_ = s.Delete(ctx, name)
		return fmt.Errorf("the store replaced a blob that existed (expected it to refuse): %v", err)
	}
	got, err := s.Get(ctx, name)
	if err != nil {
		_ = s.Delete(ctx, name)
		return fmt.Errorf("can't read from the store: %w", err)
	}
	if string(got) != string(data) {
		_ = s.Delete(ctx, name)
		return errors.New("the store returned other bytes than were written")
	}
	found := false
	err = s.List(ctx, name, func(i Info) error {
		found = found || i.Name == name
		return nil
	})
	if err != nil || !found {
		_ = s.Delete(ctx, name)
		return fmt.Errorf("can't list the store (the blob just written is missing: %t): %v", !found, err)
	}
	if err := s.Delete(ctx, name); err != nil {
		return fmt.Errorf("can't delete from the store: %w", err)
	}
	if _, err := s.Get(ctx, name); !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("a deleted blob can still be read: %v", err)
	}
	// what checks that stopped halfway left
	var old []string
	_ = s.List(ctx, checkPrefix, func(i Info) error {
		if time.Since(i.Modified) > time.Hour {
			old = append(old, i.Name)
		}
		return nil
	})
	for _, n := range old {
		_ = s.Delete(ctx, n)
	}
	return nil
}
