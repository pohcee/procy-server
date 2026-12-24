package blobstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
)

// The nodes of a cluster must share one store. With a bucket that is a matter of the same name; with a directory,
// each node may have mounted something else at the same path, and would then not find what the others recorded.
// A store holds a random ID, made by the first node that looks for it (ID); the nodes publish the ID they see in the
// database and compare.

// idName is the blob that holds the store's ID.
const idName = "store-id"

// idBytes is the length of an ID, in bytes before hex.
const idBytes = 16

// ID returns the store's ID, and makes it if the store has none. Put makes it at most once: of nodes that make it at
// the same time, one wins and the others read the winner's.
func ID(ctx context.Context, s Store) (string, error) {
	for range 3 {
		b, err := s.Get(ctx, idName)
		if err == nil {
			id := string(b)
			if v, err := hex.DecodeString(id); err != nil || len(v) != idBytes {
				return "", fmt.Errorf("blobstore: the store's ID (%s) isn't one: %q", idName, b)
			}
			return id, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return "", err
		}
		v := make([]byte, idBytes)
		_, _ = rand.Read(v)
		id := hex.EncodeToString(v)
		switch err := s.Put(ctx, idName, []byte(id)); {
		case err == nil:
			return id, nil
		case !errors.Is(err, ErrExists):
			return "", err
		}
		// another node made it first, or a retried write of this one found its own: read it
	}
	return "", errors.New("blobstore: the store's ID can't be read back")
}

// Open opens the store of kind ("directory" or "gcs") at dir or in bucket.
func Open(kind, dir, bucket string) (Store, error) {
	switch kind {
	case "directory":
		return OpenDir(dir)
	case "gcs":
		return NewGCS(GCSOptions{Bucket: bucket})
	}
	return nil, fmt.Errorf("blobstore: unknown store %q", kind)
}
