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

// The nodes of a cluster must share one store. With a bucket that is a matter of the same name; with a directory,
// each node may have mounted something else at the same path, and would then not find what the others recorded.
// Each node leaves a mark in the store when it starts (Announce); a node that can't see the mark of a live node
// doesn't share its store (Unshared).

const nodesPrefix = "nodes/"

func nodePrefix(node string) string { return nodesPrefix + hex.EncodeToString([]byte(node)) + "/" }

// Announce leaves the mark of node in s, then removes its older marks, so that a node checking meanwhile always finds
// one.
func Announce(ctx context.Context, s Store, node string, now time.Time) error {
	if node == "" {
		return errors.New("blobstore: a node needs a name to announce itself")
	}
	nonce := make([]byte, 8)
	_, _ = rand.Read(nonce)
	p := nodePrefix(node)
	mark := fmt.Sprintf("%s%d-%s", p, now.UnixMilli(), hex.EncodeToString(nonce))
	if err := s.Put(ctx, mark, []byte(node)); err != nil {
		return err
	}
	var old []string
	if err := s.List(ctx, p, func(i Info) error {
		if i.Name != mark {
			old = append(old, i.Name)
		}
		return nil
	}); err != nil {
		return err
	}
	for _, n := range old {
		if err := s.Delete(ctx, n); err != nil {
			return err
		}
	}
	return nil
}

// Unshared returns the nodes of live whose mark isn't in s: they keep their recordings somewhere else. live should
// hold only nodes that started with a release that announces itself, a while ago.
func Unshared(ctx context.Context, s Store, live []string) ([]string, error) {
	seen := map[string]bool{}
	if err := s.List(ctx, nodesPrefix, func(i Info) error {
		rest := strings.TrimPrefix(i.Name, nodesPrefix)
		if h, _, ok := strings.Cut(rest, "/"); ok {
			if b, err := hex.DecodeString(h); err == nil {
				seen[string(b)] = true
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var missing []string
	for _, n := range live {
		if !seen[n] {
			missing = append(missing, n)
		}
	}
	return missing, nil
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
