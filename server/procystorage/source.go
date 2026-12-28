package procystorage

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/tenant"
)

// Source gives the server's own access to Procy storage: source tokens (scope cloud-platform) to downscope to an
// organization's folder (gcs.Downscope), the bucket, and each organization's folder in it.
type Source interface {
	Token(ctx context.Context) (string, error)
	Bucket() string
	Prefix(tid tenant.ID) string
}

type source struct {
	cfg    Config
	tokens gcs.TokenSource
}

// NewSource returns the Source of cfg. Its credentials are the file cfg.Credentials; else the file in
// $GOOGLE_APPLICATION_CREDENTIALS; else gcloud's application default credentials; else the metadata server of a
// Google Cloud machine (its service account). A service account key is used with scope cloud-platform, which
// downscoping needs.
func NewSource(cfg Config) (Source, error) {
	ts, err := credentials(cfg.Credentials)
	if err != nil {
		return nil, err
	}
	return &source{cfg: cfg, tokens: ts}, nil
}

func credentials(path string) (gcs.TokenSource, error) {
	if path == "" {
		path = os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")
	}
	if path == "" {
		return gcs.DeviceCredentials("")
	}
	b, err := os.ReadFile(path) //nolint:gosec // the server's configuration names it
	if err != nil {
		return nil, fmt.Errorf("procy storage: credentials: %w", err)
	}
	var k struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(b, &k); err != nil {
		return nil, fmt.Errorf("procy storage: credentials %s are not JSON", path)
	}
	if k.Type == "service_account" {
		ts, err := gcs.ServiceAccountKey(b, gcs.ScopeCloudPlatform)
		if err != nil {
			return nil, fmt.Errorf("procy storage: credentials %s: %w", path, err)
		}
		return ts, nil
	}
	return gcs.DeviceCredentials(path)
}

func (s *source) Token(ctx context.Context) (string, error) { return s.tokens.Token(ctx) }

func (s *source) Bucket() string { return s.cfg.Bucket }

func (s *source) Prefix(tid tenant.ID) string { return s.cfg.OrgPrefix(tid) }

// tokenSource is the gcs.TokenSource of a Source.
type tokenSource struct{ s Source }

func (t tokenSource) Token(ctx context.Context) (string, error) { return t.s.Token(ctx) }

// Credentials returns the server's own Google credentials as NewSource finds them (path: [cloud_storage]
// procy_credentials), of scope cloud-platform.
func Credentials(path string) (gcs.TokenSource, error) { return credentials(path) }
