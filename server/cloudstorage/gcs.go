package cloudstorage

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
)

// GCS is the Google of a server: tokens and checks through share/storage/gcs. Endpoint and HTTP are for tests (the
// fake of gcs/gcstest); zero values mean Google's.
type GCS struct {
	Endpoint string
	HTTP     *http.Client
}

var _ Google = GCS{}

// source is a fresh token source of key, of scope cloud-platform: STS refuses others for downscoping, and the token
// it gives lives no longer than its source.
func source(key []byte) (gcs.TokenSource, error) {
	ts, err := gcs.ServiceAccountKey(key, gcs.ScopeCloudPlatform)
	if err != nil {
		return nil, keyError(err)
	}
	return ts, nil
}

// keyError says what is wrong with a key without quoting it (gcs's errors name fields, never values of the key, but
// a JSON error could).
func keyError(err error) error {
	return fmt.Errorf("the location's key can't be used: %w", err)
}

// Token implements Google: a token of the key's service account, downscoped by STS to bucket and prefix.
func (g GCS) Token(ctx context.Context, key []byte, bucket, prefix string, write bool) (storage.Token, error) {
	ts, err := source(key)
	if err != nil {
		return storage.Token{}, err
	}
	src, err := ts.Token(ctx)
	if err != nil {
		return storage.Token{}, fmt.Errorf("signing in with the location's key: %w", err)
	}
	tok, exp, err := gcs.Downscope(ctx, g.HTTP, src, bucket, prefix, write)
	if err != nil {
		return storage.Token{}, fmt.Errorf("limiting the token to the bucket and folder: %w", err)
	}
	return storage.Token{AccessToken: tok, Expires: exp}, nil
}

// checkTimeout bounds a whole check.
const checkTimeout = 45 * time.Second

// Check implements Google with the key's own (not downscoped) token: list one object under prefix, write and delete
// a 1-byte .procy-check-<random> object there, and read the bucket's soft delete days.
func (g GCS) Check(ctx context.Context, key []byte, bucket, prefix string) CheckResult {
	var res CheckResult
	ts, err := source(key)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	c, err := gcs.New(gcs.Options{Bucket: bucket, Endpoint: g.Endpoint, Tokens: ts, HTTP: g.HTTP, Attempts: 2,
		Backoff: 500 * time.Millisecond})
	if err != nil {
		res.Error = err.Error()
		return res
	}
	fail := func(what string, err error) {
		if res.Error == "" {
			res.Error = what + ": " + err.Error()
		}
	}
	errOne := errors.New("one is enough")
	err = c.List(ctx, prefix, "/", func(gcs.Object) error { return errOne }, func(string) error { return errOne })
	if err == nil || errors.Is(err, errOne) {
		res.Read = true
	} else {
		fail("listing", err)
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	name := prefix + ".procy-check-" + hex.EncodeToString(rnd[:])
	zero := int64(0)
	if _, err := c.Put(ctx, name, bytes.NewReader([]byte{'1'}), 1, gcs.PutOptions{IfGenerationMatch: &zero}); err != nil {
		fail("writing "+name, err)
	} else {
		res.Write = true
		if err := c.Delete(ctx, name, nil); err != nil {
			fail("deleting "+name, err)
		} else {
			res.Delete = true
		}
	}
	if days, err := c.SoftDeleteDays(ctx); err != nil {
		fail("reading the bucket's soft delete policy", err)
	} else {
		res.SoftDeleteDays = &days
	}
	return res
}
