package sharedstorage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/share/storage/gcs"
)

// Google is what shared storage needs of Google Cloud Storage (share/storage/gcs). source is an access token of an
// account with access to the bucket (scope cloud-platform); it never leaves this process.
type Google interface {
	// KeyToken signs in with a service-account key (JSON) and returns its access token and the key's account
	// (client_email).
	KeyToken(ctx context.Context, key []byte) (token, account string, expires time.Time, err error)
	// ShortToken returns a token of the service account account (scope cloud-platform) that lives lifetime
	// (iamcredentials generateAccessToken, called with source). source's account needs the role Service Account Token
	// Creator on account (on itself when the same): without, ErrTokenCreator; ErrIAMAPIOff and ErrNoAccount too.
	ShortToken(ctx context.Context, source, account string, lifetime time.Duration) (token string, expires time.Time, err error)
	// Downscope exchanges source for a token limited to grants (absolute folders of bucket, at most MaxGrants): one
	// Credential Access Boundary rule each, objectUser when Write, else objectViewer.
	Downscope(ctx context.Context, source, bucket string, grants []Grant) (token string, expires time.Time, err error)
	// ListDeleted lists the soft-deleted objects under prefix.
	ListDeleted(ctx context.Context, source, bucket, prefix string) ([]Deleted, error)
	// Restore brings back the soft-deleted generation of name; ErrFileExists when an object of that name exists (it is
	// never replaced).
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
	// UserAgent is sent on the server's own bucket requests (listing and restoring deleted files), so that the
	// usage logs of Procy storage leave them out (procystorage.UserAgent); "": the default.
	UserAgent string
	// IAMEndpoint replaces https://iamcredentials.googleapis.com (tests).
	IAMEndpoint string
}

// ErrTokenCreator: the account may not make short-lived tokens of the account asked for (it lacks the role Service
// Account Token Creator on it).
var ErrTokenCreator = errors.New("the service account may not make short-lived tokens: give it the role " +
	"Service Account Token Creator (roles/iam.serviceAccountTokenCreator) on itself")

// ErrIAMAPIOff: the IAM Service Account Credentials API is off in the project of the account.
var ErrIAMAPIOff = errors.New("the IAM Service Account Credentials API (iamcredentials.googleapis.com) is off in the " +
	"project of the service account")

// ErrFileExists: a file of the name to restore exists now (409 file_exists); nothing was replaced.
var ErrFileExists = errors2.APIError{Message: "A file with this name exists now: rename or delete it first.",
	HTTPStatus: http.StatusConflict, ErrCode: "file_exists"}

// ErrNoAccount: Google doesn't know the service account (deleted, or a wrong address).
var ErrNoAccount = errors.New("Google doesn't know the service account")

var _ Google = GCS{}

// KeyToken implements Google.
func (g GCS) KeyToken(ctx context.Context, key []byte) (string, string, time.Time, error) {
	var k struct {
		ClientEmail string `json:"client_email"`
	}
	if err := json.Unmarshal(key, &k); err != nil {
		return "", "", time.Time{}, fmt.Errorf("the key is no service account key (JSON): %w", err)
	}
	ts, err := gcs.ServiceAccountKey(key, gcs.ScopeCloudPlatform)
	if err != nil {
		return "", "", time.Time{}, err
	}
	tok, err := ts.Token(ctx)
	// a key's token lives an hour
	return tok, k.ClientEmail, time.Now().Add(time.Hour), err
}

// MaxDeletedListed is the most deleted objects listed at once.
const MaxDeletedListed = 1000
