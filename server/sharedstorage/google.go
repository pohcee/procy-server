package sharedstorage

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
)

// Google is what shared storage needs of Google Cloud Storage (share/storage/gcs). source is an access token of an
// account with access to the bucket (scope cloud-platform); it never leaves this process.
type Google interface {
	// KeyToken signs in with a service-account key (JSON) and returns its access token.
	KeyToken(ctx context.Context, key []byte) (token string, expires time.Time, err error)
	// Downscope exchanges source for a token limited to grants (absolute folders of bucket, at most MaxGrants): one
	// Credential Access Boundary rule each, objectUser when Write, else objectViewer.
	Downscope(ctx context.Context, source, bucket string, grants []Grant) (token string, expires time.Time, err error)
	// ListDeleted lists the soft-deleted objects under prefix.
	ListDeleted(ctx context.Context, source, bucket, prefix string) ([]Deleted, error)
	// Restore brings back the soft-deleted generation of name.
	Restore(ctx context.Context, source, bucket, name string, generation int64) error
}

// Deleted is a soft-deleted object: it can be restored until HardDeleteAt.
type Deleted struct {
	Name         string    `json:"name"`
	Size         int64     `json:"size"`
	Generation   int64     `json:"generation"`
	DeletedAt    time.Time `json:"deleted_at"`
	HardDeleteAt time.Time `json:"hard_delete_at"`
}

// GCS is Google's Cloud Storage (share/storage/gcs). Endpoint and HTTP are for tests; zero values mean Google's.
type GCS struct {
	Endpoint string
	HTTP     *http.Client
}

var _ Google = GCS{}

// KeyToken implements Google.
func (g GCS) KeyToken(ctx context.Context, key []byte) (string, time.Time, error) {
	ts, err := gcs.ServiceAccountKey(key, gcs.ScopeCloudPlatform)
	if err != nil {
		return "", time.Time{}, err
	}
	tok, err := ts.Token(ctx)
	// a key's token lives an hour; the downscoped tokens made from it live no longer
	return tok, time.Now().Add(time.Hour), err
}

// MaxDeletedListed is the most deleted objects listed at once.
const MaxDeletedListed = 1000

// errNeedsNewGCS is the answer of what needs share/storage v0.2.0 (more than one downscoping rule, soft-deleted
// objects) in a server built without it.
var errNeedsNewGCS = errors.New("this server can't do this with Google Cloud Storage yet")
